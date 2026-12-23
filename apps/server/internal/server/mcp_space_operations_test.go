package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPSpaceNamespacesTrustAndLifecycle(t *testing.T) {
	f := newSpaceMCPFixture(t)
	created := f.ok(t, "metadata.namespaces.create", map[string]any{"code": "test", "displayName": "测试"})
	if created["requiresTokenIssuance"] != true {
		t.Fatal("旧版创建必须告知人工签发令牌")
	}
	f.deny(t, "metadata.namespaces.create", map[string]any{"code": "test"})
	ns := fmt.Sprint(created["id"])
	f.ok(t, "metadata.namespaces.update", map[string]any{"namespaceId": ns, "displayName": "新名称", "code": "test"})
	f.deny(t, "metadata.namespaces.update", map[string]any{"namespaceId": ns, "code": "not-test", "displayName": "改错"})
	if got := f.ok(t, "metadata.namespaces.list", map[string]any{"keyword": "新名称", "pageSize": 1}); got["total"] != float64(1) || !strings.Contains(fmt.Sprint(got), "test") {
		t.Fatal(got)
	}
	f.deny(t, "metadata.namespaces.list", map[string]any{"envId": f.env, "namespaceId": f.dev})
	f.deny(t, "trust.namespace.list", map[string]any{"status": "unknown"})
	if got := f.ok(t, "trust.namespace.list", map[string]any{"envId": f.env, "toNamespaceId": f.devNSID, "status": "active"}); got["total"] != float64(1) {
		t.Fatal(got)
	}
	f.deny(t, "trust.namespace.revoke", map[string]any{"id": f.relation.ID, "reason": ""})
	f.ok(t, "trust.namespace.revoke", map[string]any{"id": f.relation.ID, "reason": "暂停互通"})
	if got := f.ok(t, "trust.namespace.list", map[string]any{"status": "revoked", "namespaceId": f.dev}); got["total"] != float64(1) {
		t.Fatal(got)
	}
	for _, action := range []string{"archive", "restore", "permanent-delete"} {
		if action == "restore" {
			if err := f.db.Model(&model.Namespace{}).Where("id = ?", f.nsID).Update("lifecycle", model.NamespaceLifecycleArchived).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Model(&model.Server{}).Where("id = ?", f.first.ID).Update("lifecycle", model.ServerLifecycleArchived).Error; err != nil {
				t.Fatal(err)
			}
		}
		f.ok(t, "lifecycle.namespace.impact", map[string]any{"namespaceId": f.prod, "action": action})
		f.ok(t, "lifecycle.server.impact", map[string]any{"namespaceId": f.prod, "serverRowId": f.first.ID, "action": action})
	}
	f.deny(t, "metadata.namespaces.update", map[string]any{"namespaceId": f.prod, "displayName": "已归档"})
	f.deny(t, "lifecycle.namespace.impact", map[string]any{"namespaceId": f.dev, "envId": f.env, "action": "archive"})
	f.deny(t, "lifecycle.server.impact", map[string]any{"namespaceId": f.prod, "serverRowId": f.second.ID, "action": "archive"})
	f.deny(t, "topology.server.enable-draining", map[string]any{"namespaceId": f.prod, "serverId": "same", "reason": "已归档"})
}

func TestMCPSpaceScopeAndPools(t *testing.T) {
	f := newSpaceMCPFixture(t)
	for _, target := range []struct {
		name string
		id   uint
	}{{"lobby-clusters", f.lobby.ID}, {"shared-pools", f.pool.ID}} {
		prefix := "topology." + target.name
		got := f.ok(t, prefix+".list", map[string]any{"envId": f.env, "pageSize": 1})
		if got["total"] != float64(1) || strings.Contains(fmt.Sprint(got), "dev") {
			t.Fatal(got)
		}
		f.deny(t, prefix+".list", map[string]any{"envId": f.env, "namespaceId": f.dev})
		f.ok(t, prefix+".get", map[string]any{"id": target.id, "namespaceId": f.prod, "memberPageSize": 1})
		f.deny(t, prefix+".get", map[string]any{"id": target.id, "namespaceId": f.dev})
	}
}

