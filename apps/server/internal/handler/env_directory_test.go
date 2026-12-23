package handler

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 超过一百个同名展示项；信任更新时间相同，翻页必须由主键稳定定序。
func TestResourceDirectoryPaginationAndMappingHTTP(t *testing.T) {
	db, _, h := newV2HandlerTestService(t)
	e := NewEnvHandler(service.NewEnvService(db, repository.NewEnvRepository(db), repository.NewNamespaceRepository(db), repository.NewAuditLogRepository(db)))
	var spaces []model.Namespace
	var groups []model.Env
	var trusts []model.NamespaceTrust
	now := time.Now().UTC()
	for id := uint(1); id <= 105; id++ {
		spaces = append(spaces, model.Namespace{ID: id, Code: fmt.Sprintf("ns-%03d", id), Name: "同名空间"})
		groups = append(groups, model.Env{ID: id, Code: fmt.Sprintf("env-%03d", id), Name: "同名环境"})
		if id > 1 {
			trusts = append(trusts, model.NamespaceTrust{ID: id, FromNamespaceID: 1, ToNamespaceID: id, Status: model.NamespaceTrustStatusActive, Capability: model.NamespaceTrustCapabilityMessage, GrantedAt: now, UpdatedAt: now})
		}
	}
	spaces[103].Lifecycle, spaces[104].Lifecycle = model.NamespaceLifecycleArchived, model.NamespaceLifecycleTombstoned
	spaces[102].Name = "仅此一项_百分%"
	for _, rows := range []any{&spaces, &groups, &trusts, &[]model.EnvNamespace{{EnvID: 101, NamespaceID: 103}, {EnvID: 1, NamespaceID: 102}, {EnvID: 2, NamespaceID: 105}}} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	list := func(fn http.HandlerFunc, path string, total, n, first int) map[string]any {
		t.Helper()
		status, body := invokeJSON(fn, http.MethodGet, path, "", nil)
		items, ok := body["items"].([]any)
		if status != http.StatusOK || !ok || len(items) != n || body["total"] != float64(total) {
			t.Fatalf("%s 实际状态=%d 条数=%d 总数=%v", path, status, len(items), body["total"])
		}
		if n == 0 {
			return nil
		}
		row := items[0].(map[string]any)
		if row["id"] != float64(first) {
			t.Fatalf("%s 首项错误：%v", path, row)
		}
		return row
	}
	list(e.List, "/envs", 105, 105, 1)
	list(h.ListNamespaces, "/namespaces", 104, 104, 1)
	list(h.ListNamespaceTrusts, "/namespace-trusts", 104, 104, 105)
	list(e.List, "/envs?page=2&pageSize=100", 105, 5, 101)
	list(h.ListNamespaces, "/namespaces?page=2&pageSize=100", 104, 4, 101)
	list(h.ListNamespaceTrusts, "/namespace-trusts?fromNamespaceId=1&capability=message&page=2&pageSize=100", 104, 4, 5)
	list(h.ListNamespaceTrusts, "/namespace-trusts?namespaceId=101&toNamespaceId=102", 0, 0, 0)
	list(h.ListNamespaces, "/namespaces?keyword=%25", 1, 1, 103)
	list(h.ListNamespaces, "/namespaces?keyword=_", 1, 1, 103)
	list(h.ListNamespaces, "/namespaces?lifecycleStatus=archived", 1, 1, 104)
	list(h.ListNamespaces, "/namespaces?id=105", 0, 0, 0)
	list(h.ListNamespaces, "/namespaces?id=105&lifecycleStatus=all", 1, 1, 105)
	list(h.ListNamespaces, "/namespaces?occupiedByOtherThan=1", 1, 1, 103)
	entry := list(h.ListNamespaces, "/namespaces?envId=101&id=103", 1, 1, 103)
	if entry["envName"] != "同名环境" || entry["incomingTrustCount"] != float64(1) || entry["outgoingTrustCount"] != float64(0) {
		t.Fatalf("统计或归属错误：%v", entry)
	}
	env := list(e.List, "/envs?id=101", 1, 1, 101)
	ref := env["namespaces"].([]any)[0].(map[string]any)
	if ref["code"] != spaces[102].Code || ref["displayName"] != spaces[102].Name {
		t.Fatalf("跨页映射摘要缺失：%v", ref)
	}
	stale := list(e.List, "/envs?id=2", 1, 1, 2)["namespaces"].([]any)[0].(map[string]any)
	if stale["code"] != "" || stale["id"] != float64(105) {
		t.Fatalf("失效映射应可移除，但不是可用身份：%v", stale)
	}
	for _, query := range []string{"envId=0", "id=", "id=1&id=2", "envId=1&unassigned=true", "occupiedByOtherThan=1&envId=2", "occupiedByOtherThan=1&unassigned=true", "page=-1", "page=9223372036854775807", "lifecycleStatus=bad"} {
		if code, _ := invokeJSON(h.ListNamespaces, http.MethodGet, "/namespaces?"+query, "", nil); code != http.StatusBadRequest {
			t.Fatalf("无效查询 %s 应拒绝，实际 %d", query, code)
		}
	}
	put := func(body map[string]any, want int) {
		t.Helper()
		status, result := invokeJSONWithParam(e.SetNamespaces, http.MethodPut, "/envs/101/namespaces", "", body, "id", "101")
		if status != want {
			t.Fatalf("映射响应应为 %d，实际 %d：%v", want, status, result)
		}
	}
	put(map[string]any{}, http.StatusBadRequest)
	put(map[string]any{"namespaceIds": []uint{}}, http.StatusOK)
	put(map[string]any{"namespaceIds": []uint{103}, "expectedVersion": env["mappingVersion"]}, http.StatusConflict)
	list(h.ListNamespaces, "/namespaces?envId=101", 0, 0, 0)
}

