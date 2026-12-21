package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// RegisterMCPAssetApprovalAdapters 登记仅供自动化资产管理使用的审批操作，管理台保留当前直执契约。
func RegisterMCPAssetApprovalAdapters(registry *authz.ApprovalRegistry, index *AssetService, previews *AssetPreviewService) {
	if registry == nil {
		return
	}
	if index != nil {
		registry.RegisterWithFeatureGate(authz.OperationAssetRescan, authz.FeatureConfigDelivery,
			authz.RequireExecutionReceipt(authz.TransactionalAdapterFunc(index.executeMCPAssetRescan)))
	}
	if previews != nil {
		registry.RegisterDescriptor(authz.OperationDescriptor{Key: authz.OperationAssetSensitiveRulesUpdate,
			Capability: auth.CapabilityApprovalRequest, SchemaVersion: approvalSchemaVersion, RiskLevel: "critical", FeatureGate: authz.FeatureConfigDelivery},
			authz.RequireExecutionReceipt(authz.TransactionalAdapterFunc(previews.executeMCPSensitiveRules)))
	}
}

// MCPAssetRequest 由协议层把已认证调用者与提交意图一起传入，操作类型由对应领域入口确定。
type MCPAssetRequest struct {
	Caller         auth.Principal
	Reason         string
	IdempotencyKey string
}

func (in MCPAssetRequest) allowed() bool {
	return in.Caller.Kind == auth.PrincipalKindMCP && in.Caller.HasCapability(auth.CapabilityManagementDirect) && in.Caller.HasCapability(auth.CapabilityApprovalRequest)
}

type assetRescanFrozen struct {
	NamespaceID uint     `json:"namespaceId"`
	Namespace   string   `json:"namespace"`
	EnvID       string   `json:"envId"`
	ServerIDs   []string `json:"serverIds"`
	RowIDs      []uint   `json:"rowIds"`
	Force       bool     `json:"force"`
}

// 新申请和执行均按完整空间和稳定行号核验；仅在执行时锁行。在线性不冻结，执行时仍按原服务逐台判断。
func (in assetRescanFrozen) resolve(db *gorm.DB, lock bool) (string, []uint, error) {
	if in.NamespaceID == 0 || len(in.ServerIDs) == 0 || len(in.ServerIDs) > maxRescanServers {
		return "", nil, apperr.ErrInvalidParam
	}
	query := db
	if lock {
		query = db.Clauses(clause.Locking{Strength: "UPDATE"}).Session(&gorm.Session{})
	}
	ns, err := findNamespaceByID(query, in.NamespaceID)
	if err != nil {
		return "", nil, err
	}
	if err := ensureNamespaceRuntimeActive(ns); err != nil {
		return "", nil, err
	}
	if in.EnvID != "" {
		resolver := NewObservationScopeResolver(repository.NewEnvRepository(query), repository.NewNamespaceRepository(query))
		if _, err := resolver.Resolve(in.EnvID, strconv.FormatUint(uint64(ns.ID), 10)); err != nil {
			return "", nil, apperr.ErrObservationScopeStale
		}
	}
	var rows []model.Server
	if err := query.Select("id, server_id, lifecycle").Where("namespace_id = ? AND server_id IN ?", ns.ID, in.ServerIDs).Order("id ASC").Find(&rows).Error; err != nil {
		return "", nil, err
	}
	if len(rows) != len(in.ServerIDs) {
		return "", nil, apperr.ErrInstanceNotFound
	}
	ids := make(map[string]uint, len(rows))
	for i := range rows {
		if !isServerActive(&rows[i]) {
			return "", nil, apperr.ErrServerArchived
		}
		ids[rows[i].ServerID] = rows[i].ID
	}
	refs := make([]uint, 0, len(rows))
	for _, serverID := range in.ServerIDs {
		if serverID == "" || strings.TrimSpace(serverID) != serverID || ids[serverID] == 0 {
			return "", nil, apperr.ErrInvalidParam
		}
		refs = append(refs, ids[serverID])
	}
	return ns.Code, refs, nil
}

// RequestMCPAssetRescan 冻结明确的服务器集合和作用域，不在申请阶段下发命令。
func (s *AssetService) RequestMCPAssetRescan(approval *ApprovalService, in MCPAssetRequest, envID string, p RescanParams) (model.ApprovalRequest, error) {
	if approval == nil || !in.allowed() {
		return model.ApprovalRequest{}, apperr.ErrForbidden
	}
	frozen := assetRescanFrozen{NamespaceID: p.NamespaceID, EnvID: envID, ServerIDs: p.ServerIDs, Force: p.Force}
	ns, refs, err := frozen.resolve(s.db, false)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	op := authz.Operation{Kind: authz.OperationAssetRescan, NamespaceID: &p.NamespaceID, Resource: model.TargetTypeServer, ResourceID: strconv.FormatUint(uint64(p.NamespaceID), 10),
		Reason: in.Reason, IdempotencyKey: in.IdempotencyKey, ImpactSummary: fmt.Sprintf("在指定空间请求 %d 台服务器重扫资产，离线实例不派发", len(refs)),
		PreconditionSummary: "执行前复核环境映射、空间、实例行号及生命周期",
		EvidenceSnapshot:    append([]authz.ApprovalEvidenceLine{{Label: "命名空间", Value: ns}, {Label: "强制重扫", Value: strconv.FormatBool(p.Force)}}, assetApprovalEvidence("目标实例", p.ServerIDs)...),
	}
	return approval.Request(op, map[string]any{"namespaceId": p.NamespaceID, "envId": envID, "namespace": ns, "serverIds": p.ServerIDs,
		"rowIds": refs, "force": p.Force, "reason": strings.TrimSpace(in.Reason)}, in.Caller, "mcp")
}

