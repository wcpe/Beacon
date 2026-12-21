package service

import (
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// RequestMCPCancel 先审计真实取消请求人，再通知已捕获的下载任务；原更新核心另记实际中断结果。
func (s *UpdateService) RequestMCPCancel(p auth.Principal) (bool, error) {
	if p.Kind != auth.PrincipalKindMCP || p.ID == "" || p.Role != model.MCPClientProfileAutomation || !p.HasCapability(auth.CapabilityManagementDirect) {
		return false, apperr.ErrForbidden
	}
	s.mu.Lock()
	cancel := s.applyCancel
	s.mu.Unlock()
	if cancel == nil {
		return false, nil
	}
	if s.approval == nil || s.approval.audit == nil {
		return false, apperr.ErrInternal
	}
	if err := s.approval.audit.Create(&model.AuditLog{
		Action: model.ActionSystemUpdateCancelRequest, Operator: p.AuditRef(), ClientIP: "mcp",
		TargetType: model.TargetTypeSystem, TargetRef: "update", Result: model.ResultOK,
	}); err != nil {
		return false, err
	}
	// 写审计期间即使已启动另一轮更新，也只取消本次确切捕获的任务。
	cancel()
	return true, nil
}
