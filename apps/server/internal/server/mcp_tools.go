package server

import (
	"context"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// MCPToolRegistry 是显式领域工具的唯一登记点；不存在 HTTP、SQL、文件或内部服务通用代理。
type MCPToolRegistry struct {
	management MCPManagementServices
	approvals  *service.ApprovalService
	apiKeys    *service.APIKeyService
	v2         *service.V2ControlPlaneService
	commands   *service.AgentCommandService
	settings   *service.SettingsService
	updates    *service.UpdateService
	messages   *service.MessagePayloadService
	// alerts 供告警事件处理工具（单条 / 批量）直执领域动作；只读列表走 reads.alertEvents。
	alerts *service.AlertEventService
	// notifications 供通知中心只读摘要/未读数查询（需理由与审计）。
	notifications *service.NotificationService
	reads         MCPReadServices
	// invocations 是工具调用流水写入方（FR-240，spec §3.1）；为 nil 时 middleware 不挂载，
	// 既有单测与未装配路径零依赖、零行为变化。
	invocations MCPInvocationRecorder
}

// NewMCPToolRegistry 构造 MCP 显式工具目录。
func NewMCPToolRegistry(approvals *service.ApprovalService, apiKeys *service.APIKeyService, v2 *service.V2ControlPlaneService, settings *service.SettingsService) *MCPToolRegistry {
	return &MCPToolRegistry{approvals: approvals, apiKeys: apiKeys, v2: v2, settings: settings}
}

// SetAgentCommandService 在命令服务完成装配后接入其显式审批工具。
func (r *MCPToolRegistry) SetAgentCommandService(commands *service.AgentCommandService) {
	r.commands = commands
}

// SetUpdateService 在在线更新服务完成装配后接入其显式审批工具。
func (r *MCPToolRegistry) SetUpdateService(updates *service.UpdateService) { r.updates = updates }

// SetSensitiveReadServices 接入只消费消息正文授权的敏感读取工具；工具不会回传正文。
func (r *MCPToolRegistry) SetSensitiveReadServices(messages *service.MessagePayloadService) {
	r.messages = messages
}

// SetAlertEventService 接入告警事件处理工具（单条 / 批量直执 + 同事务写审计）。
func (r *MCPToolRegistry) SetAlertEventService(alerts *service.AlertEventService) { r.alerts = alerts }

// SetNotificationService 接入通知中心只读查询服务（MCP 仅提供范围化脱敏摘要与未读数）。
func (r *MCPToolRegistry) SetNotificationService(notifications *service.NotificationService) {
	r.notifications = notifications
}

// SetReadServices 接入 MCP 可公开的脱敏只读查询服务；不接 repository 或运行时内部对象。
func (r *MCPToolRegistry) SetReadServices(reads MCPReadServices) { r.reads = reads }

// SetInvocationRecorder 装配工具调用流水写入方（FR-240，spec §3.1）；装配期调用一次（与其它 Set* 同区）。
//
// rec 为 nil 即关闭流水——既有测试与不需要流水的部署无需改动调用点。
func (r *MCPToolRegistry) SetInvocationRecorder(rec MCPInvocationRecorder) { r.invocations = rec }

// MCPToolNames 返回 profile 可发现的固定工具名，供覆盖门禁验证。
//
// 名字与可见性一律从 mcpToolCatalog 派生，不再维护第二份字符串清单：
// 「审批决定工具按运行时开关动态纳入」与「生产模式隐藏 critical」（FR-237）
// 都由 mcpToolDiscoverable 统一裁决，且与 mcpAddTool 的实际注册行为共用
// 同一判定，因此清单声明与真实注册不可能漂移。
func MCPToolNames(profile string) []string {
	if profile != model.MCPClientProfileObserver && profile != model.MCPClientProfileAutomation {
		return nil
	}
	names := make([]string, 0, len(mcpToolCatalog))
	for _, spec := range mcpToolCatalog {
		if spec.AutomationOnly && profile != model.MCPClientProfileAutomation {
			continue
		}
		if !mcpToolDiscoverable(spec.Name) {
			continue
		}
		names = append(names, spec.Name)
	}
	return names
}

// NewMCPServer 仅登记当前主体被允许发现的固定工具。
func (r *MCPToolRegistry) NewMCPServer(principal auth.Principal) *mcp.Server {
	server := newEmptyMCPServer()
	// 工具调用流水（FR-240，spec §3.1）：唯一挂载点，构造期即挂上。
	// MCP server 是**每请求构造**的，故每个请求的实例都带 middleware、不存在跨请求共享状态；
	// 也不必逐处改 78 个 mcpAddTool 调用点——middleware 在方法层，天然覆盖全部工具与未知工具。
	if r != nil {
		mcpAttachInvocationAudit(server, r.invocations)
	}
	if r == nil || r.approvals == nil || !principal.HasCapability(auth.CapabilityApprovalRead) {
		return server
	}
	r.registerOwnApprovalRead(server, principal)
	r.registerReadTools(server)
	r.registerAgentManagement(server, principal)
	r.registerTransferManagement(server, principal)
	r.registerObserveManagement(server, principal)
	r.registerDiagnosticsAndNotifications(server, principal)
	r.registerOperationsManagement(server, principal)
	r.registerSpaceManagement(server, principal)
	if principal.HasCapability(auth.CapabilityApprovalWithdrawOwn) {
		r.registerOwnApprovalWithdraw(server, principal)
		r.registerSensitiveReadApproval(server, principal)
		r.registerAPIKeyApproval(server, principal)
		r.registerIdentityApproval(server, principal)
		r.registerNamespaceTrustApproval(server, principal)
		r.registerTopologyApproval(server, principal)
		// 建树（FR-221）：低风险结构操作，直接执行不走审批票据；与 topologyApproval 同组可见。
		r.registerTopologyAuthoring(server, principal)
		r.registerLifecycleApproval(server, principal)
		r.registerSystemApproval(server, principal)
		// 告警处置：**高风险**（`mcpToolCatalog` 登记为 high、与 spec / API 文档同档）但直接执行——
		// 管理台同语义可直执、故不发审批票据；批量仅影响 open 行、幂等且同事务写审计；
		// 单条与批量都受调用者观测范围约束（见 mcp_alert_tools.go）。风险等级与是否走审批是两把尺子，
		// 不要因为「直接执行」就把注释写成中等风险——那会成为后人放宽门禁的借口。
		r.registerAlertTools(server, principal)
	}
	// 审批决定需专用能力；仅受信 automation 客户端持有，用于内网闭环审批。
	if principal.HasCapability(auth.CapabilityApprovalDecide) {
		r.registerApprovalDecision(server, principal)
	}
	return server
}

type mcpOwnApprovalListInput struct {
	Status    string `json:"status,omitempty"`
	Operation string `json:"operation,omitempty"`
	Page      int    `json:"page,omitempty"`
	PageSize  int    `json:"pageSize,omitempty"`
}

type mcpOwnApprovalGetInput struct {
	RequestID string `json:"requestId"`
}

type mcpAPIKeyCreateInput struct {
	Name           string `json:"name"`
	Role           string `json:"role"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpAPIKeyRotateInput struct {
	ID             uint   `json:"id"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpIdentityTransitionInput struct {
	IdentityID     string `json:"identityId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpIdentityApproveInput struct {
	IdentityID     string `json:"identityId"`
	ServerID       string `json:"serverId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpIdentityConflictInput struct {
	IdentityID     string `json:"identityId"`
	KeepBootID     string `json:"keepBootId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpNamespaceTrustInput struct {
	FromNamespaceID uint   `json:"fromNamespaceId"`
	ToNamespaceID   uint   `json:"toNamespaceId"`
	Capability      string `json:"capability"`
	Note            string `json:"note"`
	Reason          string `json:"reason"`
	IdempotencyKey  string `json:"idempotencyKey"`
}

type mcpAssignServersInput struct {
	ServerRowIDs   []uint `json:"serverRowIds"`
	TargetKind     string `json:"targetKind"`
	TargetID       uint   `json:"targetId"`
	IsDefaultEntry bool   `json:"isDefaultEntry"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpRezoneServersInput struct {
	ServerRowIDs   []uint `json:"serverRowIds"`
	TargetKind     string `json:"targetKind"`
	TargetID       uint   `json:"targetId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpPlacementTransferInput struct {
	NamespaceID    *string `json:"namespaceId,omitempty"`
	ServerID       string  `json:"serverId"`
	TargetKind     string  `json:"targetKind"`
	TargetID       uint    `json:"targetId"`
	Reason         string  `json:"reason"`
	IdempotencyKey string  `json:"idempotencyKey"`
}

type mcpDisableDrainingInput struct {
	NamespaceID    *string `json:"namespaceId,omitempty"`
	ServerID       string  `json:"serverId"`
	Reason         string  `json:"reason"`
	IdempotencyKey string  `json:"idempotencyKey"`
}

type mcpDefaultEntryInput struct {
	ServerID       string `json:"serverId"`
	Value          bool   `json:"value"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpSystemRequestInput struct {
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpDangerousSettingInput struct {
	Key            string `json:"key"`
	Value          string `json:"value"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpMessagePayloadRequestInput struct {
	MessageID      string `json:"messageId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type mcpMessagePayloadConsumeInput struct {
	GrantID   string `json:"grantId"`
	MessageID string `json:"messageId"`
}

type mcpLifecycleInput struct {
	NamespaceID          uint   `json:"namespaceId"`
	ServerRowID          uint   `json:"serverRowId"`
	Reason               string `json:"reason"`
	ConfirmationCode     string `json:"confirmationCode"`
	ConfirmationServerID string `json:"confirmationServerId"`
	IdempotencyKey       string `json:"idempotencyKey"`
}

type lifecycleRequester func(uint, service.NamespaceLifecycleParams, auth.Principal, string) (service.ApprovalTicketView, error)

func (r *MCPToolRegistry) registerLifecycleApproval(server *mcp.Server, principal auth.Principal) {
	if r.v2 == nil {
		return
	}
	type enrollment struct {
		NamespaceID      uint   `json:"namespaceId"`
		ConfirmationCode string `json:"confirmationCode"`
		Reason           string `json:"reason"`
		IdempotencyKey   string `json:"idempotencyKey"`
	}
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.metadata.namespaces.issue-initial-token", Description: "提交空空间首次签发审批申请。只在服务端限权目录交接，不返回令牌或覆盖现有凭据。"}, func(_ context.Context, caller auth.Principal, input enrollment) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestInitialNamespaceToken(input.NamespaceID, input.ConfirmationCode, input.Reason, input.IdempotencyKey, caller)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	r.registerLifecycleTool(server, "beacon.lifecycle.namespace.archive", "提交命名空间归档审批申请", principal, r.v2.RequestArchiveNamespace, func(in mcpLifecycleInput) uint { return in.NamespaceID }, "")
	r.registerLifecycleTool(server, "beacon.lifecycle.namespace.restore", "提交命名空间恢复审批申请", principal, r.v2.RequestRestoreNamespace, func(in mcpLifecycleInput) uint { return in.NamespaceID }, "")
	r.registerLifecycleTool(server, "beacon.lifecycle.namespace.permanent-delete", "提交命名空间永久删除审批申请", principal, r.v2.RequestPermanentDeleteNamespace, func(in mcpLifecycleInput) uint { return in.NamespaceID }, "namespace")
	r.registerLifecycleTool(server, "beacon.lifecycle.server.archive", "提交服务器归档审批申请", principal, r.v2.RequestArchiveServer, func(in mcpLifecycleInput) uint { return in.ServerRowID }, "")
	r.registerLifecycleTool(server, "beacon.lifecycle.server.restore", "提交服务器恢复审批申请", principal, r.v2.RequestRestoreServer, func(in mcpLifecycleInput) uint { return in.ServerRowID }, "")
	r.registerLifecycleTool(server, "beacon.lifecycle.server.permanent-delete", "提交服务器永久删除审批申请", principal, r.v2.RequestPermanentDeleteServer, func(in mcpLifecycleInput) uint { return in.ServerRowID }, "server")
}

func (r *MCPToolRegistry) registerLifecycleTool(server *mcp.Server, name, description string, principal auth.Principal, request lifecycleRequester, resourceID func(mcpLifecycleInput) uint, confirmationKind string) {
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: name, Description: description}, func(_ context.Context, principal auth.Principal, in mcpLifecycleInput) (*mcp.CallToolResult, map[string]any, error) {
		confirmation := ""
		if confirmationKind == "namespace" {
			confirmation = in.ConfirmationCode
		}
		if confirmationKind == "server" {
			confirmation = in.ConfirmationServerID
		}
		ticket, err := request(resourceID(in), service.NamespaceLifecycleParams{
			Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp", Confirmation: confirmation,
		}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, map[string]any{"approvalRequestId": ticket.ApprovalRequestID, "status": ticket.Status, "operationKey": ticket.OperationKey}, nil
	})
}

// registerSensitiveReadApproval 仅转发既有申请与一次性消费校验，不把敏感正文放进 MCP 响应。
func (r *MCPToolRegistry) registerSensitiveReadApproval(server *mcp.Server, principal auth.Principal) {
	if r.messages != nil {
		mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.messages.payload.request", Description: "提交消息正文读取审批申请"}, func(_ context.Context, principal auth.Principal, in mcpMessagePayloadRequestInput) (*mcp.CallToolResult, map[string]any, error) {
			request, err := r.messages.RequestAccess(in.MessageID, in.Reason, in.IdempotencyKey, principal, "mcp")
			if err != nil {
				return mcpRejectedResult()
			}
			return &mcp.CallToolResult{}, map[string]any{"approvalRequestId": request.RequestID, "status": request.Status}, nil
		})
		mcpAddTool(server, &mcp.Tool{Name: "beacon.messages.payload.consume", Description: "消费已批准的消息正文授权，不返回消息正文"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpMessagePayloadConsumeInput) (*mcp.CallToolResult, map[string]any, error) {
			if _, err := r.messages.Consume(in.GrantID, in.MessageID, principal); err != nil {
				return mcpRejectedResult()
			}
			return &mcp.CallToolResult{}, map[string]any{"status": "consumed"}, nil
		})
	}
}

func (r *MCPToolRegistry) registerOwnApprovalRead(server *mcp.Server, principal auth.Principal) {
	mcpAddTool(server, &mcp.Tool{Name: "beacon.approvals.own.list", Description: "查询当前 MCP 客户端自己的审批申请"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpOwnApprovalListInput) (*mcp.CallToolResult, map[string]any, error) {
		items, total, err := r.approvals.ListPage(service.ApprovalListFilter{
			Status: in.Status, OperationKey: in.Operation, Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize),
		}, principal)
		if err != nil {
			return mcpRejectedResult()
		}
		views := make([]map[string]any, 0, len(items))
		for i := range items {
			views = append(views, mcpApprovalViewLightweight(&items[i]))
		}
		return &mcp.CallToolResult{}, map[string]any{"items": views, "total": total}, nil
	})
	mcpAddTool(server, &mcp.Tool{Name: "beacon.approvals.own.get", Description: "查询当前 MCP 客户端自己的单个审批申请"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpOwnApprovalGetInput) (*mcp.CallToolResult, map[string]any, error) {
		item, err := r.approvals.Detail(in.RequestID, principal)
		if err != nil {
			return mcpRejectedResult()
		}
		view := mcpApprovalViewFull(&item)
		if mcpCanShowDevelopmentGrant(&item, principal) {
			grant, grantErr := r.approvals.DetailSensitiveAccessGrant(item.RequestID, principal)
			if grantErr != nil {
				return mcpRejectedResult()
			}
			if grant != nil {
				view["sensitiveAccessGrant"] = map[string]string{"grantId": grant.GrantID}
			}
		}
		return &mcp.CallToolResult{}, view, nil
	})
}

func mcpCanShowDevelopmentGrant(req *model.ApprovalRequest, p auth.Principal) bool {
	if req.DeciderType != model.ApprovalDeciderMCPDevelopment || req.Status != model.ApprovalStatusSucceeded ||
		p.Role != model.MCPClientProfileAutomation || !p.HasCapability(auth.CapabilityApprovalRequest) {
		return false
	}
	switch req.OperationKind {
	case authz.OperationMessagePayloadRead:
		return mcpToolDiscoverable("beacon.messages.payload.consume")
	default:
		return false
	}
}

func (r *MCPToolRegistry) registerOwnApprovalWithdraw(server *mcp.Server, principal auth.Principal) {
	mcpAddTool(server, &mcp.Tool{Name: "beacon.approvals.own.withdraw", Description: "撤回当前 MCP 客户端自己仍处于待处理状态的审批申请"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpOwnApprovalGetInput) (*mcp.CallToolResult, map[string]any, error) {
		item, err := r.approvals.Withdraw(in.RequestID, principal, "mcp")
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalViewLightweight(&item), nil
	})
}

// mcpApprovalDecisionInput 审批决定入参；reason 为拒绝/批准理由（拒绝必填）。
type mcpApprovalDecisionInput struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason,omitempty"`
}

