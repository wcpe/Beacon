package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// RegisterConfigCenterApprovalAdapters 仅为第二版配置的回收站动作与版本回退登记独立操作。
// 不走旧配置发布适配器：这里冻结既有不可变版本，不上传正文，也不直接向服务器发布。
func RegisterConfigCenterApprovalAdapters(registry *authz.ApprovalRegistry, svc *ConfigCenterService) {
	if registry == nil || svc == nil {
		return
	}
	adapter := authz.RequireExecutionReceipt(configCenterApprovalAdapter{TransactionalAdapterFunc: svc.executeConfigCenterChange, center: svc})
	for _, kind := range []string{authz.OperationConfigFileTrash, authz.OperationConfigFileRestore, authz.OperationConfigFilePurge, authz.OperationConfigVersionRollback} {
		risk := "high"
		if kind == authz.OperationConfigFilePurge {
			risk = "critical"
		}
		registry.RegisterDescriptor(authz.OperationDescriptor{Key: kind, Capability: auth.CapabilityApprovalRequest, SchemaVersion: approvalSchemaVersion, RiskLevel: risk, FeatureGate: authz.FeatureConfigDelivery}, adapter)
	}
}

// ConfigCenterApprovalInput 仅携带已经定位的资源和请求上下文，操作类型由具体方法确定。
type ConfigCenterApprovalInput struct {
	NamespaceID    uint
	EnvID          string
	Reason         string
	IdempotencyKey string
	Caller         auth.Principal
}

type configCenterFrozen struct {
	NamespaceID uint   `json:"namespaceId"`
	EnvID       string `json:"envId"`
	FileID      uint   `json:"fileId"`
	VersionID   uint   `json:"versionId"`
	Baseline    string `json:"baseline"`
}

func (s *ConfigCenterService) RequestFileTrash(approval *ApprovalService, in ConfigCenterApprovalInput, id uint) (model.ApprovalRequest, error) {
	return s.requestCenterChange(approval, in, authz.OperationConfigFileTrash, id, 0, "")
}

func (s *ConfigCenterService) RequestFileRestore(approval *ApprovalService, in ConfigCenterApprovalInput, id uint) (model.ApprovalRequest, error) {
	return s.requestCenterChange(approval, in, authz.OperationConfigFileRestore, id, 0, "")
}

func (s *ConfigCenterService) RequestFilePurge(approval *ApprovalService, in ConfigCenterApprovalInput, id uint, confirmName string) (model.ApprovalRequest, error) {
	return s.requestCenterChange(approval, in, authz.OperationConfigFilePurge, id, 0, confirmName)
}

func (s *ConfigCenterService) RequestVersionRollback(approval *ApprovalService, in ConfigCenterApprovalInput, versionID uint) (model.ApprovalRequest, error) {
	version, err := s.ScopedVersionMetadata(in.NamespaceID, versionID)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	return s.requestCenterChange(approval, in, authz.OperationConfigVersionRollback, version.ConfigFileID, versionID, "")
}

func (s *ConfigCenterService) requestCenterChange(approval *ApprovalService, in ConfigCenterApprovalInput, kind string, fileID, versionID uint, confirmName string) (model.ApprovalRequest, error) {
	if approval == nil || in.Caller.Kind != auth.PrincipalKindMCP || !in.Caller.HasCapability(auth.CapabilityManagementDirect) {
		return model.ApprovalRequest{}, apperr.ErrForbidden
	}
	frozen := configCenterFrozen{NamespaceID: in.NamespaceID, EnvID: in.EnvID, FileID: fileID, VersionID: versionID}
	file, err := s.centerApprovalTarget(frozen, kind, false)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	if kind == authz.OperationConfigFilePurge && (confirmName == "" || file.Name != confirmName) {
		return model.ApprovalRequest{}, apperr.ErrInvalidParam
	}
	reason := strings.TrimSpace(in.Reason)
	baseline, err := s.centerApprovalBaseline(file, kind, reason, frozen, in.Caller.StableID(), in.IdempotencyKey)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	impact := map[string]string{
		authz.OperationConfigFileTrash:       "将配置文件移入回收站，保留版本链",
		authz.OperationConfigFileRestore:     "从回收站恢复配置文件及原版本链",
		authz.OperationConfigFilePurge:       "永久删除配置文件及全部作用域版本，无法撤销",
		authz.OperationConfigVersionRollback: fmt.Sprintf("从版本 %d 追加新定稿，不直接发布", versionID),
	}
	op := authz.Operation{Kind: kind, NamespaceID: &in.NamespaceID, Resource: model.TargetTypeConfigFile, ResourceID: strconv.FormatUint(uint64(fileID), 10),
		Reason: reason, IdempotencyKey: in.IdempotencyKey, ImpactSummary: impact[kind], PreconditionSummary: "核验空间、文件元数据、回收站状态和版本链快照"}
	payload := map[string]any{"namespaceId": in.NamespaceID, "envId": in.EnvID, "fileId": fileID, "versionId": versionID, "baseline": baseline}
	return approval.Request(op, payload, in.Caller, "mcp")
}

