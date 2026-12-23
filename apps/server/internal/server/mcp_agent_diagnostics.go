package server

import (
	"context"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpAgentCommandInput struct {
	mcpAgentTarget
	CommandID uint `json:"commandId"`
}

type mcpAgentLogsInput struct {
	mcpAgentTarget
	CommandID *uint `json:"commandId,omitempty" jsonschema:"指定日志命令；省略时读取最近一条"`
}

type mcpAgentBrowseInput struct {
	mcpAgentTarget
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty" jsonschema:"最多统计 100 项"`
}

func (r *MCPToolRegistry) registerAgentDiagnostics(srv *mcp.Server, p auth.Principal) {
	if r.management.AgentLog != nil {
		mcpAddManagementTool(r, srv, p, "beacon.agent.logs.get", "查看最新或指定日志命令的状态、行数和告警计数，不返回日志正文", r.agentLogsGet)
		if r.management.Instances != nil {
			mcpAddManagementTool(r, srv, p, "beacon.agent.logs.request", "请求在线 Agent 回传自身日志，返回命令号，后续只能查询摘要", r.agentLogsRequest)
		}
	}
	if r.commands != nil {
		mcpAddManagementTool(r, srv, p, "beacon.agent.commands.get", "按空间、实例与命令号查询命令状态，不读取结果内容", r.agentCommandGet)
		mcpAddManagementTool(r, srv, p, "beacon.agent.browse.consume", "一次性消费本客户端的根目录列表回执，只返回分页计数，不返回文件名或路径", r.agentBrowseConsume)
		if r.management.Instances != nil {
			mcpAddManagementTool(r, srv, p, "beacon.agent.browse.request", "请求统计在线实例插件根目录的直接子项，不支持路径或文件内容", r.agentBrowseRequest)
		}
	}
}

func (r *MCPToolRegistry) agentCommandGet(_ context.Context, _ auth.Principal, in mcpAgentCommandInput) (map[string]any, error) {
	_, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	progress, err := r.commands.CommandProgress(ns, in.ServerID, in.CommandID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": progress.ID,
		"type": progress.Type, "status": progress.Status, "createdAt": progress.CreatedAt, "updatedAt": progress.UpdatedAt}, nil
}

func (r *MCPToolRegistry) agentDiagnosticNamespace(in mcpAgentTarget) (string, error) {
	_, ns, err := r.agentTarget(in)
	if err != nil {
		return "", err
	}
	if _, err := r.management.Instances.RequireRegistered(ns, in.ServerID); err != nil {
		return "", err
	}
	return ns, nil
}

func (r *MCPToolRegistry) agentLogsRequest(_ context.Context, caller auth.Principal, in mcpAgentTarget) (map[string]any, error) {
	ns, err := r.agentDiagnosticNamespace(in)
	if err != nil {
		return nil, err
	}
	cmd, err := r.management.AgentLog.RequestTailLogs(ns, in.ServerID, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": cmd.ID, "status": cmd.Status}, nil
}

func (r *MCPToolRegistry) agentLogsGet(_ context.Context, caller auth.Principal, in mcpAgentLogsInput) (map[string]any, error) {
	_, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	var logs *service.AgentLogResult
	if in.CommandID == nil {
		logs, err = r.management.AgentLog.ReadLatest(ns, in.ServerID, caller.AuditRef(), mcpClientIP)
	} else {
		logs, err = r.management.AgentLog.ReadCommand(ns, in.ServerID, *in.CommandID, caller.AuditRef(), mcpClientIP)
	}
	if err != nil {
		return nil, err
	}
	// 级别也来自上报，只按固定枚举计数，不能把原始级别作为响应键名。
	var warnings, failures int
	for _, line := range logs.Lines {
		switch strings.ToUpper(line.Level) {
		case "WARN", "WARNING":
			warnings++
		case "ERROR", "SEVERE":
			failures++
		}
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": logs.CommandID, "found": logs.CommandID != 0,
		"status": logs.Status, "lineCount": len(logs.Lines), "warnings": warnings, "errors": failures}, nil
}

func (r *MCPToolRegistry) agentBrowseRequest(ctx context.Context, caller auth.Principal, in mcpAgentBrowseInput) (map[string]any, error) {
	if in.Offset < 0 || in.Offset > 1_000_000 || in.Limit < 0 || in.Limit > 100 {
		return nil, apperr.ErrInvalidParam
	}
	ns, err := r.agentDiagnosticNamespace(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	id, err := r.commands.RequestBrowse(ctx, service.BrowseParams{
		Namespace: ns, ServerID: in.ServerID, Op: model.BrowseOpList, Offset: in.Offset, Limit: normalizedMCPPageSize(in.Limit),
		Operator: caller.AuditRef(), ClientIP: mcpClientIP,
	})
	if err != nil {
		return nil, err
	}
	commandID, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": commandID, "status": model.CommandStatusPending}, nil
}

func (r *MCPToolRegistry) agentBrowseConsume(_ context.Context, caller auth.Principal, in mcpAgentCommandInput) (map[string]any, error) {
	_, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	summary, err := r.commands.ConsumeOwnRootBrowse(in.CommandID, ns, in.ServerID, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "commandId": in.CommandID, "status": model.CommandStatusDone,
		"directories": summary.Directories, "files": summary.Files, "total": summary.Total, "hasMore": summary.HasMore}, nil
}
