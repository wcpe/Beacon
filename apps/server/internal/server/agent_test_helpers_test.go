//go:build integration

package server_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/runtime"
)

// activateAgent 注册并确认一台 agent（pending → active），返回后其 server 行已建、可调数据面上报端点。
func activateAgent(t *testing.T, ts *integrationTestServer, token, identityID, serverID string) {
	t.Helper()
	code, _ := doAgentJSON(t, http.MethodPost, ts.URL+"/beacon/v2/agent/register",
		map[string]string{"X-Beacon-Token": token}, map[string]any{
			"identityId": identityID, "serverId": serverID, "kind": "backend", "bootId": "boot-1",
		})
	if code != http.StatusAccepted {
		t.Fatalf("注册 %s 应 202 pending，实际 %d", serverID, code)
	}
	approveAgentIdentityForTest(t, ts, identityID, serverID)
}

// registerOnline 经 agent 注册端点写一个在线实例到内存注册表（供在线校验命中）。
func registerOnline(t *testing.T, baseURL, ns, serverID, group string) {
	t.Helper()
	code, _ := doJSON(t, http.MethodPost, baseURL+"/beacon/v1/agent/register", map[string]any{
		"namespace": ns, "serverId": serverID, "role": "bukkit", "group": group, "address": "10.0.0.7:25565",
	})
	if code != http.StatusOK {
		t.Fatalf("注册实例 %s 应 200，实际 %d", serverID, code)
	}
}

// registerOnlineInstance 在集成测试服务器的运行态注册表登记一台在线实例。
// online 的真源是运行态注册表（online / degraded），active 身份只代表已接入、不代表进程还活着。
func registerOnlineInstance(t *testing.T, ts *integrationTestServer, namespaceCode, serverID string) {
	t.Helper()
	if _, err := ts.registry.Register(&runtime.Instance{Namespace: namespaceCode, ServerID: serverID, Role: "bukkit"}, time.Minute, time.Now().UTC()); err != nil {
		t.Fatalf("登记 %s 在线实例失败: %v", serverID, err)
	}
}
