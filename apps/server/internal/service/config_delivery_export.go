package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// 配置下发数据导出（FR-285，见 docs/specs/config-delivery-feature-gate/spec.md §9）。
//
// 存在意义：FR-284 关掉配置下发能力后，已有数据**不删表**（spec §9.3），但运维仍需要一条
// 「把历史搬到 JianManager」的单向通道。导出是这个通道的起点——它必须回答三件事：
//   - 完整性：不只当前 head，全部历史版本都要在（否则追溯断链）
//   - 可追溯：created_by / created_at 一并不丢（否则导过去也说不清谁改的）
//   - 一致性：导出期间不能边导边改（否则同一份 bundle 内部自相矛盾）
//
// 与 git 单向导出（FR-47）的分工：那条路径导出的是**生效源层的可读快照**（供外部检视）；
// 本条导出的是**全量数据库行的迁移包**（供 JM 导入），两者目的不同，故不共用实现。
//
// # 为什么按「列名 → 值」泛化导出，而不是逐表定义 DTO
//
// 迁移包的可信度取决于「有没有悄悄少导一列」。逐表写 DTO 时，新增一列忘加字段是静默的：
// 编译通过、测试通过，直到 JM 侧发现数据缺一块。改用 map[列名]值 + 全部列导出，
// 使「模型加列」自动被覆盖，唯一需要维护的是表名单本身。
//
// # 为什么不导出 legacy v1 的 config_item / file_object
//
// spec §9.1 的包结构只列了 V2 配置中心（config_file / config_layer_version）、文件资产、
// 交付变更单与覆盖集四组表。legacy v1 两张源层表（config_item / file_object 及其 revision）
// 不在其中——这是 spec 的**覆盖缺口**，已在实现报告里单独指出，不擅自扩大包结构以免
// JM 侧导入器拿到未定义的数据。

// 导出格式（spec §9.1 的 format 取值）。
const (
	// ExportFormatBundle 是 tar.gz 包（默认；spec §9.1 的目录结构）。
	ExportFormatBundle = "bundle"
	// ExportFormatNDJSON 是单文件 ndjson（gzip）；用于小体量人工检视与流式导入。
	ExportFormatNDJSON = "ndjson"
)

// 四个导出分组名（与 spec §9.1 的请求 include 取值一致）。
const (
	ExportGroupConfig       = "config"
	ExportGroupFileAssets   = "file-assets"
	ExportGroupDelivery     = "delivery"
	ExportGroupOverrideSets = "override-sets"
)

// exportFormatVersion 是包格式版本；JM 侧据此判断能否无损导入。
// 结构变更（增删目录 / 改 manifest 字段语义）必须升版本，让旧导入器显式拒绝而不是误读。
const exportFormatVersion = "beacon-config-delivery-bundle/v1"

// 单表导出上限：防止一次导出把控制面内存打满（导出是低频人工操作，撞上限属异常部署）。
// 撞上限直接报错而非截断——**静默截断的迁移包比导不出来更危险**。
const exportMaxRowsPerTable = 500000

// exportMaxContentBytes 是内容总字节上限（1 GiB）。配置内容是文本，正常部署远达不到；
// 该上限同样是「撞了就报错」而不是截断。
const exportMaxContentBytes = 1 << 30

// exportTables 是分组 → 表名列表（spec §9.1 的包结构真源）。
//
// 顺序即写包顺序（同组内按此序），保证同一份数据两次导出的 tar 条目顺序一致，
// 便于用哈希对比两次导出的差异（排查「导出是否稳定」时省事）。
var exportTables = map[string][]string{
	ExportGroupConfig:       {"config_file", "config_layer_version"},
	ExportGroupFileAssets:   {"file_asset"},
	ExportGroupDelivery:     {"change_order", "change_order_item", "delivery_config_artifact"},
	ExportGroupOverrideSets: {"file_override_set", "file_override_set_revision"},
}

// exportGroupOrder 固定分组在包内的出现顺序（map 遍历顺序不稳定，必须显式排序）。
var exportGroupOrder = []string{ExportGroupConfig, ExportGroupFileAssets, ExportGroupDelivery, ExportGroupOverrideSets}

