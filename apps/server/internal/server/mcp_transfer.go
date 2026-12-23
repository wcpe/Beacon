package server

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// V1 文件搬运与配置交付是独立入口，遵循管理面路由的开关边界。
var mcpTransferCatalog = []mcpToolSpec{
	{Name: "beacon.transfer.reverse-fetch.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.reverse-fetch.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.reverse-fetch.conflicts", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.reverse-fetch.scan", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAgentCommandReverseScan},
	{Name: "beacon.transfer.reverse-fetch.submit", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAgentCommandReverseSubmit},
	{Name: "beacon.transfer.reverse-fetch.resolve", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAgentCommandReverseResolve},
	{Name: "beacon.transfer.reverse-fetch.consume", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.reverse-fetch.cancel", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.ignore-rules.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.ignore-rules.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.ignore-rules.delete", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.imprint.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.imprint.request", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAgentCommandImprint},
	{Name: "beacon.transfer.imprint.consume", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.imprint.confirm", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAgentCommandImprintConfirm},
	{Name: "beacon.transfer.file-sync.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.events", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.plan", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.start", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.pause", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.resume", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.terminate", RiskLevel: MCPRiskHigh, AutomationOnly: true},
}

func (r *MCPToolRegistry) registerTransferManagement(srv *mcp.Server, p auth.Principal) {
	if r.reads.scope == nil {
		return
	}
	if r.management.ReverseFetch != nil {
		r.registerTransferReverse(srv, p)
	}
	if r.management.IgnoreRules != nil {
		r.registerTransferRules(srv, p)
	}
	if r.commands != nil {
		r.registerTransferImprint(srv, p)
	}
	if r.management.FileSync != nil {
		r.registerTransferSync(srv, p)
	}
}

type mcpTransferTask struct {
	mcpAgentNamespace
	TaskID uint `json:"taskId"`
}

type mcpTransferPage struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"pageSize,omitempty"`
}

type mcpTransferDetail struct {
	mcpTransferTask
	mcpTransferPage
}

type mcpTransferList struct {
	mcpAgentNamespace
	mcpTransferPage
	Status string `json:"status,omitempty"`
}

type mcpTransferApproval struct {
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func (in mcpTransferApproval) validate() error {
	if in.IdempotencyKey == "" || strings.TrimSpace(in.IdempotencyKey) != in.IdempotencyKey || len(in.IdempotencyKey) > 64 {
		return apperr.ErrInvalidParam
	}
	return mcpAgentReason(in.Reason)
}

func (r *MCPToolRegistry) transferListNamespace(in mcpAgentNamespace, page mcpTransferPage) (string, error) {
	if err := mcpAgentPageCheck(page.Page, page.PageSize); err != nil {
		return "", err
	}
	_, ns, err := r.agentNamespace(in)
	return ns, err
}

// 相对路径仅用于定位受管文件，禁用绝对路径、目录跳转、非规范别名、控制字符和二进制包。
func mcpManagedTransferPath(path string) bool {
	if utf8.RuneCountInString(path) > 512 || strings.IndexFunc(path, unicode.IsControl) >= 0 || strings.HasSuffix(strings.ToLower(path), ".jar") {
		return false
	}
	clean, err := service.NormalizeFileSyncFilePath(path)
	return err == nil && clean == path
}

func mcpTransferLayer(scope, group, target string) error {
	if strings.TrimSpace(group) == "" || group == model.GlobalGroupCode || utf8.RuneCountInString(group) > 64 || utf8.RuneCountInString(target) > 128 {
		return apperr.ErrInvalidScope
	}
	if (scope == model.ScopeGroup && target == "") || (scope == model.ScopeServer && strings.TrimSpace(target) != "") {
		return nil
	}
	return apperr.ErrInvalidScope
}

// 客户端只提供自己的原申请编号，服务确认授权状态后再由领域消费函数复核操作、目标和正文版本。
func (r *MCPToolRegistry) transferGrant(requestID string, caller auth.Principal) (string, error) {
	grant, err := r.approvals.DetailSensitiveAccessGrant(requestID, caller)
	if err != nil {
		return "", err
	}
	if grant == nil {
		return "", apperr.ErrSensitiveAccessNotFound
	}
	return grant.GrantID, nil
}

func mcpTransferTicket(ticket service.ApprovalTicketView, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return mcpApprovalTicketView(ticket), nil
}
