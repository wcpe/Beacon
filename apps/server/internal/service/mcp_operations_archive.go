package service

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// RegisterMCPArchiveApproval 仅登记已有失败任务的恢复操作，不授予创建、清理或修改保留期的权限。
func RegisterMCPArchiveApproval(registry *authz.ApprovalRegistry, svc *ArchiveService) {
	if registry == nil || svc == nil {
		return
	}
	adapter := mcpArchiveRetryAdapter{TransactionalAdapterFunc: svc.executeMCPArchiveRetry, svc: svc}
	registry.RegisterDescriptor(authz.OperationDescriptor{
		Key: authz.OperationArchiveJobRetry, SchemaVersion: approvalSchemaVersion,
		Capability: auth.CapabilityApprovalRequest, RiskLevel: "high",
	}, authz.RequireExecutionReceipt(adapter))
}

type mcpArchiveRetryAdapter struct {
	authz.TransactionalAdapterFunc
	svc *ArchiveService
}

// RequestMCPArchiveRetry 冻结目标任务、截止时间和工作项检查点；只有审批执行器可恢复任务。
func (s *ArchiveService) RequestMCPArchiveRetry(approvals *ApprovalService, id uint, reason, key string, caller auth.Principal) (model.ApprovalRequest, error) {
	if approvals == nil || caller.Kind != auth.PrincipalKindMCP || caller.ID == "" || caller.Role != model.MCPClientProfileAutomation ||
		!caller.HasCapability(auth.CapabilityManagementDirect) || !caller.HasCapability(auth.CapabilityApprovalRequest) {
		return model.ApprovalRequest{}, apperr.ErrForbidden
	}
	if id == 0 {
		return model.ApprovalRequest{}, apperr.ErrInvalidParam
	}
	job, err := s.repo.GetJob(id)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	if job == nil {
		return model.ApprovalRequest{}, apperr.ErrArchiveJobNotFound
	}
	if job.Status != model.ArchiveJobFailed {
		return model.ApprovalRequest{}, apperr.ErrArchiveJobState
	}
	reason = strings.TrimSpace(reason)
	items, err := s.repo.Items(id)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	baseline, err := archiveRetryBaseline(job, items, caller.ID, key, reason)
	if err != nil {
		return model.ApprovalRequest{}, err
	}
	op := authz.Operation{
		Kind: authz.OperationArchiveJobRetry, Resource: model.TargetTypeArchiveJob, ResourceID: strconv.FormatUint(uint64(id), 10),
		Reason: reason, IdempotencyKey: key, PreconditionSummary: "仅恢复未变化的失败任务，且不能存在其他活动任务",
		ImpactSummary: fmt.Sprintf("按原归档范围和检查点续跑任务 %d（%s），不扩大清理范围", id, job.Mode),
	}
	return approvals.Request(op, map[string]any{"jobId": id, "baseline": baseline}, caller, "mcp")
}

// 只保留不可逆摘要，不把任务错误、内部游标或校验明细带入申请与工具输出。
func archiveRetryBaseline(job *model.ArchiveJob, items []model.ArchiveJobItem, requester, key, reason string) (string, error) {
	data, err := json.Marshal([]any{job, items, requester, key, reason})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (a mcpArchiveRetryAdapter) PrepareApprovalRequestInTx(tx *gorm.DB, req authz.ApprovalRequest) error {
	_, err := a.svc.verifyArchiveRetry(tx, req)
	return err
}

func (s *ArchiveService) verifyArchiveRetry(tx *gorm.DB, req authz.ApprovalRequest) (*model.ArchiveJob, error) {
	var frozen struct {
		ID       uint   `json:"jobId"`
		Baseline string `json:"baseline"`
	}
	if req.Operation.Kind != authz.OperationArchiveJobRetry || req.Operation.Resource != model.TargetTypeArchiveJob ||
		req.RequesterType != auth.PrincipalKindMCP || req.RequesterID == "" || req.Operation.NamespaceID != nil ||
		json.Unmarshal(req.Payload, &frozen) != nil || frozen.ID == 0 || req.Operation.ResourceID != strconv.FormatUint(uint64(frozen.ID), 10) {
		return nil, apperr.ErrForbidden
	}
	// 事务中锁定并读取当前行，不使用审批申请或执行器早先建立的快照。
	job, err := s.repo.WithTx(tx.Clauses(clause.Locking{Strength: "UPDATE"})).GetJob(frozen.ID)
	if err != nil {
		return nil, err
	}
	if job == nil || job.Status != model.ArchiveJobFailed || !model.IsValidArchiveMode(job.Mode) {
		return nil, apperr.ErrApprovalTargetChanged
	}
	items, err := s.repo.WithTx(tx.Clauses(clause.Locking{Strength: "UPDATE"})).Items(job.ID)
	if err != nil {
		return nil, err
	}
	baseline, err := archiveRetryBaseline(job, items, req.RequesterID, req.Operation.IdempotencyKey, req.Operation.Reason)
	if err != nil {
		return nil, err
	}
	if baseline != frozen.Baseline {
		return nil, apperr.ErrApprovalTargetChanged
	}
	return job, nil
}

func (s *ArchiveService) executeMCPArchiveRetry(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if tx == nil || req.Actor == "" {
		return nil, apperr.ErrForbidden
	}
	if err := ensureRequestPermit(req, permit); err != nil {
		return nil, err
	}
	if !s.reachable() {
		return nil, apperr.ErrArchiveUnavailable
	}
	if err := s.requireArchiveIdleInTx(tx); err != nil {
		return nil, err
	}
	job, err := s.verifyArchiveRetry(tx, req)
	if err != nil {
		return nil, err
	}
	if err := s.retryArchiveInTx(tx, job, auth.PrincipalKindMCP+":"+req.RequesterID); err != nil {
		return nil, err
	}
	receipt := &model.ApprovalExecutionReceipt{
		RequestID: req.RequestID, OperationKey: req.OperationKey, PayloadHash: req.PayloadHash,
		ResultRef: fmt.Sprintf("archive-job-%d", job.ID),
	}
	if err := tx.Create(receipt).Error; err != nil {
		return nil, err
	}
	return s.wake, nil
}
