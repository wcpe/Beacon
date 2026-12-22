package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// TestRequestBrowseDirectAudit 验证浏览命令可直执且写专项审计。
func TestRequestBrowseDirectAudit(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	commandID, err := svc.RequestBrowse(context.Background(), BrowseParams{
		Namespace: "prod", ServerID: "lobby-1", Op: model.BrowseOpList, Operator: "alice", ClientIP: "127.0.0.1",
	})
	if err != nil || commandID == "" {
		t.Fatalf("直接浏览应创建命令，commandId=%q err=%v", commandID, err)
	}
	var count int64
	if err := db.Model(&model.AgentCommand{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("直执浏览应创建一条命令，count=%d err=%v", count, err)
	}
	var audit model.AuditLog
	if err := db.Where("action = ?", model.ActionFileBrowse).First(&audit).Error; err != nil || strings.Contains(audit.Detail, "content") {
		t.Fatalf("直执浏览应写入不含正文的专项审计：detail=%q err=%v", audit.Detail, err)
	}
}

// TestRequestBrowseApprovalGuards 验证申请参数不完整或非法 op 时不创建审批和命令。
func TestRequestBrowseApprovalGuards(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	approval := NewApprovalService(db, repository.NewApprovalRequestRepository(db), repository.NewAuditLogRepository(db), authz.NewApprovalRegistry())
	svc.SetApprovalService(approval)
	for _, params := range []BrowseParams{
		{Namespace: "prod", Op: model.BrowseOpList, Operator: "alice"},
		{Namespace: "prod", ServerID: "lobby-1", Op: "shell", Operator: "alice"},
	} {
		if _, err := svc.RequestBrowseApproval(params, "核对文件", "browse-invalid", auth.HumanPrincipal("alice")); !errors.Is(err, apperr.ErrInvalidParam) {
			t.Fatalf("非法浏览申请应拒绝，params=%+v err=%v", params, err)
		}
	}
	var requests int64
	if err := db.Model(&model.ApprovalRequest{}).Count(&requests).Error; err != nil || requests != 0 {
		t.Fatalf("非法参数不得创建审批，count=%d err=%v", requests, err)
	}
}

// TestReceiveBrowseResultFailureRevokesGrant 验证 Agent 拒绝读取时待激活授权随命令失败原子撤销。
func TestReceiveBrowseResultFailureRevokesGrant(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	registry := authz.NewApprovalRegistry()
	approval := NewApprovalService(db, repository.NewApprovalRequestRepository(db), repository.NewAuditLogRepository(db), registry)
	grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	svc.SetApprovalService(approval)
	svc.SetSensitiveAccessGrants(grants)
	RegisterAgentCommandApprovalAdapters(registry, svc, grants)
	ticket, err := svc.RequestBrowseApproval(BrowseParams{Namespace: "prod", ServerID: "lobby-1", Op: model.BrowseOpFile, Path: "Demo/config.yml", Operator: "alice"}, "核对文件", "browse-failed", auth.HumanPrincipal("alice"))
	if err != nil {
		t.Fatalf("创建浏览审批失败: %v", err)
	}
	if _, err := approval.Approve(ticket.ApprovalRequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("批准浏览申请失败: %v", err)
	}
	if _, err := NewApprovalWorker(approval).RunOnce(); err != nil {
		t.Fatalf("worker 下发浏览命令失败: %v", err)
	}
	cmd, err := repository.NewAgentCommandRepository(db).FindOldestPending("prod", "lobby-1")
	if err != nil || cmd == nil {
		t.Fatalf("读取待执行浏览命令失败: cmd=%+v err=%v", cmd, err)
	}
	if ok, err := repository.NewAgentCommandRepository(db).UpdateStatus(cmd.ID, model.CommandStatusPending, model.CommandStatusFetched, ""); err != nil || !ok {
		t.Fatalf("模拟 agent 领取浏览命令失败: ok=%v err=%v", ok, err)
	}
	if err := svc.ReceiveBrowseResult(agentauth.Identity{Namespace: "prod", ServerID: "lobby-1", IdentityID: "identity"}, cmd.ID, false, "", "目标路径不可读取"); err != nil {
		t.Fatalf("回传浏览失败结果失败: %v", err)
	}
	var grant model.SensitiveAccessGrant
	if err := db.Where("approval_request_id = ?", ticket.ApprovalRequestID).First(&grant).Error; err != nil {
		t.Fatalf("读取浏览授权失败: %v", err)
	}
	if grant.Status != model.SensitiveAccessGrantStatusRevoked {
		t.Fatalf("失败命令的授权应撤销，实际 %s", grant.Status)
	}
	stored, _ := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if stored.ResultDetail != `{"error":"agent_browse_failed"}` || strings.Contains(stored.ResultDetail, "目标路径不可读取") {
		t.Fatalf("失败原因必须使用安全枚举摘要，实际 %q", stored.ResultDetail)
	}
}

// TestReceiveBrowseResultGuards 回传守卫：不存在或非 fs-browse 命令一律拒绝。
func TestReceiveBrowseResultGuards(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	svc.SetSensitiveAccessGrants(NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db)))
	if err := svc.ReceiveBrowseResult(agentauth.Identity{Namespace: "prod", ServerID: "s", IdentityID: "identity"}, 99999, true, "{}", ""); !errors.Is(err, apperr.ErrCommandNotFound) {
		t.Fatalf("不存在命令应 ErrCommandNotFound，实际 %v", err)
	}
	other := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeTailLogs, Status: model.CommandStatusFetched, Operator: "alice"}
	if err := db.Create(other).Error; err != nil {
		t.Fatalf("创建非浏览命令失败: %v", err)
	}
	if err := svc.ReceiveBrowseResult(agentauth.Identity{Namespace: "prod", ServerID: "lobby-1", IdentityID: "identity"}, other.ID, true, "{}", ""); !errors.Is(err, apperr.ErrCommandNotFound) {
		t.Fatalf("非 fs-browse 类型回传应被拒，实际 %v", err)
	}
}