// registerApprovalDecision 登记审批决定工具；仅 automation profile 可见，供内网受信客户端闭环审批。
// 批准与拒绝都写强审计；批准后由 approval worker 执行领域动作。
func (r *MCPToolRegistry) registerApprovalDecision(server *mcp.Server, principal auth.Principal) {
	if r.approvals == nil {
		return
	}
	mcpAddTool(server, &mcp.Tool{Name: "beacon.approvals.approve", Description: "批准一条待处理审批申请（受信 automation 客户端；服务端记强审计）"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpApprovalDecisionInput) (*mcp.CallToolResult, map[string]any, error) {
		if in.RequestID == "" {
			return mcpRejectedResultWithReason("缺少 requestId")
		}
		item, err := r.approvals.Approve(in.RequestID, principal, "mcp")
		if err != nil {
			return mcpRejectedResultWithReason(err.Error())
		}
		return &mcp.CallToolResult{}, mcpApprovalViewLightweight(&item), nil
	})
	mcpAddTool(server, &mcp.Tool{Name: "beacon.approvals.reject", Description: "拒绝一条待处理审批申请（须给理由；受信 automation 客户端）"}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpApprovalDecisionInput) (*mcp.CallToolResult, map[string]any, error) {
		if in.RequestID == "" || in.Reason == "" {
			return mcpRejectedResultWithReason("缺少 requestId 或 reason")
		}
		item, err := r.approvals.Reject(in.RequestID, principal, "mcp", in.Reason)
		if err != nil {
			return mcpRejectedResultWithReason(err.Error())
		}
		return &mcp.CallToolResult{}, mcpApprovalViewLightweight(&item), nil
	})
}