// ExportManifest 是包内 manifest.json 的结构（spec §9.1：导出时间、版本、条数统计）。
type ExportManifest struct {
	// 包格式版本（见 exportFormatVersion）
	FormatVersion string `json:"formatVersion"`
	// 导出完成时间（UTC）
	ExportedAt time.Time `json:"exportedAt"`
	// 导出的控制面版本
	BeaconVersion string `json:"beaconVersion"`
	// 请求的分组（按 exportGroupOrder 排序后）
	Include []string `json:"include"`
	// 请求的格式
	Format string `json:"format"`
	// 分组统计
	Groups []ExportManifestGroup `json:"groups"`
	// 内容寻址条目清单（配置原始内容）
	Contents []ExportManifestContent `json:"contents"`
	// 内容条目数 / 总字节数（便于导入前预估体量）
	ContentCount int   `json:"contentCount"`
	ContentBytes int64 `json:"contentBytes"`
	// 行总数（各组各表之和）
	RowCount int `json:"rowCount"`
	// 敏感值说明：本包内的敏感配置**原样导出**（这是迁移不是展示），导入方须按密级保管
	Note string `json:"note"`
}

// ExportManifestGroup 是某分组的统计。
type ExportManifestGroup struct {
	// 分组名
	Name string `json:"name"`
	// 组内各表
	Tables []ExportManifestTable `json:"tables"`
}

// ExportManifestTable 是某表的统计。
type ExportManifestTable struct {
	// 表名
	Table string `json:"table"`
	// 包内相对路径
	File string `json:"file"`
	// 行数
	Rows int `json:"rows"`
}

// ExportManifestContent 是内容寻址条目的清单行。
type ExportManifestContent struct {
	// 内容 sha256（小写 hex）
	SHA256 string `json:"sha256"`
	// 包内相对路径
	File string `json:"file"`
	// 字节数
	SizeBytes int64 `json:"sizeBytes"`
}

// ExportRequest 是导出请求（spec §9.1）。include 为空表示四组全导。
type ExportRequest struct {
	// 分组列表：config / file-assets / delivery / override-sets
	Include []string
	// 格式：bundle（默认）/ ndjson
	Format string
}

// ExportMeta 是导出请求的审计元信息（谁 / 从哪）。
type ExportMeta struct {
	// 操作者
	Operator string
	// 来源 IP
	ClientIP string
}

// ExportRowTable 是导出的单表数据。
type ExportRowTable struct {
	// 表名
	Table string
	// 行（列名 → 值，全部列，泛化导出见文件头说明）
	Rows []map[string]any
}

// ExportGroup 是一个导出分组。
type ExportGroup struct {
	// 分组名
	Name string
	// 组内各表
	Tables []ExportRowTable
}

// ExportContent 是一条内容寻址的原始内容。
type ExportContent struct {
	// 内容 sha256（小写 hex）
	SHA256 string
	// 原始字节
	Bytes []byte
}

// ExportBundle 是一次导出的完整内存快照（已收集完、待写包）。
//
// 分「收集」与「写包」两段是刻意的：收集阶段的错误还能回一个正常的 JSON 错误体；
// 一旦开始写 tar 字节，状态码与响应头都已发出，任何错误都只能表现为下载流中断。
// 故 handler 的调用顺序永远是：Prepare → 写头 → WriteTo。
type ExportBundle struct {
	// manifest 元信息
	Manifest ExportManifest
	// 分组数据（按 exportGroupOrder 排序）
	Groups []ExportGroup
	// 内容寻址条目（按 sha256 升序，去重后）
	Contents []ExportContent
}

// ConfigDeliveryExportService 提供配置下发数据的导出（FR-285）。
type ConfigDeliveryExportService struct {
	db      *gorm.DB
	audit   *repository.AuditLogRepository
	version string
	now     func() time.Time
}

// NewConfigDeliveryExportService 构造导出服务。version 为控制面版本（写入 manifest）。
func NewConfigDeliveryExportService(db *gorm.DB, audit *repository.AuditLogRepository, version string) *ConfigDeliveryExportService {
	return &ConfigDeliveryExportService{db: db, audit: audit, version: version, now: func() time.Time { return time.Now().UTC() }}
}

