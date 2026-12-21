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

type mcpTransferRulesList struct {
	mcpAgentNamespace
	mcpTransferPage
	Scope       string `json:"scope,omitempty"`
	Group       string `json:"group,omitempty"`
	ScopeTarget string `json:"scopeTarget,omitempty"`
}

type mcpTransferRuleCreate struct {
	mcpAgentNamespace
	Scope       string `json:"scope" jsonschema:"group 大区或 server 单服"`
	Group       string `json:"group"`
	ScopeTarget string `json:"scopeTarget,omitempty" jsonschema:"仅单服规则需要填写该实例标识"`
	RuleType    string `json:"ruleType" jsonschema:"exact 精确路径或 prefix 目录前缀"`
	Pattern     string `json:"pattern"`
	Comment     string `json:"comment,omitempty"`
}

type mcpTransferRuleDelete struct {
	mcpAgentNamespace
	RuleID uint `json:"ruleId"`
}

func (r *MCPToolRegistry) registerTransferRules(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.transfer.ignore-rules.list", "分页列出指定空间内的反向抓取忽略规则，不返回备注", r.transferRulesList)
	if r.v2 != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.ignore-rules.create", "为大区或单服创建反向抓取忽略规则，直接执行并审计", r.transferRuleCreate)
		mcpAddManagementTool(r, srv, p, "beacon.transfer.ignore-rules.delete", "按空间和规则主键移除反向抓取忽略规则，直接执行并审计", r.transferRuleDelete)
	}
}

func mcpTransferRuleView(rule *model.ReverseFetchIgnoreRule) map[string]any {
	view := map[string]any{"ruleId": rule.ID, "namespace": rule.NamespaceCode, "scope": rule.Scope,
		"group": rule.GroupCode, "scopeTarget": rule.ScopeTarget, "ruleType": rule.RuleType, "createdAt": rule.CreatedAt}
	if mcpManagedTransferPath(strings.TrimSuffix(rule.Pattern, "/")) {
		view["pattern"] = rule.Pattern
	} else {
		view["restricted"] = true
	}
	return view
}

func (r *MCPToolRegistry) transferRulesList(_ context.Context, _ auth.Principal, in mcpTransferRulesList) (map[string]any, error) {
	ns, err := r.transferListNamespace(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.IgnoreRules.List(ns, in.Scope, in.Group, in.ScopeTarget)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, mcpTransferRuleView(&rows[i]))
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) transferRuleCreate(_ context.Context, caller auth.Principal, in mcpTransferRuleCreate) (map[string]any, error) {
	id, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	if err := mcpTransferLayer(in.Scope, in.Group, in.ScopeTarget); err != nil {
		return nil, err
	}
	if err := r.v2.CheckAgentTargetActive(id, in.ScopeTarget); err != nil {
		return nil, err
	}
	pattern := in.Pattern
	if in.RuleType == model.IgnoreRulePrefix {
		pattern = strings.TrimSuffix(pattern, "/")
	}
	if !mcpManagedTransferPath(pattern) || utf8.RuneCountInString(in.Comment) > 512 {
		return nil, apperr.ErrInvalidParam
	}
	rule, err := r.management.IgnoreRules.Create(service.CreateRuleParams{Namespace: ns, Scope: in.Scope, Group: in.Group,
		ScopeTarget: in.ScopeTarget, RuleType: in.RuleType, Pattern: in.Pattern, Comment: in.Comment, Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, err
	}
	return mcpTransferRuleView(rule), nil
}

func (r *MCPToolRegistry) transferRuleDelete(_ context.Context, caller auth.Principal, in mcpTransferRuleDelete) (map[string]any, error) {
	id, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	rule, err := r.management.IgnoreRules.RuleInNamespace(ns, in.RuleID)
	if err != nil {
		return nil, err
	}
	if err := r.v2.CheckAgentTargetActive(id, rule.ScopeTarget); err != nil {
		return nil, err
	}
	if err := r.management.IgnoreRules.Delete(rule.ID, caller.AuditRef(), mcpClientIP); err != nil {
		return nil, err
	}
	return map[string]any{"ruleId": in.RuleID, "namespace": ns, "deleted": true}, nil
}