// 执行时先锁定空间与文件，再在同一事务中复核环境映射及目标状态；已归档空间不可写。
func (s *ConfigCenterService) centerApprovalTarget(frozen configCenterFrozen, kind string, lock bool) (*model.ConfigFile, error) {
	if frozen.NamespaceID == 0 || frozen.FileID == 0 || (kind == authz.OperationConfigVersionRollback) != (frozen.VersionID != 0) {
		return nil, apperr.ErrInvalidParam
	}
	db := s.db
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"}).Session(&gorm.Session{})
	}
	var ns model.Namespace
	err := db.Select("id", "lifecycle").Where("id = ? AND lifecycle = ?", frozen.NamespaceID, model.NamespaceLifecycleActive).First(&ns).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.ErrObservationScopeStale
	}
	if err != nil {
		return nil, err
	}
	if frozen.EnvID != "" {
		resolver := NewObservationScopeResolver(repository.NewEnvRepository(s.db), repository.NewNamespaceRepository(s.db))
		if _, err := resolver.Resolve(frozen.EnvID, strconv.FormatUint(uint64(ns.ID), 10)); err != nil {
			return nil, apperr.ErrObservationScopeStale
		}
	}
	var file model.ConfigFile
	err = db.Where("id = ? AND namespace_id = ?", frozen.FileID, ns.ID).First(&file).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.ErrConfigFileNotFound
	}
	if err != nil {
		return nil, err
	}
	trashed := kind == authz.OperationConfigFileRestore || kind == authz.OperationConfigFilePurge
	if (file.DeletedAt != nil) != trashed {
		return nil, apperr.ErrConfigFileNotFound
	}
	return &file, nil
}

// 版本链只允许追加或随文件整体清除；计数和末行主键可检测任何追加，避免只看时间戳遗漏同刻写入。
// 明文、路径、模式定义不进入审批载荷，连同回退源版本的内容摘要一起绑定到冻结指纹。
func (s *ConfigCenterService) centerApprovalBaseline(file *model.ConfigFile, kind, reason string, frozen configCenterFrozen, requester, key string) (string, error) {
	versionID := frozen.VersionID
	var chain struct {
		Total  int64
		Latest uint
	}
	if err := s.db.Model(&model.ConfigLayerVersion{}).Select("COUNT(*) AS total, COALESCE(MAX(id), 0) AS latest").Where("config_file_id = ?", file.ID).Scan(&chain).Error; err != nil {
		return "", err
	}
	sourceHash, err := s.centerRollbackFingerprint(file, versionID)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal([]any{kind, reason, file, chain, versionID, sourceHash, frozen.EnvID, requester, key})
	if err != nil {
		return "", err
	}
	return configContentHash(string(raw)), nil
}

func (s *ConfigCenterService) centerRollbackFingerprint(file *model.ConfigFile, versionID uint) (string, error) {
	if versionID == 0 {
		return "", nil
	}
	source, err := s.versions.FindByID(versionID)
	if err != nil {
		return "", err
	}
	if source == nil || source.ConfigFileID != file.ID || source.IsRemoval {
		return "", apperr.ErrConfigVersionNotFound
	}
	if err := s.CheckConfigScope(file.NamespaceID, source.ScopeLevel, source.ScopeRefID); err != nil {
		return "", err
	}
	head, err := s.versions.Head(file.ID, source.ScopeLevel, source.ScopeRefID)
	if err != nil {
		return "", err
	}
	if head == nil || (!head.IsRemoval && head.ContentHash == source.ContentHash) {
		return "", apperr.ErrConfigNoChange
	}
	if configContentHash(source.Content) != source.ContentHash {
		return "", apperr.ErrApprovalTargetChanged
	}
	return fmt.Sprintf("%s:%d:%d:%s", source.ScopeLevel, source.ScopeRefID, source.VersionNo, source.ContentHash), nil
}