// normalizeExportRequest 校验并规整导出请求；未知分组 / 未知格式一律 INVALID_PARAM。
func normalizeExportRequest(req ExportRequest) (ExportRequest, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = ExportFormatBundle
	}
	if format != ExportFormatBundle && format != ExportFormatNDJSON {
		return ExportRequest{}, apperr.ErrInvalidParam
	}
	var include []string
	if len(req.Include) == 0 {
		include = append(include, exportGroupOrder...)
	} else {
		seen := make(map[string]struct{}, len(req.Include))
		for _, raw := range req.Include {
			name := strings.TrimSpace(raw)
			if _, ok := exportTables[name]; !ok {
				return ExportRequest{}, apperr.ErrInvalidParam
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
		}
		// 按固定顺序重排：请求里的顺序不该影响包内布局（两次同样内容的导出应可逐字节比对）
		for _, name := range exportGroupOrder {
			if _, ok := seen[name]; ok {
				include = append(include, name)
			}
		}
	}
	return ExportRequest{Include: include, Format: format}, nil
}

// Prepare 在只读快照事务内收集导出内容；出错时尚未写出任何字节，调用方仍可回正常错误体。
//
// 一致性（spec §9.2「导出期间加只读锁」）：全部读操作在**同一个只读事务**内完成。
// 选数据库快照而非进程内读写锁，原因有两条：
//   - 配置写入走的是控制面进程内的事务路径，但**同一份数据也可能被另一个进程实例或运维工具改**，
//     进程内锁拦不住这些；数据库快照对所有写入者一致生效。
//   - 只读事务不阻塞任何正常写入（不会把一次导出变成一次全站写冻结），代价只是快照期的 MVCC 压力。
func (s *ConfigDeliveryExportService) Prepare(ctx context.Context, req ExportRequest, meta ExportMeta) (*ExportBundle, error) {
	normalized, err := normalizeExportRequest(req)
	if err != nil {
		return nil, err
	}
	snapshot, done, err := s.beginSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	bundle, err := s.collect(snapshot, normalized)
	if err != nil {
		// 失败路径审计尽力而为：此时敏感数据尚未发出，留痕失败不改变已拒绝的事实。
		_ = s.recordAudit(meta, normalized, nil, model.ResultFail, err.Error())
		return nil, err
	}
	bundle.Manifest.ExportedAt = s.now()
	bundle.Manifest.BeaconVersion = s.version
	return bundle, nil
}

