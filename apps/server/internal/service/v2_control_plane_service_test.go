package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/dbtext"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
)

type v2ControlPlaneTestService struct{ *V2ControlPlaneService }

func (s *v2ControlPlaneTestService) ApproveAgentIdentity(id string, p ApproveAgentIdentityParams) (*model.AgentIdentity, error) {
	return s.applyApproveAgentIdentity(id, p)
}

func (s *v2ControlPlaneTestService) EnableAgentIdentity(id string, p IdentityTransitionParams) (*model.AgentIdentity, error) {
	return s.applyTransitionIdentity(id, []string{model.AgentIdentityStatusDisabled}, model.AgentIdentityStatusActive, model.ActionIdentityEnabled, p)
}

func (s *v2ControlPlaneTestService) AllowAgentIdentityReapply(id string, p IdentityTransitionParams) (*model.AgentIdentity, error) {
	return s.applyTransitionIdentity(id, []string{model.AgentIdentityStatusRejected}, model.AgentIdentityStatusExpired, model.ActionIdentityReapplyAllowed, p)
}

func (s *v2ControlPlaneTestService) UnbindAgentIdentity(id string, p IdentityTransitionParams) (*model.AgentIdentity, error) {
	return s.applyTransitionIdentity(id, []string{model.AgentIdentityStatusActive, model.AgentIdentityStatusDisabled, model.AgentIdentityStatusConflict}, model.AgentIdentityStatusUnbound, model.ActionIdentityUnbound, p)
}

func (s *v2ControlPlaneTestService) ResolveAgentIdentityConflict(id string, p ResolveConflictParams) (*model.AgentIdentity, error) {
	return s.applyResolveAgentIdentityConflict(id, p)
}

func (s *v2ControlPlaneTestService) GrantNamespaceTrust(p GrantNamespaceTrustParams) (*NamespaceTrustView, error) {
	return s.applyGrantNamespaceTrust(p)
}
func (s *v2ControlPlaneTestService) AssignServers(p AssignServersParams) ([]model.Server, error) {
	return s.applyAssignServers(p)
}
func (s *v2ControlPlaneTestService) RezoneServers(p RezoneServersParams) ([]AssignmentResult, error) {
	return s.applyRezoneServers(p)
}
func (s *v2ControlPlaneTestService) SetServerDraining(p SetServerDrainingParams) (*ServerView, error) {
	return s.applySetServerDraining(p)
}
func (s *v2ControlPlaneTestService) SetServerDefaultEntry(p SetServerDefaultEntryParams) (*ServerView, error) {
	return s.applySetServerDefaultEntry(p)
}
func (s *v2ControlPlaneTestService) TransferServerPlacement(p ServerPlacementTransferParams) (*ServerPlacementTransferView, error) {
	return s.applyTransferServerPlacement(p)
}

func newV2ControlPlaneTestService(t *testing.T) (*gorm.DB, *v2ControlPlaneTestService) {
	t.Helper()
	dsn := "file:" + url.QueryEscape(t.Name()) + "?mode=memory&cache=shared"
	dbtext.RegisterSQLite()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Namespace{},
		&model.NamespaceTrust{},
		&model.Env{},
		&model.EnvNamespace{},
		&model.BCCluster{},
		&model.Region{},
		&model.Zone{},
		&model.LobbyCluster{},
		&model.SharedPool{},
		&model.Server{}, &model.ServerTag{},
		&model.AgentIdentity{},
		&model.AgentEndpoint{},
		&model.AuditLog{},
	); err != nil {
		t.Fatalf("迁移 v2 表失败: %v", err)
	}
	svc := &v2ControlPlaneTestService{V2ControlPlaneService: NewV2ControlPlaneService(db)}
	return db, svc
}

func TestV2DangerousPublicMutatorsFailClosed(t *testing.T) {
	_, testSvc := newV2ControlPlaneTestService(t)
	svc := testSvc.V2ControlPlaneService
	checks := []struct {
		name string
		call func() error
	}{
		{"确认身份", func() error { _, err := svc.ApproveAgentIdentity("id", ApproveAgentIdentityParams{}); return err }},
		{"启用身份", func() error { _, err := svc.EnableAgentIdentity("id", IdentityTransitionParams{}); return err }},
		{"恢复重新申请", func() error { _, err := svc.AllowAgentIdentityReapply("id", IdentityTransitionParams{}); return err }},
		{"解绑身份", func() error { _, err := svc.UnbindAgentIdentity("id", IdentityTransitionParams{}); return err }},
		{"解决冲突", func() error { _, err := svc.ResolveAgentIdentityConflict("id", ResolveConflictParams{}); return err }},
		{"授予信任", func() error { _, err := svc.GrantNamespaceTrust(GrantNamespaceTrustParams{}); return err }},
		{"分配服务器", func() error { _, err := svc.AssignServers(AssignServersParams{}); return err }},
		{"换区服务器", func() error { _, err := svc.RezoneServers(RezoneServersParams{}); return err }},
		{"默认入口", func() error { _, err := svc.SetServerDefaultEntry(SetServerDefaultEntryParams{}); return err }},
		{"迁移大厅成员", func() error { _, err := svc.TransferServerPlacement(ServerPlacementTransferParams{}); return err }},
		{"关闭排空", func() error { _, err := svc.SetServerDraining(SetServerDrainingParams{}); return err }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if err := check.call(); !errors.Is(err, apperr.ErrForbidden) {
				t.Fatalf("公开危险入口必须拒绝，实际 %v", err)
			}
		})
	}
}

func TestV2AgentRegisterApproveCreatesUnassignedServer(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{
		Name: "prod", Description: "生产环境", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}

	reg, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "11111111-1111-4111-8111-111111111111",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
		AgentVersion: "0.21.0", Addr: "10.0.0.1:25565",
	})
	if err != nil {
		t.Fatalf("首次注册失败: %v", err)
	}
	if reg.Status != model.AgentIdentityStatusPending {
		t.Fatalf("首次注册应进入 pending，实际 %s", reg.Status)
	}

	ident, err := svc.ApproveAgentIdentity("11111111-1111-4111-8111-111111111111", ApproveAgentIdentityParams{
		Operator: "admin", ServerID: "lobby-1",
	})
	if err != nil {
		t.Fatalf("确认身份失败: %v", err)
	}
	if ident.Status != model.AgentIdentityStatusActive || ident.BoundAt == nil {
		t.Fatalf("确认后应为 active 且写 boundAt，实际 %+v", ident)
	}

	var server model.Server
	if err := db.Where("namespace_id = ? AND server_id = ?", ns.ID, "lobby-1").First(&server).Error; err != nil {
		t.Fatalf("确认后应创建 server 行: %v", err)
	}
	if server.ZoneID != nil || server.BCClusterID != nil || server.IsDefaultEntry {
		t.Fatalf("首次确认后的 server 应保持未分配，实际 %+v", server)
	}
}

// approveFR203Identity 以真实强类型审批契约分配 serverId。
func approveFR203Identity(t *testing.T, svc *v2ControlPlaneTestService, identityID, serverID string) (*model.AgentIdentity, error) {
	t.Helper()
	return svc.ApproveAgentIdentity(identityID, ApproveAgentIdentityParams{Operator: "admin", ServerID: serverID})
}

func TestFR203NewIdentityWithoutServerIDEntersPending(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	identityID := "20300000-0000-4000-8000-000000000001"

	registration, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-pending",
	})
	if err != nil {
		t.Fatalf("新身份无 serverId 注册应进入 pending，实际失败: %v", err)
	}
	if registration.Status != model.AgentIdentityStatusPending {
		t.Fatalf("新身份无 serverId 应为 pending，实际 %s", registration.Status)
	}

	var row struct {
		ServerID *string `gorm:"column:server_id"`
	}
	if err := db.Model(&model.AgentIdentity{}).Select("server_id").Where("identity_id = ?", identityID).Scan(&row).Error; err != nil {
		t.Fatalf("读取待确认身份失败: %v", err)
	}
	if row.ServerID != nil {
		t.Fatalf("pending 身份的 serverId 应为 NULL，实际 %q", *row.ServerID)
	}
}

func TestFR203ApproveRequiresExplicitServerIDAndCommitsBindingAtomically(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	identityID := "20300000-0000-4000-8000-000000000002"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, ServerID: "legacy-pending-203",
		Kind: model.ServerKindBackend, BootID: "boot-approve",
	}); err != nil {
		t.Fatalf("新身份注册失败: %v", err)
	}

	if _, err := svc.ApproveAgentIdentity(identityID, ApproveAgentIdentityParams{Operator: "admin"}); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("即使 pending 行有旧 serverId，未显式分配 serverId 的审批也应被拒绝，实际 %v", err)
	}
	var pending model.AgentIdentity
	if err := db.Where("identity_id = ?", identityID).First(&pending).Error; err != nil {
		t.Fatalf("读取待确认身份失败: %v", err)
	}
	if pending.Status != model.AgentIdentityStatusPending || pending.ServerID != "legacy-pending-203" {
		t.Fatalf("失败审批不得改变 pending 绑定，实际 %+v", pending)
	}
	var serverCount int64
	if err := db.Model(&model.Server{}).Where("namespace_id = ?", ns.ID).Count(&serverCount).Error; err != nil {
		t.Fatalf("统计 server 失败: %v", err)
	}
	if serverCount != 0 {
		t.Fatalf("失败审批不得创建 server 行，实际 %d", serverCount)
	}

	identity, err := approveFR203Identity(t, svc, identityID, "lobby-203")
	if err != nil {
		t.Fatalf("显式分配 serverId 的审批应成功: %v", err)
	}
	if identity.Status != model.AgentIdentityStatusActive || identity.ServerID != "lobby-203" || identity.BoundAt == nil {
		t.Fatalf("审批成功后应原子写入 active 绑定，实际 %+v", identity)
	}
	var server model.Server
	if err := db.Where("namespace_id = ? AND server_id = ?", ns.ID, "lobby-203").First(&server).Error; err != nil {
		t.Fatalf("审批成功后应创建权威 server 行: %v", err)
	}
	var auditCount int64
	if err := db.Model(&model.AuditLog{}).Where("action = ? AND target_ref = ?", model.ActionIdentityApproved, identityID).Count(&auditCount).Error; err != nil {
		t.Fatalf("统计审批审计失败: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("审批成功后应在同一事务写一条审批审计，实际 %d", auditCount)
	}
}

