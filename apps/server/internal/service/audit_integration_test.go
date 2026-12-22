//go:build integration

package service_test

import (
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// TestAuditList 集成验证：审计按 action/targetType/operator 过滤、分页、时间倒序。
func TestAuditList(t *testing.T) {
	db := testDB(t)
	ar := repository.NewAuditLogRepository(db)
	audit := service.NewAuditService(ar)

	now := time.Now().UTC()
	rows := []model.AuditLog{
		{NamespaceCode: "prod", Operator: "carol", Action: model.ActionZoneAssign, TargetType: model.TargetTypeZone, TargetRef: "area1/zoneA", Result: model.ResultOK, CreatedAt: now},
		{NamespaceCode: "prod", Operator: "bob", Action: model.ActionServerArchive, TargetType: model.TargetTypeServer, TargetRef: "s1", Result: model.ResultOK, CreatedAt: now.Add(-time.Minute)},
		{NamespaceCode: "prod", Operator: "alice", Action: model.ActionNamespaceCreate, TargetType: model.TargetTypeNamespace, TargetRef: "prod", Result: model.ResultOK, CreatedAt: now.Add(-2 * time.Minute)},
	}
	for _, row := range rows {
		if err := ar.Create(&row); err != nil {
			t.Fatalf("写入审计失败: %v", err)
		}
	}

	all, total, err := audit.List(repository.AuditFilter{Namespace: "prod"})
	if err != nil || total != 3 {
		t.Fatalf("全量审计应 3 条，实际 total=%d err=%v", total, err)
	}
	if all[0].Action != model.ActionZoneAssign {
		t.Fatalf("时间倒序首条应为 zone.assign，实际 %s", all[0].Action)
	}
	if _, n, _ := audit.List(repository.AuditFilter{Action: model.ActionServerArchive}); n != 1 {
		t.Fatalf("server.archive 审计应 1 条，实际 %d", n)
	}
	if _, n, _ := audit.List(repository.AuditFilter{Operator: "bob"}); n != 1 {
		t.Fatalf("operator=bob 审计应 1 条，实际 %d", n)
	}
	if _, n, _ := audit.List(repository.AuditFilter{Operator: "bob", Action: model.ActionServerArchive}); n != 1 {
		t.Fatalf("operator=bob & server.archive 应 1 条，实际 %d", n)
	}
	if _, n, _ := audit.List(repository.AuditFilter{TargetType: model.TargetTypeZone}); n != 1 {
		t.Fatalf("zone 类型审计应 1 条，实际 %d", n)
	}
	page1, pTotal, _ := audit.List(repository.AuditFilter{Namespace: "prod", Page: 1, Size: 1})
	if len(page1) != 1 || pTotal != total {
		t.Fatalf("分页 size=1 应返回 1 条且 total=%d，实际 len=%d total=%d", total, len(page1), pTotal)
	}
}