func seedActiveBrowseResult(t *testing.T, db *gorm.DB, grants *SensitiveAccessGrantService) (*model.AgentCommand, *model.SensitiveAccessGrant, string) {
	t.Helper()
	const result = `{"path":"Demo/config.yml","content":"enabled: true\\n"}`
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建已完成浏览命令失败: %v", err)
	}
	grant, err := grants.CreatePending("apr_browse_consume", "human", "alice", authz.OperationAgentCommandFSBrowse, "agent-command/"+strconv.FormatUint(uint64(cmd.ID), 10), "pending")
	if err != nil {
		t.Fatalf("创建待激活授权失败: %v", err)
	}
	if err := grants.BindAndActivatePendingCommandFromAgent(cmd.ID, authz.OperationAgentCommandFSBrowse, fmt.Sprintf("%x", sha256.Sum256([]byte(result))), time.Now().UTC()); err != nil {
		t.Fatalf("激活浏览授权失败: %v", err)
	}
	return cmd, grant, result
}

// TestConsumeApprovedBrowseAtomicallyClearsResult 确保返回正文、消费 grant 与清空瞬态结果在同一事务提交。
func TestConsumeApprovedBrowseAtomicallyClearsResult(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	svc.SetSensitiveAccessGrants(grants)
	cmd, grant, want := seedActiveBrowseResult(t, db, grants)

	got, err := svc.ConsumeApprovedBrowse(grant.GrantID, cmd.ID, auth.HumanPrincipal("alice"))
	if err != nil || got != want {
		t.Fatalf("首次消费应返回原结果: got=%q err=%v", got, err)
	}
	stored, _ := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if stored.BrowseResult != "" {
		t.Fatalf("消费成功后必须清空瞬态浏览结果，实际 %q", stored.BrowseResult)
	}
	var consumed model.SensitiveAccessGrant
	if err := db.Where("grant_id = ?", grant.GrantID).First(&consumed).Error; err != nil || consumed.Status != model.SensitiveAccessGrantStatusConsumed {
		t.Fatalf("消费成功后授权应为 consumed: %+v err=%v", consumed, err)
	}
}

