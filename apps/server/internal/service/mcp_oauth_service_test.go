package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

func newMCPOAuthServiceTest(t *testing.T) (*MCPOAuthService, *repository.MCPOAuthRepository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&model.MCPOAuthClient{}, &model.MCPAccessToken{}, &model.AuditLog{}); err != nil {
		t.Fatalf("迁移 MCP OAuth 测试表失败: %v", err)
	}
	repo := repository.NewMCPOAuthRepository(db)
	return NewMCPOAuthService(db, repo, repository.NewAuditLogRepository(db)), repo, db
}

func newMCPOAuthApprovalTest(t *testing.T) (*MCPOAuthService, *ApprovalService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开审批测试数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&model.MCPOAuthClient{}, &model.MCPOAuthClientChange{}, &model.MCPAccessToken{}, &model.ApprovalRequest{}, &model.ApprovalExecutionReceipt{}, &model.AuditLog{}); err != nil {
		t.Fatalf("迁移 MCP 审批测试表失败: %v", err)
	}
	registry := authz.NewApprovalRegistry()
	oauth := NewMCPOAuthService(db, repository.NewMCPOAuthRepository(db), repository.NewAuditLogRepository(db))
	approval := NewApprovalService(db, repository.NewApprovalRequestRepository(db), repository.NewAuditLogRepository(db), registry)
	oauth.SetApprovalService(approval)
	RegisterMCPOAuthApprovalAdapters(registry, oauth)
	return oauth, approval, db
}

