package authz

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// SetMCPDevelopmentPolicy 只在开发部署启动时装配工具目录判定。未装配即关闭，不修改主体能力。
func (r *ApprovalRegistry) SetMCPDevelopmentPolicy(allowed func(string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mcpDevelopmentPolicy = allowed
}

// MCPDevelopmentEnabled 判定本部署是否启用免审，生产模式始终优先拒绝。
func (r *ApprovalRegistry) MCPDevelopmentEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.mcpDevelopmentPolicy != nil && !auth.MCPProductionModeEnabled()
}

// CheckMCPDevelopment 受理、重放和实际执行都必须通过当前目录、能力与领域开关。
func (r *ApprovalRegistry) CheckMCPDevelopment(operation string) error {
	r.mu.RLock()
	allowed := r.mcpDevelopmentPolicy
	r.mu.RUnlock()
	if allowed == nil || auth.MCPProductionModeEnabled() {
		return errors.New("MCP 开发免审已关闭，未执行的请求已终止")
	}
	descriptor, ok := r.Descriptor(operation)
	if !ok || descriptor.Capability != auth.CapabilityApprovalRequest || !r.featureGateOpen(descriptor) || !allowed(operation) {
		return apperr.ErrForbidden
	}
	return nil
}

// MCPDevelopmentBinding 返回策略记录的绑定标识，不是执行许可。任何主体、目标或冻结内容漂移都使原标识失效。
// 与适配器同事务读取当前机器身份，只取公开标识和授权状态，不读取凭据。
func (r *ApprovalRegistry) MCPDevelopmentBinding(tx *gorm.DB, req ApprovalRequest) (string, error) {
	if err := r.CheckMCPDevelopment(req.Operation.Kind); err != nil {
		return "", err
	}
	return mcpDevelopmentBinding(tx, req)
}

// VerifyMCPDevelopmentReplay 只校验已有记录，不签许可、不要求当前仍可新建开发单。
// 具体工具仍须经注册和生产模式门禁；这里再查领域开关、当前身份和原绑定，防止缓存工具越界。
func (r *ApprovalRegistry) VerifyMCPDevelopmentReplay(db *gorm.DB, req ApprovalRequest) error {
	descriptor, ok := r.Descriptor(req.Operation.Kind)
	if !ok || descriptor.Capability != auth.CapabilityApprovalRequest || !r.featureGateOpen(descriptor) ||
		(auth.MCPProductionModeEnabled() && descriptor.RiskLevel == "critical") ||
		req.DeciderType != model.ApprovalDeciderMCPDevelopment || req.DecisionReason != model.ApprovalPolicyMCPDevelopment {
		return apperr.ErrForbidden
	}
	binding, err := mcpDevelopmentBinding(db, req)
	if err != nil {
		return err
	}
	if binding != req.DeciderID {
		return apperr.ErrForbidden
	}
	return nil
}

func mcpDevelopmentBinding(tx *gorm.DB, req ApprovalRequest) (string, error) {
	if req.RequesterType != auth.PrincipalKindMCP || req.RequesterID == "" || req.RequiredCapability != auth.CapabilityApprovalRequest ||
		req.MCPInputSHA256 == nil || len(*req.MCPInputSHA256) != 64 || req.OperationKey != req.Operation.Kind {
		return "", apperr.ErrForbidden
	}
	var client model.MCPOAuthClient
	err := tx.Select("client_id", "status", "profile").Where("client_id = ?", req.RequesterID).First(&client).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if client.ClientID != req.RequesterID || client.Status != model.MCPClientStatusActive || client.Profile != model.MCPClientProfileAutomation {
		return "", errors.New("MCP 开发申请主体已失效或不再具备自动化权限")
	}
	binding, err := json.Marshal([]any{
		model.ApprovalPolicyMCPDevelopment, req.RequestID, req.RequesterType, req.RequesterID, client.Profile,
		req.OperationKey, req.RequiredCapability, req.SchemaVersion, req.Operation.Resource, req.Operation.ResourceID,
		req.Operation.NamespaceID, req.Operation.IdempotencyKey, req.Operation.Reason, req.PayloadHash, req.MCPInputSHA256,
	})
	if err != nil {
		return "", err
	}
	return frozenPayloadHash(binding), nil
}

// validateExecutionAuthority 开发免审与人工或独立的机器审批决定不混用，缺少任一策略事实均拒绝。
func (r *ApprovalRegistry) validateExecutionAuthority(tx *gorm.DB, req ApprovalRequest) error {
	if req.DeciderType != model.ApprovalDeciderMCPDevelopment && req.MCPInputSHA256 == nil {
		if !decisionPrincipalAllowed(req) || req.DeciderID == "" || req.ApprovedAt == nil {
			return apperr.ErrForbidden
		}
		return nil
	}
	if req.DeciderType != model.ApprovalDeciderMCPDevelopment || req.DecisionReason != model.ApprovalPolicyMCPDevelopment ||
		req.ApprovedAt != nil || req.Actor != auth.PrincipalKindMCP+":"+req.RequesterID {
		return apperr.ErrForbidden
	}
	binding, err := r.MCPDevelopmentBinding(tx, req)
	if err != nil {
		return err
	}
	if binding != req.DeciderID {
		return apperr.ErrForbidden
	}
	return nil
}
