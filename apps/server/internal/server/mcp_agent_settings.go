package server

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpAgentSettingsInput struct {
	mcpAgentNamespace
	ServerID string `json:"serverId,omitempty" jsonschema:"不填表示空间默认，填写表示单服覆盖"`
}

type mcpAgentSettingsBatch struct {
	mcpAgentSettingsInput
	Values            map[string]*string `json:"values" jsonschema:"键到字符串值的映射；显式 null 表示撤销本层覆盖"`
	ConfirmationScope string             `json:"confirmationScope" jsonschema:"必须原样回填查询结果中的 scopeLabel"`
	Reason            string             `json:"reason"`
}

type mcpAgentSettingsRequest struct {
	mcpAgentSettingsBatch
	IdempotencyKey string `json:"idempotencyKey"`
}

func (r *MCPToolRegistry) registerAgentSettings(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.agent.settings.get", "读取空间默认或单服覆盖的生效来源与确认串；只回显数值和布尔设置", r.agentSettingsRead)
	mcpAddManagementTool(r, srv, p, "beacon.agent.settings.update", "直接写入或撤销普通 Agent 运行配置；含任一高危键时整批拒绝", func(_ context.Context, caller auth.Principal, in mcpAgentSettingsBatch) (map[string]any, error) {
		return r.agentSettingsWrite(caller, in, nil)
	})
	if r.approvals != nil {
		mcpAddManagementTool(r, srv, p, "beacon.agent.settings.update-dangerous", "提交含高危键的整批运行配置审批申请，受理不代表已下发", func(_ context.Context, caller auth.Principal, in mcpAgentSettingsRequest) (map[string]any, error) {
			return r.agentSettingsWrite(caller, in.mcpAgentSettingsBatch, &in.IdempotencyKey)
		})
	}
}

func (r *MCPToolRegistry) agentSettingsScope(in mcpAgentSettingsInput) (uint, error) {
	if strings.TrimSpace(in.ServerID) != in.ServerID || utf8.RuneCountInString(in.ServerID) > 64 {
		return 0, apperr.ErrInvalidParam
	}
	id, _, err := r.agentNamespace(in.mcpAgentNamespace)
	return id, err
}

func (r *MCPToolRegistry) agentSettingsRead(_ context.Context, _ auth.Principal, in mcpAgentSettingsInput) (map[string]any, error) {
	nsID, err := r.agentSettingsScope(in)
	if err != nil {
		return nil, err
	}
	scope, err := r.management.AgentSettings.ListEffective(nsID, in.ServerID)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(scope.Items))
	for i := range scope.Items {
		item := &scope.Items[i]
		// 库中可能残留已退役键甚至身份禁区键，不返回键名、自由文本、路径或白名单。
		if !item.Known {
			continue
		}
		view := map[string]any{"key": item.Key, "valueType": item.ValueType, "dangerous": item.Dangerous, "source": item.Source, "updatedAt": item.UpdatedAt}
		if item.Value != "" {
			value, safe := mcpAgentSettingValue(item)
			if safe {
				view["value"] = value
			} else {
				view["redacted"] = true
			}
		}
		items = append(items, view)
	}
	return map[string]any{"namespaceId": scope.NamespaceID, "namespaceCode": scope.NamespaceCode, "serverId": scope.ServerID,
		"scopeLabel": scope.ScopeLabel, "updatedAt": scope.UpdatedAt, "items": items}, nil
}

func mcpAgentSettingValue(item *service.AgentSettingItemView) (string, bool) {
	if item.Dangerous {
		return "", false
	}
	switch item.ValueType {
	case "int":
		value, err := strconv.Atoi(item.Value)
		return strconv.Itoa(value), err == nil
	case "bool":
		value, err := strconv.ParseBool(item.Value)
		return strconv.FormatBool(value), err == nil
	default:
		return "", false
	}
}

func (r *MCPToolRegistry) agentSettingsWrite(caller auth.Principal, in mcpAgentSettingsBatch, idempotencyKey *string) (map[string]any, error) {
	nsID, err := r.agentSettingsScope(in.mcpAgentSettingsInput)
	if err != nil {
		return nil, err
	}
	if err := mcpAgentReason(in.Reason); err != nil {
		return nil, err
	}
	if len(in.Values) == 0 || len(in.Values) > 64 || in.ConfirmationScope != strings.TrimSpace(in.ConfirmationScope) {
		return nil, apperr.ErrInvalidParam
	}
	for key := range in.Values {
		// 不能让同一键的空白变体经领域归一化后覆盖彼此。错误也不能带出任意输入文本。
		if key == "" || len(key) > 128 || strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" {
			return nil, apperr.ErrInvalidParam
		}
	}
	result, err := r.management.AgentSettings.UpdateBatch(service.AgentSettingsWriteParams{
		NamespaceID: nsID, ServerID: in.ServerID, Values: in.Values, ConfirmationScope: in.ConfirmationScope,
		Principal: caller, Operator: caller.AuditRef(), ClientIP: mcpClientIP, Reason: in.Reason, MCPIdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	if result.ApprovalTicket != nil {
		view := mcpApprovalTicketView(*result.ApprovalTicket)
		view["scopeLabel"] = result.Scope.ScopeLabel
		return view, nil
	}
	return map[string]any{"namespaceId": nsID, "serverId": in.ServerID, "scopeLabel": result.Scope.ScopeLabel,
		"applied": result.Applied, "removed": result.Removed, "unchanged": result.Unchanged}, nil
}
