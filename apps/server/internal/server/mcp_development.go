package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// MCPDevelopmentOperationAllowed 从工具目录核对允许进入开发策略的操作。直执、消费和审批决定都没有申请操作。
func MCPDevelopmentOperationAllowed(operation string) bool {
	for _, spec := range mcpToolCatalog {
		if spec.OperationKind == operation && operation != "" && spec.AutomationOnly && !spec.RequireApprovalDecide && mcpToolDiscoverable(spec.Name) {
			return true
		}
	}
	return false
}

// mcpAddApprovalTool 只包装申请类工具，仍由统一注册入口处理发现、生产模式拒执与参数校验。
// 主体为当前认证请求独有的副本，不把模式、操作或摘要放入可由外部提交的参数结构。
func mcpAddApprovalTool[In any](r *MCPToolRegistry, server *mcp.Server, principal auth.Principal, tool *mcp.Tool,
	handler func(context.Context, auth.Principal, In) (*mcp.CallToolResult, map[string]any, error),
) {
	spec, _ := mcpToolSpecByName(tool.Name)
	if r.approvals.MCPDevelopmentEnabled() {
		tool.Description = strings.ReplaceAll(tool.Description, "审批申请", "请求") + "（开发模式免人工审批；受理后异步执行，请用 approvalRequestId 自查结果）"
	}
	mcpAddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, map[string]any, error) {
		if spec.OperationKind == "" || !spec.AutomationOnly || spec.RequireApprovalDecide || !mcpToolDiscoverable(tool.Name) {
			return mcpRejectedResult()
		}
		caller, key, err := mcpApprovalCaller(ctx, principal, spec, in)
		if err != nil {
			return mcpRejectedResult()
		}
		existing, err := r.approvals.ReplayMCPDevelopment(caller, key)
		if errors.Is(err, apperr.ErrIdempotencyKeyReused) {
			return mcpRejectedResultWithReason(apperr.ErrIdempotencyKeyReused.Message)
		}
		if err != nil {
			return mcpRejectedResult()
		}
		if existing != nil {
			return mcpDevelopmentReplayResult(existing)
		}
		if !r.approvals.MCPDevelopmentEnabled() {
			// 开关关闭后允许查询历史单，但普通新调用必须使用未绑定开发策略的原主体。
			return handler(ctx, principal, in)
		}
		result, view, err := handler(ctx, caller, in)
		if err != nil || (result != nil && result.IsError) {
			// 并发请求可能同时通过首次查重，随后首个事务已冻结草稿或改变版本。
			// 只读复核已提交的同键记录；没有确证时原样保留领域错误，绝不重做动作。
			stored, replayErr := r.approvals.ReplayMCPDevelopment(caller, key)
			if errors.Is(replayErr, apperr.ErrIdempotencyKeyReused) {
				return mcpRejectedResultWithReason(apperr.ErrIdempotencyKeyReused.Message)
			}
			if replayErr == nil && stored != nil {
				return mcpDevelopmentReplayResult(stored)
			}
			return result, view, err
		}
		// 领域服务可能复用此前的普通申请；仅按真实返回单号查证策略，不能从当前开关或状态推断。
		if id, ok := view["approvalRequestId"].(string); ok && err == nil && id != "" {
			if item, readErr := r.approvals.Detail(id, caller); readErr == nil && item.DeciderType == model.ApprovalDeciderMCPDevelopment {
				view["executionPolicy"] = model.ApprovalPolicyMCPDevelopment
			}
		}
		return result, view, err
	})
}

// mcpDevelopmentReplayResult 合并当前执行状态和原票据的领域兼容字段，不投影冻结载荷。
func mcpDevelopmentReplayResult(req *model.ApprovalRequest) (*mcp.CallToolResult, map[string]any, error) {
	view := mcpApprovalViewLightweight(req)
	// 单条重放与详情同口径保留完整的脱敏失败原因，不使用列表的截断值。
	view["failureSummary"] = mcpApprovalFailureSummary(req)
	switch req.OperationKind {
	case authz.OperationConfigFileTrash, authz.OperationConfigFileRestore, authz.OperationConfigFilePurge, authz.OperationConfigVersionRollback:
		view["operationKey"], view["fileId"] = req.OperationKey, req.ResourceID
	case authz.OperationAgentSettingsDangerous:
		view["scopeLabel"] = req.ResourceID
	case authz.OperationDeliveryApprove, authz.OperationDeliveryDraftDelete, authz.OperationDeliveryResume,
		authz.OperationDeliveryRollback, authz.OperationDeliveryConfirmBatch, authz.OperationDeliveryRollbackFinish:
		ticket, err := service.ReplayDeliveryTicket(req)
		if err != nil {
			return mcpRejectedResultWithReason("原交付票据的影响摘要不完整，请按审批单号查询执行结果")
		}
		view["orderId"], view["impactSummary"] = ticket.OrderID, ticket.ImpactSummary
	case authz.OperationNamespaceArchive, authz.OperationNamespaceRestore, authz.OperationNamespacePermanentDelete,
		authz.OperationServerArchive, authz.OperationServerRestore, authz.OperationServerPermanentDelete:
		view["operationKey"] = req.OperationKey
	}
	return &mcp.CallToolResult{}, view, nil
}

// mcpApprovalCaller 只对通过 SDK 校验的强类型输入做规范化摘要。摘要绑定工具和主体，不保存输入原文。
func mcpApprovalCaller(ctx context.Context, principal auth.Principal, spec mcpToolSpec, in any) (auth.Principal, string, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return principal, "", err
	}
	var meta struct {
		Key string `json:"idempotencyKey"`
	}
	if err := json.Unmarshal(body, &meta); err != nil {
		return principal, "", err
	}
	canonical, err := json.Marshal([]any{spec.Name, spec.OperationKind, principal.Kind, principal.ID, json.RawMessage(body)})
	if err != nil {
		return principal, "", err
	}
	sum := sha256.Sum256(canonical)
	return principal.WithMCPTool(spec.OperationKind, hex.EncodeToString(sum[:]), render.TraceID(ctx)), meta.Key, nil
}