func TestMCPOAuthCreateApprovalAppliesClientAndNeverPersistsPlaintext(t *testing.T) {
	oauth, approval, db := newMCPOAuthApprovalTest(t)
	created, err := oauth.RequestCreate("部署机器人", model.MCPClientProfileAutomation, "需要连接控制面", "mcp-create-1", auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("创建 MCP 客户端审批失败: %v", err)
	}
	if !strings.HasPrefix(created.ClientSecret, mcpSecretPrefix) {
		t.Fatalf("首次响应应含一次性 secret，实际 %q", created.ClientSecret)
	}
	var request model.ApprovalRequest
	if err := db.Where("request_id = ?", created.ApprovalRequestID).First(&request).Error; err != nil {
		t.Fatalf("查询审批请求失败: %v", err)
	}
	if strings.Contains(request.Payload, created.ClientSecret) || strings.Contains(request.Payload, mcpHash(created.ClientSecret)) {
		t.Fatalf("审批载荷泄露 secret 或 hash: %s", request.Payload)
	}
	repeated, err := oauth.RequestCreate("部署机器人", model.MCPClientProfileAutomation, "需要连接控制面", "mcp-create-1", auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil || repeated.ApprovalRequestID != created.ApprovalRequestID || repeated.ClientSecret != "" {
		t.Fatalf("幂等重试只能返回原 request ID 且不能重放 secret: ticket=%+v err=%v", repeated, err)
	}
	if _, err := approval.Approve(created.ApprovalRequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("批准 MCP 客户端审批失败: %v", err)
	}
	if processed, err := NewApprovalWorker(approval).RunOnce(); err != nil || processed != 1 {
		t.Fatalf("worker 应执行一次，processed=%d err=%v", processed, err)
	}
	var client model.MCPOAuthClient
	if err := db.Where("client_id = ?", created.ClientID).First(&client).Error; err != nil || client.Status != model.MCPClientStatusActive || client.SecretVersion != 1 {
		t.Fatalf("已批准客户端状态不符: client=%+v err=%v", client, err)
	}
	if _, _, _, err := oauth.IssueAccessToken(created.ClientID, created.ClientSecret, "https://beacon.example/admin/v2/mcp", "observer"); err != nil {
		t.Fatalf("批准后 secret 应可换取 token: %v", err)
	}
	var receipt model.ApprovalExecutionReceipt
	if err := db.Where("request_id = ?", created.ApprovalRequestID).First(&receipt).Error; err != nil || receipt.ResultRef != created.ClientID {
		t.Fatalf("领域写入应与 receipt 同事务完成: receipt=%+v err=%v", receipt, err)
	}
}

func TestMCPOAuthWithdrawInvalidatesPendingChange(t *testing.T) {
	oauth, approval, db := newMCPOAuthApprovalTest(t)
	created, err := oauth.RequestCreate("观察者", model.MCPClientProfileObserver, "需要只读访问", "mcp-withdraw-1", auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("创建审批失败: %v", err)
	}
	requester := auth.HumanPrincipal("alice")
	if _, err := approval.Withdraw(created.ApprovalRequestID, requester, "127.0.0.1"); err != nil {
		t.Fatalf("撤回审批失败: %v", err)
	}
	var change model.MCPOAuthClientChange
	if err := db.Where("approval_request_id = ?", created.ApprovalRequestID).First(&change).Error; err != nil || change.Status != model.MCPClientChangeInvalidated {
		t.Fatalf("撤回应使待应用变更失效: change=%+v err=%v", change, err)
	}
	if _, err := oauth.RequestCreate("不同名称", model.MCPClientProfileObserver, "需要只读访问", "mcp-withdraw-1", auth.HumanPrincipal("alice"), "127.0.0.1"); !errors.Is(err, apperr.ErrIdempotencyKeyReused) {
		t.Fatalf("同幂等键改变语义应拒绝，实际 %v", err)
	}
}

func TestMCPOAuthIssueAndVerifyAudienceBoundToken(t *testing.T) {
	svc, repo, _ := newMCPOAuthServiceTest(t)
	secret, hash, err := NewMCPClientSecret()
	if err != nil {
		t.Fatalf("生成客户端 secret 失败: %v", err)
	}
	if err := repo.CreateClient(&model.MCPOAuthClient{ClientID: secret.ClientID, DisplayName: "自动化", SecretHash: hash, SecretPrefix: secret.Prefix, Profile: model.MCPClientProfileAutomation, Status: model.MCPClientStatusActive, SecretVersion: 1, CreatedBy: "human:admin"}); err != nil {
		t.Fatalf("创建测试客户端失败: %v", err)
	}
	const audience = "https://beacon.example/admin/v2/mcp"
	token, ttl, principal, err := svc.IssueAccessToken(secret.ClientID, secret.Secret, audience, "observer")
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}
	if ttl != mcpAccessTokenTTL || principal.Kind != auth.PrincipalKindMCP || principal.Role != model.MCPClientProfileAutomation {
		t.Fatalf("签发主体或有效期不符: ttl=%s principal=%+v", ttl, principal)
	}
	if _, err := svc.VerifyAccessToken(token, audience); err != nil {
		t.Fatalf("合法 audience 的 token 应通过: %v", err)
	}
	if _, err := svc.VerifyAccessToken(token, "https://beacon.example/admin/v2/other"); err == nil {
		t.Fatal("错误 audience 不应通过 token 校验")
	}
}

func TestMCPOAuthRotationVersionImmediatelyInvalidatesOldToken(t *testing.T) {
	svc, repo, db := newMCPOAuthServiceTest(t)
	secret, hash, err := NewMCPClientSecret()
	if err != nil {
		t.Fatalf("生成客户端 secret 失败: %v", err)
	}
	client := &model.MCPOAuthClient{ClientID: secret.ClientID, DisplayName: "只读", SecretHash: hash, SecretPrefix: secret.Prefix, Profile: model.MCPClientProfileObserver, Status: model.MCPClientStatusActive, SecretVersion: 1, CreatedBy: "human:admin"}
	if err := repo.CreateClient(client); err != nil {
		t.Fatalf("创建测试客户端失败: %v", err)
	}
	const audience = "https://beacon.example/admin/v2/mcp"
	token, _, _, err := svc.IssueAccessToken(secret.ClientID, secret.Secret, audience, "")
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}
	if err := db.Model(&model.MCPOAuthClient{}).Where("client_id = ?", secret.ClientID).Update("secret_version", 2).Error; err != nil {
		t.Fatalf("模拟轮换失败: %v", err)
	}
	if _, err := svc.VerifyAccessToken(token, audience); err == nil {
		t.Fatal("轮换后的旧 token 不应通过")
	}
}

