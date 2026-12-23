package server

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpImprintRequest struct {
	mcpAgentTarget
	mcpTransferApproval
	Path string `json:"path" jsonschema:"仅限插件目录内的受管文本配置相对路径"`
}

type mcpImprintLayer struct {
	Scope string `json:"scope" jsonschema:"global、group、zone 或 server"`
	Group string `json:"group,omitempty"`
	Zone  string `json:"zone,omitempty"`
}

type mcpImprintConsume struct {
	mcpAgentCommandInput
	mcpImprintLayer
	RequestID string `json:"approvalRequestId" jsonschema:"本客户端申请拓印时取得的申请编号"`
}

type mcpImprintConfirm struct {
	mcpAgentCommandInput
	mcpImprintLayer
	mcpTransferApproval
	Target      string `json:"target,omitempty" jsonschema:"仅 server 层需要，必须与拓印源实例一致"`
	ReviewedMD5 string `json:"reviewedMd5" jsonschema:"原样回填本次授权差异摘要中的 actualMd5"`
}

func (r *MCPToolRegistry) registerTransferImprint(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.transfer.imprint.get", "按空间、实例及命令号查询拓印状态，不返回命令载荷或正文", r.transferImprintGet)
	if r.approvals == nil {
		return
	}
	if r.management.Instances != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.imprint.request", "提交在线实例单文件拓印审批申请，仅限插件配置相对路径", r.transferImprintRequest)
	}
	mcpAddManagementTool(r, srv, p, "beacon.transfer.imprint.consume", "凭拓印申请编号一次消费差异摘要，返回大小、变更标记及自审摘要，不返回正文", r.transferImprintConsume)
	if r.v2 != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.imprint.confirm", "提交已审核拓印的落库审批申请，保留原命令、目标层和自审摘要校验", r.transferImprintConfirm)
	}
}

func (in mcpImprintLayer) validateLayer() error {
	if in.Scope == model.ScopeGlobal {
		if in.Group != "" || in.Zone != "" {
			return apperr.ErrInvalidScope
		}
		return nil
	}
	if !model.IsValidScopeLevel(in.Scope) || strings.TrimSpace(in.Group) == "" || in.Group == model.GlobalGroupCode || utf8.RuneCountInString(in.Group) > 64 {
		return apperr.ErrInvalidScope
	}
	if in.Scope == model.ScopeZone && strings.TrimSpace(in.Zone) == "" || utf8.RuneCountInString(in.Zone) > 64 {
		return apperr.ErrInvalidScope
	}
	return nil
}

func (r *MCPToolRegistry) transferImprintRequest(_ context.Context, caller auth.Principal, in mcpImprintRequest) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	if !mcpManagedTransferPath(in.Path) {
		return nil, apperr.ErrInvalidPath
	}
	ns, err := r.agentDiagnosticNamespace(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	return mcpTransferTicket(r.commands.RequestImprintApproval(ns, in.ServerID, in.Path, in.Reason, in.IdempotencyKey, caller.AuditRef(), mcpClientIP, caller))
}

func (r *MCPToolRegistry) imprintProgress(in mcpAgentCommandInput) (uint, string, *service.AgentCommandProgress, error) {
	id, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return 0, "", nil, err
	}
	progress, err := r.commands.ImprintProgress(ns, in.ServerID, in.CommandID)
	return id, ns, progress, err
}

func (r *MCPToolRegistry) transferImprintGet(_ context.Context, _ auth.Principal, in mcpAgentCommandInput) (map[string]any, error) {
	_, ns, cmd, err := r.imprintProgress(in)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": cmd.ID, "status": cmd.Status,
		"createdAt": cmd.CreatedAt, "updatedAt": cmd.UpdatedAt}, nil
}

func (r *MCPToolRegistry) transferImprintConsume(_ context.Context, caller auth.Principal, in mcpImprintConsume) (map[string]any, error) {
	if err := in.validateLayer(); err != nil {
		return nil, err
	}
	_, ns, cmd, err := r.imprintProgress(in.mcpAgentCommandInput)
	if err != nil {
		return nil, err
	}
	grant, err := r.transferGrant(in.RequestID, caller)
	if err != nil {
		return nil, err
	}
	diff, err := r.commands.ConsumeApprovedImprint(grant, cmd.ID, in.Scope, in.Group, in.Zone, caller)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": cmd.ID, "differs": diff.Differs,
		"actualMd5": diff.ActualMD5, "actualBytes": len(diff.ActualContent), "expectedBytes": len(diff.ExpectedContent),
		"expectedWholeFile": diff.ExpectedWholeFile, "sourceCount": len(diff.ExpectedSources), "deletionCount": len(diff.ExpectedDeletions)}, nil
}

func (r *MCPToolRegistry) transferImprintConfirm(_ context.Context, caller auth.Principal, in mcpImprintConfirm) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	if err := in.validateLayer(); err != nil {
		return nil, err
	}
	if in.Scope == model.ScopeServer && in.Target != in.ServerID || in.Scope != model.ScopeServer && in.Target != "" {
		return nil, apperr.ErrInvalidScope
	}
	id, _, cmd, err := r.imprintProgress(in.mcpAgentCommandInput)
	if err != nil {
		return nil, err
	}
	if err := r.v2.CheckAgentTargetActive(id, in.ServerID); err != nil {
		return nil, err
	}
	if err := r.commands.RequireReviewedImprint(cmd.ID, caller); err != nil {
		return nil, err
	}
	return mcpTransferTicket(r.commands.RequestImprintConfirmApproval(cmd.ID, in.Scope, in.Group, in.Zone, in.Target, in.ReviewedMD5,
		in.Reason, in.IdempotencyKey, caller.AuditRef(), mcpClientIP, caller))
}