func TestFR203ExistingIdentityAutoKeepsBindingAndMismatchesFailClosed(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	_, prodToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 prod namespace 失败: %v", err)
	}
	_, otherToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "other", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 other namespace 失败: %v", err)
	}
	identityID := "20300000-0000-4000-8000-000000000003"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: prodToken, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-first",
	}); err != nil {
		t.Fatalf("首次注册失败: %v", err)
	}
	if _, err := approveFR203Identity(t, svc, identityID, "legacy-203"); err != nil {
		t.Fatalf("首次审批失败: %v", err)
	}

	registration, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: prodToken, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-upgrade",
	})
	if err != nil {
		t.Fatalf("既有匹配身份应自动保持 active，实际失败: %v", err)
	}
	if registration.Status != model.AgentIdentityStatusActive || registration.ServerID == nil || *registration.ServerID != "legacy-203" {
		t.Fatalf("既有匹配身份应沿用权威绑定，实际 %+v", registration)
	}

	if err := db.Model(&model.AgentIdentity{}).Where("identity_id = ?", identityID).Update("server_id", nil).Error; err != nil {
		t.Fatalf("构造缺 serverId 的活跃脏数据失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: prodToken, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-invalid-active",
	}); !errors.Is(err, apperr.ErrIdentityBindingMismatch) {
		t.Fatalf("活跃身份缺 serverId 必须 fail-closed，实际 %v", err)
	}
	if _, err := svc.AuthenticateAgentReport(prodToken, identityID, "", ""); !errors.Is(err, apperr.ErrAgentNotConfirmed) {
		t.Fatalf("活跃身份缺 serverId 的数据面必须 fail-closed，实际 %v", err)
	}

	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: prodToken, IdentityID: identityID, Kind: model.ServerKindProxy, BootID: "boot-kind-mismatch",
	}); !errors.Is(err, apperr.ErrIdentityBindingMismatch) {
		t.Fatalf("角色不匹配必须 fail-closed，实际 %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: otherToken, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-namespace-mismatch",
	}); !errors.Is(err, apperr.ErrIdentityBindingMismatch) {
		t.Fatalf("token namespace 不匹配必须 fail-closed，实际 %v", err)
	}
}

func TestFR203ActiveBindingSnapshotUsesAuthority(t *testing.T) {
	_, svc, token, identityID, boundAt := arrangeFR203BindingSnapshot(t)

	poll, err := svc.GetAgentRegistrationV2(token, identityID)
	if err != nil {
		t.Fatalf("轮询身份状态失败: %v", err)
	}
	if poll.BoundAt == nil || !poll.BoundAt.Equal(boundAt) || poll.BindingFingerprint == nil {
		t.Fatalf("active 轮询必须返回权威绑定快照，实际 %+v", poll)
	}
	expected := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{
		"beacon-binding-v1", identityID, "prod", "lobby-binding", model.ServerKindBackend,
		boundAt.Format(time.RFC3339Nano),
	}, "\n"))))
	if *poll.BindingFingerprint != expected {
		t.Fatalf("绑定指纹必须使用稳定权威字段摘要，期望 %s，实际 %s", expected, *poll.BindingFingerprint)
	}
}

func TestFR203DisabledAndReregisteredBindingSnapshotsUseAuthority(t *testing.T) {
	db, svc, token, identityID, boundAt := arrangeFR203BindingSnapshot(t)
	expected := agentBindingFingerprint(identityID, "prod", "lobby-binding", model.ServerKindBackend, boundAt)

	if err := db.Model(&model.AgentIdentity{}).Where("identity_id = ?", identityID).
		Update("status", model.AgentIdentityStatusDisabled).Error; err != nil {
		t.Fatalf("构造 disabled 身份失败: %v", err)
	}
	disabled, err := svc.GetAgentRegistrationV2(token, identityID)
	if err != nil {
		t.Fatalf("disabled 身份轮询失败: %v", err)
	}
	if disabled.BoundAt == nil || disabled.BindingFingerprint == nil ||
		!disabled.BoundAt.Equal(boundAt) || *disabled.BindingFingerprint != expected {
		t.Fatalf("disabled 身份也必须返回原有权威绑定快照，实际 %+v", disabled)
	}
	disabledRegistration, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-binding-disabled",
	})
	if err != nil {
		t.Fatalf("disabled 身份重注册失败: %v", err)
	}
	if disabledRegistration.BoundAt == nil || disabledRegistration.BindingFingerprint == nil ||
		!disabledRegistration.BoundAt.Equal(boundAt) || *disabledRegistration.BindingFingerprint != expected {
		t.Fatalf("disabled 注册也必须返回原有权威绑定快照，实际 %+v", disabledRegistration)
	}
	if err := db.Model(&model.AgentIdentity{}).Where("identity_id = ?", identityID).
		Update("status", model.AgentIdentityStatusActive).Error; err != nil {
		t.Fatalf("恢复 active 身份失败: %v", err)
	}
	registration, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-binding-reregister",
	})
	if err != nil {
		t.Fatalf("active 身份重注册失败: %v", err)
	}
	if registration.BoundAt == nil || registration.BindingFingerprint == nil ||
		!registration.BoundAt.Equal(boundAt) || *registration.BindingFingerprint != expected {
		t.Fatalf("active 重注册必须返回同一绑定快照，实际 %+v", registration)
	}
}

func TestFR203BindingSnapshotFailsClosedWhenBoundAtMissing(t *testing.T) {
	db, svc, token, identityID, _ := arrangeFR203BindingSnapshot(t)

	if err := db.Model(&model.AgentIdentity{}).Where("identity_id = ?", identityID).Update("bound_at", nil).Error; err != nil {
		t.Fatalf("构造缺 boundAt 的 active 脏数据失败: %v", err)
	}
	poll, err := svc.GetAgentRegistrationV2(token, identityID)
	if err != nil {
		t.Fatalf("缺 boundAt 身份轮询失败: %v", err)
	}
	if poll.BoundAt != nil || poll.BindingFingerprint != nil {
		t.Fatalf("active 身份缺任一绑定事实时不得伪造快照，实际 %+v", poll)
	}
	registration, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-binding-incomplete",
	})
	if err != nil {
		t.Fatalf("缺 boundAt 身份重注册失败: %v", err)
	}
	if registration.BoundAt != nil || registration.BindingFingerprint != nil {
		t.Fatalf("注册响应缺任一绑定事实时不得生成本地快照，实际 %+v", registration)
	}
}

func arrangeFR203BindingSnapshot(t *testing.T) (*gorm.DB, *v2ControlPlaneTestService, string, string, time.Time) {
	t.Helper()
	db, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	identityID := "20300000-0000-4000-8000-000000000004"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-binding",
	}); err != nil {
		t.Fatalf("创建待确认身份失败: %v", err)
	}
	if _, err := approveFR203Identity(t, svc, identityID, "lobby-binding"); err != nil {
		t.Fatalf("审批身份失败: %v", err)
	}
	boundAt := time.Date(2026, time.July, 28, 9, 30, 0, 123456789, time.UTC)
	if err := db.Model(&model.AgentIdentity{}).Where("identity_id = ?", identityID).Update("bound_at", boundAt).Error; err != nil {
		t.Fatalf("写入固定权威 boundAt 失败: %v", err)
	}
	return db, svc, token, identityID, boundAt
}

func TestV2NamespaceIsolationAllowsSameServerIDInDifferentNamespaces(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	_, prodToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 prod 失败: %v", err)
	}
	_, testToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "test", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 test 失败: %v", err)
	}

	_, err = svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: prodToken, IdentityID: "22222222-2222-4222-8222-222222222222",
		ServerID: "shared-1", Kind: model.ServerKindBackend, BootID: "boot-prod",
	})
	if err != nil {
		t.Fatalf("prod 注册失败: %v", err)
	}
	_, err = svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: testToken, IdentityID: "33333333-3333-4333-8333-333333333333",
		ServerID: "shared-1", Kind: model.ServerKindBackend, BootID: "boot-test",
	})
	if err != nil {
		t.Fatalf("不同 namespace 应允许同名 serverId，实际失败: %v", err)
	}
}

func TestV2SameNamespacePendingServerIDConflict(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "12121212-1212-4212-8212-121212121212",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
	}); err != nil {
		t.Fatalf("首次 pending 注册失败: %v", err)
	}
	_, err = svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "13131313-1313-4313-8313-131313131313",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-b",
	})
	if !errors.Is(err, apperr.ErrServerIDPendingElsewhere) {
		t.Fatalf("同 namespace/serverId 的第二个 pending 应被拒绝，实际 %v", err)
	}
}

func TestV2ActiveIdentityAuthenticatesLegacyDataPlane(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	identityID := "14141414-1414-4414-8414-141414141414"
	bootID := "boot-a"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID,
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: bootID,
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if err := svc.AuthenticateAgentV2(token, identityID, bootID); !errors.Is(err, apperr.ErrUnauthorized) {
		t.Fatalf("pending 身份不应通过 legacy 数据面鉴权，实际 %v", err)
	}
	if _, err := svc.ApproveAgentIdentity(identityID, ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-1"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	if err := svc.AuthenticateAgentV2(token, identityID, bootID); err != nil {
		t.Fatalf("active 身份应通过 legacy 数据面鉴权: %v", err)
	}
	if err := svc.AuthenticateAgentV2(token, identityID, "boot-b"); !errors.Is(err, apperr.ErrAgentStaleReregister) {
		t.Fatalf("bootId 不匹配应判陈旧 404 促重注册，实际 %v", err)
	}
}

func TestV2NamespaceTrustGrantRevokeUpdatesAllowedCheck(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	prod, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 prod 失败: %v", err)
	}
	test, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "test", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 test 失败: %v", err)
	}

	trust, err := svc.GrantNamespaceTrust(GrantNamespaceTrustParams{
		FromNamespaceID: prod.ID, ToNamespaceID: test.ID,
		Capability: model.NamespaceTrustCapabilitySchedule,
		Note:       "联调调度", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("授予信任失败: %v", err)
	}
	if !svc.NamespaceTrustAllowed(prod.ID, test.ID, model.NamespaceTrustCapabilitySchedule) {
		t.Fatalf("授予后 schedule 信任应立即生效")
	}
	if svc.NamespaceTrustAllowed(test.ID, prod.ID, model.NamespaceTrustCapabilitySchedule) {
		t.Fatalf("信任关系必须保持单向")
	}

	if err := svc.RevokeNamespaceTrust(trust.ID, "演练结束", "admin"); err != nil {
		t.Fatalf("收回信任失败: %v", err)
	}
	if svc.NamespaceTrustAllowed(prod.ID, test.ID, model.NamespaceTrustCapabilitySchedule) {
		t.Fatalf("收回后新请求应立即失去信任")
	}
}

func TestV2ServerAssignmentRequiresUnassignedServer(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "44444444-4444-4444-8444-444444444444",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("44444444-4444-4444-8444-444444444444", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-1"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-a", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r1", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zoneA, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-a", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区 A 失败: %v", err)
	}
	zoneB, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-b", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区 B 失败: %v", err)
	}

	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{1}, TargetKind: model.AssignmentTargetZone, TargetID: zoneA.ID,
		IsDefaultEntry: true, Reason: "首次分配", Operator: "admin",
	}); err != nil {
		t.Fatalf("首次分配应成功: %v", err)
	}

	_, err = svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{1}, TargetKind: model.AssignmentTargetZone, TargetID: zoneB.ID,
		Reason: "直接改派", Operator: "admin",
	})
	if !errors.Is(err, apperr.ErrRezoneRequired) {
		t.Fatalf("已分配 server 直接改派应返回 rezone_required，实际 %v", err)
	}
}

