package server

import "github.com/go-chi/chi/v5"

// registerApprovalRoutes 注册统一审批管理端点。
func registerApprovalRoutes(r chi.Router, h Handlers) {
	if h.Approval == nil {
		return
	}
	r.Get("/approval-requests", h.Approval.List)
	// 批量拒绝（POST）为静态路由，与 {requestId} 通配并列注册；chi 静态段本就优先，此处仅为可读性置前。
	r.Post("/approval-requests/batch-reject", h.Approval.BatchReject)
	r.Get("/approval-requests/{requestId}", h.Approval.Detail)
	r.Post("/approval-requests/{requestId}/approve", h.Approval.Approve)
	r.Post("/approval-requests/{requestId}/reject", h.Approval.Reject)
	r.Post("/approval-requests/{requestId}/withdraw", h.Approval.Withdraw)
	r.Post("/approval-requests/{requestId}/credential-secret/redeem", h.Approval.RedeemCredentialSecret)
	r.Get("/approvals", h.Approval.List)
	r.Get("/approvals/{id}", h.Approval.Detail)
	r.Post("/approvals/{id}/approve", h.Approval.Approve)
	r.Post("/approvals/{id}/reject", h.Approval.Reject)
	r.Post("/approvals/{id}/withdraw", h.Approval.Withdraw)
	r.Post("/approvals/{id}/credential-secret/redeem", h.Approval.RedeemCredentialSecret)
}