// beginSnapshot 开启只读快照事务，返回事务句柄与「务必调用」的收尾函数。
//
// sqlite（glebarez/modernc）对 ReadOnly 事务选项支持不完整，故在**开启失败**时回退到普通事务：
// 单连接的 sqlite 部署下写与读本就串行，快照语义由 WAL 的读一致性保证。
// MySQL 走 REPEATABLE READ + ReadOnly，这是本文件真正的并发一致性来源。
//
// 隔离级别必须**显式**给 REPEATABLE READ 而不是依赖默认：MySQL 的默认虽是这个，
// 但会话 / 全局可改成 READ COMMITTED——那种级别下事务内每次 SELECT 看到的是各自时刻的
// 已提交快照，并发清理（如回收站清扫）会让迁移包里文件行与版本链行来自不同时间点，
// 「一致性导出」的承诺就静默失效了。
func (s *ConfigDeliveryExportService) beginSnapshot(ctx context.Context) (*gorm.DB, func(), error) {
	base := s.db.WithContext(ctx)
	tx := base.Begin(&sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if tx.Error == nil {
		return tx, func() { _ = tx.Rollback().Error }, nil
	}
	slog.Debug("只读事务不可用，回退为普通事务导出", "原因", tx.Error)
	tx = base.Begin()
	if tx.Error != nil {
		return nil, nil, fmt.Errorf("开启导出快照事务失败: %w", tx.Error)
	}
	return tx, func() { _ = tx.Rollback().Error }, nil
}

// collect 按分组收集全部表数据与内容寻址条目。
func (s *ConfigDeliveryExportService) collect(snapshot *gorm.DB, req ExportRequest) (*ExportBundle, error) {
	bundle := &ExportBundle{Manifest: ExportManifest{
		FormatVersion: exportFormatVersion,
		Include:       req.Include,
		Format:        req.Format,
		Note:          "敏感配置按原样导出（迁移用途，非展示）；请按密级保管本包",
	}}
	contents := newExportContentSet()
	for _, groupName := range req.Include {
		group := ExportGroup{Name: groupName}
		for _, table := range exportTables[groupName] {
			rows, err := loadExportRows(snapshot, table)
			if err != nil {
				return nil, err
			}
			group.Tables = append(group.Tables, ExportRowTable{Table: table, Rows: rows})
			bundle.Manifest.RowCount += len(rows)
		}
		bundle.Groups = append(bundle.Groups, group)
	}
	// 内容寻址只在 config 组出现：file_asset 是索引（内容在 agent 本机），交付工件内容在磁盘 blob。
	if containsExportGroup(req.Include, ExportGroupConfig) {
		if err := collectConfigContents(snapshot, contents); err != nil {
			return nil, err
		}
	}
	bundle.Contents = contents.sorted()
	bundle.Manifest.ContentCount = len(bundle.Contents)
	for _, content := range bundle.Contents {
		bundle.Manifest.ContentBytes += int64(len(content.Bytes))
	}
	bundle.Manifest.Groups = manifestGroups(bundle.Groups)
	bundle.Manifest.Contents = manifestContents(bundle.Contents)
	return bundle, nil
}

// loadExportRows 读取单表全部行（列名 → 值），按主键升序保证导出稳定。
func loadExportRows(snapshot *gorm.DB, table string) ([]map[string]any, error) {
	var rows []map[string]any
	// Order("id")：所有被导出的表都有自增主键 id（见 exportTables 的表名单）；
	// 无 id 的表（如 delivery_blob 的 sha256 主键）不进导出清单。
	if err := snapshot.Table(table).Order("id").Limit(exportMaxRowsPerTable + 1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", table, err)
	}
	if len(rows) > exportMaxRowsPerTable {
		return nil, fmt.Errorf("%s 行数超过单表导出上限 %d，拒绝生成可能被截断的迁移包", table, exportMaxRowsPerTable)
	}
	return rows, nil
}

// exportContentSet 是按 sha256 去重的内容集合（spec §9.2「内容寻址」）。
type exportContentSet struct {
	bySHA map[string][]byte
	bytes int64
}

// newExportContentSet 构造空集合。
func newExportContentSet() *exportContentSet { return &exportContentSet{bySHA: map[string][]byte{}} }

// add 按内容自身 sha256 入集合；同内容重复出现只保留一份。
//
// 用**重新计算的 sha256** 而不是行上的 content_hash 列作键：后者是历史写入时算的，
// 一旦哪次写入路径漏算 / 算错，按它命名就会让两份不同内容挤到同一个条目里（后写覆盖前写，
// 静默丢数据）。重算让「包里每个 sha256 恰好等于其内容的 sha256」成为结构上成立的事实。
func (s *exportContentSet) add(content string) (string, error) {
	sum := sha256.Sum256([]byte(content))
	sha := hex.EncodeToString(sum[:])
	if _, exists := s.bySHA[sha]; exists {
		return sha, nil
	}
	s.bytes += int64(len(content))
	if s.bytes > exportMaxContentBytes {
		return "", errors.New("配置内容总量超过导出上限，拒绝生成可能被截断的迁移包")
	}
	s.bySHA[sha] = []byte(content)
	return sha, nil
}

// sorted 返回按 sha256 升序排列的内容切片（顺序稳定，便于比对两次导出）。
func (s *exportContentSet) sorted() []ExportContent {
	out := make([]ExportContent, 0, len(s.bySHA))
	for sha, data := range s.bySHA {
		out = append(out, ExportContent{SHA256: sha, Bytes: data})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SHA256 < out[j].SHA256 })
	return out
}

// collectConfigContents 收集 config 组的内容寻址原始内容。
//
// 必须**逐版本全部取**：head 只有一行，按 head 导会让全部历史版本内容缺席（spec §9.2 首条要求）。
func collectConfigContents(snapshot *gorm.DB, contents *exportContentSet) error {
	var versions []model.ConfigLayerVersion
	if err := snapshot.Select("id", "content", "is_removal").Order("id").Find(&versions).Error; err != nil {
		return fmt.Errorf("读取配置版本内容失败: %w", err)
	}
	for _, v := range versions {
		// 撤销版本没有内容（content 为空串），但它本身是链上的事实，已随 ndjson 导出；
		// 这里只为有内容的版本落一份内容条目。
		if v.IsRemoval {
			continue
		}
		if _, err := contents.add(v.Content); err != nil {
			return err
		}
	}
	return nil
}

