package auth

import (
	"context"
	"sync/atomic"
)

// 主体来源，保留给旧调用方兼容。
const (
	SourceLogin  = "login"
	SourceAPIKey = "api_key"
	SourceMCP    = "mcp"
	SourceSystem = "system"
)

// 主体类型。
const (
	PrincipalKindHuman  = "human"
	PrincipalKindAPIKey = "api_key"
	PrincipalKindMCP    = "mcp"
	PrincipalKindSystem = "system"
)

// 认证方式。
const (
	AuthMethodLoginToken = "login_token"
	AuthMethodAPIKey     = "api_key"
	AuthMethodMCPToken   = "mcp"
	AuthMethodSystem     = "system"
)

// 能力标识。
const (
	CapabilityManagementRead      = "management.read"
	CapabilityManagementDirect    = "management.direct"
	CapabilityApprovalRequest     = "approval.request"
	CapabilityApprovalRead        = "approval.read"
	CapabilityApprovalWithdrawOwn = "approval.withdraw.own"
	CapabilityApprovalDecide      = "approval.decide"
	CapabilityDeliveryApprove     = CapabilityApprovalRequest
	CapabilityEmergencyRollback   = CapabilityManagementDirect
)

// Principal 表示经过认证后的调用主体。
type Principal struct {
	ID            string
	Kind          string
	DisplayName   string
	CredentialRef string
	AuthMethod    string
	Operator      string
	Source        string
	Role          string
	Capabilities  []string
	// 只在受控工具处理器内填入，未经过 MCP 的调用不能从请求参数构造这些事实。
	mcpToolOperation string
	mcpInputSHA256   string
	mcpTraceID       string
}

// WithMCPTool 为已认证的工具调用绑定目录中的操作和服务端计算的输入摘要，不增加能力。
func (p Principal) WithMCPTool(operation, inputSHA256, traceID string) Principal {
	p.mcpToolOperation, p.mcpInputSHA256, p.mcpTraceID = operation, inputSHA256, traceID
	return p
}

// MCPTool 返回本次调用的操作、输入摘要与调用流水追踪号；非工具调用均为空。
func (p Principal) MCPTool() (operation, inputSHA256, traceID string) {
	return p.mcpToolOperation, p.mcpInputSHA256, p.mcpTraceID
}

// HumanPrincipal 构造登录令牌主体。
func HumanPrincipal(username string) Principal {
	return normalize(Principal{
		ID: username, Kind: PrincipalKindHuman, DisplayName: username, Operator: username,
		Source: SourceLogin, Role: "full", AuthMethod: AuthMethodLoginToken,
		Capabilities: CapabilitiesForRole(PrincipalKindHuman, "full"),
	})
}

// APIKeyPrincipal 构造 API key 主体。
func APIKeyPrincipal(id, name, role, credentialRef string) Principal {
	return normalize(Principal{
		ID: id, Kind: PrincipalKindAPIKey, DisplayName: name, CredentialRef: credentialRef, Operator: id,
		Source: SourceAPIKey, Role: role, AuthMethod: AuthMethodAPIKey,
		Capabilities: CapabilitiesForRole(PrincipalKindAPIKey, role),
	})
}

// MCPPrincipal 构造 MCP 主体。
func MCPPrincipal(id, name, role string) Principal {
	return normalize(Principal{
		ID: id, Kind: PrincipalKindMCP, DisplayName: name, Operator: id,
		Source: SourceMCP, Role: role, AuthMethod: AuthMethodMCPToken,
		Capabilities: CapabilitiesForRole(PrincipalKindMCP, role),
	})
}

// CapabilitiesForRole 把旧角色映射为语义能力集合。
func CapabilitiesForRole(kind, role string) []string {
	if kind == PrincipalKindMCP {
		return mcpCapabilities(role)
	}
	caps := []string{CapabilityManagementRead}
	if role != "full" {
		return append(caps, CapabilityApprovalRead)
	}
	caps = append(caps, CapabilityManagementDirect, CapabilityApprovalRequest, CapabilityApprovalRead, CapabilityApprovalWithdrawOwn)
	if kind == PrincipalKindHuman {
		caps = append(caps, CapabilityApprovalDecide)
	}
	return caps
}

func mcpCapabilities(profile string) []string {
	caps := []string{CapabilityManagementRead, CapabilityApprovalRead}
	if profile != "automation" {
		return caps
	}
	caps = append(caps, CapabilityManagementDirect, CapabilityApprovalRequest, CapabilityApprovalRead, CapabilityApprovalWithdrawOwn)
	if mcpDecideCapability.Load() {
		// 仅显式开启的内网部署：允许 automation 客户端闭环审批（默认 false，保持人类独决）。
		caps = append(caps, CapabilityApprovalDecide)
	}
	return caps
}

// mcpDecideCapability 让 automation 客户端按部署开关获得 approval.decide。
// 默认关闭：审批决定权归人类，机器自审会破坏分权。仅内网单操作者部署可显式开启。
var mcpDecideCapability atomic.Bool

// SetMCPApprovalDecide 设置 automation 客户端是否可执行审批决定（进程启动时按配置调用一次）。
func SetMCPApprovalDecide(enabled bool) { mcpDecideCapability.Store(enabled) }

// MCPApprovalDecideEnabled 报告 automation 客户端当前是否可执行审批决定。
func MCPApprovalDecideEnabled() bool { return mcpDecideCapability.Load() }

