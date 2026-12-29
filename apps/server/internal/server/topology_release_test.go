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
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

func TestTopologyReleaseHTTP(t *testing.T) {
	db, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: "file:topology_http?mode=memory&cache=shared", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ns := model.Namespace{Code: "test", Name: "test"}
	if err := db.Create(&ns).Error; err != nil {
		t.Fatal(err)
	}
	authn, err := auth.New("tester", "test-pass", "test-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, err := authn.Login("tester", "test-pass")
	if err != nil {
		t.Fatal(err)
	}
	keys := service.NewAPIKeyService(db, repository.NewAPIKeyRepository(db), repository.NewAuditLogRepository(db))
	testKey := func(role string) string {
		t.Helper()
		plain, hash, prefix, err := apikey.Generate()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.APIKey{Name: role, KeyHash: hash, KeyPrefix: prefix, Role: role}).Error; err != nil {
			t.Fatal(err)
		}
		return plain
	}
	full, readonly := testKey(model.RoleFull), testKey(model.RoleReadonly)
	router := NewRouter(Handlers{V2: &handler.V2ControlPlaneHandler{}, TopologyApply: handler.NewTopologyApplyHandler(service.NewTopologyApplyService(db)), Web: http.NotFoundHandler()}, "", authn, keys, &recordingAuditCreator{})
	request := func(key, body string, want int) string {
		t.Helper()
		var req *http.Request
		if body == "" {
			req = httptest.NewRequest(http.MethodGet, "/admin/v2/topology/current?namespace=test", nil)
		} else {
			req = httptest.NewRequest(http.MethodPost, "/admin/v2/topology/apply", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		}
		if key == full {
			req.Header.Set(apiKeyHeader, key)
		} else if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("status %d, want %d: %s", res.Code, want, res.Body.String())
		}
		if body == "" && want == 200 && res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("current must bypass caches")
		}
		return res.Body.String()
	}
	request("", "", 401)
	initial := request(readonly, "", 200)
	for _, field := range []string{`"namespace":"test"`, `"manifest":null`, `"revision":0`, `"manifestDigest":""`, `"consistent":true`} {
		if !strings.Contains(initial, field) {
			t.Fatalf("missing initial state %s: %s", field, initial)
		}
	}
	body, digest := topologyRequestBody(t, ns.ID)
	request(token, body, 403)
	request(readonly, body, 403)
	request(full, strings.Replace(body, `"expectedRevision":0,`, "", 1), 400)
	request(full, strings.Replace(body, `"expectedDigest":"",`, "", 1), 400)
	request(full, body+"{}", 400)
	request(full, strings.Replace(body, `"revision":1`, `"revision":1,"unrecognized":false`, 1), 400)
	if result := request(full, body, 200); !strings.Contains(result, `"applied":true`) {
		t.Fatalf("apply: %s", result)
	}
	if result := request(full, body, 200); !strings.Contains(result, `"applied":false`) {
		t.Fatalf("retry: %s", result)
	}
	var current service.TopologyCurrent
	if err := json.Unmarshal([]byte(request(readonly, "", 200)), &current); err != nil || current.NamespaceID != ns.ID || current.Revision != 1 || current.ManifestDigest != digest || !current.Consistent || current.Manifest == nil {
		t.Fatalf("read back: %+v err=%v", current, err)
	}
	var audits []model.AuditLog
	if err := db.Where("action = ?", "topology.apply").Find(&audits).Error; err != nil || len(audits) != 1 || !strings.HasPrefix(audits[0].Operator, auth.PrincipalKindAPIKey+":") {
		t.Fatalf("transactional API key audit: %+v %v", audits, err)
	}
	if err := db.Exec("DELETE FROM route_group_zone").Error; err != nil {
		t.Fatal(err)
	}
	request(full, body, 409)
	if result := request(readonly, "", 200); !strings.Contains(result, `"consistent":false`) {
		t.Fatalf("drift: %s", result)
	}
}

func topologyRequestBody(t *testing.T, namespaceID uint) (string, string) {
	t.Helper()
	m := topology.Manifest{
		APIVersion: topology.APIVersion, Kind: topology.Kind, Metadata: topology.Metadata{Namespace: "test", Environment: "test", Name: "test"},
		Spec: topology.Spec{
			Physical: topology.Physical{Clusters: []topology.Cluster{{Code: "test-main", Regions: []topology.Region{{Code: "test-region", Zones: []topology.Zone{{Code: "test-1", StableID: "test-1"}}}}}}},
			Virtual:  topology.Virtual{RouteGroups: []topology.RouteGroup{{Code: "test-routing", ZoneRefs: []string{"test-1"}}}},
		},
	}
	digest, err := m.CanonicalDigest()
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"namespaceId": namespaceID, "expectedRevision": 0, "expectedDigest": "", "revision": 1, "manifestDigest": digest, "sourceCommit": strings.Repeat("a", 40), "manifest": m}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	return body, digest
}