func (r *MCPToolRegistry) registerAPIKeyApproval(server *mcp.Server, principal auth.Principal) {
	if r.apiKeys == nil {
		return
	}
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.credentials.api-key.create", Description: "提交 API 密钥创建审批申请"}, func(_ context.Context, principal auth.Principal, in mcpAPIKeyCreateInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.apiKeys.RequestCreate(in.Name, in.Role, nil, in.Reason, principal.AuditRef(), "mcp", in.IdempotencyKey, principal)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.credentials.api-key.rotate", Description: "提交 API 密钥轮换审批申请"}, func(_ context.Context, principal auth.Principal, in mcpAPIKeyRotateInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.apiKeys.RequestReset(in.ID, in.Reason, principal.AuditRef(), "mcp", in.IdempotencyKey, principal)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

func (r *MCPToolRegistry) registerIdentityApproval(server *mcp.Server, principal auth.Principal) {
	if r.v2 == nil {
		return
	}
	r.registerIdentityTransitionTool(server, "beacon.identity.agent.unbind", principal, r.v2.RequestUnbindAgentIdentity)
	r.registerIdentityTransitionTool(server, "beacon.identity.agent.enable", principal, r.v2.RequestEnableAgentIdentity)
	r.registerIdentityTransitionTool(server, "beacon.identity.agent.allow-reapply", principal, r.v2.RequestAllowAgentIdentityReapply)
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.identity.agent.approve", Description: "提交身份确认审批申请"}, func(_ context.Context, principal auth.Principal, in mcpIdentityApproveInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestApproveAgentIdentity(in.IdentityID, service.ApproveAgentIdentityParams{ServerID: in.ServerID, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.identity.agent.resolve-conflict", Description: "提交身份冲突处置审批申请"}, func(_ context.Context, principal auth.Principal, in mcpIdentityConflictInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestResolveAgentIdentityConflict(in.IdentityID, service.ResolveConflictParams{KeepBootID: in.KeepBootID, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

type identityApprovalRequester func(string, service.IdentityTransitionParams, auth.Principal, string) (service.ApprovalTicketView, error)

func (r *MCPToolRegistry) registerIdentityTransitionTool(server *mcp.Server, name string, principal auth.Principal, request identityApprovalRequester) {
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: name, Description: "提交身份生命周期审批申请"}, func(_ context.Context, principal auth.Principal, in mcpIdentityTransitionInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := request(in.IdentityID, service.IdentityTransitionParams{Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

func (r *MCPToolRegistry) registerNamespaceTrustApproval(server *mcp.Server, principal auth.Principal) {
	if r.v2 == nil {
		return
	}
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.trust.namespace.grant", Description: "提交 namespace 信任授予审批申请"}, func(_ context.Context, principal auth.Principal, in mcpNamespaceTrustInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestGrantNamespaceTrust(service.GrantNamespaceTrustParams{FromNamespaceID: in.FromNamespaceID, ToNamespaceID: in.ToNamespaceID, Capability: in.Capability, Note: in.Note, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

func (r *MCPToolRegistry) registerTopologyApproval(server *mcp.Server, principal auth.Principal) {
	if r.v2 == nil {
		return
	}
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.topology.servers.assign", Description: "提交服务器分配审批申请"}, func(_ context.Context, principal auth.Principal, in mcpAssignServersInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestAssignServers(service.AssignServersParams{ServerIDs: in.ServerRowIDs, TargetKind: in.TargetKind, TargetID: in.TargetID, IsDefaultEntry: in.IsDefaultEntry, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.topology.servers.rezone", Description: "提交服务器换区审批申请"}, func(_ context.Context, principal auth.Principal, in mcpRezoneServersInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestRezoneServers(service.RezoneServersParams{ServerIDs: in.ServerRowIDs, TargetKind: in.TargetKind, TargetID: in.TargetID, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.topology.server.transfer-placement", Description: "提交服务器大厅归属迁移审批申请"}, func(_ context.Context, principal auth.Principal, in mcpPlacementTransferInput) (*mcp.CallToolResult, map[string]any, error) {
		nsID, err := r.optionalSpaceTarget(in.NamespaceID)
		if err != nil {
			return mcpRejectedResult()
		}
		ticket, err := r.v2.RequestTransferServerPlacement(service.ServerPlacementTransferParams{NamespaceID: nsID, ServerID: in.ServerID, TargetKind: in.TargetKind, TargetID: in.TargetID, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.topology.server.disable-draining", Description: "提交服务器取消排空审批申请"}, func(_ context.Context, principal auth.Principal, in mcpDisableDrainingInput) (*mcp.CallToolResult, map[string]any, error) {
		nsID, err := r.optionalSpaceTarget(in.NamespaceID)
		if err != nil {
			return mcpRejectedResult()
		}
		ticket, err := r.v2.RequestDisableServerDraining(service.SetServerDrainingParams{NamespaceID: nsID, ServerID: in.ServerID, Draining: false, Reason: in.Reason, Operator: principal.AuditRef(), ClientIP: "mcp"}, principal, in.IdempotencyKey)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.topology.server.set-default-entry", Description: "提交服务器默认入口变更审批申请"}, func(_ context.Context, principal auth.Principal, in mcpDefaultEntryInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestSetServerDefaultEntryByServerID(in.ServerID, in.Value, in.Reason, principal.AuditRef(), "mcp", in.IdempotencyKey, principal)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

func (r *MCPToolRegistry) registerSystemApproval(server *mcp.Server, principal auth.Principal) {
	if r.updates != nil {
		mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.system.update.apply", Description: "提交控制面更新审批申请"}, func(ctx context.Context, principal auth.Principal, in mcpSystemRequestInput) (*mcp.CallToolResult, map[string]any, error) {
			ticket, err := r.updates.RequestApply(ctx, in.Reason, in.IdempotencyKey, principal.AuditRef(), "mcp", principal)
			if err != nil {
				return mcpRejectedResult()
			}
			return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
		})
		mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.system.update.rollback", Description: "提交控制面回滚审批申请"}, func(_ context.Context, principal auth.Principal, in mcpSystemRequestInput) (*mcp.CallToolResult, map[string]any, error) {
			ticket, err := r.updates.RequestRollback(in.Reason, in.IdempotencyKey, principal.AuditRef(), "mcp", principal)
			if err != nil {
				return mcpRejectedResult()
			}
			return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
		})
	}
	if r.settings == nil {
		return
	}
	mcpAddApprovalTool(r, server, principal, &mcp.Tool{Name: "beacon.system.settings.update-dangerous", Description: "提交高影响设置变更审批申请"}, func(_ context.Context, principal auth.Principal, in mcpDangerousSettingInput) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.settings.RequestUpdate(in.Key, in.Value, in.Reason, in.IdempotencyKey, principal.AuditRef(), "mcp", principal)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

// mcpClientIP 是 MCP 面写操作在审计 / 冻结 payload 里登记的来源地址口径。
//
// MCP 工具拿不到（也不需要）调用方的网络地址，而领域方法都要一个 clientIP：统一记 "mcp"，
// 使审计能区分「机器主体经 MCP 直执」与「人类管理台操作（记真实来源地址）」。语义为**来源类别**
// 而非网络地址，已在 docs/API.md 的 MCP 段声明。
const mcpClientIP = "mcp"

func normalizedMCPPage(page int) int {
	if page < 1 {
		return 1
	}
	return page
}

func normalizedMCPPageSize(size int) int {
	if size < 1 {
		return 20
	}
	if size > 100 {
		return 100
	}
	return size
}

// mcpApprovalViewLightweight 是审批申请的轻量投影（own.list / own.withdraw / approve / reject 共用）：
// 只回定位与状态必需字段，失败摘要按单行上限截断——列表一次可能回多行，完整摘要留给 own.get。
func mcpApprovalViewLightweight(req *model.ApprovalRequest) map[string]any {
	view := map[string]any{
		"approvalRequestId": req.RequestID,
		"status":            req.Status,
		"operation":         req.OperationKey,
		"resultRef":         req.ResultRef,
		"createdAt":         req.CreatedAt.UTC().Format(time.RFC3339),
		"expiresAt":         approvalTime(req.ExpiresAt),
		"failureSummary":    mcpClampRunes(mcpApprovalFailureSummary(req), mcpApprovalFailureSummaryMaxRunes),
		"finishedAt":        approvalTime(req.FinishedAt),
	}
	// 反向抓取回执包含仅供原调用者使用的一次性授权；自查列表和详情只暴露命令引用。
	if strings.HasPrefix(req.ResultRef, "agent-sensitive-operation/") {
		view["resultRef"] = service.MCPInvocationResultReference(req.ResultRef)
	}
	if req.DeciderType == model.ApprovalDeciderMCPDevelopment {
		view["executionPolicy"] = model.ApprovalPolicyMCPDevelopment
		// 文件预览回执兼有命令号与授权引用；授权仅在详情里按实时的可消费状态投影。
		if req.OperationKind == authz.OperationAgentCommandFSBrowse {
			command, _, _ := strings.Cut(req.ResultRef, ":grant:")
			view["resultRef"] = command
		}
	}
	return view
}

// mcpApprovalViewFull 是审批申请的全量投影（仅 own.get）：在轻量档之上补审批理由、审批主体与执行时间线。
// 时间字段有值即返（无值回空串），不组装数组，由 AI 按字段名自行解读时序。
// 刻意不投影审批申请的 text 列 ImpactSummary / SafeSummary——那会与票据的 impactSummary 对象同名两型。
func mcpApprovalViewFull(req *model.ApprovalRequest) map[string]any {
	view := mcpApprovalViewLightweight(req)
	view["failureSummary"] = mcpApprovalFailureSummary(req)
	view["rejectReason"] = req.RejectReason
	view["decisionReason"] = req.DecisionReason
	view["approvedBy"] = approvalText(req.ApprovedBy)
	view["decidedAt"] = approvalTime(req.DecidedAt)
	view["approvedAt"] = approvalTime(req.ApprovedAt)
	view["executedAt"] = approvalTime(req.ExecutedAt)
	return view
}

// mcpApprovalFailureSummaryMaxRunes 是 own.list 单行失败摘要的字符上限（完整摘要由 own.get 返回）。
const mcpApprovalFailureSummaryMaxRunes = 200

// mcpApprovalFailureSummary 取审批失败摘要：优先 FailureSummary，缺失时退回 FailureReason
// （两者都由审批 worker 在失败时写入，且已按 ADR-0057 脱敏，原样透出）。
func mcpApprovalFailureSummary(req *model.ApprovalRequest) string {
	if strings.TrimSpace(req.FailureSummary) != "" {
		return req.FailureSummary
	}
	return req.FailureReason
}

func mcpApprovalTicketView(ticket service.ApprovalTicketView) map[string]any {
	return map[string]any{"approvalRequestId": ticket.ApprovalRequestID, "status": ticket.Status, "operation": ticket.OperationKey}
}

func approvalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// approvalText 取可选文本列的值；未落库（NULL）回空串。
func approvalText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func mcpToolError() *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "请求被拒绝或目标不可用"}}, IsError: true}
}

// mcpToolErrorWithReason 同 mcpToolError，但附带可读原因（用于审批决定等需要运维定位的场景）。
func mcpToolErrorWithReason(reason string) *mcp.CallToolResult {
	text := "请求被拒绝或目标不可用"
	if strings.TrimSpace(reason) != "" {
		text = text + "：" + reason
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: true}
}

// mcpRejectedResult 以 MCP 结果表达已处理的业务拒绝，不把领域错误作为协议故障泄露给客户端。
// 第三个返回值给出非 null 的空对象，避免 SDK 校验 structuredContent 为 record 时报错。
func mcpRejectedResult() (*mcp.CallToolResult, map[string]any, error) {
	return mcpToolError(), map[string]any{}, nil
}

// mcpRejectedResultWithReason 带原因的拒绝结果（同样满足 structuredContent 非 null）。
func mcpRejectedResultWithReason(reason string) (*mcp.CallToolResult, map[string]any, error) {
	return mcpToolErrorWithReason(reason), map[string]any{}, nil
}