func TestMCPSpaceCompositeTargetsAndDraining(t *testing.T) {
	f := newSpaceMCPFixture(t)
	f.deny(t, "topology.server.update", map[string]any{"namespaceId": f.dev, "serverRowId": f.first.ID, "displayName": "不能串服"})
	f.ok(t, "topology.server.update", map[string]any{"namespaceId": f.dev, "serverRowId": f.second.ID, "displayName": "开发服"})
	f.deny(t, "topology.server.tags.set", map[string]any{"namespaceId": f.dev, "serverId": "same", "tags": map[string]string{}})
	f.ok(t, "topology.server.tags.set", map[string]any{"namespaceId": f.dev, "serverId": "same", "tags": map[string]string{"tier": "db"}})
	var tag model.ServerTag
	if err := f.db.First(&tag).Error; err != nil || tag.ServerPK != f.second.ID {
		t.Fatalf("标签不能误写同名服：%v %v", tag, err)
	}
	f.deny(t, "topology.server.tags.delete", map[string]any{"namespaceId": f.dev, "serverId": "same", "key": " "})
	f.ok(t, "topology.server.tags.delete", map[string]any{"namespaceId": f.dev, "serverId": "same", "key": "tier"})
	var count int64
	if err := f.db.Model(&model.ServerTag{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("标签未删除：%d %v", count, err)
	}
	f.deny(t, "topology.server.enable-draining", map[string]any{"namespaceId": f.dev, "serverId": "same", "reason": ""})
	f.ok(t, "topology.server.enable-draining", map[string]any{"namespaceId": f.dev, "serverId": "same", "reason": "维护"})
	f.deny(t, "topology.server.disable-draining", map[string]any{"serverId": "same", "reason": "不可歧义", "idempotencyKey": "ambiguous-disable"})
	var a, b model.Server
	if err := f.db.First(&a, f.first.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&b, f.second.ID).Error; err != nil {
		t.Fatal(err)
	}
	if a.Draining || !b.Draining || b.DisplayName != "开发服" {
		t.Fatalf("排空或改名作用于错误目标：%+v %+v", a, b)
	}
	args := map[string]any{"namespaceId": f.dev, "serverId": "same", "reason": "维护完成", "idempotencyKey": "disable-second"}
	ticket := f.ok(t, "topology.server.disable-draining", args)
	if replay := f.ok(t, "topology.server.disable-draining", args); replay["approvalRequestId"] != ticket["approvalRequestId"] {
		t.Fatal("同键重放不应创建多张审批单")
	}
	f.approve(t, ticket)
	var reloaded model.Server
	if err := f.db.First(&reloaded, f.second.ID).Error; err != nil || reloaded.Draining {
		t.Fatalf("取消排空必须在审批后执行于冻结目标：%v %v", reloaded, err)
	}
}

func (f *spaceMCPFixture) approve(t *testing.T, ticket map[string]any) {
	t.Helper()
	if _, err := f.registry.approvals.Approve(ticket["approvalRequestId"].(string), auth.HumanPrincipal("reviewer"), "已核对"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); err != nil {
		t.Fatal(err)
	}
}

func TestMCPSpacePlacementAndTargetDrift(t *testing.T) {
	f := newSpaceMCPFixture(t)
	args := map[string]any{"serverId": "same", "targetKind": service.LobbyPlacementKind, "targetId": f.lobby.ID, "reason": "迁入大厅", "idempotencyKey": "move-prod"}
	f.deny(t, "topology.server.transfer-placement", args)
	args["namespaceId"] = f.dev
	f.deny(t, "topology.server.transfer-placement", args)
	if _, err := f.registry.v2.RequestLobbyMemberAssignments(service.AssignServersParams{ServerIDs: []uint{f.first.ID, f.second.ID}, TargetID: f.lobby.ID, Operator: f.principal.AuditRef(), Reason: "混合批次"}, f.principal, "mixed"); err == nil {
		t.Fatal("混合命名空间不应允许创建首张迁移单")
	}
	var count int64
	if err := f.db.Model(&model.ApprovalRequest{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("拒绝路径不能留下审批：%d %v", count, err)
	}
	f.seed(t, &model.AgentIdentity{NamespaceID: f.nsID, ServerID: "same", Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusActive, IdentityID: "12345678-1234-4123-8123-123456789abd"})
	args["namespaceId"] = f.prod
	f.approve(t, f.ok(t, "topology.server.transfer-placement", args))
	var moved model.Server
	if err := f.db.First(&moved, f.first.ID).Error; err != nil || moved.LobbyClusterID == nil || *moved.LobbyClusterID != f.lobby.ID {
		t.Fatalf("迁入大厅后应保留正确目标：%v %v", moved, err)
	}
	args["targetKind"], args["targetId"], args["idempotencyKey"] = service.SharedPoolPlacementKind, f.pool.ID, "move-shared"
	f.approve(t, f.ok(t, "topology.server.transfer-placement", args))
	var shared model.Server
	if err := f.db.First(&shared, f.first.ID).Error; err != nil || shared.SharedPoolID == nil || *shared.SharedPoolID != f.pool.ID {
		t.Fatalf("迁入共享池后应保留正确目标：%v %v", shared, err)
	}
	f.ok(t, "topology.server.enable-draining", map[string]any{"namespaceId": f.prod, "serverId": "same", "reason": "维护"})
	ticket := f.ok(t, "topology.server.disable-draining", map[string]any{"namespaceId": f.prod, "serverId": "same", "reason": "完成", "idempotencyKey": "drift"})
	if err := f.db.Model(&model.Server{}).Where("id = ?", f.first.ID).Update("shared_pool_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	f.approve(t, ticket)
	var changed model.Server
	if err := f.db.First(&changed, f.first.ID).Error; err != nil || !changed.Draining {
		t.Fatalf("审批后归属漂移不能取消排空：%v %v", changed, err)
	}
}

func TestMCPSpaceSchedulingAndSync(t *testing.T) {
	f := newSpaceMCPFixture(t)
	clusterID := uint(1)
	proxy := &model.Server{NamespaceID: f.nsID, ServerID: "proxy", Kind: model.ServerKindProxy, BCClusterID: &clusterID}
	f.seed(t, proxy, &model.AgentIdentity{NamespaceID: f.nsID, ServerID: "proxy", Kind: model.ServerKindProxy, Status: model.AgentIdentityStatusActive, IdentityID: "12345678-1234-4123-8123-123456789abc"})
	for _, id := range []string{"proxy", "same"} {
		if _, err := f.runtime.Register(&runtime.Instance{Namespace: "prod", ServerID: id, Role: "bukkit", Address: "192.0.2.1:25565", ResolvedZone: "zone-a"}, time.Minute, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	f.deny(t, "topology.server.resync-directory", map[string]any{"namespaceId": f.dev, "serverRowId": proxy.ID})
	result := f.ok(t, "topology.server.resync-directory", map[string]any{"namespaceId": f.prod, "serverRowId": proxy.ID})
	if result["accepted"] != true || result["commandId"] == nil || result["namespaceId"] != float64(f.nsID) || result["serverId"] != proxy.ServerID || result["status"] != model.CommandStatusPending {
		t.Fatal(result)
	}
	f.deny(t, "topology.namespace.resync-directory", map[string]any{"namespaceId": f.prod})
	if err := f.db.Model(&model.AgentCommand{}).Where("id = ?", result["commandId"]).Update("status", "succeeded").Error; err != nil {
		t.Fatal(err)
	}
	if got := f.ok(t, "topology.namespace.resync-directory", map[string]any{"namespaceId": f.prod}); got["accepted"] != float64(1) {
		t.Fatal(got)
	}
	f.deny(t, "scheduling.placement.get", map[string]any{"namespaceId": f.dev, "envId": f.env, "zone": "zone-a"})
	if got := f.ok(t, "scheduling.placement.get", map[string]any{"namespaceId": f.prod, "zone": "zone-a", "pageSize": 1}); got["total"] != float64(2) || len(got["candidates"].([]any)) != 1 {
		t.Fatalf("推荐顺序分页必须返回全量计数：%v", got)
	}
	f.deny(t, "scheduling.drains.set", map[string]any{"namespaceId": f.dev, "envId": f.env, "serverId": "same", "reason": "错误归属"})
	if got := f.ok(t, "scheduling.drains.set", map[string]any{"namespaceId": f.prod, "serverId": "same", "reason": "不可返回正文"}); got["namespace"] != "prod" || got["serverId"] != "same" || got["drained"] != true {
		t.Fatal(got)
	}
	if got := f.ok(t, "scheduling.drains.list", map[string]any{"namespaceId": f.dev}); got["total"] != float64(0) {
		t.Fatalf("跨空间同名服务器不能读到排空记录：%v", got)
	}
	if got := f.ok(t, "scheduling.placement.get", map[string]any{"namespaceId": f.prod, "zone": "zone-a"}); got["total"] != float64(1) || strings.Contains(fmt.Sprint(got), "same") {
		t.Fatalf("旧版调度必须剔除排空实例：%v", got)
	}
	f.deny(t, "scheduling.drains.list", map[string]any{"namespaceId": "0"})
	if got := f.ok(t, "scheduling.drains.list", map[string]any{"namespaceId": f.prod}); got["total"] != float64(1) {
		t.Fatal(got)
	}
	f.deny(t, "scheduling.drains.remove", map[string]any{"namespaceId": f.dev, "serverId": "same", "reason": "未排空", "idempotencyKey": "mismatched"})
	ticket := f.ok(t, "scheduling.drains.remove", map[string]any{"namespaceId": f.prod, "serverId": "same", "reason": "维护完成", "idempotencyKey": "undrain-legacy"})
	if ticket["status"] != model.ApprovalStatusPending || ticket["approvalRequestId"] == nil {
		t.Fatalf("受理时只能返回审批票据：%v", ticket)
	}
	f.approve(t, ticket)
	if got := f.ok(t, "scheduling.drains.list", map[string]any{"namespaceId": f.prod}); got["total"] != float64(0) {
		t.Fatal(got)
	}
	for action, want := range map[string]int64{
		model.ActionSchedulingDrain:            1,
		model.ActionSchedulingUndrain:          1,
		model.ActionInstanceBCDirectoryResync:  2,
		model.ActionNamespaceBCDirectoryResync: 1,
	} {
		var count int64
		err := f.db.Model(&model.AuditLog{}).Where("action = ? AND operator = ? AND namespace_code = ?", action, f.principal.AuditRef(), "prod").Count(&count).Error
		if err != nil || count != want {
			t.Fatalf("%s 预期原主体和空间专项审计 %d 条，实际 %d：%v", action, want, count, err)
		}
	}
}