func TestMCPOAuthRejectsExpiredToken(t *testing.T) {
	svc, repo, db := newMCPOAuthServiceTest(t)
	secret, hash, err := NewMCPClientSecret()
	if err != nil {
		t.Fatalf("生成客户端 secret 失败: %v", err)
	}
	if err := repo.CreateClient(&model.MCPOAuthClient{ClientID: secret.ClientID, DisplayName: "只读", SecretHash: hash, SecretPrefix: secret.Prefix, Profile: model.MCPClientProfileObserver, Status: model.MCPClientStatusActive, SecretVersion: 1, CreatedBy: "human:admin"}); err != nil {
		t.Fatalf("创建测试客户端失败: %v", err)
	}
	const audience = "https://beacon.example/admin/v2/mcp"
	token, _, _, err := svc.IssueAccessToken(secret.ClientID, secret.Secret, audience, "")
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}
	if err := db.Model(&model.MCPAccessToken{}).Where("client_id = ?", secret.ClientID).Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatalf("模拟过期失败: %v", err)
	}
	if _, err := svc.VerifyAccessToken(token, audience); err == nil {
		t.Fatal("过期 token 不应通过")
	}
}

// seedMCPActiveClient 落一行 active 客户端，返回其一次性明文 secret（含入库展示前缀）。
func seedMCPActiveClient(t *testing.T, repo *repository.MCPOAuthRepository, displayName, profile string) MCPClientSecret {
	t.Helper()
	secret, hash, err := NewMCPClientSecret()
	if err != nil {
		t.Fatalf("生成客户端 secret 失败: %v", err)
	}
	client := &model.MCPOAuthClient{ClientID: secret.ClientID, DisplayName: displayName, SecretHash: hash, SecretPrefix: secret.Prefix, Profile: profile, Status: model.MCPClientStatusActive, SecretVersion: 1, CreatedBy: "human:admin"}
	if err := repo.CreateClient(client); err != nil {
		t.Fatalf("创建测试客户端失败: %v", err)
	}
	return secret
}

// TestMCPOAuthVerifyClientSecretAcceptsActiveClient 覆盖「客户端凭据直连」的放行路径：
// mcs_ 客户端 secret 可直接作为 bearer，主体按客户端记录构造，且凭据可反复使用
// （不签发也不消费 token，故没有 15 分钟过期）。
func TestMCPOAuthVerifyClientSecretAcceptsActiveClient(t *testing.T) {
	svc, repo, _ := newMCPOAuthServiceTest(t)
	secret := seedMCPActiveClient(t, repo, "长驻客户端", model.MCPClientProfileAutomation)
	const audience = "https://beacon.example/admin/v2/mcp"
	principal, err := svc.VerifyAccessToken(secret.Secret, audience)
	if err != nil {
		t.Fatalf("客户端 secret 直连应通过: %v", err)
	}
	if principal.Kind != auth.PrincipalKindMCP || principal.ID != secret.ClientID ||
		principal.DisplayName != "长驻客户端" || principal.Role != model.MCPClientProfileAutomation {
		t.Fatalf("直连主体应与客户端记录一致: %+v", principal)
	}
	if _, err := svc.VerifyAccessToken(secret.Secret, audience); err != nil {
		t.Fatalf("直连凭据应可重复使用: %v", err)
	}
}

