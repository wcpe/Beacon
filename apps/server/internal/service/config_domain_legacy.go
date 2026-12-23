package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// 旧配置、文件和覆盖集共享同一套软删与修订链元数据，不向调用者交付配置或文件正文。
type ConfigMetadataQuery = repository.ConfigMetadataQuery
type ConfigMetadataPage[T any] = repository.ConfigMetadataPage[T]
type RevisionMetadata = repository.RevisionMetadata

// 服务端单服写入必须指向本空间的活跃业务编号；不把行号、同名异空间或归档服当作可写目标。
func checkLegacyTarget(db *gorm.DB, ns, level, group, target string) error {
	if _, _, err := normalizeScope(level, group, target); err != nil {
		return err
	}
	if level != model.ScopeServer {
		return nil
	}
	owner := db.Model(&model.Namespace{}).Select("id").Where("code = ? AND lifecycle = ?", ns, model.NamespaceLifecycleActive)
	var count int64
	if err := db.Model(&model.Server{}).Where("namespace_id IN (?) AND server_id = ? AND lifecycle = ?", owner, target, model.ServerLifecycleActive).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return apperr.ErrInvalidScope
	}
	return nil
}

func (s *ConfigService) CheckLegacyTarget(ns, level, group, target string) error {
	return checkLegacyTarget(s.db, ns, level, group, target)
}
func (s *OverrideSetService) CheckLegacyTarget(ns, level, group, target string) error {
	return checkLegacyTarget(s.db, ns, level, group, target)
}

func (s *ConfigService) Metadata(q ConfigMetadataQuery, dataID string) (ConfigMetadataPage[model.ConfigItem], error) {
	return s.configRepo.Metadata(q, dataID)
}

func (s *FileService) Metadata(q ConfigMetadataQuery, path string) (ConfigMetadataPage[model.FileObject], error) {
	if path != "" {
		clean, err := normalizePath(path)
		if err != nil || clean != path || strings.ContainsAny(path, ":\x00\n\r") {
			return ConfigMetadataPage[model.FileObject]{}, apperr.ErrInvalidPath
		}
	}
	return s.fileRepo.Metadata(q, path)
}

func (s *ConfigGrayService) Metadata(q ConfigMetadataQuery) (ConfigMetadataPage[model.ConfigGray], error) {
	return s.grayRepo.Metadata(q)
}

func (s *OverrideSetService) ScopedList(namespace, group, scopeLevel string) ([]model.FileOverrideSet, error) {
	if namespace == "" {
		return nil, apperr.ErrInvalidParam
	}
	return s.List(repository.OverrideSetFilter{Namespace: namespace, Group: group, ScopeLevel: scopeLevel})
}

func (s *ConfigService) RevisionMetadata(q ConfigMetadataQuery, version int64) (ConfigMetadataPage[RevisionMetadata], error) {
	return s.configRepo.RevisionMetadata(q, version)
}

func (s *FileService) RevisionMetadata(q ConfigMetadataQuery, version int64) (ConfigMetadataPage[RevisionMetadata], error) {
	return s.fileRepo.RevisionMetadata(q, version)
}

func (s *OverrideSetService) RevisionMetadata(q ConfigMetadataQuery) (ConfigMetadataPage[RevisionMetadata], error) {
	return s.setRepo.RevisionMetadata(q)
}

// DiffSummary 同管理台一样拒绝敏感配置；比较仅在服务内进行，不将任何文本或键值带出服务。
func (s *ConfigService) DiffSummary(namespace string, id uint, from, to int64) (bool, error) {
	if id == 0 || from <= 0 || to <= 0 {
		return false, apperr.ErrInvalidParam
	}
	page, err := s.Metadata(ConfigMetadataQuery{Namespace: namespace, ID: id, Page: 1, PageSize: 1}, "")
	if err != nil {
		return false, err
	}
	if len(page.Items) != 1 {
		return false, apperr.ErrConfigNotFound
	}
	if page.Items[0].Sensitive {
		return false, apperr.ErrOperationRequiresApproval
	}
	left, right, err := s.Diff(id, from, to)
	if err != nil {
		return false, err
	}
	return left != right, nil
}