type configCenterApprovalAdapter struct {
	authz.TransactionalAdapterFunc
	center *ConfigCenterService
}

// PrepareApprovalRequestInTx 把入口校验放在正式申请事务内复核，通用申请不能自行指定未冻结的配置操作。
func (a configCenterApprovalAdapter) PrepareApprovalRequestInTx(tx *gorm.DB, req authz.ApprovalRequest) error {
	_, err := a.center.inApprovalTx(tx).verifyCenterChange(req)
	return err
}

// 领域服务及其仓储均绑定执行器事务，内部事务降为保存点，审计、变更和回执一并提交。
func (s *ConfigCenterService) inApprovalTx(tx *gorm.DB) *ConfigCenterService {
	return NewConfigCenterService(tx, s.files.WithTx(tx), s.versions.WithTx(tx), s.auditRepo.WithTx(tx))
}

func (s *ConfigCenterService) verifyCenterChange(req authz.ApprovalRequest) (configCenterFrozen, error) {
	var frozen configCenterFrozen
	if req.RequesterType != auth.PrincipalKindMCP || req.RequesterID == "" || req.Operation.NamespaceID == nil || req.Operation.Resource != model.TargetTypeConfigFile {
		return frozen, apperr.ErrForbidden
	}
	if err := json.Unmarshal(req.Payload, &frozen); err != nil || frozen.NamespaceID != *req.Operation.NamespaceID || req.Operation.ResourceID != strconv.FormatUint(uint64(frozen.FileID), 10) {
		return frozen, apperr.ErrForbidden
	}
	file, err := s.centerApprovalTarget(frozen, req.Operation.Kind, true)
	if err != nil {
		return frozen, err
	}
	baseline, err := s.centerApprovalBaseline(file, req.Operation.Kind, req.Operation.Reason, frozen, req.RequesterID, req.Operation.IdempotencyKey)
	if err != nil {
		return frozen, err
	}
	if baseline != frozen.Baseline {
		return frozen, apperr.ErrApprovalTargetChanged
	}
	return frozen, nil
}

func (s *ConfigCenterService) executeConfigCenterChange(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if tx == nil || req.Actor == "" {
		return nil, apperr.ErrForbidden
	}
	if err := ensureRequestPermit(req, permit); err != nil {
		return nil, err
	}
	scoped := s.inApprovalTx(tx)
	frozen, err := scoped.verifyCenterChange(req)
	if err != nil {
		return nil, err
	}
	result, err := scoped.applyCenterChange(req, frozen)
	if err != nil {
		return nil, err
	}
	return nil, tx.Create(&model.ApprovalExecutionReceipt{RequestID: req.RequestID, OperationKey: req.OperationKey, PayloadHash: req.PayloadHash, ResultRef: result}).Error
}

func (s *ConfigCenterService) applyCenterChange(req authz.ApprovalRequest, frozen configCenterFrozen) (string, error) {
	ref := fmt.Sprintf("config-file-%d", frozen.FileID)
	// 决策者由统一审批审计记录，文件专项审计与定稿作者保持原机器申请主体。
	operator := req.RequesterType + ":" + req.RequesterID
	switch req.Operation.Kind {
	case authz.OperationConfigFileTrash:
		return ref, s.TrashFile(frozen.FileID, req.Operation.Reason, operator, "mcp")
	case authz.OperationConfigFileRestore:
		_, err := s.RestoreFile(frozen.FileID, operator, "mcp")
		return ref, err
	case authz.OperationConfigFilePurge:
		return ref, s.PurgeFile(frozen.FileID, req.Operation.Reason, operator, "mcp")
	case authz.OperationConfigVersionRollback:
		out, err := s.RollbackVersion(frozen.VersionID, req.Operation.Reason, operator, "mcp")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("config-version-%d", out.VersionID), nil
	default:
		return "", apperr.ErrForbidden
	}
}