// TestConsumeApprovedBrowseConcurrent 确保并发消费者至多一人取得正文，另一人只能收到已消费错误。
func TestConsumeApprovedBrowseConcurrent(t *testing.T) {
	db := newCommandSvcTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("取得 sqlite 连接失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	svc := newCommandSvc(db)
	grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	svc.SetSensitiveAccessGrants(grants)
	cmd, grant, want := seedActiveBrowseResult(t, db, grants)
	start := make(chan struct{})
	results := make(chan struct {
		result string
		err    error
	}, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			result, consumeErr := svc.ConsumeApprovedBrowse(grant.GrantID, cmd.ID, auth.HumanPrincipal("alice"))
			results <- struct {
				result string
				err    error
			}{result, consumeErr}
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	successes := 0
	for item := range results {
		if item.err == nil {
			if item.result != want {
				t.Fatalf("成功消费者必须获得完整结果，实际 %q", item.result)
			}
			successes++
			continue
		}
		if !errors.Is(item.err, apperr.ErrSensitiveAccessConsumed) {
			t.Fatalf("并发第二消费者应收到已消费错误，实际 %v", item.err)
		}
	}
	if successes != 1 {
		t.Fatalf("并发消费必须恰有一人成功，实际 %d", successes)
	}
}

// TestConsumeApprovedBrowseRollsBackOnClearFailure 清空瞬态结果失败时必须回滚 grant 消费，不能丢结果或吞掉授权。
func TestConsumeApprovedBrowseRollsBackOnClearFailure(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	svc.SetSensitiveAccessGrants(grants)
	cmd, grant, want := seedActiveBrowseResult(t, db, grants)
	clearErr := errors.New("模拟清空浏览结果失败")
	if err := db.Callback().Update().Before("gorm:update").Register(t.Name(), func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*model.AgentCommand); ok {
			if err := tx.AddError(clearErr); !errors.Is(err, clearErr) {
				t.Errorf("注入清空错误失败: %v", err)
			}
		}
	}); err != nil {
		t.Fatalf("注册清空错误回调失败: %v", err)
	}

	if _, err := svc.ConsumeApprovedBrowse(grant.GrantID, cmd.ID, auth.HumanPrincipal("alice")); !errors.Is(err, clearErr) {
		t.Fatalf("清空失败应回传原错误，实际 %v", err)
	}
	stored, _ := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if stored.BrowseResult != want {
		t.Fatalf("事务回滚后结果必须保留，实际 %q", stored.BrowseResult)
	}
	var active model.SensitiveAccessGrant
	if err := db.Where("grant_id = ?", grant.GrantID).First(&active).Error; err != nil || active.Status != model.SensitiveAccessGrantStatusActive {
		t.Fatalf("事务回滚后授权必须保持 active: %+v err=%v", active, err)
	}
}

// TestClearExpiredBrowseResults 无论关联授权是否过期，都按浏览正文独立到期时间清理。
func TestClearExpiredBrowseResults(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	svc := newCommandSvc(db)
	grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	svc.SetSensitiveAccessGrants(grants)
	cmd, _, _ := seedActiveBrowseResult(t, db, grants)
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(-time.Second))
	if n, err := svc.ClearExpiredBrowseResults(time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("应清理一条到期浏览结果: n=%d err=%v", n, err)
	}
	stored, _ := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if stored.BrowseResult != "" {
		t.Fatalf("到期未消费正文必须清空，实际 %q", stored.BrowseResult)
	}
}