// TestV2ServerUnassignViaTargetNull target 零值（对应 API target:null）解除分配并清空默认入口。
func TestV2ServerUnassignViaTargetNull(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "55555555-5555-4555-8555-555555555555",
		ServerID: "lobby-u", Kind: model.ServerKindBackend, BootID: "boot-u",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("55555555-5555-4555-8555-555555555555", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-u"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-u", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r-u", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-u", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{1}, TargetKind: model.AssignmentTargetZone, TargetID: zone.ID,
		IsDefaultEntry: true, Reason: "首次分配", Operator: "admin",
	}); err != nil {
		t.Fatalf("首次分配应成功: %v", err)
	}
	var lobby model.LobbyCluster
	if err := db.Where("namespace_id = ?", ns.ID).First(&lobby).Error; err != nil {
		t.Fatalf("读取大厅集群失败: %v", err)
	}
	if err := db.Model(&model.Server{}).Where("id = ?", 1).Update("lobby_cluster_id", lobby.ID).Error; err != nil {
		t.Fatalf("构造历史双挂数据失败: %v", err)
	}
	// 解除分配：TargetKind/TargetID 零值
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{1}, Reason: "下线维护", Operator: "admin",
	}); err != nil {
		t.Fatalf("target 零值解除分配应成功: %v", err)
	}
	var server model.Server
	if err := db.First(&server, 1).Error; err != nil {
		t.Fatalf("读 server 失败: %v", err)
	}
	if server.ZoneID != nil || server.BCClusterID != nil || server.LobbyClusterID != nil || server.IsDefaultEntry {
		t.Fatalf("解除分配后应清空归属与默认入口，实际 zone=%v bc=%v lobby=%v default=%v", server.ZoneID, server.BCClusterID, server.LobbyClusterID, server.IsDefaultEntry)
	}
}

// TestV2UnbindClearsServerAssignment 解绑身份时同步清空 server 区服归属。
func TestV2UnbindClearsServerAssignment(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	identityID := "66666666-6666-4666-8666-666666666666"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: identityID,
		ServerID: "lobby-ub", Kind: model.ServerKindBackend, BootID: "boot-ub",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity(identityID, ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-ub"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-ub", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r-ub", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-ub", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{1}, TargetKind: model.AssignmentTargetZone, TargetID: zone.ID,
		IsDefaultEntry: true, Reason: "首次分配", Operator: "admin",
	}); err != nil {
		t.Fatalf("首次分配应成功: %v", err)
	}
	var lobby model.LobbyCluster
	if err := db.Where("namespace_id = ?", ns.ID).First(&lobby).Error; err != nil {
		t.Fatalf("读取大厅集群失败: %v", err)
	}
	if err := db.Model(&model.Server{}).Where("id = ?", 1).Update("lobby_cluster_id", lobby.ID).Error; err != nil {
		t.Fatalf("构造历史双挂数据失败: %v", err)
	}
	if _, err := svc.UnbindAgentIdentity(identityID, IdentityTransitionParams{Reason: "退役", Operator: "admin"}); err != nil {
		t.Fatalf("解绑应成功: %v", err)
	}
	var server model.Server
	if err := db.First(&server, 1).Error; err != nil {
		t.Fatalf("读 server 失败: %v", err)
	}
	if server.ZoneID != nil || server.BCClusterID != nil || server.LobbyClusterID != nil || server.IsDefaultEntry {
		t.Fatalf("解绑后应清空全部归属，实际 zone=%v bc=%v lobby=%v default=%v", server.ZoneID, server.BCClusterID, server.LobbyClusterID, server.IsDefaultEntry)
	}
	var ident model.AgentIdentity
	if err := db.Where("identity_id = ?", identityID).First(&ident).Error; err != nil {
		t.Fatalf("读 identity 失败: %v", err)
	}
	if ident.Status != model.AgentIdentityStatusUnbound {
		t.Fatalf("身份状态应为 unbound，实际 %s", ident.Status)
	}
}

// TestFR215ListServersLifecycleFilter 锁定 server 列表默认 active、显式 archived/all 过滤及非法值校验。
func TestFR215ListServersLifecycleFilter(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	active := model.Server{NamespaceID: ns.ID, ServerID: "active-server", Kind: model.ServerKindBackend}
	archived := model.Server{NamespaceID: ns.ID, ServerID: "archived-server", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived}
	if err := db.Create(&active).Error; err != nil {
		t.Fatalf("创建 active server 失败: %v", err)
	}
	if err := db.Create(&archived).Error; err != nil {
		t.Fatalf("创建 archived server 失败: %v", err)
	}
	items, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 20})
	if err != nil || total != 1 || len(items) != 1 || items[0].ServerID != active.ServerID || !items[0].EffectiveActive {
		t.Fatalf("默认列表应只返回 active，total=%d items=%+v err=%v", total, items, err)
	}
	items, total, err = svc.ListServers(ListServersParams{NamespaceID: ns.ID, LifecycleStatus: model.ServerLifecycleArchived, PageSize: 20})
	if err != nil || total != 1 || len(items) != 1 || items[0].ServerID != archived.ServerID || items[0].EffectiveActive {
		t.Fatalf("archived 列表不正确，total=%d items=%+v err=%v", total, items, err)
	}
	_, total, err = svc.ListServers(ListServersParams{NamespaceID: ns.ID, LifecycleStatus: "all", PageSize: 20})
	if err != nil || total != 2 {
		t.Fatalf("all 列表应返回两台，total=%d err=%v", total, err)
	}
	if _, _, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, LifecycleStatus: "invalid"}); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("非法 lifecycleStatus 应失败，实际 %v", err)
	}
}

// TestFR215ServerLifecycleImpactPreview 锁定 lifecycle impact 只读、有界且按 action 校验当前状态。
func TestFR215ServerLifecycleImpactPreview(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := model.Server{NamespaceID: ns.ID, ServerID: "impact-server", Kind: model.ServerKindBackend}
	if err := db.Create(&server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}
	impact, err := svc.GetServerLifecycleImpact(server.ID, "archive")
	if err != nil {
		t.Fatalf("读取 archive impact 失败: %v", err)
	}
	if impact.Action != "archive" || impact.CurrentLifecycle != model.ServerLifecycleActive || impact.TargetLifecycle != model.ServerLifecycleArchived || !impact.EffectiveActive {
		t.Fatalf("archive impact 摘要不正确: %+v", impact)
	}
	var unchanged model.Server
	if err := db.First(&unchanged, server.ID).Error; err != nil || unchanged.Lifecycle != model.ServerLifecycleActive {
		t.Fatalf("impact 预览不得改变生命周期，server=%+v err=%v", unchanged, err)
	}
	if _, err := svc.GetServerLifecycleImpact(server.ID, "invalid"); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("非法 action 应失败，实际 %v", err)
	}
	if _, err := svc.GetServerLifecycleImpact(server.ID, "restore"); !errors.Is(err, apperr.ErrServerNotArchived) {
		t.Fatalf("active server 不应预览 restore，实际 %v", err)
	}
}

// TestFR199LobbyMembershipCountsAsAssigned 锁定大厅成员也属于已分配资产，普通分配不得跨越大厅归属。
func TestFR199LobbyMembershipCountsAsAssigned(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	var lobby model.LobbyCluster
	if err := db.Where("namespace_id = ?", ns.ID).First(&lobby).Error; err != nil {
		t.Fatalf("读取大厅集群失败: %v", err)
	}
	server := model.Server{NamespaceID: ns.ID, ServerID: "lobby-only", Kind: model.ServerKindBackend, LobbyClusterID: &lobby.ID}
	if err := db.Create(&server).Error; err != nil {
		t.Fatalf("创建大厅成员 server 失败: %v", err)
	}
	assigned := true
	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Assigned: &assigned})
	if err != nil {
		t.Fatalf("查询已分配 server 失败: %v", err)
	}
	if total != 1 || len(views) != 1 || !views[0].Assigned {
		t.Fatalf("大厅成员必须计为已分配，实际 total=%d views=%+v", total, views)
	}
	if err := validateAssignableServer(&server, ns.ID, model.AssignmentTargetZone); !errors.Is(err, apperr.ErrRezoneRequired) {
		t.Fatalf("大厅成员不得走普通分配，实际 %v", err)
	}
	applyAssignment(&server, model.AssignmentTargetZone, 77, true)
	if server.LobbyClusterID != nil || server.ZoneID == nil || *server.ZoneID != 77 {
		t.Fatalf("普通归属写入必须清理大厅归属，实际 %+v", server)
	}
}

// TestFR199ServerViewProjectsNullableLobbyClusterID 锁定大厅归属在列表与单条读视图中一致投影。
func TestFR199ServerViewProjectsNullableLobbyClusterID(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	var lobby model.LobbyCluster
	if err := db.Where("namespace_id = ?", ns.ID).First(&lobby).Error; err != nil {
		t.Fatalf("读取大厅集群失败: %v", err)
	}
	lobbyServer := model.Server{NamespaceID: ns.ID, ServerID: "lobby-view", Kind: model.ServerKindBackend, LobbyClusterID: &lobby.ID}
	regularServer := model.Server{NamespaceID: ns.ID, ServerID: "regular-view", Kind: model.ServerKindBackend}
	if err := db.Create(&lobbyServer).Error; err != nil {
		t.Fatalf("创建大厅成员失败: %v", err)
	}
	if err := db.Create(&regularServer).Error; err != nil {
		t.Fatalf("创建普通服务器失败: %v", err)
	}

	items, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 20})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("读取 server 列表失败: total=%d items=%d err=%v", total, len(items), err)
	}
	views := map[string]ServerView{}
	for _, item := range items {
		views[item.ServerID] = item
	}
	if view := views[lobbyServer.ServerID]; view.LobbyClusterID == nil || *view.LobbyClusterID != lobby.ID || !view.Assigned {
		t.Fatalf("大厅成员应投影 lobbyClusterId 且 assigned=true，实际 %+v", view)
	}
	if view := views[regularServer.ServerID]; view.LobbyClusterID != nil || view.Assigned {
		t.Fatalf("普通服务器应投影 lobbyClusterId=null 且 assigned=false，实际 %+v", view)
	}

	single, err := enrichSingleServer(db, nil, lobbyServer)
	if err != nil || single.LobbyClusterID == nil || *single.LobbyClusterID != lobby.ID || !single.Assigned {
		t.Fatalf("单条富化读应与列表保持大厅归属一致，view=%+v err=%v", single, err)
	}
}

