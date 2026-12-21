package service

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// MCPDevelopmentEnabled 仅报告本审批执行器启动时装配的部署策略。
func (s *ApprovalService) MCPDevelopmentEnabled() bool {
	return s != nil && s.registry != nil && s.registry.MCPDevelopmentEnabled()
}

// checkDevelopmentCaller 只接受由 MCP 工具绑定的原主体；地址、操作参数和客户端自报角色都不是策略来源。
func (s *ApprovalService) checkDevelopmentCaller(p auth.Principal, operation string) error {
	if err := checkMCPToolCaller(p, operation); err != nil {
		return err
	}
	return s.registry.CheckMCPDevelopment(operation)
}

func checkMCPToolCaller(p auth.Principal, operation string) error {
	kind, digest, _ := p.MCPTool()
	if kind == "" || kind != operation || p.Kind != auth.PrincipalKindMCP || p.Source != auth.SourceMCP || p.AuthMethod != auth.AuthMethodMCPToken ||
		p.ID == "" || p.Role != model.MCPClientProfileAutomation || !p.HasCapability(auth.CapabilityApprovalRequest) || !p.HasCapability(auth.CapabilityApprovalRead) {
		return apperr.ErrForbidden
	}
	if raw, err := hex.DecodeString(digest); err != nil || len(raw) != 32 {
		return apperr.ErrForbidden
	}
	return nil
}

// ReplayMCPDevelopment 在重新计算领域版本之前识别原样重放。普通旧申请无输入摘要，仍走原领域冻结与幂等校验。
func (s *ApprovalService) ReplayMCPDevelopment(p auth.Principal, key string) (*model.ApprovalRequest, error) {
	kind, digest, _ := p.MCPTool()
	if err := checkMCPToolCaller(p, kind); err != nil {
		return nil, err
	}
	if !validIdempotencyKey(key) {
		if !s.MCPDevelopmentEnabled() {
			// 普通模式由原领域决定是拒绝缺失的键，还是按已有约定派生默认键。
			return nil, nil
		}
		return nil, apperr.ErrInvalidParam
	}
	if s == nil || s.repo == nil || s.registry == nil {
		return nil, apperr.ErrInternal
	}
	req, err := s.repo.FindByPrincipalOperationIdempotency(p.Kind, p.ID, kind, key)
	if err != nil || req == nil || req.MCPInputSHA256 == nil {
		return nil, err
	}
	if !sameRequester(req, p) || req.OperationKind != kind {
		return nil, apperr.ErrForbidden
	}
	if err := s.registry.VerifyMCPDevelopmentReplay(s.db, toAuthzRequest(req)); err != nil {
		return nil, err
	}
	if *req.MCPInputSHA256 != digest {
		return nil, apperr.ErrIdempotencyKeyReused
	}
	return req, nil
}

// 交付票据计数的证据标签同时是持久格式。只追加这四个整数，不改原审批依据和执行载荷。
type deliveryTicketCount struct {
	label string
	value *int
}

func (s *DeliveryImpactSummaryView) ticketCounts() []deliveryTicketCount {
	return []deliveryTicketCount{
		{"申请时目标数", &s.TargetCount}, {"申请时批次数", &s.BatchCount},
		{"申请时文件数", &s.PayloadFiles}, {"申请时配置数", &s.PayloadConfigs},
	}
}

func (s *ApprovalService) requestDeliveryApproval(summary DeliveryImpactSummaryView, op authz.Operation, payload map[string]any, p auth.Principal, clientIP string) (model.ApprovalRequest, error) {
	if operation, _, _ := p.MCPTool(); operation != "" {
		for _, count := range summary.ticketCounts() {
			op.EvidenceSnapshot = append(op.EvidenceSnapshot, authz.ApprovalEvidenceLine{Label: count.label, Value: strconv.Itoa(*count.value)})
		}
	}
	return s.Request(op, payload, p, clientIP)
}

