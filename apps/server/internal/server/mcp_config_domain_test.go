package server

import (
	"strconv"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPConfigDomainFilesList(t *testing.T) {
	f, _ := newConfigCenterFixture(t, false)
	for i, ns := range []uint{f.nsID, f.devNSID, f.nsID} {
		_, err := f.registry.management.ConfigCenter.CreateFile(service.CreateConfigFileRequest{
			NamespaceID: ns, Name: "file-" + strconv.Itoa(i), Format: "yaml", Description: "不得返回",
		}, "测试", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	srv := f.server(t)
	const name = "beacon.config.files.list"
	env := strconv.Itoa(int(f.envID))
	for _, args := range []map[string]any{{}, {"envId": env, "namespaceId": strconv.Itoa(int(f.devNSID))}} {
		if !mustCallMCPTool(t, srv, name, args).IsError {
			t.Fatalf("缺少范围或跨空间应拒绝：%v", args)
		}
	}
	out := mcpStructuredMap(t, mustCallMCPTool(t, srv, name, map[string]any{"namespaceId": strconv.Itoa(int(f.nsID)), "envId": env, "pageSize": 1, "page": 2}))
	items := mcpItems(t, out)
	if len(items) != 1 || out["total"] != float64(2) || items[0]["namespaceId"] != float64(f.nsID) {
		t.Fatalf("列表必须先按空间筛选再分页：%v", out)
	}
	assertExactKeys(t, "配置文件摘要", items[0], "id", "namespaceId", "name", "format", "contributingLayerCount", "updatedAt")
	many := make([]model.ConfigFile, 101)
	for i := range many {
		many[i] = model.ConfigFile{NamespaceID: f.nsID, Name: "page-" + strconv.Itoa(i), Format: "yaml"}
	}
	if err := f.db.Create(&many).Error; err != nil {
		t.Fatal(err)
	}
	bounded := configSDK(t, f, srv, name, map[string]any{"keyword": "page-", "pageSize": 9999})
	if bounded["total"] != float64(101) || len(mcpItems(t, bounded)) != 100 {
		t.Fatalf("大页应裁至一百行：%v", bounded["total"])
	}
}

func TestMCPConfigDomainServerRef(t *testing.T) {
	f, _ := newConfigCenterFixture(t, false)
	for _, server := range []model.Server{
		{ID: 1001, ServerID: "lobby", NamespaceID: f.nsID, Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive},
		{ID: 1002, ServerID: "1001", NamespaceID: f.nsID, Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive},
		{ID: 1003, ServerID: "lobby", NamespaceID: f.devNSID, Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive},
		{ID: 1004, ServerID: "archived", NamespaceID: f.nsID, Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived},
	} {
		if err := f.db.Create(&server).Error; err != nil {
			t.Fatal(err)
		}
	}
	srv := f.server(t)
	const name = "beacon.config.files.list"
	for _, ref := range []string{"1001", "1003", "archived"} {
		configRejected(t, srv, name, map[string]any{"namespaceId": strconv.FormatUint(uint64(f.nsID), 10), "serverRef": ref})
	}
	if out := configSDK(t, f, srv, name, map[string]any{"serverRef": "lobby"}); out["total"] != float64(0) {
		t.Fatal("同名异空间应按目标空间解析")
	}
}