// TestClearExpiredBrowseResultsWithoutGrant 直执浏览没有 grant 时，过期正文仍必须清理。
func TestClearExpiredBrowseResultsWithoutGrant(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	svc := newCommandSvc(db)
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusFetched, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建浏览命令失败: %v", err)
	}
	if err := svc.ReceiveBrowseResult(agentauth.Identity{Namespace: "prod", ServerID: "lobby-1", IdentityID: "identity"}, cmd.ID, true, `{"content":"敏感正文"}`, ""); err != nil {
		t.Fatalf("无 grant 回传浏览结果失败: %v", err)
	}
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(-time.Second))
	if n, err := svc.ClearExpiredBrowseResults(time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("无 grant 的过期浏览正文应清理，n=%d err=%v", n, err)
	}
	stored, err := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if err != nil || stored.BrowseResult != "" || stored.Status != model.CommandStatusDone {
		t.Fatalf("应只清正文并保留 done 元数据，命令=%+v err=%v", stored, err)
	}
}

// TestClearCompletedUnreadBrowseResults 已完成但尚未读取的正文按独立到期时间清理。
func TestClearCompletedUnreadBrowseResults(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	svc := newCommandSvc(db)
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, BrowseResult: `{"content":"未读取正文"}`, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建未读取的 done 浏览命令失败: %v", err)
	}
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(-time.Second))
	if n, err := svc.ClearExpiredBrowseResults(time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("已完成未读取正文应清理，n=%d err=%v", n, err)
	}
	stored, err := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if err != nil || stored.BrowseResult != "" || stored.Status != model.CommandStatusDone {
		t.Fatalf("过期后应清正文并保留 done 状态，命令=%+v err=%v", stored, err)
	}
}

func ensureBrowseResultExpiryColumn(t *testing.T, db *gorm.DB) {
	t.Helper()
	if !db.Migrator().HasColumn("agent_command", "browse_result_expires_at") {
		if err := db.Exec("ALTER TABLE agent_command ADD COLUMN browse_result_expires_at datetime").Error; err != nil {
			t.Fatalf("添加浏览结果过期测试列失败: %v", err)
		}
	}
}

func setBrowseResultExpiry(t *testing.T, db *gorm.DB, commandID uint, expiresAt time.Time) {
	t.Helper()
	if err := db.Model(&model.AgentCommand{}).Where("id = ?", commandID).Update("browse_result_expires_at", expiresAt).Error; err != nil {
		t.Fatalf("设置浏览结果过期时间失败: %v", err)
	}
}

// TestReceiveBrowseResultRejectsMismatchedIdentity Agent 回传必须与命令的权威 namespace/server 绑定一致。
func TestReceiveBrowseResultRejectsMismatchedIdentity(t *testing.T) {
	db := newCommandSvcTestDB(t)
	svc := newCommandSvc(db)
	svc.SetSensitiveAccessGrants(NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db)))
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusFetched, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建浏览命令失败: %v", err)
	}
	identity := agentauth.Identity{Namespace: "prod", ServerID: "other", IdentityID: "identity"}
	if err := svc.ReceiveBrowseResult(identity, cmd.ID, true, `{}`, ""); !errors.Is(err, apperr.ErrCommandNotFound) {
		t.Fatalf("错身份回传必须拒绝，实际 %v", err)
	}
}

// allCommands 取全部命令行，供同包敏感命令测试断言生命周期。
func allCommands(t *testing.T, db *gorm.DB) []model.AgentCommand {
	t.Helper()
	var cmds []model.AgentCommand
	if err := db.Order("id asc").Find(&cmds).Error; err != nil {
		t.Fatalf("查命令失败: %v", err)
	}
	return cmds
}

// auditDetailContains 判断审计 detail 是否包含敏感正文片段。
func auditDetailContains(t *testing.T, db *gorm.DB, action, sub string) bool {
	t.Helper()
	var logs []model.AuditLog
	if err := db.Where("action = ?", action).Find(&logs).Error; err != nil {
		t.Fatalf("查审计失败: %v", err)
	}
	for _, log := range logs {
		if strings.Contains(log.Detail, sub) {
			return true
		}
	}
	return false
}