// ReplayDeliveryTicket 从本次受理的只读计数恢复票据，不查询已删除或继续演进的变更单。
func ReplayDeliveryTicket(req *model.ApprovalRequest) (DeliveryApprovalTicketView, error) {
	id, err := strconv.ParseUint(req.ResourceID, 10, strconv.IntSize)
	if err != nil || id == 0 || req.ResourceType != model.TargetTypeChangeOrder {
		return DeliveryApprovalTicketView{}, apperr.ErrApprovalTargetChanged
	}
	var evidence []authz.ApprovalEvidenceLine
	if err := json.Unmarshal([]byte(req.EvidenceSnapshot), &evidence); err != nil {
		return DeliveryApprovalTicketView{}, apperr.ErrApprovalTargetChanged
	}
	facts := make(map[string]string, len(evidence))
	for _, line := range evidence {
		facts[line.Label] = line.Value
	}
	ticket := DeliveryApprovalTicketView{ApprovalRequestID: req.RequestID, Status: req.Status, OperationKey: req.OperationKey, OrderID: uint(id)}
	for _, count := range ticket.ImpactSummary.ticketCounts() {
		value, err := strconv.Atoi(facts[count.label])
		if err != nil || value < 0 {
			return DeliveryApprovalTicketView{}, apperr.ErrApprovalTargetChanged
		}
		*count.value = value
	}
	return ticket, nil
}

// reserveApproval 对开发调用先争用唯一键，再准备领域数据。普通申请保留原有查重与创建顺序。
func reserveApproval(repo *repository.ApprovalRequestRepository, req *model.ApprovalRequest) (*model.ApprovalRequest, error) {
	if req.MCPInputSHA256 != nil {
		return repo.CreateOrFind(req)
	}
	existing, err := repo.FindByPrincipalOperationIdempotency(req.RequesterType, req.RequesterID, req.OperationKey, req.IdempotencyKey)
	if err != nil || existing != nil {
		return existing, err
	}
	return req, repo.Create(req)
}

// acceptMCPDevelopment 仅由新建事务调用。策略与审批决定分型，不填人工批准人或批准时间。
func (s *ApprovalService) acceptMCPDevelopment(tx *gorm.DB, req *model.ApprovalRequest, traceID, clientIP string) error {
	binding, err := s.registry.MCPDevelopmentBinding(tx, toAuthzRequest(req))
	if err != nil {
		return err
	}
	req.DeciderType, req.DeciderID = model.ApprovalDeciderMCPDevelopment, binding
	req.DecisionReason = model.ApprovalPolicyMCPDevelopment
	req.Status = model.ApprovalStatusExecuting
	if err := updatePendingApproval(tx, req, map[string]any{
		"status": req.Status, "decider_type": req.DeciderType, "decider_id": req.DeciderID,
		"decision_reason": req.DecisionReason, "expires_at": nil,
	}); err != nil {
		return err
	}
	req.Version++
	req.ExpiresAt = nil
	return s.auditMCPDevelopment(tx, req, req.Status, traceID, clientIP, "")
}

// auditMCPDevelopment 与受理或终态变更同事务，只记策略事实，不复制业务审计、冻结参数或敏感授权回执。
func (s *ApprovalService) auditMCPDevelopment(tx *gorm.DB, req *model.ApprovalRequest, status, traceID, clientIP, failure string) error {
	if req.DeciderType != model.ApprovalDeciderMCPDevelopment {
		return nil
	}
	detail := map[string]any{
		"executionPolicy": model.ApprovalPolicyMCPDevelopment, "requestId": req.RequestID, "operationKey": req.OperationKey,
		"requesterType": req.RequesterType, "requesterId": req.RequesterID, "status": status,
		"resourceType": req.ResourceType, "resourceId": req.ResourceID,
	}
	action, result := model.ActionApprovalDevelopmentResult, model.ResultOK
	switch status {
	case model.ApprovalStatusExecuting:
		action = model.ActionApprovalDevelopmentAccept
		detail["traceId"] = traceID
	case model.ApprovalStatusFailed:
		result = model.ResultFail
		detail["failureSummary"] = failure
	}
	return s.audit.WithTx(tx).Create(&model.AuditLog{
		Operator: req.RequestedBy, Action: action, TargetType: model.TargetTypeApprovalRequest, TargetRef: req.RequestID,
		Detail: auditJSON(detail), Result: result, ClientIP: clientIP,
	})
}

// grantActiveFor 只投影仍可由申请者本人消费的授权，避免把过期或错绑的引用交给调用方。
func grantActiveFor(grant *model.SensitiveAccessGrant, req model.ApprovalRequest) bool {
	return grant != nil && grant.Status == model.SensitiveAccessGrantStatusActive && grant.Operation == req.OperationKind &&
		grant.RequesterType == req.RequesterType && grant.RequesterID == req.RequesterID && grant.UsedAt == nil && time.Now().Before(grant.ExpiresAt)
}