// TestFR199RezoneClearsStaleLobbyMembership 锁定历史双挂数据走既有换区链时，不能残留大厅归属。
func TestFR199RezoneClearsStaleLobbyMembership(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	from, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "from", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建源小区失败: %v", err)
	}
	to, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "to", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建目标小区失败: %v", err)
	}
	var lobby model.LobbyCluster
	if err := db.Where("namespace_id = ?", ns.ID).First(&lobby).Error; err != nil {
		t.Fatalf("读取大厅集群失败: %v", err)
	}
	server := model.Server{NamespaceID: ns.ID, ServerID: "legacy-double", Kind: model.ServerKindBackend, ZoneID: &from.ID, LobbyClusterID: &lobby.ID}
	if err := db.Create(&server).Error; err != nil {
		t.Fatalf("创建历史双挂 server 失败: %v", err)
	}
	now := time.Now().UTC()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.initRezone(tx, &server, RezoneServersParams{TargetID: to.ID, Reason: "迁移"}, model.AssignmentTargetZone, now, now.Add(time.Hour))
	}); err != nil {
		t.Fatalf("历史双挂 server 发起换区应成功，实际 %v", err)
	}
	var got model.Server
	if err := db.First(&got, server.ID).Error; err != nil {
		t.Fatalf("读取换区后的 server 失败: %v", err)
	}
	if got.ZoneID != nil || got.BCClusterID != nil || got.LobbyClusterID != nil || got.PendingZoneID == nil || *got.PendingZoneID != to.ID {
		t.Fatalf("换区必须清空全部当前归属并保留目标预填，实际 %+v", got)
	}
}

func TestV2ApproveDoesNotAssignServerDirectly(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-a", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r1", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-a", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "15151515-1515-4515-8515-151515151515",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	_, err = svc.ApproveAgentIdentity("15151515-1515-4515-8515-151515151515", ApproveAgentIdentityParams{
		Operator: "admin", ServerID: "lobby-1", TargetKind: model.AssignmentTargetZone, TargetID: &zone.ID,
	})
	if !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("P1 确认身份不应直接分配 server，实际 %v", err)
	}
}

func TestV2AuthorityCreationValidatesParents(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	if _, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: 404, Name: "bc-a", Operator: "admin"}); !errors.Is(err, apperr.ErrNamespaceNotFound) {
		t.Fatalf("不存在 namespace 不应创建 BC 集群，实际 %v", err)
	}
	if _, err := svc.CreateRegion(CreateRegionParams{BCClusterID: 404, Name: "r1", Operator: "admin"}); !errors.Is(err, apperr.ErrInstanceNotFound) {
		t.Fatalf("不存在 BC 集群不应创建大区，实际 %v", err)
	}
	if _, err := svc.CreateZone(CreateZoneParams{RegionID: 404, Name: "z-a", Operator: "admin"}); !errors.Is(err, apperr.ErrInstanceNotFound) {
		t.Fatalf("不存在大区不应创建小区，实际 %v", err)
	}
}

// TestV2AuthorityNodeDeleteGuards 空节点可删；有子节点 / 已分配服时 409。
func TestV2AuthorityNodeDeleteGuards(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-del", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r-del", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-del", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}

	// 有大区的集群不可删
	if err := svc.DeleteBCCluster(DeleteNodeParams{ID: cluster.ID, Operator: "admin"}); !errors.Is(err, apperr.ErrBCClusterHasRegions) {
		t.Fatalf("有大区的集群删除应 BC_CLUSTER_HAS_REGIONS，实际 %v", err)
	}
	// 有小区的大区不可删
	if err := svc.DeleteRegion(DeleteNodeParams{ID: region.ID, Operator: "admin"}); !errors.Is(err, apperr.ErrRegionHasZones) {
		t.Fatalf("有小区的大区删除应 REGION_HAS_ZONES，实际 %v", err)
	}

	// 注册并分配子服后小区不可删
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "d0100000-0000-4000-8000-000000000001",
		ServerID: "lobby-del", Kind: model.ServerKindBackend, BootID: "boot-del",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("d0100000-0000-4000-8000-000000000001", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-del"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	var server model.Server
	if err := db.Where("server_id = ?", "lobby-del").First(&server).Error; err != nil {
		t.Fatalf("取 server 失败: %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{server.ID}, TargetKind: model.AssignmentTargetZone, TargetID: zone.ID,
		Reason: "测删", Operator: "admin",
	}); err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	if err := svc.DeleteZone(DeleteNodeParams{ID: zone.ID, Operator: "admin"}); !errors.Is(err, apperr.ErrZoneHasServers) {
		t.Fatalf("有子服的小区删除应 ZONE_HAS_SERVERS，实际 %v", err)
	}

	// 解除分配后：小区 → 大区 → 集群 可依次删空
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{server.ID}, Reason: "解除以便删除", Operator: "admin",
	}); err != nil {
		t.Fatalf("解除分配失败: %v", err)
	}
	if err := svc.DeleteZone(DeleteNodeParams{ID: zone.ID, Operator: "admin"}); err != nil {
		t.Fatalf("空小区应可删: %v", err)
	}
	if err := svc.DeleteRegion(DeleteNodeParams{ID: region.ID, Operator: "admin"}); err != nil {
		t.Fatalf("空大区应可删: %v", err)
	}
	// 代理分配后集群不可删
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "d0100000-0000-4000-8000-000000000002",
		ServerID: "proxy-del", Kind: model.ServerKindProxy, BootID: "boot-proxy-del",
	}); err != nil {
		t.Fatalf("代理注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("d0100000-0000-4000-8000-000000000002", ApproveAgentIdentityParams{Operator: "admin", ServerID: "proxy-del"}); err != nil {
		t.Fatalf("代理确认失败: %v", err)
	}
	var proxy model.Server
	if err := db.Where("server_id = ?", "proxy-del").First(&proxy).Error; err != nil {
		t.Fatalf("取 proxy 失败: %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{proxy.ID}, TargetKind: model.AssignmentTargetBCCluster, TargetID: cluster.ID,
		Reason: "测代理删", Operator: "admin",
	}); err != nil {
		t.Fatalf("代理分配失败: %v", err)
	}
	if err := svc.DeleteBCCluster(DeleteNodeParams{ID: cluster.ID, Operator: "admin"}); !errors.Is(err, apperr.ErrBCClusterHasProxies) {
		t.Fatalf("有代理的集群删除应 BC_CLUSTER_HAS_PROXIES，实际 %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{proxy.ID}, Reason: "解除代理", Operator: "admin",
	}); err != nil {
		t.Fatalf("解除代理失败: %v", err)
	}
	if err := svc.DeleteBCCluster(DeleteNodeParams{ID: cluster.ID, Operator: "admin"}); err != nil {
		t.Fatalf("空集群应可删: %v", err)
	}
	// 不存在
	if err := svc.DeleteZone(DeleteNodeParams{ID: 404, Operator: "admin"}); !errors.Is(err, apperr.ErrZoneNotFound) {
		t.Fatalf("不存在小区应 ZONE_NOT_FOUND，实际 %v", err)
	}
}

// TestV2ZoneTreeCountsAssignedServers 分配后 zone-tree 计数与 ListServers 归属一致。
func TestV2ZoneTreeCountsAssignedServers(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-tree", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r-tree", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-tree", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "a1ee0000-0000-4000-8000-000000000001",
		ServerID: "lobby-tree", Kind: model.ServerKindBackend, BootID: "boot-tree",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("a1ee0000-0000-4000-8000-000000000001", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-tree"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	var server model.Server
	if err := db.Where("server_id = ?", "lobby-tree").First(&server).Error; err != nil {
		t.Fatalf("取 server 失败: %v", err)
	}
	if _, err := svc.AssignServers(AssignServersParams{
		ServerIDs: []uint{server.ID}, TargetKind: model.AssignmentTargetZone, TargetID: zone.ID,
		IsDefaultEntry: true, Reason: "测树计数", Operator: "admin",
	}); err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	tree, err := svc.ZoneTree(ns.ID)
	if err != nil {
		t.Fatalf("zone-tree 失败: %v", err)
	}
	if len(tree.Clusters) != 1 || tree.Clusters[0].ProxyCount != 0 {
		t.Fatalf("树应 1 集群 0 代理，实际 %+v", tree.Clusters)
	}
	if len(tree.Clusters[0].Regions) != 1 || len(tree.Clusters[0].Regions[0].Zones) != 1 {
		t.Fatalf("树应有 1 大区 1 小区，实际 %+v", tree.Clusters[0])
	}
	z := tree.Clusters[0].Regions[0].Zones[0]
	if z.ServerCount != 1 || z.DefaultEntryCount != 1 {
		t.Fatalf("分配后 serverCount/defaultEntry 应为 1，实际 %+v", z)
	}
	if tree.UnassignedCount != 0 {
		t.Fatalf("分配后 unassigned 应为 0，实际 %d", tree.UnassignedCount)
	}
	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 50})
	if err != nil || total != 1 {
		t.Fatalf("ListServers 应 1 台，total=%d err=%v", total, err)
	}
	if views[0].ZoneID == nil || *views[0].ZoneID != zone.ID || !views[0].Assigned {
		t.Fatalf("ListServers 应带 zone 且 assigned，实际 %+v", views[0])
	}
}

// TestZoneTreeUnassignedExcludesArchivedAndTombstoned 归档 / 墓碑行不计入「未分配」。
//
// 回归：归档/墓碑行即使原本未分配，也不可能再被分配；若计入 unassignedCount，
// 页面会显示 N 个未分配，但抽屉里一台也拿不到。
func TestZoneTreeUnassignedExcludesArchivedAndTombstoned(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	// 三行：一台 active 未分配（应计入）、一台 archived、一台 tombstoned（都不该计入）
	rows := []model.Server{
		{NamespaceID: ns.ID, ServerID: "live-unassigned", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive},
		{NamespaceID: ns.ID, ServerID: "old-archived", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived},
		{NamespaceID: ns.ID, ServerID: "old-tombstoned", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleTombstoned},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("建 server 失败: %v", err)
		}
	}

	tree, err := svc.ZoneTree(ns.ID)
	if err != nil {
		t.Fatalf("zone-tree 失败: %v", err)
	}
	if tree.UnassignedCount != 1 {
		t.Fatalf("未分配应只含 active 那台（1），实际 %d", tree.UnassignedCount)
	}

	// 与列表口径对齐：ListServers 默认也不返回归档行
	_, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 50})
	if err != nil {
		t.Fatalf("ListServers 失败: %v", err)
	}
	if total != 1 {
		t.Fatalf("ListServers 默认应只 1 台 active，实际 %d", total)
	}
}

