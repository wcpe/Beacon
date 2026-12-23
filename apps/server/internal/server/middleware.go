// Package server 是 HTTP 装配层：中间件与路由注册。
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apikey"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
)

// bearerPrefix 是 Authorization 头的 Bearer 方案前缀。
const bearerPrefix = "Bearer "

// apiKeyHeader 是 API 密钥的独立请求头（与 Authorization: Bearer <bk_...> 二选一，FR-42）。
const apiKeyHeader = "X-Beacon-Api-Key"

// APIKeyVerifier 校验明文 API 密钥并返回认证主体（由 service 实现，中间件依赖此接口）。
// 失败返回错误：ErrAdminUnauthorized（缺失 / 错误 / 过期 / 吊销）→401，DB 故障 → 500。
type APIKeyVerifier interface {
	Verify(rawKey string) (auth.Principal, error)
}

// AgentV2Authenticator 校验已确认 v2 身份对 legacy v1 数据面的兼容访问。
type AgentV2Authenticator interface {
	AuthenticateAgentV2(token, identityID, bootID string) error
}

// AgentV2ReportAuthenticator 校验 v2 agent 数据面上报端点（指标 / 调度）鉴权并返回权威绑定身份（FR-144，见 §5.1）。
// bootID / addr 供并发身份冲突检测（FR-177，spec §4.5）：陈旧 boot 404 促重注册、冲突态 / 落败方 409。
type AgentV2ReportAuthenticator interface {
	AuthenticateAgentReport(token, identityID, bootID, addr string) (agentauth.Identity, error)
}

// agentV2ReportMiddleware 校验 v2 agent 数据面端点鉴权：token↔namespace + identity 绑定（spec §4.2/§5.1）。
// 通过则把权威身份（namespace / serverId / kind）注入 context，供 handler 归属上报数据、绝不信任请求体自报身份；
// 失败按服务层 apperr 决定状态码——未确认（status≠active）403、token / 身份非法 401、冲突 / 落败 409，经 render.WriteError 脱敏。
func agentV2ReportMiddleware(authn AgentV2ReportAuthenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, err := authn.AuthenticateAgentReport(
				r.Header.Get("X-Beacon-Token"), r.Header.Get("X-Beacon-Identity"),
				r.Header.Get("X-Beacon-Boot"), r.RemoteAddr)
			if err != nil {
				render.WriteError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(agentauth.WithIdentity(r.Context(), identity)))
		})
	}
}

// agentTokenMiddleware 校验 agent 端共享 token。
// 全局 token 为空时仅接受成功的 v2 兼容鉴权，避免匿名请求绕过校验。
//
// 共享 token 命中的请求额外注入「受信内部调用方」标记（FR-222，见 specs/internal-trust-channel.md §3.3）：
// 机器注册开关开启时，该标记是注册直落 active 的唯一依据（绝非请求体字段，防伪造）；
// 本中间件只挂在 v1 数据面（`/beacon/v1/agent` 组），故机器注册分支也落在 v1 注册端点；
// v2 兼容鉴权分支与失败分支一律不注入，故 agent 自持身份仍走人工审批（默认语义不破）。
func agentTokenMiddleware(token string, v2 AgentV2Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawToken := r.Header.Get("X-Beacon-Token")
			// 共享 token 是机器注册通道（FR-222）的唯一信任源，比较须常数时间，
			// 防时序侧信道逐字节推断；写法与 auth.go 的用户名比较同范式。
			if token != "" && subtle.ConstantTimeCompare([]byte(rawToken), []byte(token)) == 1 {
				next.ServeHTTP(w, r.WithContext(agentauth.WithTrustedInternal(r.Context())))
				return
			}
			if v2 != nil {
				err := v2.AuthenticateAgentV2(rawToken, r.Header.Get("X-Beacon-Identity"), r.Header.Get("X-Beacon-Boot"))
				if err == nil {
					next.ServeHTTP(w, r)
					return
				}
				// 保留 v2 鉴权的真实错误状态（陈旧 boot 404 促重注册 / 未激活 403 / 冲突 409 / 落败 409），
				// 不吞成固定 401——否则 agent 收不到 404、v1 数据面（心跳）无法据此触发重注册喂养并发双实例往复检测（FR-177，spec §4.5）。
				render.WriteError(w, r, err)
				return
			}
			render.WriteError(w, r, apperr.ErrUnauthorized)
		})
	}
}

