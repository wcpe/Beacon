// Package repository 是数据访问层：各表的纯 GORM CRUD，不含业务规则。
package repository

import (
	"errors"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// NamespaceRepository 提供 namespace 表的数据访问。
type NamespaceRepository struct {
	db *gorm.DB
}

// NamespaceListFilter 描述 namespace 目录的筛选与分页条件。
type NamespaceListFilter struct {
	Keyword             string
	ID                  *uint
	Scoped              bool
	NamespaceIDs        []uint
	LifecycleStatus     string
	EnvID               *uint
	Unassigned          bool
	OccupiedByOtherThan *uint
	Page                int
	PageSize            int
}

// NewNamespaceRepository 构造仓库。
func NewNamespaceRepository(db *gorm.DB) *NamespaceRepository {
	return &NamespaceRepository{db: db}
}

// WithTx 返回绑定到事务的仓库副本。
func (r *NamespaceRepository) WithTx(tx *gorm.DB) *NamespaceRepository {
	return &NamespaceRepository{db: tx}
}

// List 返回全部环境（按 code 升序）。
func (r *NamespaceRepository) List() ([]model.Namespace, error) {
	var items []model.Namespace
	if err := r.db.Order("code asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListPage 在数据库内先应用目录筛选，再返回总数和稳定分页结果。
func (r *NamespaceRepository) ListPage(filter NamespaceListFilter) ([]model.Namespace, int64, error) {
	query := r.db.Model(&model.Namespace{})
	if filter.ID != nil {
		query = query.Where("id = ?", *filter.ID)
	}
	if filter.Scoped {
		if len(filter.NamespaceIDs) == 0 {
			return []model.Namespace{}, 0, nil
		}
		query = query.Where("id IN ?", filter.NamespaceIDs)
	}
	query = directoryKeyword(query, filter.Keyword)
	switch filter.LifecycleStatus {
	case "":
		query = query.Where("(lifecycle <> ? OR lifecycle = '' OR lifecycle IS NULL)", model.NamespaceLifecycleTombstoned)
	case model.NamespaceLifecycleActive:
		query = query.Where("(lifecycle = ? OR lifecycle = '' OR lifecycle IS NULL)", model.NamespaceLifecycleActive)
	case "all":
		// 显式包含墓碑，兼容旧版完整目录。
	default:
		query = query.Where("lifecycle = ?", filter.LifecycleStatus)
	}
	if filter.EnvID != nil {
		query = query.Where("EXISTS (SELECT 1 FROM env_namespace AS en WHERE en.namespace_id = namespace.id AND en.env_id = ?)", *filter.EnvID)
	}
	if filter.Unassigned {
		query = query.Where("NOT EXISTS (SELECT 1 FROM env_namespace AS en WHERE en.namespace_id = namespace.id)")
	}
	if filter.OccupiedByOtherThan != nil {
		query = query.Where("EXISTS (SELECT 1 FROM env_namespace AS en WHERE en.namespace_id = namespace.id AND en.env_id <> ?)", *filter.OccupiedByOtherThan)
	}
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
	var items []model.Namespace
	if err := query.Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// Count 返回环境总数（用于预置时的幂等判断）。
func (r *NamespaceRepository) Count() (int64, error) {
	var n int64
	if err := r.db.Model(&model.Namespace{}).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// FindByCode 按 code 查找；不存在返回 (nil, nil)。
func (r *NamespaceRepository) FindByCode(code string) (*model.Namespace, error) {
	var ns model.Namespace
	err := r.db.Where("code = ?", code).First(&ns).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ns, nil
}

// FindByID 按主键查找 namespace；不存在返回 (nil, nil)。
func (r *NamespaceRepository) FindByID(id uint) (*model.Namespace, error) {
	var ns model.Namespace
	err := r.db.First(&ns, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ns, nil
}

// FindByIDs 批量读取 namespace，供观测范围把历史 code 查询绑定到同一冻结快照。
func (r *NamespaceRepository) FindByIDs(ids []uint) ([]model.Namespace, error) {
	if len(ids) == 0 {
		return []model.Namespace{}, nil
	}
	var items []model.Namespace
	if err := r.db.Where("id IN ?", ids).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// Create 插入一个环境。
func (r *NamespaceRepository) Create(ns *model.Namespace) error {
	return r.db.Create(ns).Error
}

// UpdateName 按 code 更新环境显示名；返回命中行数（0 表示该 code 不存在）。
func (r *NamespaceRepository) UpdateName(code, name string) (int64, error) {
	res := r.db.Model(&model.Namespace{}).Where("code = ?", code).Update("name", name)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// DeleteByCode 按 code 硬删环境；返回命中行数（0 表示该 code 不存在）。
// namespace 表无软删需求（删除仅在环境内已无在用数据时放行），故直接硬删（见 docs/specs/namespace-crud.md §3）。
func (r *NamespaceRepository) DeleteByCode(code string) (int64, error) {
	res := r.db.Where("code = ?", code).Delete(&model.Namespace{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
