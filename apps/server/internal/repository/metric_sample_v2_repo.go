package repository

import (
	"sort"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

// metricV2InsertBatchSize 是单条批量插入的分批大小（避免单 SQL 参数过多触达驱动上限）。
// 写入协程每次 flush 攒约 200 行，分批主要作上界保护。
const metricV2InsertBatchSize = 200

// MetricSampleV2Repository 提供 P4 指标批日表（metric_sample_YYYYMMDD）的数据访问（FR-144）：
// 按行内 bucket_start_ms 定当日表、跨日批自动拆分、幂等批量写（唯一键冲突忽略并计去重）。
type MetricSampleV2Repository struct {
	db        *gorm.DB
	archiveDB *gorm.DB // 归档库连接，供冷查询并表（FR-152）；nil 表示不可达 / 未配置
}

// NewMetricSampleV2Repository 构造仓库。
func NewMetricSampleV2Repository(db *gorm.DB) *MetricSampleV2Repository {
	return &MetricSampleV2Repository{db: db}
}

// WithTx 返回绑定到事务的仓库副本（供内部事务复用；对外接口仍以 FlushDaily 为主）。
func (r *MetricSampleV2Repository) WithTx(tx *gorm.DB) *MetricSampleV2Repository {
	return &MetricSampleV2Repository{db: tx}
}

// SetArchiveDB 注入归档库连接供冷查询（includeArchived）并表（FR-152，见 ADR-0066）。
func (r *MetricSampleV2Repository) SetArchiveDB(archiveDB *gorm.DB) { r.archiveDB = archiveDB }

// HasArchive 归档库连接是否就绪（冷查询可用性）。
func (r *MetricSampleV2Repository) HasArchive() bool { return r.archiveDB != nil }

// FlushDaily 幂等批量写一批（可能跨日）聚合行到各自当日表，返回被唯一键去重的行数。
//
// 流程：① 按 bucket_start_ms 的 UTC 日期分组；② 事务外按需建各当日表（DDL 在 MySQL 触发隐式提交，
// 必须在事务外，见 store.EnsureDailyTable）；③ 一个事务内逐日 OnConflict{DoNothing} 批插到其当日表，
// 汇总去重数。任一日写失败整事务回滚，交由上层重试（幂等，重放安全）。
func (r *MetricSampleV2Repository) FlushDaily(rows []model.MetricSampleV2) (deduplicated int, err error) {
	if len(rows) == 0 {
		return 0, nil
	}
	byDay := groupRowsByDay(rows)
	// 先在事务外确保所有目标日表存在（DDL 隐式提交，不能置于下面的事务内）。
	tableByDay := make(map[time.Time]string, len(byDay))
	for day := range byDay {
		name, ensureErr := store.EnsureDailyTable(r.db, &model.MetricSampleV2{}, day)
		if ensureErr != nil {
			return 0, ensureErr
		}
		tableByDay[day] = name
	}
	err = r.db.Transaction(func(tx *gorm.DB) error {
		for day, dayRows := range byDay {
			dedup, insErr := insertBatchIgnore(tx, tableByDay[day], dayRows)
			if insErr != nil {
				return insErr
			}
			deduplicated += dedup
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deduplicated, nil
}

// insertBatchIgnore 幂等批插到指定日表：唯一键 (server_id, bucket_start_ms) 冲突即忽略，
// 返回被去重（未插入）的行数（= 期望行数 − 实际插入行数）。
func insertBatchIgnore(tx *gorm.DB, tableName string, rows []model.MetricSampleV2) (int, error) {
	res := tx.Table(tableName).
		Clauses(clause.OnConflict{DoNothing: true}).
		CreateInBatches(&rows, metricV2InsertBatchSize)
	if res.Error != nil {
		return 0, res.Error
	}
	deduplicated := len(rows) - int(res.RowsAffected)
	if deduplicated < 0 {
		deduplicated = 0
	}
	return deduplicated, nil
}

// QueryRange 查一组 server 在 [fromMs, toMs] 的 5s 聚合行（跨日并表、bucket_start_ms 升序）。
// serverIDs 必填（1000+ 子服禁全量扫，§5.2）；查询侧严禁隐式建表——逐日 HasTable 判存在，缺表跳过。
func (r *MetricSampleV2Repository) QueryRange(keys []ServerKey, fromMs, toMs int64, namespaceIDs []uint) ([]model.MetricSampleV2, error) {
	return r.queryRangeOn(r.db, keys, fromMs, toMs, namespaceIDs)
}

// QueryRangeCold 冷查询并表（FR-152，spec §4.4）：对热 + 归档连接执行同构区间查询，
// 应用层按 (server_id, bucket_start_ms) 去重保热侧并表（无分页，整段交上层按 step 聚合）。归并后仍按 bucket 升序。
func (r *MetricSampleV2Repository) QueryRangeCold(keys []ServerKey, fromMs, toMs int64, namespaceIDs []uint) ([]model.MetricSampleV2, error) {
	if len(keys) == 0 {
		return []model.MetricSampleV2{}, nil
	}
	hot, err := r.queryRangeOn(r.db, keys, fromMs, toMs, namespaceIDs)
	if err != nil {
		return nil, err
	}
	arcDB, cancelArc := withColdArchiveBudget(r.archiveDB)
	defer cancelArc()
	arc, err := r.queryRangeOn(arcDB, keys, fromMs, toMs, namespaceIDs)
	if err != nil {
		return nil, err
	}
	merged := unionColdRows(hot, arc, metricSampleDedupKey)
	sort.Slice(merged, func(i, j int) bool { return merged[i].BucketStartMs < merged[j].BucketStartMs })
	return merged, nil
}

// queryRangeOn 在指定连接上按 [fromMs, toMs] 跨日并表查聚合行（bucket 升序、缺表跳过、禁隐式建表）。
func (r *MetricSampleV2Repository) queryRangeOn(db *gorm.DB, keys []ServerKey, fromMs, toMs int64, namespaceIDs []uint) ([]model.MetricSampleV2, error) {
	if len(keys) == 0 {
		return []model.MetricSampleV2{}, nil
	}
	out := make([]model.MetricSampleV2, 0, 256)
	for _, day := range utcDaysBetween(fromMs, toMs) {
		name := store.DailyTableName(model.MetricSampleV2{}.TableName(), day)
		if !db.Migrator().HasTable(name) {
			continue
		}
		// serverId 只在 namespace 内唯一：pinned 键按 (namespace_id, server_id) 复合精确匹配，
		// 裸键退化为既有语义；scope namespace 过滤对全部分支依旧生效（AND）。
		q := db.Table(name).
			Where("bucket_start_ms >= ? AND bucket_start_ms <= ?", fromMs, toMs)
		q = serverKeyCond(q, keys)
		if len(namespaceIDs) > 0 {
			q = q.Where("namespace_id IN ?", namespaceIDs)
		}
		var rows []model.MetricSampleV2
		if err := q.Order("bucket_start_ms ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// metricSampleDedupKey 冷查询去重键：(namespace_id, server_id, bucket_start_ms)——范围内多 namespace 同名服样本并表不得互吞。
func metricSampleDedupKey(s model.MetricSampleV2) string {
	return strconv.FormatUint(uint64(s.NamespaceID), 10) + "\x00" + s.ServerID + "\x00" + strconv.FormatInt(s.BucketStartMs, 10)
}

// groupRowsByDay 按 bucket_start_ms 对应的 UTC 日（零点）分组，支撑跨日批拆分。
func groupRowsByDay(rows []model.MetricSampleV2) map[time.Time]([]model.MetricSampleV2) {
	byDay := make(map[time.Time][]model.MetricSampleV2)
	for _, row := range rows {
		day := utcDayStart(row.BucketStartMs)
		byDay[day] = append(byDay[day], row)
	}
	return byDay
}

// utcDayStart 把毫秒时间戳归到其 UTC 当日零点，作日表分组键。
func utcDayStart(ms int64) time.Time {
	t := time.UnixMilli(ms).UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