// ensureReadScopeTables 迁移读路径作用域校验所需的 namespace / server 表。
// 命令测试库默认只迁移命令与文件表；两张表位于同一共享内存库，需逐表清理避免跨用例残留。
func ensureReadScopeTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&model.Namespace{}, &model.Server{}); err != nil {
		t.Fatalf("迁移 namespace / server 表失败: %v", err)
	}
	for _, tbl := range []string{"server", "namespace"} {
		if err := db.Exec("DELETE FROM " + tbl).Error; err != nil {
			t.Fatalf("清表 %s 失败: %v", tbl, err)
		}
	}
}

// seedReadScopeServer 为指定 (namespace, serverId) 准备服务器行，供读路径反查命名空间归属。
func seedReadScopeServer(t *testing.T, db *gorm.DB, namespaceCode, serverID string) {
	t.Helper()
	var namespace model.Namespace
	if err := db.Where("code = ?", namespaceCode).First(&namespace).Error; err != nil {
		namespace = model.Namespace{Code: namespaceCode, Name: namespaceCode}
		if err := db.Create(&namespace).Error; err != nil {
			t.Fatalf("创建 namespace %s 失败: %v", namespaceCode, err)
		}
	}
	if err := db.Create(&model.Server{NamespaceID: namespace.ID, ServerID: serverID, Kind: "backend"}).Error; err != nil {
		t.Fatalf("创建 server %s/%s 失败: %v", namespaceCode, serverID, err)
	}
}

// countBrowseAudit 统计读正文类审计条数，供断言「拒绝读取不写成功审计」。
func countBrowseAudit(t *testing.T, db *gorm.DB, action string) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", action).Count(&n).Error; err != nil {
		t.Fatalf("统计审计失败: %v", err)
	}
	return n
}

// TestReadBrowseResultNamespaceScope 同名 serverId 跨 namespace 不能互相读到浏览正文。
// 修复前 ReadBrowseResult 只比对裸 serverId，prod 作用域可读到 test 环境同名实例的正文。
func TestReadBrowseResultNamespaceScope(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureReadScopeTables(t, db)
	seedReadScopeServer(t, db, "prod", "lobby-1")
	seedReadScopeServer(t, db, "test", "lobby-1")
	// lobby-2 只存在于 prod，用于验证缺省 namespace 时按 serverId 反查仍可读（v1 路由兼容）。
	seedReadScopeServer(t, db, "prod", "lobby-2")
	svc := newCommandSvc(db)

	const result = `{"path":"Demo/config.yml","content":"enabled: true\n"}`
	cmd := &model.AgentCommand{NamespaceCode: "test", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建 test 环境浏览命令失败: %v", err)
	}

	if _, err := svc.ReadBrowseResult(cmd.ID, "prod", "lobby-1", "alice", "127.0.0.1"); !errors.Is(err, apperr.ErrCommandNotFound) {
		t.Fatalf("跨 namespace 读取必须按不存在拒绝，实际 %v", err)
	}
	// 缺省 namespace 且同名 serverId 跨环境共存时无法消歧，必须拒绝而不是猜一条。
	if _, err := svc.ReadBrowseResult(cmd.ID, "", "lobby-1", "alice", "127.0.0.1"); !errors.Is(err, apperr.ErrCommandNotFound) {
		t.Fatalf("同名 serverId 跨环境歧义必须拒绝，实际 %v", err)
	}
	stored, err := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if err != nil || stored.BrowseResult != result {
		t.Fatalf("被拒绝的读取不得消费正文：%+v err=%v", stored, err)
	}
	if n := countBrowseAudit(t, db, model.ActionFileBrowseRead); n != 0 {
		t.Fatalf("被拒绝的读取不得写成功审计，实际 %d 条", n)
	}

	if got, err := svc.ReadBrowseResult(cmd.ID, "test", "lobby-1", "alice", "127.0.0.1"); err != nil || got != result {
		t.Fatalf("正确 namespace 应读到正文：got=%q err=%v", got, err)
	}

	// 唯一归属的 serverId 在缺省 namespace 时按反查结果读取，保持旧调用方兼容。
	unique := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-2", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(unique).Error; err != nil {
		t.Fatalf("创建 prod 环境浏览命令失败: %v", err)
	}
	if got, err := svc.ReadBrowseResult(unique.ID, "", "lobby-2", "alice", "127.0.0.1"); err != nil || got != result {
		t.Fatalf("唯一归属实例应在缺省 namespace 时反查成功：got=%q err=%v", got, err)
	}
}