func (s *AssetService) executeMCPAssetRescan(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if tx == nil || ensureRequestPermit(req, permit) != nil || req.RequesterType != auth.PrincipalKindMCP || permit.Operation() != authz.OperationAssetRescan {
		return nil, apperr.ErrForbidden
	}
	var in assetRescanFrozen
	if json.Unmarshal(req.Payload, &in) != nil || req.Operation.NamespaceID == nil || *req.Operation.NamespaceID != in.NamespaceID || req.Operation.ResourceID != strconv.FormatUint(uint64(in.NamespaceID), 10) || req.Operation.Resource != model.TargetTypeServer {
		return nil, apperr.ErrApprovalTargetChanged
	}
	ns, refs, err := in.resolve(tx, true)
	if err != nil {
		return nil, err
	}
	if ns != in.Namespace || !slices.Equal(refs, in.RowIDs) {
		return nil, apperr.ErrApprovalTargetChanged
	}
	online, err := loadOnlineServerKeys(tx, s.registry, in.ServerIDs)
	if err != nil {
		return nil, err
	}
	p := RescanParams{NamespaceID: in.NamespaceID, ServerIDs: in.ServerIDs, Force: in.Force, Operator: req.RequesterType + ":" + req.RequesterID, ClientIP: "mcp"}
	_, dispatched, err := s.rescanInTx(tx, p, ns, online, req.RequestID)
	if err != nil {
		return nil, err
	}
	if err := assetApprovalReceipt(tx, req, "asset-rescan/"+req.RequestID); err != nil {
		return nil, err
	}
	return func() { s.notifyRescan(p, ns, dispatched) }, nil
}

// 审批证据每行上限 512 字节；逐段保留完整规则和实例标识，空清单明确展示。
func assetApprovalEvidence(label string, values []string) []authz.ApprovalEvidenceLine {
	if len(values) == 0 {
		return []authz.ApprovalEvidenceLine{{Label: label, Value: "空清单"}}
	}
	var lines []authz.ApprovalEvidenceLine
	for _, value := range values {
		for len(value) > 512 {
			end := 512
			for !utf8.RuneStart(value[end]) {
				end--
			}
			lines = append(lines, authz.ApprovalEvidenceLine{Label: label, Value: value[:end]})
			value = value[end:]
		}
		lines = append(lines, authz.ApprovalEvidenceLine{Label: label, Value: value})
	}
	return lines
}

func assetApprovalReceipt(tx *gorm.DB, req authz.ApprovalRequest, ref string) error {
	return tx.Create(&model.ApprovalExecutionReceipt{RequestID: req.RequestID, OperationKey: req.OperationKey, PayloadHash: req.PayloadHash, ResultRef: ref}).Error
}

// MCPRescanResults 只投影本人重扫的目标与命令引用，审计原文不离开应用层。
func (s *AssetService) MCPRescanResults(approval *ApprovalService, caller auth.Principal, namespaceID uint, namespace, requestID string) ([]RescanServerResult, error) {
	req, err := approval.Detail(requestID, caller)
	if err != nil {
		return nil, err
	}
	if !sameRequester(&req, caller) || req.OperationKind != authz.OperationAssetRescan || req.NamespaceID == nil || *req.NamespaceID != namespaceID || req.Status != model.ApprovalStatusSucceeded || req.ResultRef != "asset-rescan/"+req.RequestID {
		return nil, apperr.ErrForbidden
	}
	var audit model.AuditLog
	err = s.db.Select("detail").Where("target_type = ? AND target_ref = ? AND namespace_code = ? AND operator = ? AND action = ?", model.TargetTypeServer, req.ResultRef, namespace, caller.AuditRef(), model.ActionAssetRescan).First(&audit).Error
	if err != nil {
		return nil, err
	}
	var out RescanResult
	if json.Unmarshal([]byte(audit.Detail), &out) != nil || len(out.Results) == 0 || len(out.Results) > maxRescanServers {
		return nil, apperr.ErrInternal
	}
	return out.Results, nil
}

// MCPSensitiveRules 在同一读快照返回规则和提交时所需版本，未落库的默认清单为版本零。
func (s *AssetPreviewService) MCPSensitiveRules() ([]string, int, error) {
	row, err := s.settingRepo.Get(SettingAssetsSensitivePathPatterns)
	if err != nil {
		return nil, 0, err
	}
	version := 0
	if row != nil {
		version = row.Version
	}
	return sensitivePatternsFromSetting(row), version, nil
}