func TestNamespaceUpdateReturnsDirectoryProjection(t *testing.T) {
	db, _, h := newV2HandlerTestService(t)
	space := &model.Namespace{Code: "stable", Name: "原名", AccessTokenHash: "不属于响应的内部字段"}
	if err := db.Create(space).Error; err != nil {
		t.Fatal(err)
	}
	group := &model.Env{Code: "env", Name: "分组"}
	cluster := &model.BCCluster{NamespaceID: space.ID, Code: "cluster"}
	for _, row := range []any{group, cluster, &model.Namespace{ID: 2, Code: "from"}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []any{
		&model.EnvNamespace{EnvID: group.ID, NamespaceID: space.ID},
		&model.Server{NamespaceID: space.ID, ServerID: "a", Kind: model.ServerKindProxy, BCClusterID: &cluster.ID},
		&model.NamespaceTrust{FromNamespaceID: 2, ToNamespaceID: space.ID, Capability: "message", Status: "active", GrantedAt: time.Now().UTC()},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	code, body := invokeJSONWithParam(h.UpdateNamespace, http.MethodPatch, "/admin/v2/namespaces/1", "", map[string]any{"displayName": "新名", "description": "已更新"}, "id", fmt.Sprint(space.ID))
	for _, key := range []string{"AccessTokenHash", "accessTokenHash", "accessToken", "ID"} {
		if _, found := body[key]; found {
			t.Fatalf("空间更新响应不能包含 %s", key)
		}
	}
	if code != http.StatusOK || body["displayName"] != "新名" || body["name"] != space.Code || body["code"] != space.Code || body["description"] != "已更新" || body["envName"] != group.Name {
		t.Fatalf("更新响应须复用目录展示契约：%d %v", code, body)
	}
	for _, key := range []string{"id", "envId", "serverCount", "bcClusterCount", "activeTrustCount", "incomingTrustCount"} {
		if body[key] != float64(1) {
			t.Fatalf("字段 %s 不能丢失或清零：%v", key, body)
		}
	}
}