// TestReadBrowseResultRejectsExpiredResult 正文过期后读路径必须直接拒绝：不返回正文、不写成功审计。
// 清理器周期等于正文 TTL，读路径不自校验等于过期正文最长还能多读一整个周期。
func TestReadBrowseResultRejectsExpiredResult(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	ensureReadScopeTables(t, db)
	seedReadScopeServer(t, db, "prod", "lobby-1")
	svc := newCommandSvc(db)

	const result = `{"path":"Demo/config.yml","content":"enabled: true\n"}`
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建已过期浏览命令失败: %v", err)
	}
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(-time.Second))

	got, err := svc.ReadBrowseResult(cmd.ID, "prod", "lobby-1", "alice", "127.0.0.1")
	if got != "" || !errors.Is(err, apperr.ErrSensitiveAccessConsumed) {
		t.Fatalf("过期正文必须按已消费拒绝，got=%q err=%v", got, err)
	}
	if n := countBrowseAudit(t, db, model.ActionFileBrowseRead); n != 0 {
		t.Fatalf("过期正文不得写成功读取审计，实际 %d 条", n)
	}
	stored, findErr := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if findErr != nil || stored.BrowseResult != result {
		t.Fatalf("读路径拒绝时不得消费正文，交由清理器回收：%+v err=%v", stored, findErr)
	}
}

// TestReadBrowseResultReturnsUnexpiredResult 未过期正文正常返回并清空；过期时间为空按无限制处理（兼容历史数据）。
func TestReadBrowseResultReturnsUnexpiredResult(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	ensureReadScopeTables(t, db)
	seedReadScopeServer(t, db, "prod", "lobby-1")
	svc := newCommandSvc(db)

	const result = `{"path":"Demo/config.yml","content":"enabled: true\n"}`
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建未过期浏览命令失败: %v", err)
	}
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(time.Minute))

	got, err := svc.ReadBrowseResult(cmd.ID, "prod", "lobby-1", "alice", "127.0.0.1")
	if err != nil || got != result {
		t.Fatalf("未过期正文应正常返回：got=%q err=%v", got, err)
	}
	stored, findErr := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if findErr != nil || stored.BrowseResult != "" {
		t.Fatalf("读取成功后应清空正文：%+v err=%v", stored, findErr)
	}
	if n := countBrowseAudit(t, db, model.ActionFileBrowseRead); n != 1 {
		t.Fatalf("读取成功应写入一条成功审计，实际 %d 条", n)
	}

	// 历史数据没有独立过期时间，nil 视为无过期限制但仍受其它校验约束。
	legacy := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatalf("创建历史浏览命令失败: %v", err)
	}
	if got, err := svc.ReadBrowseResult(legacy.ID, "prod", "lobby-1", "alice", "127.0.0.1"); err != nil || got != result {
		t.Fatalf("无过期时间的正文应可读：got=%q err=%v", got, err)
	}
}

// failAuditCreate 注册一个让审计落库失败的回调（仅影响 *model.AuditLog 的 INSERT）。
func failAuditCreate(t *testing.T, db *gorm.DB, cause error) {
	t.Helper()
	if err := db.Callback().Create().Before("gorm:create").Register(t.Name(), func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*model.AuditLog); ok {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatalf("注册审计失败回调失败: %v", err)
	}
}

