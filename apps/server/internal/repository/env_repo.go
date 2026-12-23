package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// EnvRepository 提供 env 展示维度与 env→namespace 映射表的数据访问（FR-178）。
// 纯 GORM CRUD，不含业务规则；映射的整体替换语义、冲突判定与审计由 service 编排。
type EnvRepository struct {
	db *gorm.DB
}

// EnvListFilter 描述环境目录的筛选与分页条件。
type EnvListFilter struct {
	Keyword  string
	ID       *uint
	Page     int
	PageSize int
}

// NewEnvRepository 构造仓库。
func NewEnvRepository(db *gorm.DB) *EnvRepository {
	return &EnvRepository{db: db}
}

// WithTx 返回绑定到事务的仓库副本。
func (r *EnvRepository) WithTx(tx *gorm.DB) *EnvRepository {
	return &EnvRepository{db: tx}
}

// List 返回全部 env（按 id 升序，展示稳定）。
func (r *EnvRepository) List() ([]model.Env, error) {
	var items []model.Env
	if err := r.db.Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// directoryKeyword 在两类目录按编码、展示名或描述做字面匹配，百分号和下划线不能扩大范围。
func directoryKeyword(q *gorm.DB, keyword string) *gorm.DB {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return q
	}
	pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(keyword)) + "%"
	return q.Where("(LOWER(code) LIKE ? ESCAPE '!' OR LOWER(name) LIKE ? ESCAPE '!' OR LOWER(description) LIKE ? ESCAPE '!')", pattern, pattern, pattern)
}

// ListPage 按稳定标识或展示名搜索环境，并在数据库内完成总数与分页。
func (r *EnvRepository) ListPage(filter EnvListFilter) ([]model.Env, int64, error) {
	query := r.db.Model(&model.Env{})
	if filter.ID != nil {
		query = query.Where("id = ?", *filter.ID)
	}
	query = directoryKeyword(query, filter.Keyword)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = query.Order("id ASC")
	if filter.PageSize > 0 {
		page := filter.Page
		if page < 1 {
			page = 1
		}
		query = query.Limit(filter.PageSize).Offset((page - 1) * filter.PageSize)
	}
	var items []model.Env
	if err := query.Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// FindByID 按 id 查 env；不存在返回 (nil, nil)。
func (r *EnvRepository) FindByID(id uint) (*model.Env, error) {
	var env model.Env
	err := r.db.First(&env, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &env, nil
}

// FindByName 按显示名查 env；不存在返回 (nil, nil)。
func (r *EnvRepository) FindByName(name string) (*model.Env, error) {
	var env model.Env
	err := r.db.Where("name = ?", name).First(&env).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &env, nil
}

// FindByCode 按稳定 code 查 env；不存在返回 (nil, nil)。
func (r *EnvRepository) FindByCode(code string) (*model.Env, error) {
	var env model.Env
	err := r.db.Where("code = ?", code).First(&env).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &env, nil
}

// Create 插入一个 env。
func (r *EnvRepository) Create(env *model.Env) error {
	return r.db.Create(env).Error
}

// Save 只更新展示字段，防止并发改名把映射版本写回旧值。
func (r *EnvRepository) Save(env *model.Env) error {
	return r.db.Model(env).Select("name", "description", "updated_at").Updates(env).Error
}

// AdvanceMappingVersion 在映射替换事务内作为第一条语句执行；无版本老请求同样推进版本。
func (r *EnvRepository) AdvanceMappingVersion(id uint, expected *uint64) (bool, error) {
	q := r.db.Model(&model.Env{}).Where("id = ?", id)
	if expected != nil {
		q = q.Where("mapping_version = ?", *expected)
	}
	result := q.Update("mapping_version", gorm.Expr("mapping_version + 1"))
	return result.RowsAffected == 1, result.Error
}

// DeleteByID 按 id 硬删 env（映射行的级联删除由 service 在事务内先行完成）。
func (r *EnvRepository) DeleteByID(id uint) error {
	return r.db.Delete(&model.Env{}, id).Error
}

// ListMappings 返回全部 env→namespace 映射行（列表富化用，批量取避免 N+1）。
func (r *EnvRepository) ListMappings() ([]model.EnvNamespace, error) {
	var items []model.EnvNamespace
	if err := r.db.Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListMappingsByEnv 返回某 env 的映射行。
func (r *EnvRepository) ListMappingsByEnv(envID uint) ([]model.EnvNamespace, error) {
	var items []model.EnvNamespace
	if err := r.db.Where("env_id = ?", envID).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListMappingsByEnvIDs 批量读取指定环境的映射行，避免按环境逐个查询。
func (r *EnvRepository) ListMappingsByEnvIDs(envIDs []uint) ([]model.EnvNamespace, error) {
	if len(envIDs) == 0 {
		return []model.EnvNamespace{}, nil
	}
	var items []model.EnvNamespace
	if err := r.db.Where("env_id IN ?", envIDs).Order("env_id ASC, namespace_id ASC, id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// FindMappingsByNamespaceIDs 查给定 namespace 的现有映射行（冲突判定用）。
func (r *EnvRepository) FindMappingsByNamespaceIDs(namespaceIDs []uint) ([]model.EnvNamespace, error) {
	if len(namespaceIDs) == 0 {
		return nil, nil
	}
	var items []model.EnvNamespace
	if err := r.db.Where("namespace_id IN ?", namespaceIDs).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// DeleteMappingsByEnv 删除某 env 的全部映射行（整体替换的先删步骤）。
func (r *EnvRepository) DeleteMappingsByEnv(envID uint) error {
	return r.db.Where("env_id = ?", envID).Delete(&model.EnvNamespace{}).Error
}

// CreateMappings 批量插入映射行（整体替换的后插步骤）；空切片无操作。
func (r *EnvRepository) CreateMappings(rows []model.EnvNamespace) error {
	if len(rows) == 0 {
		return nil
	}
	return r.db.Create(&rows).Error
}