// containsExportGroup 判断分组是否在请求内。
func containsExportGroup(groups []string, want string) bool {
	for _, g := range groups {
		if g == want {
			return true
		}
	}
	return false
}

// manifestGroups 由已收集的分组生成 manifest 统计。
func manifestGroups(groups []ExportGroup) []ExportManifestGroup {
	out := make([]ExportManifestGroup, 0, len(groups))
	for _, group := range groups {
		item := ExportManifestGroup{Name: group.Name}
		for _, table := range group.Tables {
			item.Tables = append(item.Tables, ExportManifestTable{
				Table: table.Table, File: exportTablePath(group.Name, table.Table), Rows: len(table.Rows),
			})
		}
		out = append(out, item)
	}
	return out
}

// manifestContents 生成内容清单（路径与 WriteTo 的落盘路径必须一致）。
func manifestContents(contents []ExportContent) []ExportManifestContent {
	out := make([]ExportManifestContent, 0, len(contents))
	for _, content := range contents {
		out = append(out, ExportManifestContent{
			SHA256: content.SHA256, File: exportContentPath(content.SHA256), SizeBytes: int64(len(content.Bytes)),
		})
	}
	return out
}

// exportTablePath 返回某表在包内的相对路径（spec §9.1 的目录结构）。
func exportTablePath(group, table string) string { return group + "/" + table + ".ndjson" }

// exportContentPath 返回内容条目在包内的相对路径（按 sha256 寻址）。
func exportContentPath(sha string) string { return "config/contents/" + sha }

// WriteTo 把 bundle 写成 tar.gz（format=bundle）或 gzip 后的 ndjson（format=ndjson）。
func (b *ExportBundle) WriteTo(w io.Writer, format string) error {
	if format == ExportFormatNDJSON {
		return b.writeNDJSON(w)
	}
	return b.writeBundle(w)
}

// writeBundle 按 spec §9.1 的目录结构写 tar.gz：manifest.json 置于最前（流式读取时先看到元信息）。
func (b *ExportBundle) writeBundle(w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	manifest, err := json.MarshalIndent(b.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 manifest 失败: %w", err)
	}
	if err := writeTarEntry(tw, "manifest.json", manifest); err != nil {
		return err
	}
	for _, group := range b.Groups {
		for _, table := range group.Tables {
			if err := writeTarNDJSON(tw, exportTablePath(group.Name, table.Table), table.Rows); err != nil {
				return err
			}
		}
	}
	for _, content := range b.Contents {
		if err := writeTarEntry(tw, exportContentPath(content.SHA256), content.Bytes); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("收尾 tar 失败: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("收尾 gzip 失败: %w", err)
	}
	return nil
}

// writeNDJSON 写单文件 ndjson（gzip）：每行一个自描述记录，内容条目紧随其首/唯一引用之后并不重复。
//
// 为什么保留这条格式：tar 包适合程序导入，但排查「到底导了什么」时要先解包再翻文件；
// ndjson 可以直接 zcat | head 看头几行。两者共用同一份收集结果，故不构成第二套真源。
func (b *ExportBundle) writeNDJSON(w io.Writer) error {
	gz := gzip.NewWriter(w)
	enc := json.NewEncoder(gz)
	manifest := map[string]any{"kind": "manifest", "manifest": b.Manifest}
	if err := enc.Encode(manifest); err != nil {
		return fmt.Errorf("写出 ndjson manifest 失败: %w", err)
	}
	for _, group := range b.Groups {
		for _, table := range group.Tables {
			for _, row := range table.Rows {
				line := map[string]any{"kind": "row", "group": group.Name, "table": table.Table, "row": row}
				if err := enc.Encode(line); err != nil {
					return fmt.Errorf("写出 ndjson 行失败: %w", err)
				}
			}
		}
	}
	for _, content := range b.Contents {
		line := map[string]any{"kind": "content", "sha256": content.SHA256, "content": string(content.Bytes)}
		if err := enc.Encode(line); err != nil {
			return fmt.Errorf("写出 ndjson 内容失败: %w", err)
		}
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("收尾 gzip 失败: %w", err)
	}
	return nil
}

// writeTarEntry 写一条普通文件条目。
func writeTarEntry(tw *tar.Writer, name string, data []byte) error {
	header := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC()}
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("写 %s 头失败: %w", name, err)
	}
	if _, err := tw.Write(data); err != nil {
		return fmt.Errorf("写 %s 内容失败: %w", name, err)
	}
	return nil
}