func (s *ReversibleOperationService) Metadata(q ConfigMetadataQuery, opType, status string) (ConfigMetadataPage[model.ReversibleOperation], error) {
	if opType != "" && !model.IsValidReversibleOpType(opType) {
		return ConfigMetadataPage[model.ReversibleOperation]{}, apperr.ErrInvalidParam
	}
	switch status {
	case "", model.ReversibleStatusReversible, model.ReversibleStatusReversed, model.ReversibleStatusExpired, model.ReversibleStatusSuperseded:
		return s.repo.Metadata(q, opType, status)
	default:
		return ConfigMetadataPage[model.ReversibleOperation]{}, apperr.ErrInvalidParam
	}
}

// UndoInNamespace 账目的空间与反向快照创建后不可改，先验证账目唯一归属，再复用原撤回事务与幂等闸。
func (s *ReversibleOperationService) UndoInNamespace(namespace string, id uint, operator, clientIP string) (*model.ReversibleOperation, error) {
	if id == 0 || namespace == "" {
		return nil, apperr.ErrInvalidParam
	}
	op, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if op == nil || op.NamespaceCode != namespace {
		return nil, apperr.ErrReversibleOpNotFound
	}
	return s.Undo(id, operator, clientIP)
}

// 创建与批量变更在申请、执行两个时点都由可信数据解析空间，执行时在当前事务内锁定归属。
func bindActiveFileNamespace(db *gorm.DB, pending *filePendingPayload, code string) error {
	var ns model.Namespace
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "code").Where("code = ? AND lifecycle = ?", code, model.NamespaceLifecycleActive).First(&ns).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && ns.Code != code) {
		return apperr.ErrObservationScopeStale
	}
	if err != nil {
		return err
	}
	pending.NamespaceID, pending.NamespaceCode = &ns.ID, ns.Code
	return nil
}

func bindFileCreateScope(db *gorm.DB, pending *filePendingPayload) error {
	p := pending.Create
	if p == nil {
		return apperr.ErrApprovalTargetChanged
	}
	if strings.ContainsAny(p.Path, ":\x00\r\n") {
		return apperr.ErrInvalidPath
	}
	if err := bindActiveFileNamespace(db, pending, p.Namespace); err != nil {
		return err
	}
	return checkLegacyTarget(db, p.Namespace, p.ScopeLevel, p.Group, p.ScopeTarget)
}

// 只读取版本、状态与空间；批量查询无返回顺序承诺，按请求中的去重主键重新排列冻结行。
func bindFileBatchScope(db *gorm.DB, pending *filePendingPayload) error {
	if len(pending.IDs) == 0 || len(pending.IDs) > MaxImportFiles {
		return apperr.ErrInvalidParam
	}
	var rows []model.FileObject
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "namespace_code", "version", "enabled").Where("id IN ? AND deleted_at = ?", pending.IDs, model.SoftDeleteSentinel).Order("id").Find(&rows).Error
	if err != nil {
		return err
	}
	if len(rows) != len(pending.IDs) {
		return apperr.ErrFileNotFound
	}
	byID := make(map[uint]filePendingExpected, len(rows))
	for _, row := range rows {
		if row.NamespaceCode != rows[0].NamespaceCode {
			return apperr.ErrApprovalCrossNamespace
		}
		byID[row.ID] = filePendingExpected{ID: row.ID, Version: row.Version, Enabled: &row.Enabled}
	}
	pending.Expected = make([]filePendingExpected, 0, len(rows))
	for _, id := range pending.IDs {
		pending.Expected = append(pending.Expected, byID[id])
	}
	return bindActiveFileNamespace(db, pending, rows[0].NamespaceCode)
}

func verifyFileApprovalScope(tx *gorm.DB, req authz.ApprovalRequest, pending filePendingPayload) error {
	if req.RequesterType != auth.PrincipalKindMCP {
		return nil
	}
	current := pending
	var err error
	switch req.Operation.Kind {
	case authz.OperationFileCreate:
		err = bindFileCreateScope(tx, &current)
	case authz.OperationFileBatchEnable, authz.OperationFileBatchDisable, authz.OperationFileBatchDelete:
		err = bindFileBatchScope(tx, &current)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	// 历史机器票据没有额外字段，仍须通过上面的单空间、活跃状态检查和原执行器版本校验。
	if pending.NamespaceID == nil && req.Operation.NamespaceID == nil {
		return nil
	}
	if req.Operation.NamespaceID == nil || *req.Operation.NamespaceID != *current.NamespaceID || pendingHash(pending) != pendingHash(current) {
		return apperr.ErrApprovalTargetChanged
	}
	return nil
}