// TestListServersAssignedCountsSharedPool 只属共享池的服务器算「已分配」。
//
// 回归：FR-281 把归属扩成四选一（zone / bc_cluster / lobby_cluster / shared_pool），
// Assigned 过滤若漏掉 shared_pool_id，共享池成员会被误判成未分配。
// TestZoneTreeKeepsArchivedMembersInNodeCounts 归档成员仍计入节点占用计数。
//
// archive 保留归属供 restore 还原，DeleteZone/DeleteCluster 后端也按全部 lifecycle
// 把这些行算作占用；若树计数只按 active，前端会把非空节点误显示为可删除。
func TestZoneTreeKeepsArchivedMembersInNodeCounts(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc-archive", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建集群失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "r-archive", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "z-archive", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	if err := db.Create(&model.Server{
		NamespaceID: ns.ID, ServerID: "archived-member", Kind: model.ServerKindBackend,
		Lifecycle: model.ServerLifecycleArchived, ZoneID: &zone.ID,
	}).Error; err != nil {
		t.Fatalf("建归档 server 失败: %v", err)
	}

	tree, err := svc.ZoneTree(ns.ID)
	if err != nil {
		t.Fatalf("zone-tree 失败: %v", err)
	}
	if len(tree.Clusters) != 1 || len(tree.Clusters[0].Regions) != 1 || len(tree.Clusters[0].Regions[0].Zones) != 1 {
		t.Fatalf("树结构缺失，实际 %+v", tree.Clusters)
	}
	if got := tree.Clusters[0].Regions[0].Zones[0].ServerCount; got != 1 {
		t.Fatalf("归档成员仍应计入小区占用（1），实际 %d", got)
	}
	if tree.UnassignedCount != 0 {
		t.Fatalf("已分配归档成员不应计入未分配，实际 %d", tree.UnassignedCount)
	}
}

func TestListServersAssignedCountsSharedPool(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	poolID := uint(7)
	row := model.Server{
		NamespaceID: ns.ID, ServerID: "pool-only", Kind: model.ServerKindBackend,
		Lifecycle: model.ServerLifecycleActive, SharedPoolID: &poolID,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("建 server 失败: %v", err)
	}

	assigned := true
	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Assigned: &assigned, PageSize: 50})
	if err != nil {
		t.Fatalf("ListServers 失败: %v", err)
	}
	if total != 1 || len(views) != 1 || !views[0].Assigned {
		t.Fatalf("共享池成员应算已分配，total=%d views=%+v", total, views)
	}

	unassigned := false
	_, total, err = svc.ListServers(ListServersParams{NamespaceID: ns.ID, Assigned: &unassigned, PageSize: 50})
	if err != nil {
		t.Fatalf("ListServers 失败: %v", err)
	}
	if total != 0 {
		t.Fatalf("共享池成员不应出现在未分配里，实际 %d", total)
	}

	zoneID := uint(11)
	if err := db.Create(&model.Server{
		NamespaceID: ns.ID, ServerID: "zone-member", Kind: model.ServerKindBackend,
		Lifecycle: model.ServerLifecycleActive, ZoneID: &zoneID,
	}).Error; err != nil {
		t.Fatalf("建 zone server 失败: %v", err)
	}
	zoneAssigned := true
	views, total, err = svc.ListServers(ListServersParams{NamespaceID: ns.ID, ZoneAssigned: &zoneAssigned, PageSize: 50})
	if err != nil {
		t.Fatalf("ListServers zoneAssigned 失败: %v", err)
	}
	if total != 1 || len(views) != 1 || views[0].ServerID != "zone-member" {
		t.Fatalf("zoneAssigned 应只返回小区成员，total=%d views=%+v", total, views)
	}
}

func TestV2Q3ServerIDOccupiedRequiresForceUnbind(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "55555555-5555-4555-8555-555555555555",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-old",
	}); err != nil {
		t.Fatalf("旧身份注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("55555555-5555-4555-8555-555555555555", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-1"}); err != nil {
		t.Fatalf("旧身份确认失败: %v", err)
	}

	reg, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "66666666-6666-4666-8666-666666666666",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-new",
	})
	if err != nil {
		t.Fatalf("新身份抢占已绑定 serverId 应进入 pending，实际失败: %v", err)
	}
	if reg.Status != model.AgentIdentityStatusPending {
		t.Fatalf("新身份应保持 pending，实际 %s", reg.Status)
	}
	var pending model.AgentIdentity
	if err := db.Where("identity_id = ?", "66666666-6666-4666-8666-666666666666").First(&pending).Error; err != nil {
		t.Fatalf("新身份应已落库: %v", err)
	}
	if pending.ConflictReason != "server-id-occupied" {
		t.Fatalf("Q3 pending 应带占用冲突原因，实际 %q", pending.ConflictReason)
	}

	_, err = svc.ApproveAgentIdentity("66666666-6666-4666-8666-666666666666", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-1"})
	if !errors.Is(err, apperr.ErrServerIDOccupied) {
		t.Fatalf("未强制解绑旧身份时确认应失败，实际 %v", err)
	}
	if _, err = svc.ApproveAgentIdentity("66666666-6666-4666-8666-666666666666", ApproveAgentIdentityParams{
		Operator: "admin", ServerID: "lobby-1", ForceUnbindOccupier: true,
	}); err != nil {
		t.Fatalf("强制解绑后确认新身份应成功: %v", err)
	}
	var old model.AgentIdentity
	if err := db.Where("namespace_id = ? AND server_id = ? AND identity_id = ?", ns.ID, "lobby-1", "55555555-5555-4555-8555-555555555555").First(&old).Error; err != nil {
		t.Fatalf("旧身份应仍保留历史行: %v", err)
	}
	if old.Status != model.AgentIdentityStatusUnbound {
		t.Fatalf("旧身份应被解绑，实际 %s", old.Status)
	}
}

func TestV2IdentityAdminTransitions(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "77777777-7777-4777-8777-777777777777",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	rejected, err := svc.RejectAgentIdentity("77777777-7777-4777-8777-777777777777", IdentityTransitionParams{
		Reason: "重复申请", Operator: "admin",
	})
	if err != nil || rejected.Status != model.AgentIdentityStatusRejected {
		t.Fatalf("拒绝 pending 应成功，实际 %+v err=%v", rejected, err)
	}
	reapply, err := svc.AllowAgentIdentityReapply("77777777-7777-4777-8777-777777777777", IdentityTransitionParams{
		Reason: "资料已修正", Operator: "admin",
	})
	if err != nil || reapply.Status != model.AgentIdentityStatusExpired {
		t.Fatalf("允许重新申请应转 expired，实际 %+v err=%v", reapply, err)
	}
}

func TestV2IdentityDisableEnableUnbind(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	_, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "88888888-8888-4888-8888-888888888888",
		ServerID: "lobby-1", Kind: model.ServerKindBackend, BootID: "boot-a",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("88888888-8888-4888-8888-888888888888", ApproveAgentIdentityParams{Operator: "admin", ServerID: "lobby-1"}); err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	disabled, err := svc.DisableAgentIdentity("88888888-8888-4888-8888-888888888888", IdentityTransitionParams{
		Reason: "维护", Operator: "admin",
	})
	if err != nil || disabled.Status != model.AgentIdentityStatusDisabled {
		t.Fatalf("禁用 active 应成功，实际 %+v err=%v", disabled, err)
	}
	enabled, err := svc.EnableAgentIdentity("88888888-8888-4888-8888-888888888888", IdentityTransitionParams{Operator: "admin"})
	if err != nil || enabled.Status != model.AgentIdentityStatusActive {
		t.Fatalf("启用 disabled 应成功，实际 %+v err=%v", enabled, err)
	}
	unbound, err := svc.UnbindAgentIdentity("88888888-8888-4888-8888-888888888888", IdentityTransitionParams{
		Reason: "换区", Operator: "admin",
	})
	if err != nil || unbound.Status != model.AgentIdentityStatusUnbound {
		t.Fatalf("解绑 active 应成功，实际 %+v err=%v", unbound, err)
	}
	_, err = svc.DisableAgentIdentity("88888888-8888-4888-8888-888888888888", IdentityTransitionParams{
		Reason: "非法状态", Operator: "admin",
	})
	if !errors.Is(err, apperr.ErrIllegalState) {
		t.Fatalf("unbound 再禁用应 illegal_state，实际 %v", err)
	}
}

func TestFR205StableNamesCreateAndPatch(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Code: "prod", DisplayName: "生产", Operator: "admin"})
	if err != nil {
		t.Fatalf("code/displayName 创建 namespace 应成功: %v", err)
	}
	if ns.Code != "prod" || ns.Name != "生产" {
		t.Fatalf("namespace 双名称不符：%+v", ns)
	}
	if _, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "old", Code: "new", Operator: "admin"}); !errors.Is(err, apperr.ErrAmbiguousIdentifier) {
		t.Fatalf("name/code 不一致应返回 AMBIGUOUS_IDENTIFIER，实际 %v", err)
	}
	if _, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Code: "too-long", DisplayName: strings.Repeat("名", 129), Operator: "admin"}); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("超过 128 字符的 displayName 应返回参数错误，实际 %v", err)
	}

	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Code: "bc", DisplayName: "代理", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	if _, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Code: "bc-2", DisplayName: "代理", Operator: "admin"}); err != nil {
		t.Fatalf("displayName 重复应允许，实际 %v", err)
	}
	if _, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Code: "bc", DisplayName: "另一个", Operator: "admin"}); !errors.Is(err, apperr.ErrBCClusterConflict) {
		t.Fatalf("同 namespace 下 code 重复应冲突，实际 %v", err)
	}

	nextDisplay := "代理新名"
	updated, err := svc.UpdateBCCluster(UpdateDisplayResourceParams{ID: cluster.ID, DisplayName: &nextDisplay, Operator: "admin"})
	if err != nil {
		t.Fatalf("更新 displayName 应成功: %v", err)
	}
	if updated.Code != "bc" || updated.Name != "代理新名" {
		t.Fatalf("更新后 code 不应变化，实际 %+v", updated)
	}
	changedCode := "bc-new"
	if _, err := svc.UpdateBCCluster(UpdateDisplayResourceParams{ID: cluster.ID, Code: &changedCode, Operator: "admin"}); !errors.Is(err, apperr.ErrImmutableIdentifier) {
		t.Fatalf("修改 code 应返回 IMMUTABLE_IDENTIFIER，实际 %v", err)
	}
	legacyName := "bc"
	unchanged, err := svc.UpdateBCCluster(UpdateDisplayResourceParams{ID: cluster.ID, Name: &legacyName, Operator: "admin"})
	if err != nil || unchanged.Name != "代理新名" {
		t.Fatalf("旧 name 与 code 相同时应幂等忽略，实际 %+v err=%v", unchanged, err)
	}
	legacyName = "误改标识"
	if _, err := svc.UpdateBCCluster(UpdateDisplayResourceParams{ID: cluster.ID, Name: &legacyName, Operator: "admin"}); !errors.Is(err, apperr.ErrImmutableIdentifier) {
		t.Fatalf("旧 name 修改标识应返回 IMMUTABLE_IDENTIFIER，实际 %v", err)
	}

	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Code: "region", DisplayName: "大区", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建大区失败: %v", err)
	}
	_, err = svc.CreateZone(CreateZoneParams{RegionID: region.ID, Code: "zone", DisplayName: "小区", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建小区失败: %v", err)
	}
	tree, err := svc.ZoneTree(ns.ID)
	if err != nil {
		t.Fatalf("读取 zone-tree 失败: %v", err)
	}
	gotZone := tree.Clusters[0].Regions[0].Zones[0]
	if tree.Clusters[0].Name != "bc" || tree.Clusters[0].DisplayName != "代理新名" || gotZone.Name != "zone" || gotZone.DisplayName != "小区" {
		t.Fatalf("zone-tree 双名称不符：%+v", tree)
	}
}

