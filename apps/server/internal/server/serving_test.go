package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apikey"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

type servingHTTPFixture struct {
	full, read, user, boot string
	call                   func(path, body, credential string, want int) map[string]any
}

func newServingHTTP(t *testing.T) servingHTTPFixture {
	t.Helper()
	db, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: "file:serving_http?mode=memory&cache=shared", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	registry := runtime.NewRegistry()
	cp := service.NewV2ControlPlaneService(db)
	cp.SetRuntimeRegistry(registry)
	ns, token, err := cp.CreateV2Namespace(service.CreateV2NamespaceParams{Name: "alpha", Operator: "test"})
	if err != nil {
		t.Fatal(err)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	const boot = "current-boot"
	ident := model.AgentIdentity{NamespaceID: ns.ID, Kind: model.ServerKindBackend, ServerID: "arena", IdentityID: id, BootID: boot, Status: model.AgentIdentityStatusActive}
	row := model.Server{NamespaceID: ns.ID, ServerID: "arena", Kind: model.ServerKindBackend}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ident).Error; err != nil {
		t.Fatal(err)
	}
	audits := repository.NewAuditLogRepository(db)
	keys := service.NewAPIKeyService(db, repository.NewAPIKeyRepository(db), audits)
	key := func(role string) string {
		t.Helper()
		raw, hash, prefix, err := apikey.Generate()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.APIKey{Name: role, KeyHash: hash, KeyPrefix: prefix, Role: role}).Error; err != nil {
			t.Fatal(err)
		}
		return raw
	}
	full, read := key(model.RoleFull), key(model.RoleReadonly)
	authn, err := auth.New("tester", "test-pass", "test-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	user, err := authn.Login("tester", "test-pass")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := service.NewServingService(db, registry)
	if err != nil {
		t.Fatal(err)
	}
	agents := service.NewInstanceService(db, registry, repository.NewServerPlacementRepository(db), repository.NewServerOfflineRepository(db), audits, time.Second, time.Minute)
	h := handler.NewAgentHandler(agents, nil)
	v2 := handler.NewV2ControlPlaneHandler(cp)
	h.SetReportAuthenticator(v2)
	router := NewRouter(Handlers{V2: v2, Agent: h, Serving: handler.NewServingHandler(svc), Web: http.NotFoundHandler()}, "", authn, keys, &recordingAuditCreator{})
	call := func(path, body, credential string, want int) map[string]any {
		t.Helper()
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if strings.HasPrefix(path, "/beacon/") {
			req.Header.Set("X-Beacon-Token", token)
			req.Header.Set("X-Beacon-Identity", id)
			req.Header.Set("X-Beacon-Boot", credential)
		} else if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s 应返回 %d，实际 %d %s", path, want, out.Code, out.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	return servingHTTPFixture{full: full, read: read, user: user, boot: boot, call: call}
}

func TestServingHTTPRequiresBindingAndOperationOwner(t *testing.T) {
	f := newServingHTTP(t)
	full, read, user, boot, call := f.full, f.read, f.user, f.boot, f.call
	const status = "/admin/v2/serving/status?namespace=alpha&serverId=arena"
	const report = "/beacon/v2/agent/serving/report"
	const drain = "/admin/v2/serving/drain"
	const initial = `{"runId":"22222222-2222-4222-8222-222222222222","operationId":"","sequence":1,"ready":true,"admissionsClosed":false,"players":0,"activeRooms":0,"reservations":0,"pendingWrites":0}`
	const operation = `{"namespace":"alpha","serverId":"arena","reason":"测试发布","operationId":"33333333-3333-4333-8333-333333333333","expectedRunId":"22222222-2222-4222-8222-222222222222"}`
	const ack = `{"runId":"22222222-2222-4222-8222-222222222222","operationId":"33333333-3333-4333-8333-333333333333","sequence":2,"ready":true,"admissionsClosed":true,"players":0,"activeRooms":0,"reservations":0,"pendingWrites":0}`
	call(status, "", "", 401)
	if data := call(status, "", read, 200); data["state"] != "UNKNOWN" || data["safeToStop"] != false {
		t.Fatal(data)
	}
	call(report, initial, "", 401)
	call(report, initial, "former-boot", 404)
	call(report, initial, boot, 404)
	call("/beacon/v1/agent/data-plane/attach", `{"namespace":"alpha","serverId":"arena","address":"127.0.0.1:25565","role":"bukkit","capacity":20}`, boot, 200)
	for _, bad := range []string{
		strings.Replace(initial, `"players":0`, `"players":null`, 1),
		strings.Replace(initial, `"players":0`, `"players":2,"players":0`, 1),
		strings.Replace(initial, `,"pendingWrites":0`, "", 1),
		strings.Replace(initial, `"ready":true`, `"ready":null`, 1),
		strings.Replace(initial, `"players":0`, `"players":-2`, 1),
		strings.Replace(initial, `"players":0`, `"players":0,"serverId":"other"`, 1),
		initial + "{}",
	} {
		call(report, bad, boot, 400)
	}
	call(report, initial, boot, 200)
	call(report, initial, boot, 409)
	if data := call(status, "", full, 200); data["state"] != "SERVING" || data["fresh"] != true {
		t.Fatal(data)
	}
	call(drain, operation, user, 403)
	call(drain, operation, read, 403)
	call(drain, strings.Replace(operation, "alpha", "other", 1), full, 404)
	if v := call(drain, operation, full, 200); v["state"] != "DRAINING" || v["safeToStop"] != false {
		t.Fatal(v)
	}
	v := call(report, ack, boot, 200)
	if v["draining"] != true || v["operationId"] != "33333333-3333-4333-8333-333333333333" {
		t.Fatal(v)
	}
	call("/beacon/v1/agent/report", `{"namespace":"alpha","serverId":"arena"}`, boot, 200)
	if v := call(status, "", read, 200); v["safeToStop"] != false {
		t.Fatal("缺失人数不能视作零", v)
	}
	call("/beacon/v1/agent/report", `{"namespace":"alpha","serverId":"arena","playerCount":0}`, boot, 200)
	if v := call(status, "", read, 200); v["safeToStop"] != true || v["state"] != "DRAINED" {
		t.Fatal(v)
	}
	call(report, strings.Replace(ack, `,"pendingWrites":0`, "", 1), boot, 400)
	if v := call(status, "", read, 200); v["safeToStop"] != false || v["state"] != "UNKNOWN" || v["draining"] != true {
		t.Fatal("残缺报告必须使此前的可停回执失效", v)
	}
	call(report, strings.Replace(ack, `"sequence":2`, `"sequence":3`, 1), boot, 200)
	if v := call("/admin/v2/serving/resume", operation, full, 200); v["state"] != "WARMING" || v["draining"] != false {
		t.Fatal(v)
	}
}
