package server

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/render"
)

// MCPOAuthIssuer 是 OAuth token 端点需要的最小应用服务边界。
type MCPOAuthIssuer interface {
	IssueAccessTokenFrom(clientID, clientSecret, audience, scope, clientIP string) (string, time.Duration, auth.Principal, error)
}

// MCPProtocolHandler 聚合固定 metadata、token 与 MCP resource；不提供任何通用 REST 代理。
type MCPProtocolHandler struct {
	policy *MCPProxyPolicy
	issuer MCPOAuthIssuer
	mcp    http.Handler
}

// NewMCPProtocolHandler 只在有效受信反代策略下构造协议入口。
// 直连模式（policy.Direct()）下关闭 SDK 的 DNS rebinding Host 校验，改由 policy 的 Host 白名单负责。
func NewMCPProtocolHandler(policy *MCPProxyPolicy, issuer MCPOAuthIssuer, verifier MCPAccessTokenVerifier, tools MCPToolRegistrar) *MCPProtocolHandler {
	if policy == nil || !policy.Enabled() || issuer == nil || verifier == nil {
		return nil
	}
	return &MCPProtocolHandler{
		policy: policy, issuer: issuer,
		mcp: NewPublicMCPHandlerWithTools(verifier, policy, tools, policy.Direct()),
	}
}

// Metadata 处理 OAuth Protected Resource Metadata。
func (h *MCPProtocolHandler) Metadata(w http.ResponseWriter, r *http.Request) {
	if !h.accept(w, r) {
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"resource": h.policy.Audience(), "authorization_servers": []string{strings.TrimSuffix(h.policy.Audience(), "/admin/v2/mcp")}})
}

// AuthorizationServerMetadata 处理 OAuth Authorization Server Metadata。
func (h *MCPProtocolHandler) AuthorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	if !h.accept(w, r) {
		return
	}
	base := strings.TrimSuffix(h.policy.Audience(), "/admin/v2/mcp")
	render.WriteJSON(w, http.StatusOK, map[string]any{"issuer": base, "token_endpoint": base + "/admin/v2/oauth/token", "grant_types_supported": []string{"client_credentials"}, "token_endpoint_auth_methods_supported": []string{"client_secret_post"}})
}

// Token 处理固定 audience 的 Client Credentials 换 token。
func (h *MCPProtocolHandler) Token(w http.ResponseWriter, r *http.Request) {
	if !h.accept(w, r) {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" || r.ParseForm() != nil || r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("audience") != h.policy.Audience() {
		render.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}
	token, ttl, principal, err := h.issuer.IssueAccessTokenFrom(r.Form.Get("client_id"), r.Form.Get("client_secret"), r.Form.Get("audience"), r.Form.Get("scope"), trustedMCPClientIP(r))
	if err != nil || principal.Kind != auth.PrincipalKindMCP {
		// 按 apperr 的规范错误码回写 OAuth error 字段，与 auditTokenDenied 记录的原因一致。
		// 其余（含凭证错误）统一 401 invalid_client，不区分内部原因以防枚举探测（RFC 6749 §5.2）。
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Code == apperr.ErrOAuthInvalidScope.Code {
			render.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_scope"})
			return
		}
		if errors.As(err, &ae) && ae.Code == apperr.ErrOAuthInvalidRequest.Code {
			render.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
			return
		}
		render.WriteJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
		return
	}
	scope := r.Form.Get("scope")
	if scope == "" {
		scope = principal.Role
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(ttl.Seconds()), "scope": scope})
}

// MCP 处理 Streamable HTTP resource。
func (h *MCPProtocolHandler) MCP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.mcp == nil {
		render.WriteError(w, r, apperr.ErrAdminUnauthorized)
		return
	}
	h.mcp.ServeHTTP(w, r)
}

func (h *MCPProtocolHandler) accept(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.policy == nil || !h.policy.Accepts(r) {
		render.WriteError(w, r, apperr.ErrAdminUnauthorized)
		return false
	}
	return true
}

// clientIPMaxLen 与 model.MCPInvocation.ClientIP 的列宽（size:45）对齐。
// 超长值写入 MySQL strict 模式会报 1406，而该错误对 async_daily_writer 而言是确定性失败——
// 重试 3 次结果不变，最终整批（含同批他人的）审计流水被丢弃。故入口处必须截断。
const clientIPMaxLen = 45

// trustedMCPClientIP 取受信反代注入的 X-Forwarded-For 首段作为客户端地址。
//
// 该值是**观测字段而非安全边界**，但会直接进入审计落库路径，故在此做归一化：
// 能解析为合法 IP 就取规范形式（同时去掉端口、方括号等噪声），否则去掉控制字符并截断到列宽。
// 不可信输入因此不可能超出 client_ip 列能容纳的长度，避免单行超限拖垮整批审计写入。
func trustedMCPClientIP(r *http.Request) string {
	raw := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
	if raw == "" {
		return ""
	}
	// 常见形态 "1.2.3.4:5678" 或 "[::1]:5678"：去掉端口后再尝试解析。
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return ip.String()
	}
	// 非 IP 形态（脏头 / 伪造值）：剔除控制字符后截断，保证不超列宽、不破坏日志。
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, raw)
	if len(cleaned) > clientIPMaxLen {
		cleaned = cleaned[:clientIPMaxLen]
	}
	return cleaned
}
