package server

import (
	"context"
	"unicode/utf8"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpAssetRulesInput struct {
	mcpTransferApproval
	Patterns        []string `json:"patterns" jsonschema:"替换全部全局敏感规则；显式空数组会关闭保护"`
	ExpectedVersion int      `json:"expectedVersion" jsonschema:"从敏感路径规则查询结果原样回填版本"`
	Confirmation    string   `json:"confirmation" jsonschema:"从敏感路径规则查询结果回填确认串"`
}

func (r *MCPToolRegistry) assetRulesRead(_ context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	patterns, version, err := r.assets.MCPSensitiveRules()
	if err != nil {
		return nil, err
	}
	return map[string]any{"patterns": patterns, "version": version, "confirmation": service.SettingAssetsSensitivePathPatterns}, nil
}

func (r *MCPToolRegistry) assetRulesWrite(_ context.Context, caller auth.Principal, in mcpAssetRulesInput) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	return mcpAssetTicket(r.assets.RequestMCPSensitiveRules(r.approvals, mcpAssetRequest(caller, in.mcpTransferApproval), in.Patterns, in.ExpectedVersion, in.Confirmation))
}

type mcpAssetLocator struct {
	ServerID  string `json:"serverId"`
	Path      string `json:"path,omitempty" jsonschema:"与 commandId 二选一，仅限受管清单中的相对路径"`
	CommandID uint   `json:"commandId,omitempty" jsonschema:"本客户端已完成的资产读取命令号，作为替代定位器"`
}

type mcpAssetPreviewSummary struct {
	mcpAgentNamespace
	mcpAssetLocator
	Reason string `json:"reason,omitempty" jsonschema:"命中敏感路径规则时必填"`
}

type mcpAssetDiffSummary struct {
	mcpAgentNamespace
	Left   mcpAssetLocator `json:"left"`
	Right  mcpAssetLocator `json:"right"`
	Reason string          `json:"reason,omitempty" jsonschema:"任一侧命中敏感规则时必填"`
}

func (r *MCPToolRegistry) scopedAsset(caller auth.Principal, id uint, in mcpAssetLocator) (service.AssetRef, error) {
	if (in.Path == "") == (in.CommandID == 0) || in.ServerID == "" || utf8.RuneCountInString(in.ServerID) > 64 {
		return service.AssetRef{}, apperr.ErrInvalidParam
	}
	if in.CommandID != 0 {
		return r.assets.MCPAssetCommandRef(id, in.CommandID, in.ServerID, caller.AuditRef())
	}
	return r.assets.ScopedAssetRef(id, in.ServerID, in.Path)
}

func (r *MCPToolRegistry) assetPreviewSummary(ctx context.Context, caller auth.Principal, in mcpAssetPreviewSummary) (map[string]any, error) {
	id, _, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Reason) > 512 {
		return nil, apperr.ErrInvalidParam
	}
	ref, err := r.scopedAsset(caller, id, in.mcpAssetLocator)
	if err != nil {
		return nil, err
	}
	// 只有原读取与专项审计成功，才允许返回元数据。正文始终不进入协议输出。
	result, err := r.assets.Preview(ctx, service.PreviewParams{NamespaceID: id, ServerID: ref.ServerID, Path: ref.Path, Reason: in.Reason, Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverId": ref.ServerID, "size": result.Size, "binary": result.Binary, "truncated": result.Truncated, "sensitive": result.Sensitive}, nil
}

func (r *MCPToolRegistry) assetDiffSummary(ctx context.Context, caller auth.Principal, in mcpAssetDiffSummary) (map[string]any, error) {
	id, _, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Reason) > 512 {
		return nil, apperr.ErrInvalidParam
	}
	left, err := r.scopedAsset(caller, id, in.Left)
	if err != nil {
		return nil, err
	}
	right, err := r.scopedAsset(caller, id, in.Right)
	if err != nil {
		return nil, err
	}
	result, err := r.assets.Diff(ctx, service.DiffParams{Left: left, Right: right, Reason: in.Reason, Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, err
	}
	view := map[string]any{"namespaceId": id, "leftServerId": left.ServerID, "rightServerId": right.ServerID, "identical": result.Identical}
	if result.Left != nil && result.Right != nil {
		view["leftBytes"], view["rightBytes"] = len(result.Left.Content), len(result.Right.Content)
	}
	return view, nil
}