func TestListServersKeywordMatchesZoneAndRegionNames(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	cluster, err := svc.CreateBCCluster(CreateBCClusterParams{NamespaceID: ns.ID, Name: "bc", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 bc 失败: %v", err)
	}
	region, err := svc.CreateRegion(CreateRegionParams{BCClusterID: cluster.ID, Name: "华东一区", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 region 失败: %v", err)
	}
	zone, err := svc.CreateZone(CreateZoneParams{RegionID: region.ID, Name: "大厅小区", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 zone 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "game-1", DisplayName: "game-1", Kind: model.ServerKindBackend, ZoneID: &zone.ID}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}
	for _, keyword := range []string{"大厅小区", "华东一区"} {
		views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: keyword, PageSize: 20})
		if err != nil || total != 1 || len(views) != 1 || views[0].ServerID != "game-1" {
			t.Fatalf("keyword %q 应匹配归属名，total=%d views=%+v err=%v", keyword, total, views, err)
		}
	}
}

func TestListServersKeywordFoldsUnicodeCase(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "café-01", DisplayName: "Café 大厅", Kind: model.ServerKindBackend}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}
	for _, keyword := range []string{"CAFÉ", "café", "CAFÉ 大厅"} {
		views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: keyword, PageSize: 20})
		if err != nil || total != 1 || len(views) != 1 || views[0].ServerID != "café-01" {
			t.Fatalf("Unicode 大小写应折叠匹配 keyword %q，total=%d views=%+v err=%v", keyword, total, views, err)
		}
	}
}

func TestListServersKeywordFoldsUnicodeZoneName(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	bc := &model.BCCluster{NamespaceID: ns.ID, Code: "bc1", Name: "BC1"}
	if err := db.Create(bc).Error; err != nil {
		t.Fatalf("创建 BC 集群失败: %v", err)
	}
	region := &model.Region{BCClusterID: bc.ID, Code: "r1", Name: "R1"}
	if err := db.Create(region).Error; err != nil {
		t.Fatalf("创建 region 失败: %v", err)
	}
	zone := &model.Zone{RegionID: region.ID, Code: "z1", Name: "Café 小区"}
	if err := db.Create(zone).Error; err != nil {
		t.Fatalf("创建 zone 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ZoneID: &zone.ID, ServerID: "game-1", DisplayName: "一号服", Kind: model.ServerKindBackend}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}
	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: "CAFÉ", PageSize: 20})
	if err != nil || total != 1 || len(views) != 1 || views[0].ServerID != "game-1" {
		t.Fatalf("大写 Unicode 输入应命中折叠后的大区名，total=%d views=%+v err=%v", total, views, err)
	}
}

func TestListServersKeywordTreatsLikeWildcardsAsLiterals(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	for _, serverID := range []string{"game-01", "game_01"} {
		server := &model.Server{NamespaceID: ns.ID, ServerID: serverID, DisplayName: serverID, Kind: model.ServerKindBackend}
		if err := db.Create(server).Error; err != nil {
			t.Fatalf("创建 server 失败: %v", err)
		}
	}
	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: "game_01", PageSize: 20})
	if err != nil || total != 1 || len(views) != 1 || views[0].ServerID != "game_01" {
		t.Fatalf("下划线必须按字面量匹配，total=%d views=%+v err=%v", total, views, err)
	}
}

func TestFR205ServerDisplayNameUpdateAndKeyword(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "lobby-1", DisplayName: "大厅一", Kind: model.ServerKindBackend}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}

	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: "大厅", PageSize: 20})
	if err != nil || total != 1 || len(views) != 1 || views[0].DisplayName != "大厅一" {
		t.Fatalf("keyword 应匹配 displayName，total=%d views=%+v err=%v", total, views, err)
	}
	next := "大厅新名"
	updated, err := svc.UpdateServerDisplayName(UpdateServerDisplayNameParams{ID: server.ID, DisplayName: &next, Operator: "admin"})
	if err != nil {
		t.Fatalf("更新 server displayName 失败: %v", err)
	}
	if updated.ServerID != "lobby-1" || updated.DisplayName != "大厅新名" {
		t.Fatalf("server 更新视图不符：%+v", updated)
	}
	changedServerID := "lobby-2"
	if _, err := svc.UpdateServerDisplayName(UpdateServerDisplayNameParams{ID: server.ID, ServerID: &changedServerID, Operator: "admin"}); !errors.Is(err, apperr.ErrImmutableIdentifier) {
		t.Fatalf("修改 serverId 应返回 IMMUTABLE_IDENTIFIER，实际 %v", err)
	}
}

// TestFR205ServerCreatedWithServerIdAsDisplayName 验证身份确认创建 server 时，
// displayName 自动回填为 serverId（spec §3.2）。
func TestFR205ServerCreatedWithServerIdAsDisplayName(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "20500000-0000-4000-8000-000000000001",
		ServerID: "lobby-205", Kind: model.ServerKindBackend, BootID: "boot-205",
		AgentVersion: "0.21.0", Addr: "10.0.0.1:25565",
	}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if _, err := svc.ApproveAgentIdentity("20500000-0000-4000-8000-000000000001", ApproveAgentIdentityParams{
		Operator: "admin", ServerID: "lobby-205",
	}); err != nil {
		t.Fatalf("确认身份失败: %v", err)
	}
	var server model.Server
	if err := db.Where("namespace_id = ? AND server_id = ?", ns.ID, "lobby-205").First(&server).Error; err != nil {
		t.Fatalf("确认后应创建 server 行: %v", err)
	}
	if server.DisplayName != "lobby-205" {
		t.Fatalf("server 创建时 displayName 应回填 serverId，实际 %q", server.DisplayName)
	}
}

// TestArchivedServerRejectsAgentIdentityRuntimePaths 验证归档 server 不可被注册、审批绑定或运行鉴权重新激活。
func TestArchivedServerRejectsAgentIdentityRuntimePaths(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, token, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "archived-runtime", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "archived-1", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建归档 server 失败: %v", err)
	}
	now := time.Now().UTC()
	active := &model.AgentIdentity{
		IdentityID: "a0010000-0000-4000-8000-000000000001", NamespaceID: ns.ID, ServerID: model.NullableServerID(server.ServerID),
		Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusActive, BootID: "b0010000-0000-4000-8000-000000000001", StatusChangedAt: now,
	}
	if err := db.Create(active).Error; err != nil {
		t.Fatalf("创建归档 server 的活跃身份失败: %v", err)
	}

	_, err = svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: active.IdentityID, Kind: active.Kind, BootID: active.BootID, Addr: "127.0.0.1:25565",
	})
	if !errors.Is(err, apperr.ErrServerArchived) {
		t.Fatalf("归档 server 的既有身份注册应返回 SERVER_ARCHIVED，实际 %v", err)
	}
	if err := svc.AuthenticateAgentV2(token, active.IdentityID, active.BootID); !errors.Is(err, apperr.ErrServerArchived) {
		t.Fatalf("归档 server 的运行鉴权应返回 SERVER_ARCHIVED，实际 %v", err)
	}
	if _, err := svc.AuthenticateAgentReport(token, active.IdentityID, active.BootID, active.LastAddr); !errors.Is(err, apperr.ErrServerArchived) {
		t.Fatalf("归档 server 的上报鉴权应返回 SERVER_ARCHIVED，实际 %v", err)
	}

	pendingID := "a0010000-0000-4000-8000-000000000002"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: pendingID, Kind: model.ServerKindBackend, BootID: "b0010000-0000-4000-8000-000000000002",
	}); err != nil {
		t.Fatalf("创建待确认身份失败: %v", err)
	}
	if _, err := svc.RequestApproveAgentIdentity(pendingID, ApproveAgentIdentityParams{ServerID: server.ServerID, Operator: "admin"}, auth.HumanPrincipal("admin"), "archived-approval"); !errors.Is(err, apperr.ErrServerArchived) {
		t.Fatalf("身份审批请求绑定归档 server 应返回 SERVER_ARCHIVED，实际 %v", err)
	}
	_, err = svc.ApproveAgentIdentity(pendingID, ApproveAgentIdentityParams{ServerID: server.ServerID, Operator: "admin"})
	if !errors.Is(err, apperr.ErrServerArchived) {
		t.Fatalf("身份最终执行绑定归档 server 应返回 SERVER_ARCHIVED，实际 %v", err)
	}
	var pending model.AgentIdentity
	if err := db.Where("identity_id = ?", pendingID).First(&pending).Error; err != nil {
		t.Fatalf("读取审批失败后的身份失败: %v", err)
	}
	if pending.Status != model.AgentIdentityStatusPending || pending.ServerID.Assigned() {
		t.Fatalf("审批失败后应保留待确认未绑定状态，实际 status=%s serverId=%q", pending.Status, string(pending.ServerID))
	}

	activeServer := &model.Server{NamespaceID: ns.ID, ServerID: "active-1", Kind: model.ServerKindBackend}
	if err := db.Create(activeServer).Error; err != nil {
		t.Fatalf("创建 active server 失败: %v", err)
	}
	activeIdentity := &model.AgentIdentity{
		IdentityID: "a0010000-0000-4000-8000-000000000003", NamespaceID: ns.ID, ServerID: model.NullableServerID(activeServer.ServerID),
		Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusActive, BootID: "b0010000-0000-4000-8000-000000000003", StatusChangedAt: now,
	}
	if err := db.Create(activeIdentity).Error; err != nil {
		t.Fatalf("创建 active server 的身份失败: %v", err)
	}
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: token, IdentityID: "a0010000-0000-4000-8000-000000000004", ServerID: activeServer.ServerID,
		Kind: model.ServerKindBackend, BootID: "b0010000-0000-4000-8000-000000000004",
	}); err != nil {
		t.Fatalf("active server 注册应保持可用，实际 %v", err)
	}
	if err := svc.AuthenticateAgentV2(token, activeIdentity.IdentityID, activeIdentity.BootID); err != nil {
		t.Fatalf("active server 的运行鉴权应保持可用，实际 %v", err)
	}
	if _, err := svc.AuthenticateAgentReport(token, activeIdentity.IdentityID, activeIdentity.BootID, ""); err != nil {
		t.Fatalf("active server 的上报鉴权应保持可用，实际 %v", err)
	}
}

