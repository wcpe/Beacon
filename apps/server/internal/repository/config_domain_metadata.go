package repository

import (
	"math"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ConfigMetadataQuery 专用于旧版受控摘要；必须先约束单一空间，再查询总数或分页。
type ConfigMetadataQuery struct {
	Namespace  string
	ID         uint
	Group      string
	ScopeLevel string
	Page       int
	PageSize   int
}

// ConfigMetadataPage 对外只给分页和总数，实际投影列由每个仓储固定。
type ConfigMetadataPage[T any] struct {
	Items []T
	Total int64
}

func metadataBase(db *gorm.DB, q ConfigMetadataQuery) *gorm.DB {
	db = db.Where("namespace_code = ?", q.Namespace)
	if q.ID != 0 {
		db = db.Where("id = ?", q.ID)
	}
	if q.Group != "" {
		db = db.Where("group_code = ?", q.Group)
	}
	if q.ScopeLevel != "" {
		db = db.Where("scope_level = ?", q.ScopeLevel)
	}
	return db
}

func metadataPage[T any](db *gorm.DB, q ConfigMetadataQuery, order string, columns ...string) (ConfigMetadataPage[T], error) {
	var result ConfigMetadataPage[T]
	if q.Namespace == "" || q.Page < 1 || q.PageSize < 1 || q.PageSize > 100 || q.Page > math.MaxInt/q.PageSize {
		return result, apperr.ErrInvalidParam
	}
	if err := db.Count(&result.Total).Error; err != nil {
		return result, err
	}
	err := db.Select(columns).Order(order).Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize).Find(&result.Items).Error
	return result, err
}

// Metadata 不读取内容、摘要或密文，故不经过常规正文解密路径。
func (r *ConfigItemRepository) Metadata(q ConfigMetadataQuery, dataID string) (ConfigMetadataPage[model.ConfigItem], error) {
	db := metadataBase(r.active().Model(&model.ConfigItem{}), q)
	if dataID != "" {
		db = db.Where("data_id = ?", dataID)
	}
	return metadataPage[model.ConfigItem](db, q, "group_code, data_id, scope_level, scope_target, id", "id", "namespace_code", "data_id", "scope_level", "scope_target", "group_code", "format", "enabled", "sensitive", "version", "current_revision", "updated_at")
}

// Metadata 仅取已纳管文件身份及版本，不加载文件内容。
func (r *FileObjectRepository) Metadata(q ConfigMetadataQuery, path string) (ConfigMetadataPage[model.FileObject], error) {
	db := metadataBase(r.active().Model(&model.FileObject{}), q)
	if path != "" {
		db = db.Where("path = ?", path)
	}
	return metadataPage[model.FileObject](db, q, "group_code, path, scope_level, scope_target, id", "id", "namespace_code", "path", "scope_level", "scope_target", "group_code", "enabled", "whole_file_override", "version", "current_revision", "updated_at")
}

// Metadata 只查活跃灰度，名单供应用服务统计数量，不加载灰度正文。
func (r *ConfigGrayRepository) Metadata(q ConfigMetadataQuery) (ConfigMetadataPage[model.ConfigGray], error) {
	db := r.db.Model(&model.ConfigGray{}).Where("namespace_code = ? AND deleted_at = ?", q.Namespace, model.SoftDeleteSentinel)
	return metadataPage[model.ConfigGray](db, q, "config_item_id", "id", "config_item_id", "format", "cohort", "updated_at")
}

// RevisionMetadata 是配置项、文件和覆盖集修订链的共同元数据，不包含正文、说明或重载命令。
type RevisionMetadata struct {
	ID             uint
	Version        int64
	SourceRevision *uint
	CreatedAt      time.Time
}

func revisionMetadata(db *gorm.DB, q ConfigMetadataQuery, version int64) (ConfigMetadataPage[RevisionMetadata], error) {
	if q.ID == 0 || version < 0 {
		return ConfigMetadataPage[RevisionMetadata]{}, apperr.ErrInvalidParam
	}
	if version > 0 {
		db = db.Where("version = ?", version)
	}
	return metadataPage[RevisionMetadata](db, q, "version DESC", "id", "version", "source_revision", "created_at")
}

func (r *ConfigItemRepository) RevisionMetadata(q ConfigMetadataQuery, version int64) (ConfigMetadataPage[RevisionMetadata], error) {
	owner := metadataBase(r.active().Model(&model.ConfigItem{}), q).Select("id")
	return revisionMetadata(r.db.Model(&model.ConfigRevision{}).Where("config_item_id IN (?)", owner), q, version)
}

func (r *FileObjectRepository) RevisionMetadata(q ConfigMetadataQuery, version int64) (ConfigMetadataPage[RevisionMetadata], error) {
	owner := metadataBase(r.active().Model(&model.FileObject{}), q).Select("id")
	return revisionMetadata(r.db.Model(&model.FileRevision{}).Where("file_object_id IN (?)", owner), q, version)
}

func (r *FileOverrideSetRepository) RevisionMetadata(q ConfigMetadataQuery) (ConfigMetadataPage[RevisionMetadata], error) {
	owner := metadataBase(r.active().Model(&model.FileOverrideSet{}), q).Select("id")
	return revisionMetadata(r.db.Model(&model.FileOverrideSetRevision{}).Where("override_set_id IN (?)", owner), q, 0)
}

// Metadata 不取反向快照与自由文本，撤回时才经领域服务读取单个账目。
func (r *ReversibleOperationRepository) Metadata(q ConfigMetadataQuery, opType, status string) (ConfigMetadataPage[model.ReversibleOperation], error) {
	db := r.db.Model(&model.ReversibleOperation{}).Where("namespace_code = ?", q.Namespace)
	if opType != "" {
		db = db.Where("op_type = ?", opType)
	}
	if status != "" {
		db = db.Where("status = ?", status)
	}
	return metadataPage[model.ReversibleOperation](db, q, "id DESC", "id", "namespace_code", "op_type", "scope", "scope_target", "status", "created_at", "reversed_at")
}