// adminAuthMiddleware 校验管理台身份并注入操作者 + 角色到 context（FR-42）。
// 支持两类凭据：① 登录令牌（Authorization: Bearer <HMAC 令牌>，角色恒为 full）；
// ② API 密钥（X-Beacon-Api-Key: <bk_...> 或 Authorization: Bearer <bk_...>，角色随其落库记录）。
// 通过则注入认证身份（写操作审计取用）与角色（只读拒写裁决取用）；缺/错凭据一律 401。
func adminAuthMiddleware(authn *auth.Authenticator, apiKeys APIKeyVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			apiKeyRaw := strings.TrimSpace(r.Header.Get(apiKeyHeader))
			if apiKeyRaw != "" && strings.HasPrefix(header, bearerPrefix) {
				render.WriteError(w, r, apperr.ErrAdminUnauthorized)
				return
			}
			// ① 独立密钥头
			if apiKeyRaw != "" {
				authenticateAPIKey(w, r, next, apiKeys, apiKeyRaw)
				return
			}
			// ② Authorization: Bearer <凭据>
			if !strings.HasPrefix(header, bearerPrefix) {
				render.WriteError(w, r, apperr.ErrAdminUnauthorized)
				return
			}
			credential := strings.TrimSpace(strings.TrimPrefix(header, bearerPrefix))
			// bk_ 前缀的按 API 密钥校验，否则按登录令牌校验（两类形态不相交）
			if apikey.HasPrefix(credential) {
				authenticateAPIKey(w, r, next, apiKeys, credential)
				return
			}
			operator, err := authn.Verify(credential)
			if err != nil {
				// 正常会话到期会同时结束多路轮询；保留逐次访问记录，避免重复计为异常。
				level := slog.LevelWarn
				if errors.Is(err, auth.ErrTokenExpired) {
					level = slog.LevelDebug
				}
				slog.Log(r.Context(), level, "管理台令牌校验失败", "路径", r.URL.Path, "原因", err, "traceId", render.TraceID(r.Context()))
				render.WriteError(w, r, apperr.ErrAdminUnauthorized)
				return
			}
			principal := auth.HumanPrincipal(operator)
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
		})
	}
}

// authenticateAPIKey 校验 API 密钥并注入身份 + 角色；失败按 Verify 返回的错误响应（401/500）。
func authenticateAPIKey(w http.ResponseWriter, r *http.Request, next http.Handler, apiKeys APIKeyVerifier, raw string) {
	principal, err := apiKeys.Verify(raw)
	if err != nil {
		slog.Warn("管理台 API 密钥校验失败", "路径", r.URL.Path, "原因", err, "traceId", render.TraceID(r.Context()))
		render.WriteError(w, r, err)
		return
	}
	next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
}

// readonlyWriteGuard 统一裁决"只读拒写"：readonly 角色访问写方法端点一律 403（FR-42）。
// 放在鉴权中间件之后（角色已注入 context）；handler 不再散落角色判断。
func readonlyWriteGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if descriptor, ok := adminRouteDescriptorForRequest(r.Method, r.URL.Path); ok && descriptor.Operation == "content.read" && descriptor.Classification == routeDirect {
			principal, hasPrincipal := auth.FromContext(r.Context())
			if !hasPrincipal || !principal.HasCapability(descriptor.Capability) {
				render.WriteError(w, r, apperr.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if auth.Role(r.Context()) == model.RoleReadonly && isWriteMethod(r.Method) {
			render.WriteError(w, r, apperr.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireFullRole 守卫只允许 full 角色访问的端点：readonly 角色一律 403（FR-110，扩展 ADR-0026）。
// 用于「方法是 GET 但触发写副作用」的端点（如文件浏览：GET 触发建命令 / 唤醒 agent / 入审计）——
// readonlyWriteGuard 只拦写方法、放过 GET，故这类端点须显式挂本守卫。放在鉴权之后（角色已注入 context）。
func requireFullRole(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.Role(r.Context()) != model.RoleFull {
			render.WriteError(w, r, apperr.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isWriteMethod 判断 HTTP 方法是否为写操作（POST/PUT/PATCH/DELETE）；纯函数，便于单测。
func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// traceMiddleware 为每个请求生成 traceId，注入 context 并回写响应头。
func traceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid := newTraceID()
		w.Header().Set("X-Trace-Id", tid)
		next.ServeHTTP(w, r.WithContext(render.WithTraceID(r.Context(), tid)))
	})
}

// newTraceID 生成 16 位十六进制 traceId。
func newTraceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// statusWriter 包装 ResponseWriter 以记录响应状态码供访问日志使用。
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Flush 透传到底层 Flusher，支持 SSE 等流式响应（FR-24 单条推送流）。
// 否则本包装器内嵌的是 http.ResponseWriter 接口、不含 Flush，会遮蔽底层 Flusher，
// 致 StreamHandler 的 w.(http.Flusher) 断言失败、SSE 端点在访问日志中间件后返回 500。
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 暴露被包装的 ResponseWriter，供 http.ResponseController 沿包装链逐层下钻。
//
// 缺了它，`http.NewResponseController(w)` 在本层就断了：`SetWriteDeadline` /
// `SetReadDeadline` / `Hijack` / `Flush` 等一律返回 `http.ErrNotSupported`
// （错误文案 "feature not supported"）。这不是理论风险——httpx.StallWriter 正是靠
// SetWriteDeadline 实现「单次写 30s stall 上限」的慢客户端保护，而它此前把该错误
// 静默丢弃，于是防线从未真正建立（实测慢客户端挂满 75s 无一被中断）。
//
// 与上面 Flush 的关系：Flush 是「显式透传某个具体能力」，Unwrap 是「让标准库
// 自己能找到底层 writer」——两者不可互替，且能力集合随 Go 版本增长（如
// SetReadDeadline / Hijack / EnableFullDuplex），逐个透传必然漏，Unwrap 才是正解。
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// accessLog 输出中文访问日志。
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		slog.Info("访问",
			"方法", r.Method,
			"路径", r.URL.Path,
			"状态", sw.status,
			"耗时", time.Since(start).String(),
			"traceId", render.TraceID(r.Context()),
		)
	})
}

// recoverMiddleware 捕获 panic，避免单个请求拖垮进程。
func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("请求处理 panic", "路径", r.URL.Path, "panic", rec)
				render.WriteJSON(w, http.StatusInternalServerError, map[string]string{
					"code":    "INTERNAL",
					"message": "内部错误",
					"traceId": render.TraceID(r.Context()),
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