// TestListServerViewsArchivedAlwaysOffline 验证归档 server 保留生命周期展示，但不会因 active identity 被标成在线。
func TestListServerViewsArchivedAlwaysOffline(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "archived-view", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "archived-view-1", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建归档 server 失败: %v", err)
	}
	if err := db.Create(&model.AgentIdentity{
		IdentityID: "a0020000-0000-4000-8000-000000000001", NamespaceID: ns.ID, ServerID: model.NullableServerID(server.ServerID),
		Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusActive, StatusChangedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("创建活跃身份失败: %v", err)
	}

	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, LifecycleStatus: model.ServerLifecycleArchived, PageSize: 20})
	if err != nil {
		t.Fatalf("列出 server 视图失败: %v", err)
	}
	if total != 1 || len(views) != 1 || views[0].Lifecycle != model.ServerLifecycleArchived || views[0].Online {
		t.Fatalf("归档 server 应展示 archived 且 online=false，实际 total=%d views=%+v", total, views)
	}
}

// TestListServersOnlineFollowsRuntimeRegistry 锁定 /admin/v2/servers 的 online 取运行时口径：
// 真源是运行态注册表（online / degraded 算在线），**不是** agent_identity.status=active。
// 旧实现读身份表，进程被杀后身份仍停在 active，会把死进程误报在线——生产验收即因此误判（运维脚本据此断言）。
// 本用例同时锁死 code↔id 换算与 namespace 隔离：注册表内部按 namespace code 分桶，而 onlineKey 用 namespace id。
func TestListServersOnlineFollowsRuntimeRegistry(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "online-view", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	other, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "online-view-other", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建第二个 namespace 失败: %v", err)
	}
	now := time.Now().UTC()
	// 六台 server 全部建 active 身份（旧口径下都会 online=true），差别只在运行态注册表有无可用条目。
	seed := func(namespaceID uint, prefix string, serverIDs ...string) {
		t.Helper()
		for i, sid := range serverIDs {
			if err := db.Create(&model.Server{NamespaceID: namespaceID, ServerID: sid, Kind: model.ServerKindBackend}).Error; err != nil {
				t.Fatalf("创建 server %s 失败: %v", sid, err)
			}
			if err := db.Create(&model.AgentIdentity{
				IdentityID: fmt.Sprintf("%s-0000-4000-8000-%012d", prefix, i), NamespaceID: namespaceID,
				ServerID: model.NullableServerID(sid), Kind: model.ServerKindBackend,
				Status: model.AgentIdentityStatusActive, StatusChangedAt: now,
			}).Error; err != nil {
				t.Fatalf("创建 %s 活跃身份失败: %v", sid, err)
			}
		}
	}
	// prod：alive-1 新鲜在线；stale-1 心跳陈旧→degraded（仍算在线）；lost-1 超 TTL→lost（不算）；
	// dead-1 注册表内无条目（模拟进程已被杀）；ns-isolated-1 只在别的 namespace 有同名在线实例。
	seed(ns.ID, "a0040000", "alive-1", "stale-1", "lost-1", "dead-1", "ns-isolated-1")
	seed(other.ID, "a0050000", "ns-isolated-1")

	reg := runtime.NewRegistry()
	register := func(nsCode, serverID string, heartbeatAt time.Time) {
		t.Helper()
		if _, err := reg.Register(&runtime.Instance{Namespace: nsCode, ServerID: serverID, Role: "bukkit"}, 30*time.Second, heartbeatAt); err != nil {
			t.Fatalf("注册运行实例 %s/%s 失败: %v", nsCode, serverID, err)
		}
	}
	register(ns.Code, "alive-1", now)
	register(ns.Code, "stale-1", now.Add(-20*time.Second))
	register(ns.Code, "lost-1", now.Add(-40*time.Second))
	register(other.Code, "ns-isolated-1", now)
	// 按 heartbeatAt 陈旧度推进状态机：stale-1→degraded（>15s）、lost-1→lost（>30s），其余保持 online。
	reg.SweepExpired(now, 15*time.Second, 30*time.Second, time.Minute)
	svc.SetRuntimeRegistry(reg)

	views, _, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 20})
	if err != nil {
		t.Fatalf("列出 server 视图失败: %v", err)
	}
	byID := map[string]ServerView{}
	for _, view := range views {
		byID[view.ServerID] = view
	}
	if len(byID) != 5 {
		t.Fatalf("prod 应列出 5 台，实际 %d：%+v", len(byID), byID)
	}
	want := map[string]bool{
		"alive-1":       true,  // 注册表内 online
		"stale-1":       true,  // 注册表内 degraded：仍算在线（与 serverOnline 语义一致）
		"lost-1":        false, // 注册表内 lost：不算在线
		"dead-1":        false, // 身份 active 但注册表无条目（进程已死）：旧口径会误报 true
		"ns-isolated-1": false, // 只有别的 namespace 的同名实例在线：不得串环境点亮
	}
	for sid, wantOnline := range want {
		if got := byID[sid].Online; got != wantOnline {
			t.Fatalf("%s 的 online 应为 %v（运行时口径），实际 %v", sid, wantOnline, got)
		}
	}
	// 反向：另一 namespace 的同名 server 行确实由它自己的实例点亮（证明 code→id 换算生效，未把 code 当 id）。
	otherViews, _, err := svc.ListServers(ListServersParams{NamespaceID: other.ID, PageSize: 20})
	if err != nil {
		t.Fatalf("列出另一 namespace 视图失败: %v", err)
	}
	if len(otherViews) != 1 || !otherViews[0].Online {
		t.Fatalf("另一 namespace 的 ns-isolated-1 应在线，实际 %+v", otherViews)
	}
	// 单台富化（enrichSingleServer）同口径：改标签返回的视图与列表一致。
	if tagged, err := svc.SetServerTags(SetServerTagsParams{ServerID: "alive-1", Tags: map[string]string{"tier": "core"}, Operator: "admin"}); err != nil || !tagged.Online {
		t.Fatalf("在线 server 的标签回包应 online=true，实际 %+v err=%v", tagged, err)
	}
	if tagged, err := svc.SetServerTags(SetServerTagsParams{ServerID: "dead-1", Tags: map[string]string{"tier": "core"}, Operator: "admin"}); err != nil || tagged.Online {
		t.Fatalf("注册表无条目的 server 标签回包应 online=false，实际 %+v err=%v", tagged, err)
	}
}

// TestOnlineSemanticsAgreeAcrossViews 锁定「online = 注册表内 online 或 degraded」在列表与生命周期影响预览两处一致：
// degraded（心跳陈旧但未达 TTL）两处都算在线，注册表内条目消失后两处都转离线——避免两条读路径各自漂移。
func TestOnlineSemanticsAgreeAcrossViews(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "agree-view", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{NamespaceID: ns.ID, ServerID: "agree-1", Kind: model.ServerKindBackend}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}
	if err := db.Create(&model.AgentIdentity{
		IdentityID: "a0060000-0000-4000-8000-000000000001", NamespaceID: ns.ID, ServerID: model.NullableServerID(server.ServerID),
		Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusActive, StatusChangedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("创建活跃身份失败: %v", err)
	}
	now := time.Now().UTC()
	reg := runtime.NewRegistry()
	if _, err := reg.Register(&runtime.Instance{Namespace: ns.Code, ServerID: server.ServerID, Role: "bukkit"}, 30*time.Second, now.Add(-20*time.Second)); err != nil {
		t.Fatalf("注册运行实例失败: %v", err)
	}
	// 心跳陈旧 20s > degraded-after 15s → degraded。
	reg.SweepExpired(now, 15*time.Second, 30*time.Second, time.Minute)
	if inst := reg.Get(ns.Code, server.ServerID); inst == nil || inst.Status != runtime.StatusDegraded {
		t.Fatalf("测试前置：实例应为 degraded，实际 %+v", inst)
	}
	svc.SetRuntimeRegistry(reg)
	assertOnline := func(want bool, stage string) {
		t.Helper()
		views, _, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 20})
		if err != nil || len(views) != 1 {
			t.Fatalf("%s：列出 server 视图失败: views=%+v err=%v", stage, views, err)
		}
		if views[0].Online != want {
			t.Fatalf("%s：列表 online 应为 %v，实际 %v", stage, want, views[0].Online)
		}
		impact, err := svc.GetServerLifecycleImpact(server.ID, "archive")
		if err != nil {
			t.Fatalf("%s：读取影响预览失败: %v", stage, err)
		}
		if impact.Online != want {
			t.Fatalf("%s：影响预览 online 应为 %v，实际 %v", stage, want, impact.Online)
		}
	}
	assertOnline(true, "注册表内 degraded")
	// 手动下线（条目移除，等价于进程已从注册表消失）→ 两处同步转离线。
	if !reg.Offline(ns.Code, server.ServerID) {
		t.Fatal("测试前置：手动下线应成功")
	}
	assertOnline(false, "注册表内条目已移除")
}

// TestListServersOnlineMatchesNamespaceCodeCaseInsensitively 守护：注册表上报的 namespace code
// 与 DB 的 code 列仅大小写/空白不同时，实例仍必须被点亮为在线。
//
// 回归背景（code review P1）：注册表分桶键来自 agent 上报的原始字符串（instance_service 直接写
// p.Namespace，上游 ensureServerActiveForNamespace 对不存在的 namespace 返回 nil、不校验也不改写），
// 而 code→id 换算要拿它与 DB 的 code 列做 join。此前用原值逐字节匹配，两侧仅大小写不同即落空，
// 结果是**运行中的实例被显示为 offline**（假阴性——与本次修复要消灭的假阳性同型，方向相反）。
//
// 判别力：把 normalizeNamespaceCode 换回恒等（或不归一）→ 本用例立刻报「应在线，实际 false」。
func TestListServersOnlineMatchesNamespaceCodeCaseInsensitively(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "code-case", Operator: "admin"})
	if err != nil {
		t.Fatalf("建 namespace 失败: %v", err)
	}
	if err := db.Create(&model.Server{NamespaceID: ns.ID, ServerID: "case-1", Kind: model.ServerKindBackend}).Error; err != nil {
		t.Fatalf("seed server 失败: %v", err)
	}
	if err := db.Create(&model.AgentIdentity{
		IdentityID: "a0060000-0000-4000-8000-000000000001", NamespaceID: ns.ID,
		ServerID: "case-1", Status: model.AgentIdentityStatusActive,
	}).Error; err != nil {
		t.Fatalf("seed identity 失败: %v", err)
	}

	// 用**大写变形**注册：DB 里是 ns.Code（规范小写），注册表拿到的却可能是 agent 自报的大写。
	reg := runtime.NewRegistry()
	if _, err := reg.Register(&runtime.Instance{
		Namespace: strings.ToUpper(ns.Code), ServerID: "case-1", Role: "bukkit",
	}, 30*time.Second, time.Now().UTC()); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	svc.SetRuntimeRegistry(reg)

	views, _, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, PageSize: 20})
	if err != nil {
		t.Fatalf("列出视图失败: %v", err)
	}
	if len(views) != 1 {
		t.Fatalf("应列出 1 台，实际 %d", len(views))
	}
	if !views[0].Online {
		t.Fatalf("大小写不一致的 namespace code 仍须点亮在线（已按 AlertOrphanMatchKey 同范式归一），实际 online=false")
	}
}