// TestMCPOAuthVerifyClientSecretRejectsBadCredentials 表驱动覆盖拒绝路径：前缀命中但哈希不匹配、
// 非 mcs_ 前缀（必须仍走 access token 路径而被拒）、短于前缀长度、空凭据。
func TestMCPOAuthVerifyClientSecretRejectsBadCredentials(t *testing.T) {
	svc, repo, _ := newMCPOAuthServiceTest(t)
	secret := seedMCPActiveClient(t, repo, "只读", model.MCPClientProfileObserver)
	const audience = "https://beacon.example/admin/v2/mcp"
	// 先确认该前缀确实能命中候选行，否则「前缀对但 secret 错」会因候选为空而变成假通过。
	candidates, err := repo.FindClientsBySecretPrefix(secret.Prefix)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("测试前置不成立：前缀应命中 1 个候选，实际 %d 个 err=%v", len(candidates), err)
	}
	cases := []struct {
		name       string
		credential string
	}{
		// 前缀与入库行一致、后缀不同：前缀能命中候选，但完整 secret 的哈希对不上。
		{"前缀对但 secret 错", secret.Prefix + strings.Repeat("A", 43)},
		// mct_ 形状的串不得被直连分支吞下，仍按 access token 查库后拒绝。
		{"非 mcs_ 前缀仍走 token 路径", mcpTokenPrefix + strings.Repeat("B", 43)},
		{"短于展示前缀长度", mcpSecretPrefix + "abc"},
		{"空凭据", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.VerifyAccessToken(tc.credential, audience); !errors.Is(err, apperr.ErrAdminUnauthorized) {
				t.Fatalf("应回 401 拒绝，实际 %v", err)
			}
		})
	}
	// 拒绝错误凭据后合法 secret 仍可用，确认拒绝分支未破坏正常路径。
	if _, err := svc.VerifyAccessToken(secret.Secret, audience); err != nil {
		t.Fatalf("错误凭据被拒不应影响合法 secret: %v", err)
	}
}

// TestMCPOAuthVerifyClientSecretRejectsRevokedClient 覆盖吊销对直连凭据即时生效：
// client 转 revoked 后下一次校验立即拒绝，无需等待任何缓存或 TTL 到期。
func TestMCPOAuthVerifyClientSecretRejectsRevokedClient(t *testing.T) {
	svc, repo, db := newMCPOAuthServiceTest(t)
	secret := seedMCPActiveClient(t, repo, "待吊销", model.MCPClientProfileAutomation)
	const audience = "https://beacon.example/admin/v2/mcp"
	if _, err := svc.VerifyAccessToken(secret.Secret, audience); err != nil {
		t.Fatalf("吊销前直连应通过: %v", err)
	}
	if err := db.Model(&model.MCPOAuthClient{}).Where("client_id = ?", secret.ClientID).Update("status", model.MCPClientStatusRevoked).Error; err != nil {
		t.Fatalf("模拟吊销失败: %v", err)
	}
	if _, err := svc.VerifyAccessToken(secret.Secret, audience); !errors.Is(err, apperr.ErrAdminUnauthorized) {
		t.Fatalf("已吊销客户端的 secret 不应通过，实际 %v", err)
	}
}

