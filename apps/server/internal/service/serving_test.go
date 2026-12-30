package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

const (
	servingRun       = "11111111-1111-4111-8111-111111111111"
	servingNextRun   = "22222222-2222-4222-8222-222222222222"
	servingOperation = "33333333-3333-4333-8333-333333333333"
	servingOther     = "44444444-4444-4444-8444-444444444444"
)

type servingTest struct {
	t        *testing.T
	db       *gorm.DB
	registry *runtime.Registry
	id       agentauth.Identity
	boot     string
	cmd      ServingCommand
	target   ServingReport
	now      time.Time
	control  *ServingService
}

func newServingTest(t *testing.T) *servingTest {
	t.Helper()
	db := topologyApplyDB(t)
	if err := db.AutoMigrate(&model.ServingFence{}, &model.ServingOperation{}, &model.ServerDrain{}, &model.ServerTag{}, &model.LobbyCluster{}, &model.SharedPool{}); err != nil {
		t.Fatal(err)
	}
	id := agentauth.Identity{NamespaceID: 1, Namespace: "prod", ServerID: "old-1", IdentityID: "55555555-5555-4555-8555-555555555555", Kind: model.ServerKindBackend}
	f := &servingTest{t: t, db: db, registry: runtime.NewRegistry(), id: id, boot: "boot-a", now: time.Now().Add(-2 * time.Second)}
	f.cmd = ServingCommand{Namespace: id.Namespace, ServerID: id.ServerID, Reason: "验证发布排空", ExpectedRunID: servingRun, OperationID: servingOperation}
	f.target = ServingReport{RunID: servingRun, Ready: true}
	if err := db.Create(&model.AgentIdentity{NamespaceID: 1, ServerID: model.NullableServerID(id.ServerID), IdentityID: id.IdentityID, Kind: id.Kind, BootID: f.boot, Status: model.AgentIdentityStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	f.newControl()
	f.attach()
	return f
}

func (f *servingTest) newControl() {
	f.t.Helper()
	svc, err := NewServingService(f.db, f.registry)
	if err != nil {
		f.t.Fatal(err)
	}
	svc.now = func() time.Time { return f.now }
	f.control = svc
}

func (f *servingTest) attach() {
	f.t.Helper()
	_, err := f.registry.Register(&runtime.Instance{Namespace: f.id.Namespace, ServerID: f.id.ServerID, Role: "bukkit",
		AttachmentBoot: f.boot, AttachmentIdentity: f.id.IdentityID}, time.Minute, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *servingTest) send() ServingReply {
	f.t.Helper()
	f.target.Sequence++
	reply, err := f.control.Report(f.t.Context(), f.id, f.boot, f.target)
	if err != nil {
		f.t.Fatal(err)
	}
	return reply
}

func (f *servingTest) want(state string) ServingStatus {
	f.t.Helper()
	view, err := f.control.Status(f.t.Context(), f.id.Namespace, f.id.ServerID)
	if err != nil || view.State != state || view.SafeToStop != (state == servingDrained) || view.Fresh != (state != servingUnknown) {
		f.t.Fatalf("预期 %s，实际 %+v，错误 %v", state, view, err)
	}
	return view
}

func (f *servingTest) change(resume, success bool) {
	f.t.Helper()
	_, err := f.control.ChangeDrain(f.t.Context(), f.cmd, resume, "api_key:one", "")
	if (err == nil) != success || err != nil && !errors.Is(err, errServingConflict) {
		f.t.Fatalf("恢复=%t，预期成功=%t，实际 %v", resume, success, err)
	}
}

func (f *servingTest) players(count int) {
	f.t.Helper()
	if err := f.registry.ReportObserved(f.id.Namespace, f.id.ServerID, nil, runtime.MetricsObservation{ConfirmedPlayerBoot: f.boot, PlayerCount: count}); err != nil {
		f.t.Fatal(err)
	}
	f.now = time.Now()
}

func TestServingRequiresFreshScopedConfirmation(t *testing.T) {
	f := newServingTest(t)
	f.want(servingUnknown)
	f.change(false, false)
	f.target.Ready = false
	f.send()
	f.want(servingWarming)
	f.change(false, false)
	f.target.Ready = true
	f.send()
	f.want(servingOpen)
	f.change(false, true)
	f.change(false, true)
	f.want(servingDraining)
	f.target.AdmissionsClosed = true
	f.target.OperationID = servingOther
	if reply := f.send(); !reply.Draining || reply.OperationID != servingOperation {
		t.Fatal("不能信任过时的操作号")
	}
	f.want(servingDraining)
	f.target.OperationID = servingOperation
	f.send()
	f.want(servingDraining)
	f.players(1)
	f.want(servingDraining)
	f.players(0)
	f.want(servingDrained)
	for _, field := range []*int{&f.target.ActiveRooms, &f.target.Reservations, &f.target.PendingWrites, &f.target.Players} {
		for _, busy := range []int{1, -1} {
			*field = busy
			f.send()
			f.want(servingDraining)
		}
		*field = 0
	}
	f.target.Ready = false
	f.send()
	f.want(servingDraining)
	f.target.Ready = true
	f.send()
	f.want(servingDrained)
	f.now = f.now.Add(11 * time.Second)
	f.want(servingUnknown)
	f.change(true, false)
	f.send()
	f.want(servingDraining)
	if _, err := f.control.Report(t.Context(), f.id, f.boot, f.target); !errors.Is(err, errServingConflict) {
		t.Fatal("旧帧不能续期", err)
	}
	f.registry.Offline(f.id.Namespace, f.id.ServerID)
	f.want(servingUnknown)
}

func TestServingOperationOwnershipAndRestart(t *testing.T) {
	f := newServingTest(t)
	f.send()
	f.change(false, true)
	f.target.OperationID = servingOperation
	f.target.AdmissionsClosed = true
	f.send()
	f.players(0)
	f.want(servingDrained)
	if _, err := f.control.ChangeDrain(t.Context(), f.cmd, true, "api_key:other", ""); !errors.Is(err, errServingConflict) {
		t.Fatal("其他密钥不能解除排空", err)
	}
	f.cmd.OperationID = servingOther
	f.change(false, false)
	f.change(true, false)
	f.cmd.OperationID = servingOperation
	f.newControl()
	f.want(servingUnknown)
	if f.control.AdmissionReason(f.id.NamespaceID, f.id.ServerID) == "" {
		t.Fatal("控制面重启后首帧前不可开门")
	}
	if _, err := f.control.Report(t.Context(), f.id, f.boot, f.target); !errors.Is(err, errServingConflict) {
		t.Fatal("重启后仍要拒绝旧帧", err)
	}
	f.target.RunID = servingNextRun
	f.target.Sequence = 0
	if _, err := f.control.Report(t.Context(), f.id, f.boot, ServingReport{RunID: servingNextRun, Sequence: 1}); !errors.Is(err, errServingConflict) {
		t.Fatal("同一进程不能更换运行代", err)
	}
	f.boot = "boot-b"
	if err := f.db.Model(&model.AgentIdentity{}).Where("identity_id=?", f.id.IdentityID).Update("boot_id", f.boot).Error; err != nil {
		t.Fatal(err)
	}
	f.attach()
	f.target.OperationID = ""
	f.target.AdmissionsClosed = false
	if ack := f.send(); !ack.Draining || ack.OperationID != servingOperation {
		t.Fatal("新进程必须继承未完成的排空")
	}
	f.want(servingDraining)
	f.change(true, false)
	f.cmd.ExpectedRunID = servingNextRun
	f.change(true, false)
	f.target.OperationID = servingOperation
	f.target.AdmissionsClosed = true
	f.send()
	f.want(servingDraining)
	f.players(0)
	f.want(servingDrained)
	f.change(true, true)
	f.change(true, true)
	f.want(servingWarming)
	f.target.OperationID = ""
	f.target.AdmissionsClosed = false
	f.send()
	f.want(servingOpen)
	f.change(false, false)
	var audits int64
	if err := f.db.Model(&model.AuditLog{}).Where("action=?", model.ActionServerSetDraining).Count(&audits).Error; err != nil || audits != 2 {
		t.Fatalf("幂等请求不能重复执行，审计数 %d，错误 %v", audits, err)
	}
}

// 恢复请求只撤销数据库排空意图，必须等待新的 Agent 回执后才能重新开放。
func TestServingResumeRequiresFreshReportBeforeServing(t *testing.T) {
	f := newServingTest(t)
	f.send()
	f.change(false, true)
	f.target.AdmissionsClosed = true
	f.target.OperationID = servingOperation
	f.send()
	f.players(0)
	f.want(servingDrained)

	f.change(true, true)
	if view := f.want(servingWarming); view.Draining {
		t.Fatal("恢复后的旧内存帧不能继续证明排空已生效")
	}
	if view := f.control.AdmissionReason(f.id.NamespaceID, f.id.ServerID); view == "" {
		t.Fatal("恢复后在新回执到达前仍必须拒绝新准入")
	}

	f.target.AdmissionsClosed = false
	f.target.OperationID = ""
	f.send()
	f.want(servingOpen)
}

func TestServingRejectsManualDrainAndAllowsCancel(t *testing.T) {
	f := newServingTest(t)
	f.send()
	legacy := repository.NewServerDrainRepository(f.db)
	if _, err := legacy.Upsert(f.id.Namespace, f.id.ServerID, "维护"); err != nil {
		t.Fatal(err)
	}
	f.change(false, false)
	if err := f.db.Where("namespace_code=?", f.id.Namespace).Delete(&model.ServerDrain{}).Error; err != nil {
		t.Fatal(err)
	}
	v2 := NewV2ControlPlaneService(f.db)
	v2.SetRuntimeRegistry(f.registry)
	params := SetServerDrainingParams{NamespaceID: f.id.NamespaceID, ServerID: f.id.ServerID, Draining: true, Reason: "人工维护"}
	if _, err := v2.SetServerDraining(params); err != nil {
		t.Fatal(err)
	}
	if cmd := f.send(); !cmd.Draining || cmd.OperationID != "" {
		t.Fatal("手动维护标记不能当成发布操作")
	}
	f.change(false, false)
	f.change(true, false)
	if err := f.db.Model(&model.Server{}).Where("server_id=?", f.id.ServerID).Update("draining", false).Error; err != nil {
		t.Fatal(err)
	}
	f.send()
	f.change(false, true)
	if _, err := v2.SetServerDraining(params); !errors.Is(err, errServingConflict) {
		t.Fatal("不能接管发布操作", err)
	}
	f.change(true, true)
	f.want(servingWarming)
	f.send()
	f.want(servingOpen)
}

func TestServingEligibilityUsesOnlyFreshReports(t *testing.T) {
	f := newServingTest(t)
	views := healthview.NewStore()
	views.SetAdmission(f.control.AdmissionReason)
	row := backendView(f.id.ServerID, "area-1", 100, 0, 20)
	views.ReplaceAll([]healthview.View{row})
	schedule := newSchedServiceForTest(views, 1)
	check := func(expected bool) {
		t.Helper()
		candidate := len(schedule.Candidates(f.id).Zones) == 1
		decision, err := schedule.Decide(f.id, "area-1", "", "")
		if err != nil || candidate != expected || decision.Chosen() != expected {
			t.Fatalf("候选和决策应一致，预期可接流 %t，实际 %+v %v", expected, decision, err)
		}
	}
	check(true)
	f.target.Ready = false
	f.send()
	check(false)
	f.target.Ready = true
	f.send()
	check(true)
	f.now = f.now.Add(11 * time.Second)
	check(false)
	f.send()
	check(true)
	f.attach()
	check(false)
	f.send()
	check(true)
	f.change(false, true)
	check(false)
	if f.control.AdmissionReason(2, f.id.ServerID) != "" {
		t.Fatal("排空不得影响其他空间同名节点")
	}
}

func TestServingDrainRetainsTopologyConsistency(t *testing.T) {
	f := newServingTest(t)
	topology := NewTopologyApplyService(f.db)
	m := topologyApplyManifest()
	digest, err := m.CanonicalDigest()
	if err != nil {
		t.Fatal(err)
	}
	p := ApplyTopologyParams{NamespaceID: 1, Revision: 1, SourceCommit: strings.Repeat("a", 40), ManifestDigest: digest, Manifest: m}
	if _, err := topology.Apply(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	f.id.ServerID = m.Spec.Servers[1].ServerID
	f.cmd.ServerID = f.id.ServerID
	if err := f.db.Model(&model.AgentIdentity{}).Where("identity_id=?", f.id.IdentityID).Update("server_id", f.id.ServerID).Error; err != nil {
		t.Fatal(err)
	}
	f.attach()
	f.send()
	f.change(false, true)
	if view, err := topology.Current(t.Context(), f.id.Namespace); err != nil || !view.Consistent {
		t.Fatalf("本次排空属于临时运维而非拓扑漂移 %v", err)
	}
	p.ExpectedDigest = digest
	p.ExpectedRevision = 1
	p.Revision = 2
	p.SourceCommit = strings.Repeat("b", 40)
	if _, err := topology.Apply(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if v := f.want(servingDraining); v.OperationID != servingOperation {
		t.Fatal("拓扑写入不能覆盖发布占用")
	}
	if err := f.db.Model(&model.ServingOperation{}).Where("operation_id=?", servingOperation).Update("resumed_run_id", servingRun).Error; err != nil {
		t.Fatal(err)
	}
	if view, err := topology.Current(t.Context(), f.id.Namespace); err != nil || view.Consistent {
		t.Fatal("失效的排空记录不可掩盖配置漂移", err)
	}
}

func TestServingFailClosedOnWriteFailure(t *testing.T) {
	f := newServingTest(t)
	f.send()
	if err := f.db.Migrator().DropTable(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.control.ChangeDrain(t.Context(), f.cmd, false, "api_key:one", ""); err == nil {
		t.Fatal("缺失审计时必须回滚操作")
	}
	f.want(servingOpen)
	if op, err := repository.NewServingRepository(f.db).Operation(f.cmd.OperationID); err != nil || op != nil {
		t.Fatal("排空所有权也必须一起回滚", err)
	}
}

func TestServingConcurrentDrainSingleOwner(t *testing.T) {
	f := newServingTest(t)
	f.send()
	ctx := t.Context()
	start := make(chan struct{})
	type result struct {
		operation string
		err       error
	}
	results := make(chan result, 2)
	for _, op := range []string{servingOperation, servingOther} {
		p := f.cmd
		p.OperationID = op
		go func() {
			<-start
			_, err := f.control.ChangeDrain(ctx, p, false, "api_key:controller", "")
			results <- result{operation: p.OperationID, err: err}
		}()
	}
	close(start)
	winner := ""
	for range 2 {
		out := <-results
		switch {
		case out.err == nil:
			if winner != "" {
				t.Fatal("并发排空不允许两个操作同时成功")
			}
			winner = out.operation
		case !errors.Is(out.err, errServingConflict):
			t.Fatal(out.err)
		}
	}
	if winner == "" || f.want(servingDraining).OperationID != winner {
		t.Fatal("成功操作必须持有排空权")
	}
}

func TestServingManualMaintenanceCannotBeReleasedByController(t *testing.T) {
	f := newServingTest(t)
	f.send()
	f.change(false, true)
	f.target.OperationID = servingOperation
	f.target.AdmissionsClosed = true
	f.send()
	f.players(0)
	f.want(servingDrained)
	if _, err := repository.NewServerDrainRepository(f.db).Upsert(f.id.Namespace, f.id.ServerID, "保留维护"); err != nil {
		t.Fatal(err)
	}
	f.want(servingDraining)
	f.change(true, false)
}