// mcpProductionMode 标记当前部署是否处于 MCP 生产模式（FR-237）。
// 开启时 MCP 面隐藏 critical 风险等级的工具——即不可逆、影响控制面自身
// 或可造成权限提升的那一档（理由见 specs/mcp-tool-risk-grading.md §3.3）。
var mcpProductionMode atomic.Bool

// SetMCPProductionMode 设置 MCP 生产模式（进程启动时按配置调用一次）。
func SetMCPProductionMode(enabled bool) { mcpProductionMode.Store(enabled) }

// MCPProductionModeEnabled 报告 MCP 生产模式当前是否开启。
func MCPProductionModeEnabled() bool { return mcpProductionMode.Load() }

// HasCapability 判断主体是否具备指定能力。
func (p Principal) HasCapability(capability string) bool {
	for _, c := range p.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

// AddCapability 返回增加指定能力后的主体副本。
func (p Principal) AddCapability(capability string) Principal {
	if capability == "" || p.HasCapability(capability) {
		return p
	}
	p.Capabilities = append(p.Capabilities, capability)
	return normalize(p)
}

// RemoveCapability 返回移除指定能力后的主体副本。
func (p Principal) RemoveCapability(capability string) Principal {
	p.Capabilities = removeCapability(p.Capabilities, capability)
	return p
}

// StableKind 返回规范主体类型。
func (p Principal) StableKind() string {
	return normalize(p).Kind
}

// StableID 返回规范主体 ID。
func (p Principal) StableID() string {
	return normalize(p).ID
}

// AuditRef 返回规范审计引用。
func (p Principal) AuditRef() string {
	n := normalize(p)
	return n.Kind + ":" + n.ID
}

// IsHuman 判断主体是否为人工登录主体。
func (p Principal) IsHuman() bool {
	return p.StableKind() == PrincipalKindHuman
}

// SystemPrincipal 返回系统执行主体。
func SystemPrincipal() Principal {
	return normalize(Principal{ID: "system", Kind: PrincipalKindSystem, DisplayName: "system", Operator: "system", Source: SourceSystem, Role: SourceSystem, AuthMethod: AuthMethodSystem, Capabilities: []string{CapabilityManagementRead}})
}

// NormalizePrincipal 补齐旧字段构造的主体语义字段。
func NormalizePrincipal(principal Principal) Principal {
	return normalize(principal)
}

// WithPrincipal 把认证主体放入 context，并兼容旧的 operator / role 读取。
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	principal = normalize(principal)
	ctx = WithOperator(ctx, principal.Operator)
	ctx = WithRole(ctx, principal.Role)
	return context.WithValue(ctx, principalKey, principal)
}

// FromContext 从 context 读取主体。
func FromContext(ctx context.Context) (Principal, bool) {
	if v, ok := ctx.Value(principalKey).(Principal); ok {
		return normalize(v), true
	}
	return Principal{}, false
}

func normalize(p Principal) Principal {
	if sourceKind := kindFromSource(p.Source); sourceKind != "" {
		p.Kind = sourceKind
		p.AuthMethod = authMethodFromSource(p.Source)
	}
	if p.Kind == "" && p.Operator != "" {
		p.Kind = PrincipalKindHuman
	}
	if p.Source == "" {
		p.Source = sourceFromKind(p.Kind)
	}
	if p.AuthMethod == "" {
		p.AuthMethod = authMethodFromSource(p.Source)
	}
	if p.AuthMethod == "" && p.Kind == PrincipalKindHuman {
		p.AuthMethod = AuthMethodLoginToken
	}
	if p.ID == "" {
		p.ID = p.Operator
	}
	if p.DisplayName == "" {
		p.DisplayName = p.Operator
	}
	if p.Operator == "" && p.Kind != "" && p.ID != "" {
		p.Operator = p.Kind + ":" + p.ID
	}
	if len(p.Capabilities) == 0 && p.Role != "" {
		p.Capabilities = CapabilitiesForRole(p.Kind, p.Role)
	}
	if p.Kind == PrincipalKindAPIKey || p.Kind == PrincipalKindSystem {
		p.Capabilities = removeCapability(p.Capabilities, CapabilityApprovalDecide)
	}
	// MCP 主体默认同样剥离审批决定权（人类独决）；仅显式开启的内网部署保留。
	if p.Kind == PrincipalKindMCP && !mcpDecideCapability.Load() {
		p.Capabilities = removeCapability(p.Capabilities, CapabilityApprovalDecide)
	}
	return p
}

func kindFromSource(source string) string {
	switch source {
	case SourceLogin:
		return PrincipalKindHuman
	case SourceAPIKey:
		return PrincipalKindAPIKey
	case SourceMCP:
		return PrincipalKindMCP
	case SourceSystem:
		return PrincipalKindSystem
	default:
		return ""
	}
}

func removeCapability(caps []string, denied string) []string {
	out := make([]string, 0, len(caps))
	for _, cap := range caps {
		if cap != denied {
			out = append(out, cap)
		}
	}
	return out
}

func sourceFromKind(kind string) string {
	switch kind {
	case PrincipalKindHuman:
		return SourceLogin
	case PrincipalKindAPIKey:
		return SourceAPIKey
	case PrincipalKindMCP:
		return SourceMCP
	case PrincipalKindSystem:
		return SourceSystem
	default:
		return ""
	}
}

func authMethodFromSource(source string) string {
	switch source {
	case SourceLogin:
		return AuthMethodLoginToken
	case SourceAPIKey:
		return AuthMethodAPIKey
	case SourceMCP:
		return AuthMethodMCPToken
	case SourceSystem:
		return AuthMethodSystem
	default:
		return ""
	}
}