// TestMCPOAuthVerifyClientSecretRotationInvalidatesOldSecret 覆盖轮换对直连凭据即时生效。
// 这里按 mcp_oauth_approval.go 的实际落库动作模拟轮换：改写 secret_hash 与 secret_prefix
// 并递增 secret_version；旧 secret 随即失效，新 secret 生效且仍指向同一 client。
func TestMCPOAuthVerifyClientSecretRotationInvalidatesOldSecret(t *testing.T) {
	svc, repo, db := newMCPOAuthServiceTest(t)
	old := seedMCPActiveClient(t, repo, "待轮换", model.MCPClientProfileObserver)
	const audience = "https://beacon.example/admin/v2/mcp"
	rotated, rotatedHash, err := NewMCPClientSecret()
	if err != nil {
		t.Fatalf("生成轮换 secret 失败: %v", err)
	}
	updates := map[string]any{"secret_hash": rotatedHash, "secret_prefix": rotated.Prefix, "secret_version": 2}
	if err := db.Model(&model.MCPOAuthClient{}).Where("client_id = ?", old.ClientID).Updates(updates).Error; err != nil {
		t.Fatalf("模拟轮换失败: %v", err)
	}
	if _, err := svc.VerifyAccessToken(old.Secret, audience); !errors.Is(err, apperr.ErrAdminUnauthorized) {
		t.Fatalf("轮换后旧 secret 不应通过，实际 %v", err)
	}
	principal, err := svc.VerifyAccessToken(rotated.Secret, audience)
	if err != nil {
		t.Fatalf("轮换后新 secret 应通过: %v", err)
	}
	if principal.ID != old.ClientID || principal.Role != model.MCPClientProfileObserver {
		t.Fatalf("新 secret 应指向同一 client 与其 profile: %+v", principal)
	}
}

// TestMCPOAuthRequestCredentialChangeDistinguishesPreconditions 验证四类前置失败各自返回
// 可区分的错误码，而不是合并成一个泛化 403。
//
// 动机：这四类失败的正确处置完全不同——无审批服务要去查部署，非人类主体要换主体，
// 缺原因要补原因，缺幂等键要补请求头。此前统一回 ErrForbidden（文案「只读密钥无权执行写操作」），
// 会把调用方引向排查权限，方向完全错误。
func TestMCPOAuthRequestCredentialChangeDistinguishesPreconditions(t *testing.T) {
	const (
		reason = "需要连接控制面"
		key    = "mcp-precond-1"
	)
	cases := []struct {
		name      string
		reason    string
		key       string
		principal auth.Principal
		want      *apperr.Error
	}{
		{"缺原因", " ", key, auth.HumanPrincipal("alice"), apperr.ErrReasonRequired},
		{"缺幂等键", reason, "", auth.HumanPrincipal("alice"), apperr.ErrIdempotencyKeyRequired},
		{"非人类主体", reason, key, auth.MCPPrincipal("mcp_robot", "自动化", model.MCPClientProfileAutomation), apperr.ErrHumanOnlyOperation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oauth, _, _ := newMCPOAuthApprovalTest(t)
			_, err := oauth.RequestCreate("机器人", model.MCPClientProfileObserver, tc.reason, tc.key, tc.principal, "127.0.0.1")
			if err == nil {
				t.Fatal("应拒绝，实际通过")
			}
			var ae *apperr.Error
			if !errors.As(err, &ae) {
				t.Fatalf("应为 *apperr.Error，实际 %T", err)
			}
			if ae.Code != tc.want.Code {
				t.Fatalf("错误码应为 %q，实际 %q（文案 %q）", tc.want.Code, ae.Code, ae.Message)
			}
			// 明确不得退化为泛化 403 文案，否则等于回到修复前。
			if ae.Code == apperr.ErrForbidden.Code {
				t.Fatalf("不应复用泛化 %q", apperr.ErrForbidden.Code)
			}
		})
	}
}

// TestMCPOAuthRequestCredentialChangeWithoutApprovalIsInternal 覆盖第四类分支：审批服务未装配。
//
// 装配缺失是服务端问题（500 INTERNAL），不能与调用方的前置失败（400 / 403）混用同一个码，
// 否则调用方会去核对参数或权限，而真实原因是部署未接线。
func TestMCPOAuthRequestCredentialChangeWithoutApprovalIsInternal(t *testing.T) {
	// 刻意不调用 SetApprovalService：模拟装配缺失。
	oauth, _, _ := newMCPOAuthServiceTest(t)
	_, err := oauth.RequestCreate("机器人", model.MCPClientProfileObserver, "合法原因", "mcp-precond-no-approval", auth.HumanPrincipal("alice"), "127.0.0.1")
	if !errors.Is(err, apperr.ErrInternal) {
		t.Fatalf("审批服务未装配应回 500 INTERNAL，实际 %v", err)
	}
	if errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("装配缺失不应报成调用方越权（%q）", apperr.ErrForbidden.Code)
	}
}