type assetRulesFrozen struct {
	Patterns     []string `json:"patterns"`
	Version      int      `json:"version"`
	Confirmation string   `json:"confirmation"`
}

func (in assetRulesFrozen) validate() (string, error) {
	if in.Confirmation != SettingAssetsSensitivePathPatterns || in.Version < 0 || in.Patterns == nil || len(in.Patterns) > 256 {
		return "", apperr.ErrInvalidParam
	}
	for _, pattern := range in.Patterns {
		if pattern == "" || strings.TrimSpace(pattern) != pattern || strings.IndexFunc(pattern, unicode.IsControl) >= 0 {
			return "", apperr.ErrInvalidParam
		}
	}
	raw, err := json.Marshal(in.Patterns)
	if err != nil || utf8.RuneCount(raw) > 1024 {
		return "", apperr.ErrInvalidParam
	}
	if _, err := newSensitiveMatcher(in.Patterns); err != nil {
		return "", apperr.ErrInvalidParam
	}
	return string(raw), nil
}

// RequestMCPSensitiveRules 规则全量替换会改变所有空间的内容读取保护，必须显式确认设置键与当前版本。
func (s *AssetPreviewService) RequestMCPSensitiveRules(approval *ApprovalService, in MCPAssetRequest, patterns []string, version int, confirmation string) (model.ApprovalRequest, error) {
	if approval == nil || !in.allowed() {
		return model.ApprovalRequest{}, apperr.ErrForbidden
	}
	frozen := assetRulesFrozen{Patterns: patterns, Version: version, Confirmation: confirmation}
	if _, err := frozen.validate(); err != nil {
		return model.ApprovalRequest{}, err
	}
	before, current, err := s.MCPSensitiveRules()
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	op := authz.Operation{Kind: authz.OperationAssetSensitiveRulesUpdate, Resource: model.TargetTypeSettings, ResourceID: SettingAssetsSensitivePathPatterns,
		Reason: in.Reason, IdempotencyKey: in.IdempotencyKey, PreconditionSummary: fmt.Sprintf("全局规则当前版本 %d，执行前重新核对", version),
		ImpactSummary:    fmt.Sprintf("全量替换资产敏感路径规则：%d 条改为 %d 条；空清单会关闭保护", len(before), len(patterns)),
		EvidenceSnapshot: append(assetApprovalEvidence("原规则", before), assetApprovalEvidence("新规则", patterns)...)}
	// 只对新申请校验提交快照；普通审批执行后，同一主体同键重放仍应命中原票而非误报版本变化。
	payload := map[string]any{"patterns": patterns, "version": version, "confirmation": confirmation, "reason": strings.TrimSpace(in.Reason)}
	return approval.request(op, payload, in.Caller, "mcp", func(tx *gorm.DB, _ authz.ApprovalRequest) error {
		if current != version {
			return apperr.ErrApprovalTargetChanged
		}
		row, err := s.settingRepo.WithTx(tx).Get(SettingAssetsSensitivePathPatterns)
		if err != nil {
			return err
		}
		if row == nil && version != 0 || row != nil && row.Version != version || !slices.Equal(before, sensitivePatternsFromSetting(row)) {
			return apperr.ErrApprovalTargetChanged
		}
		return nil
	})
}

func (s *AssetPreviewService) executeMCPSensitiveRules(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if tx == nil || ensureRequestPermit(req, permit) != nil || req.RequesterType != auth.PrincipalKindMCP || permit.Operation() != authz.OperationAssetSensitiveRulesUpdate {
		return nil, apperr.ErrForbidden
	}
	var in assetRulesFrozen
	if json.Unmarshal(req.Payload, &in) != nil || req.Operation.NamespaceID != nil || req.Operation.Resource != model.TargetTypeSettings || req.Operation.ResourceID != SettingAssetsSensitivePathPatterns {
		return nil, apperr.ErrApprovalTargetChanged
	}
	raw, err := in.validate()
	if err != nil {
		return nil, err
	}
	repo := s.settingRepo.WithTx(tx)
	row, err := repo.Get(SettingAssetsSensitivePathPatterns)
	if err != nil {
		return nil, err
	}
	// 首次按唯一键建行，其余以冻结版本执行条件更新，不能在版本漂移后按最新值重试。
	if row == nil {
		if in.Version != 0 {
			return nil, apperr.ErrApprovalTargetChanged
		}
		err = tx.Create(&model.Setting{Key: SettingAssetsSensitivePathPatterns, Value: raw, ValueType: model.SettingValueTypeString, Version: 1}).Error
	} else {
		_, err = repo.UpdateIfVersion(SettingAssetsSensitivePathPatterns, raw, model.SettingValueTypeString, in.Version)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil, apperr.ErrApprovalTargetChanged
	}
	if err != nil {
		return nil, err
	}
	if err := s.auditSensitiveRulesInTx(tx, sensitivePatternsFromSetting(row), in.Patterns, req.RequesterType+":"+req.RequesterID, "mcp"); err != nil {
		return nil, err
	}
	return nil, assetApprovalReceipt(tx, req, fmt.Sprintf("asset-sensitive-rules/%d", in.Version+1))
}