// writeTarNDJSON 把行集合写成一条 ndjson 文件条目。
func writeTarNDJSON(tw *tar.Writer, name string, rows []map[string]any) error {
	var sb strings.Builder
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			return fmt.Errorf("序列化 %s 行失败: %w", name, err)
		}
		sb.Write(raw)
		sb.WriteByte('\n')
	}
	// ModTime 固定为零值：tar 默认会把当前时间写进头，导致同内容两次导出字节不同，
	// 让「用哈希比对两次导出是否一致」这种最实用的自检手段失效。
	return writeTarEntry(tw, name, []byte(sb.String()))
}

// recordAudit 落一条导出专项审计（spec §9.2「导出操作本身入审计」）。
//
// 记录内容刻意包含「导了哪几组、多少行、多少字节」，但不含任何配置正文：
// 审计的用途是回答「谁在什么时候把哪些数据带走了」，而不是再存一份敏感内容。
// 返回值语义分层：成功路径（RecordPrepared，敏感原文即将发出）由 handler 失败关闭——
// 审计写不进去就不发导出包；失败路径（Prepare 内）尽力而为、忽略返回值，
// 因为那时数据尚未发出，留痕失败不改变已拒绝的事实。
func (s *ConfigDeliveryExportService) recordAudit(meta ExportMeta, req ExportRequest, bundle *ExportBundle, result, failure string) error {
	if s.audit == nil {
		return nil
	}
	detail := map[string]any{
		"include": req.Include,
		"format":  req.Format,
		"result":  result,
	}
	if bundle != nil {
		detail["rowCount"] = bundle.Manifest.RowCount
		detail["contentCount"] = bundle.Manifest.ContentCount
		detail["contentBytes"] = bundle.Manifest.ContentBytes
		detail["tables"] = tableStats(bundle.Manifest)
	}
	if failure != "" {
		// 失败原因可能是 DB 错误文本，经 redact 处理后落库（复用统一脱敏，避免把连接串带进审计）。
		detail["error"] = redact.Desensitize(failure)
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		slog.Warn("导出审计 detail 序列化失败", "原因", err)
		return err
	}
	entry := &model.AuditLog{
		Operator:   operatorOrSystem(meta.Operator),
		Action:     "export.config-delivery",
		TargetType: "config-delivery",
		TargetRef:  strings.Join(req.Include, ","),
		Detail:     string(raw),
		Result:     result,
		ClientIP:   meta.ClientIP,
	}
	if err := s.audit.Create(entry); err != nil {
		slog.Warn("导出审计落库失败", "原因", err)
		return err
	}
	return nil
}

// RecordPrepared 在收集成功后写一条成功审计（handler 在写出前调用，保证「下载已开始」必有留痕）。
//
// 审计写不进去就**失败关闭**（返回错误、handler 不发出导出包）：
// 「先留痕再下载」的设计意图恰恰是敏感数据被带走的那次必须有痕——
// 若审计落库失败仍放行导出（例如超长来源头被严格模式 MySQL 拒写），
// 最需要留痕的那次下载反而无痕，设计就完全落空。
func (s *ConfigDeliveryExportService) RecordPrepared(meta ExportMeta, req ExportRequest, bundle *ExportBundle) error {
	normalized, err := normalizeExportRequest(req)
	if err != nil {
		return err
	}
	return s.recordAudit(meta, normalized, bundle, model.ResultOK, "")
}

// tableStats 把 manifest 的分组统计压成 {表名: 行数}，供审计 detail 使用。
func tableStats(manifest ExportManifest) map[string]int {
	out := map[string]int{}
	for _, group := range manifest.Groups {
		for _, table := range group.Tables {
			out[table.Table] = table.Rows
		}
	}
	return out
}
