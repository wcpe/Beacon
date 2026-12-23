package service

import (
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

func TestMCPOperationsUpdateCancelRequest(t *testing.T) {
	_, db := newTestSettingsService(t)
	svc := NewUpdateService(&fakeUpdateCore{}, &fakeSettingsReader{})
	svc.SetApprovalService(NewApprovalService(db, repository.NewApprovalRequestRepository(db), repository.NewAuditLogRepository(db), authz.NewApprovalRegistry()))
	p := auth.MCPPrincipal("cancel-test", "取消请求", model.MCPClientProfileAutomation)
	calls := 0
	svc.applyCancel = func() { calls++ }
	if ok, err := svc.RequestMCPCancel(auth.MCPPrincipal("reader", "只读", model.MCPClientProfileObserver)); ok || err == nil || calls != 0 {
		t.Fatal("只读主体不得取消")
	}
	if ok, err := svc.RequestMCPCancel(p); !ok || err != nil || calls != 1 {
		t.Fatalf("有进行中任务时应发出取消请求：%v，%v", ok, err)
	}
	var entries []model.AuditLog
	if err := db.Find(&entries).Error; err != nil || len(entries) != 1 || entries[0].Action != model.ActionSystemUpdateCancelRequest || entries[0].Operator != p.AuditRef() {
		t.Fatalf("必须单独记录当前取消申请人，不能误报实际已取消：%v，%v", entries, err)
	}
	if err := db.Migrator().DropTable(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.RequestMCPCancel(p); ok || err == nil || calls != 1 {
		t.Fatal("审计写入失败时不得执行取消")
	}
}
