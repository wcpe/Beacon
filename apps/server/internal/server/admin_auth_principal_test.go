package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// principalVerifierStub 是管理面 API key 鉴权的主体返回替身。
type principalVerifierStub struct {
	principal auth.Principal
	err       error
}

func (s principalVerifierStub) Verify(_ string) (auth.Principal, error) {
	return s.principal, s.err
}

// TestAdminAuthMiddlewareInjectsPrincipal 验证登录令牌与 API key 都会注入完整主体，并保持旧 operator/role 兼容。
func TestAdminAuthMiddlewareInjectsPrincipal(t *testing.T) {
	authn, err := auth.New("alice", "pass", "secret", time.Hour)
	if err != nil {
		t.Fatalf("构造认证器失败: %v", err)
	}
	token, err := authn.Login("alice", "pass")
	if err != nil {
		t.Fatalf("签发令牌失败: %v", err)
	}
	assertPrincipalInjected(t, authn, principalVerifierStub{}, "Authorization", "Bearer "+token, auth.SourceLogin, "alice", model.RoleFull)

	apiPrincipal := auth.Principal{ID: "apikey:ci", Operator: "apikey:ci", Source: auth.SourceAPIKey, Role: model.RoleReadonly}
	assertPrincipalInjected(t, authn, principalVerifierStub{principal: apiPrincipal}, apiKeyHeader, "bk_test", auth.SourceAPIKey, "apikey:ci", model.RoleReadonly)
}

// 正常到期的并发轮询不刷警告，但非法令牌仍需告警；两者对客户端均为未授权。
func TestAdminAuthMiddlewareSessionLogLevels(t *testing.T) {
	authn, err := auth.New("alice", "pass", "secret", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := authn.Login("alice", "pass")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	h := adminAuthMiddleware(authn, principalVerifierStub{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("校验失败不能进入业务处理器")
	}))
	for _, tc := range []struct{ token, level string }{{expired, "DEBUG"}, {"invalid-session", "WARN"}} {
		logs.Reset()
		req := httptest.NewRequest(http.MethodGet, "/admin/v1/system/status", nil)
		req.Header.Set("Authorization", bearerPrefix+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "ADMIN_UNAUTHORIZED") {
			t.Fatalf("未保持原 401 语义：%d %s", w.Code, w.Body.String())
		}
		if !strings.Contains(logs.String(), "level="+tc.level) || strings.Contains(logs.String(), tc.token) {
			t.Errorf("令牌校验应记 %s 且不含凭据", tc.level)
		}
	}
}

// TestAdminAuthMiddlewareRejectsMultipleCredentials 验证同请求出现多份管理面凭据时失败关闭。
func TestAdminAuthMiddlewareRejectsMultipleCredentials(t *testing.T) {
	authn, err := auth.New("alice", "pass", "secret", time.Hour)
	if err != nil {
		t.Fatalf("构造认证器失败: %v", err)
	}
	token, err := authn.Login("alice", "pass")
	if err != nil {
		t.Fatalf("签发令牌失败: %v", err)
	}

	called := false
	h := adminAuthMiddleware(authn, principalVerifierStub{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/api-keys", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(apiKeyHeader, "bk_other")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("多凭据应返回 401，实际 %d", w.Code)
	}
	if called {
		t.Fatal("多凭据请求不应进入后续处理器")
	}
}

func assertPrincipalInjected(t *testing.T, authn *auth.Authenticator, verifier APIKeyVerifier, header, value, source, operator, role string) {
	t.Helper()
	h := adminAuthMiddleware(authn, verifier)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.FromContext(r.Context())
		if !ok {
			t.Fatal("应注入完整认证主体")
		}
		if p.Source != source || p.Operator != operator || p.Role != role {
			t.Fatalf("主体字段不符：%+v", p)
		}
		if auth.Operator(r.Context()) != operator || auth.Role(r.Context()) != role {
			t.Fatalf("旧 operator/role 读取不兼容：operator=%q role=%q", auth.Operator(r.Context()), auth.Role(r.Context()))
		}
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/api-keys", nil)
	req.Header.Set(header, value)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("鉴权应通过，实际 %d", w.Code)
	}
}