// TestReadBrowseResultAuditFailFailsRequest 验证审计写失败时不返回浏览正文。
//
// 这是直读改造后最关键的一条负向护栏：正文可以不经审批直读，但「看了必留痕」不能失守。
// 一旦有人误删审计写入或把审计失败降级成日志，本用例会立刻变红。
func TestReadBrowseResultAuditFailFailsRequest(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	ensureReadScopeTables(t, db)
	seedReadScopeServer(t, db, "prod", "lobby-1")
	svc := newCommandSvc(db)
	const result = `{"path":"Demo/config.yml","content":"enabled: true\n"}`
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"Demo/config.yml"}`, BrowseResult: result, Operator: "alice"}
	if err := db.Create(cmd).Error; err != nil {
		t.Fatalf("创建已完成浏览命令失败: %v", err)
	}
	setBrowseResultExpiry(t, db, cmd.ID, time.Now().UTC().Add(time.Minute))
	failAuditCreate(t, db, errors.New("模拟审计不可用"))

	got, err := svc.ReadBrowseResult(cmd.ID, "prod", "lobby-1", "alice", "127.0.0.1")
	if err == nil {
		t.Fatal("审计写失败必须拒绝返回正文")
	}
	if got != "" {
		t.Fatalf("审计写失败时绝不应返回正文，实际 %q", got)
	}
	// 事务必须整体回滚：正文不能被「读了但没记」地清掉，也不能写下半条审计。
	stored, findErr := repository.NewAgentCommandRepository(db).FindByID(cmd.ID)
	if findErr != nil || stored.BrowseResult != result {
		t.Fatalf("审计失败必须回滚正文清理：%+v err=%v", stored, findErr)
	}
	if n := countBrowseAudit(t, db, model.ActionFileBrowseRead); n != 0 {
		t.Fatalf("审计失败不得留下成功读取审计，实际 %d 条", n)
	}
}

// TestReadBrowseResultRejectsUnavailableResult 验证不存在 / 类型不符 / 未完成 / 正文已被消费时一律不返回正文。
func TestReadBrowseResultRejectsUnavailableResult(t *testing.T) {
	db := newCommandSvcTestDB(t)
	ensureBrowseResultExpiryColumn(t, db)
	ensureReadScopeTables(t, db)
	seedReadScopeServer(t, db, "prod", "lobby-1")
	svc := newCommandSvc(db)

	cases := []struct {
		name   string
		cmd    *model.AgentCommand
		want   error
		absent bool
	}{
		{name: "类型不符", cmd: &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeTailLogs, Status: model.CommandStatusDone, BrowseResult: `{"content":"x"}`}, want: apperr.ErrCommandNotFound},
		{name: "尚未完成", cmd: &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusPending, Payload: `{"op":"file","path":"a.yml"}`, BrowseResult: `{"content":"x"}`}, want: apperr.ErrCommandNotFound},
		{name: "正文已消费", cmd: &model.AgentCommand{NamespaceCode: "prod", ServerID: "lobby-1", Type: model.CommandTypeFsBrowse, Status: model.CommandStatusDone, Payload: `{"op":"file","path":"a.yml"}`, BrowseResult: "", Operator: "alice"}, want: apperr.ErrSensitiveAccessConsumed},
	}
	for _, tc := range cases {
		if err := db.Create(tc.cmd).Error; err != nil {
			t.Fatalf("创建命令失败（%s）: %v", tc.name, err)
		}
		got, err := svc.ReadBrowseResult(tc.cmd.ID, "prod", "lobby-1", "alice", "127.0.0.1")
		if !errors.Is(err, tc.want) || got != "" {
			t.Fatalf("%s 应按 %v 拒绝且不返回正文，实际 got=%q err=%v", tc.name, tc.want, got, err)
		}
	}
	// 不存在的命令：按不存在拒绝（不区分「无权限」，避免枚举探测）。
	if got, err := svc.ReadBrowseResult(999999, "prod", "lobby-1", "alice", "127.0.0.1"); !errors.Is(err, apperr.ErrCommandNotFound) || got != "" {
		t.Fatalf("不存在的命令应拒绝且不返回正文，实际 got=%q err=%v", got, err)
	}
	if n := countBrowseAudit(t, db, model.ActionFileBrowseRead); n != 0 {
		t.Fatalf("被拒绝的读取不得写成功审计，实际 %d 条", n)
	}
}