// TestMCPOAuthRequestCredentialChangeHumanStillWorks 保证收敛错误码后正常人类提审不受影响。
func TestMCPOAuthRequestCredentialChangeHumanStillWorks(t *testing.T) {
	oauth, _, _ := newMCPOAuthApprovalTest(t)
	ticket, err := oauth.RequestCreate("正常机器人", model.MCPClientProfileObserver, "合法原因", "mcp-precond-ok", auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("人类主体带齐参数应成功，实际 %v", err)
	}
	if ticket.ApprovalRequestID == "" || ticket.ClientSecret == "" {
		t.Fatalf("应返回票据与一次性明文，实际 %+v", ticket)
	}
}

// TestMCPOAuthListClientsPageFiltersAndTotal 验证客户端清单支持关键字、profile、status 交集，
// 并按创建时间与数据库主键稳定排序返回 total。
func TestMCPOAuthListClientsPageFiltersAndTotal(t *testing.T) {
	svc, repo, _ := newMCPOAuthServiceTest(t)
	seed := []struct {
		name    string
		prefix  string
		profile string
		status  string
		at      time.Time
	}{
		{"自动化生产", "mcs_prod", model.MCPClientProfileAutomation, model.MCPClientStatusActive, time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)},
		{"自动化测试", "mcs_test", model.MCPClientProfileAutomation, model.MCPClientStatusRevoked, time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)},
		{"只读生产", "mcs_read", model.MCPClientProfileObserver, model.MCPClientStatusActive, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)},
	}
	for i, item := range seed {
		secret, hash, err := NewMCPClientSecret()
		if err != nil {
			t.Fatalf("生成测试凭据失败: %v", err)
		}
		client := &model.MCPOAuthClient{
			ClientID: secret.ClientID, DisplayName: item.name, SecretHash: hash, SecretPrefix: item.prefix,
			Profile: item.profile, Status: item.status, SecretVersion: 1, CreatedBy: "human:test",
			CreatedAt: item.at, UpdatedAt: item.at,
		}
		if err := repo.CreateClient(client); err != nil {
			t.Fatalf("创建第 %d 个测试客户端失败: %v", i, err)
		}
	}

	page, err := svc.ListClientsPage(MCPClientListParams{Keyword: "生产", Profile: model.MCPClientProfileAutomation, Page: 1, PageSize: 1}, auth.HumanPrincipal("admin"))
	if err != nil {
		t.Fatalf("筛选客户端失败: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].DisplayName != "自动化生产" {
		t.Fatalf("关键字/profile 交集不符: total=%d items=%+v", page.Total, page.Items)
	}
	page, err = svc.ListClientsPage(MCPClientListParams{Keyword: "mcs_test", Status: model.MCPClientStatusRevoked, Page: 1, PageSize: 20}, auth.HumanPrincipal("admin"))
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].DisplayName != "自动化测试" {
		t.Fatalf("secret 前缀/status 筛选不符: page=%+v err=%v", page, err)
	}
	page, err = svc.ListClientsPage(MCPClientListParams{Page: 1, PageSize: 2}, auth.HumanPrincipal("admin"))
	if err != nil || page.Total != 3 || len(page.Items) != 2 || page.Items[0].DisplayName != "自动化生产" || page.Items[1].DisplayName != "自动化测试" {
		t.Fatalf("分页或稳定排序不符: page=%+v err=%v", page, err)
	}
	if _, err := svc.ListClientsPage(MCPClientListParams{Profile: "unknown"}, auth.HumanPrincipal("admin")); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("非法 profile 应返回 INVALID_PARAM，实际 %v", err)
	}
}