// TestFR279AgentTokenFingerprintDerivesStableShortId 钉住 FR-279 的 token 标识派生规则：
// 同一 token 摘要恒得同一 8 位小写 hex；不同摘要互相可区分；未签发 token（空摘要）返回 nil；
// 派生值既不等于明文 token，也不是摘要的子串（不把凭据摘要的前缀直接下发）。
func TestFR279AgentTokenFingerprintDerivesStableShortId(t *testing.T) {
	prodToken, testToken := "bn_000000000000000000000000000000000000000000000001",
		"bn_000000000000000000000000000000000000000000000002"
	prodHash := tokenHash(prodToken)

	first := agentTokenFingerprint(prodHash)
	if first == nil {
		t.Fatalf("已签发 token 的 namespace 必须给出 token 标识")
	}
	if len(*first) != 8 || *first != strings.ToLower(*first) {
		t.Fatalf("token 标识必须是 8 位小写 hex，实际 %q", *first)
	}
	for _, ch := range *first {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			t.Fatalf("token 标识只能含小写 hex 字符，实际 %q", *first)
		}
	}
	// 同一摘要重复派生必须恒定，否则前端每次刷新都会变，运维无法据此认 token。
	if again := agentTokenFingerprint(prodHash); again == nil || *again != *first {
		t.Fatalf("同 token 的标识必须恒定，期望 %q，实际 %v", *first, again)
	}
	other := agentTokenFingerprint(tokenHash(testToken))
	if other == nil || *other == *first {
		t.Fatalf("不同 token 必须派生不同标识，实际 %v 与 %q", other, *first)
	}
	if agentTokenFingerprint("") != nil {
		t.Fatalf("未签发 token 的旧 namespace 必须返回 nil，不得伪造标识")
	}
	// 反向约束：标识不得等于 token 明文，也不得是摘要的子串。
	if *first == prodToken || strings.Contains(prodToken, *first) || strings.Contains(prodHash, *first) {
		t.Fatalf("token 标识泄露了 token 或摘要片段：%q", *first)
	}
}

// TestFR279AgentIdentityReadViewsCarryTokenFingerprint 校验 FR-279 的列表读视图口径：
// 同 token（同 namespace）的多个身份标识一致、跨 namespace 可区分，空 namespace 无 token 时为 nil，
// 且令牌标识不会因为身份状态变化（例如 pending → active）而漂移。
func TestFR279AgentIdentityReadViewsCarryTokenFingerprint(t *testing.T) {
	_, svc := newV2ControlPlaneTestService(t)
	prodNS, prodToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 prod 失败: %v", err)
	}
	_, testToken, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "test", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 test 失败: %v", err)
	}
	// 两个同 token（同 namespace）身份 + 一个异 namespace 身份，用于校验标识的一致性与可区分性。
	prodIDs := []string{"27900000-0000-4000-8000-000000000001", "27900000-0000-4000-8000-000000000002"}
	for _, identityID := range prodIDs {
		if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
			Token: prodToken, IdentityID: identityID, Kind: model.ServerKindBackend, BootID: "boot-" + identityID,
		}); err != nil {
			t.Fatalf("注册 prod 待确认身份失败: %v", err)
		}
	}
	foreignID := "27900000-0000-4000-8000-000000000003"
	if _, err := svc.RegisterAgentV2(AgentRegisterV2Params{
		Token: testToken, IdentityID: foreignID, Kind: model.ServerKindBackend, BootID: "boot-" + foreignID,
	}); err != nil {
		t.Fatalf("注册 test 待确认身份失败: %v", err)
	}

	views, _, err := svc.ListAgentIdentityReadViews(ListAgentIdentitiesParams{Status: model.AgentIdentityStatusPending, PageSize: 100})
	if err != nil {
		t.Fatalf("查询身份列表失败: %v", err)
	}
	byID := map[string]*string{}
	for i := range views {
		byID[views[i].Identity.IdentityID] = views[i].TokenFingerprint
	}
	for _, identityID := range append(append([]string{}, prodIDs...), foreignID) {
		if fingerprint, ok := byID[identityID]; !ok || fingerprint == nil {
			t.Fatalf("身份 %s 必须带 token 标识，实际 %v", identityID, byID[identityID])
		}
	}
	// 同 token 的两个身份标识必须相等：运维据此确认「这批请求出自同一个接入凭据」。
	if *byID[prodIDs[0]] != *byID[prodIDs[1]] {
		t.Fatalf("同 namespace 身份必须共享 token 标识，实际 %q 与 %q", *byID[prodIDs[0]], *byID[prodIDs[1]])
	}
	if *byID[prodIDs[0]] == *byID[foreignID] {
		t.Fatalf("不同 namespace 的 token 标识必须可区分，实际均为 %q", *byID[prodIDs[0]])
	}

	// 轮换 token 后标识必须随之改变，避免界面继续显示已失效凭据的旧标识。
	if _, _, err := svc.RotateNamespaceToken(RotateNamespaceTokenParams{ID: prodNS.ID, Operator: "admin"}); err != nil {
		t.Fatalf("轮换 prod token 失败: %v", err)
	}
	rotated, _, err := svc.ListAgentIdentityReadViews(ListAgentIdentitiesParams{Status: model.AgentIdentityStatusPending, PageSize: 100})
	if err != nil {
		t.Fatalf("轮换后查询身份列表失败: %v", err)
	}
	for i := range rotated {
		if rotated[i].Identity.IdentityID == prodIDs[0] && (rotated[i].TokenFingerprint == nil || *rotated[i].TokenFingerprint == *byID[prodIDs[0]]) {
			t.Fatalf("轮换 token 后标识必须改变，实际仍为 %v", rotated[i].TokenFingerprint)
		}
	}
}

func TestListServersFiltersServerIDsBeforePagination(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns, _, err := svc.CreateV2Namespace(CreateV2NamespaceParams{Name: "prod", Operator: "admin"})
	if err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	for _, serverID := range []string{"s-1", "s-2", "s-3"} {
		row := model.Server{NamespaceID: ns.ID, ServerID: serverID, Kind: model.ServerKindBackend}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("创建服务器失败: %v", err)
		}
	}

	items, total, err := svc.ListServers(ListServersParams{
		NamespaceID: ns.ID,
		ServerIDs:   []string{"s-3"},
		Page:        1,
		PageSize:    1,
	})
	if err != nil {
		t.Fatalf("查询服务器失败: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ServerID != "s-3" {
		t.Fatalf("serverIds 应在分页前过滤并命中 s-3，实际 total=%d items=%+v", total, items)
	}

	items, total, err = svc.ListServers(ListServersParams{
		NamespaceID: ns.ID,
		ServerIDs:   []string{"missing"},
		Page:        1,
		PageSize:    10,
	})
	if err != nil {
		t.Fatalf("查询不存在服务器失败: %v", err)
	}
	if total != 0 || len(items) != 0 {
		t.Fatalf("未命中 serverIds 应为空集，实际 total=%d items=%+v", total, items)
	}
}

func TestDirectoryNamespaceAndTrustPagingFiltersBeforePage(t *testing.T) {
	db, svc := newV2ControlPlaneTestService(t)
	ns1 := &model.Namespace{Code: "prod", Name: "生产", Lifecycle: model.NamespaceLifecycleActive}
	ns2 := &model.Namespace{Code: "test", Name: "测试", Lifecycle: model.NamespaceLifecycleActive}
	ns3 := &model.Namespace{Code: "staging", Name: "预发布", Lifecycle: model.NamespaceLifecycleActive}
	if err := db.Create([]*model.Namespace{ns1, ns2, ns3}).Error; err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	env := &model.Env{Code: "prod-env", Name: "生产环境"}
	if err := db.Create(env).Error; err != nil {
		t.Fatalf("创建 env 失败: %v", err)
	}
	if err := db.Create(&model.EnvNamespace{EnvID: env.ID, NamespaceID: ns1.ID}).Error; err != nil {
		t.Fatalf("创建 env 映射失败: %v", err)
	}
	if err := db.Create([]*model.NamespaceTrust{
		{FromNamespaceID: ns2.ID, ToNamespaceID: ns1.ID, Capability: model.NamespaceTrustCapabilityMessage, Status: model.NamespaceTrustStatusActive, Note: "active", GrantedBy: "admin", GrantedAt: time.Now().UTC()},
		{FromNamespaceID: ns1.ID, ToNamespaceID: ns2.ID, Capability: model.NamespaceTrustCapabilitySchedule, Status: model.NamespaceTrustStatusRevoked, Note: "revoked", GrantedBy: "admin", GrantedAt: time.Now().UTC()},
	}).Error; err != nil {
		t.Fatalf("创建 namespace 信任失败: %v", err)
	}

	page, err := svc.ListNamespacesWithStatsPage(ListNamespacesParams{Keyword: "prod", Page: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("namespace 搜索应先筛选再分页，实际 page=%+v err=%v", page, err)
	}
	item := page.Items[0]
	if item.EnvID == nil || *item.EnvID != env.ID || item.EnvName == nil || *item.EnvName != "生产环境" {
		t.Fatalf("namespace 映射展示字段不符：%+v", item)
	}
	if item.IncomingTrustCount != 1 || item.OutgoingTrustCount != 0 {
		t.Fatalf("namespace 信任出入统计应只算 active，实际入=%d 出=%d", item.IncomingTrustCount, item.OutgoingTrustCount)
	}

	unassigned, err := svc.ListNamespacesWithStatsPage(ListNamespacesParams{Unassigned: true, Page: 1, PageSize: 10})
	if err != nil || unassigned.Total != 2 {
		t.Fatalf("unassigned 筛选不符：page=%+v err=%v", unassigned, err)
	}
	other, err := svc.ListNamespacesWithStatsPage(ListNamespacesParams{OccupiedByOtherThan: &env.ID, Page: 1, PageSize: 10})
	if err != nil || other.Total != 0 {
		t.Fatalf("occupiedByOtherThan 应排除当前 env，实际 page=%+v err=%v", other, err)
	}
	if _, err := svc.ListNamespacesWithStatsPage(ListNamespacesParams{EnvID: &env.ID, Unassigned: true}); err == nil {
		t.Fatal("envId 与 unassigned=true 同时出现必须拒绝")
	}

	trustPage, err := svc.ListNamespaceTrustsPage(NamespaceTrustListParams{NamespaceID: &ns1.ID, Status: model.NamespaceTrustStatusActive, Page: 1, PageSize: 1})
	if err != nil || trustPage.Total != 1 || len(trustPage.Items) != 1 || trustPage.Items[0].FromNamespaceID != ns2.ID {
		t.Fatalf("namespaceId/status 信任筛选不符：page=%+v err=%v", trustPage, err)
	}
}
