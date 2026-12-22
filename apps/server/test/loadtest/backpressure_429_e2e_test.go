//go:build e2e && loadtest

// 429 背压边界 e2e 的共享装配与 HTTP 辅助（供 backpressure_429_ingest_test.go 使用）。
//
// 交付数据面的上传/下载限流用例已随配置交付能力一起删除；本文件只保留仍然被核心链路
// （v2 连接上报队列）复用的真实进程装配、身份注册与请求辅助，避免用例间重复造轮子。
package loadtest_e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/wcpe/Beacon/apps/server/test/e2e/harness"
)

const (
	// bp429RequestTimeout 是普通请求（设置写入 / 上报请求 / 指标抓取）的上限。
	bp429RequestTimeout = 30 * time.Second
)

// bp429EnvConfig 是一次 e2e 的隔离参数（不同用例取不同值，保证可并行运行互不覆盖）。
type bp429EnvConfig struct {
	DBName    string // sqlite 库文件名（.tmp/loadtest/ 下）
	LogPrefix string // 控制面日志前缀（.tmp/<prefix>.{out,err}.log）
	BinName   string // 控制面二进制文件名（.tmp/loadtest/ 下，避免与他人共用输出路径被覆盖）
	Namespace string // v2 namespace code
}

// bp429Identity 是一次真实 agent 身份的凭据（双 header 鉴权：token + identity，bootId 参与陈旧判定）。
type bp429Identity struct {
	AccessToken string
	IdentityID  string
	BootID      string
	ServerID    string
}

// bp429Env 是一次真实链路 e2e 的共享装配结果。
type bp429Env struct {
	cp         *harness.ControlPlane
	baseURL    string
	adminToken string
	stderrPath string
	namespace  string
	ident      bp429Identity
}

// bp429Setup 装配真实链路：独立 sqlite 库 + 独立二进制 + 控制面进程 + v2 namespace + active 身份。
func bp429Setup(t *testing.T, cfg bp429EnvConfig) *bp429Env {
	t.Helper()
	adminPass := requireEnv(t, "E2E_ADMIN_PASS")
	authSecret := requireEnv(t, "E2E_AUTH_SECRET")

	repoRoot, err := harness.RepoRoot()
	if err != nil {
		t.Fatalf("定位仓库根失败：%v", err)
	}
	workDir := filepath.Join(repoRoot, ".tmp", "loadtest")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("创建压测工作目录失败：%v", err)
	}
	bp429RemoveStaleDB(t, workDir, cfg.DBName)
	t.Cleanup(func() { bp429CleanupDBFiles(t, workDir, cfg.DBName) })

	t.Log("== 构建控制面二进制（独立输出路径，不与他人共用）==")
	binPath := filepath.Join(workDir, cfg.BinName)
	if err := buildBeaconTo(repoRoot, binPath); err != nil {
		t.Fatalf("构建控制面失败：%v", err)
	}
	t.Cleanup(func() { bp429RemoveFile(binPath) })

	t.Log("== 起控制面（独立 sqlite + 动态端口）==")
	dbPath := filepath.Join(workDir, cfg.DBName)
	cpCfg := harness.ControlPlaneConfig{
		BinPath: binPath, RepoRoot: repoRoot,
		DBDriver: "sqlite", DBDSN: dbPath,
		AdminPassword: adminPass, AuthSecret: authSecret, BootstrapToken: bootstrapToken,
		LogPrefix: cfg.LogPrefix,
		// 保留访问日志（默认 WARN 会压掉）：429 在控制面日志里留痕是证据链的一环。
		ExtraEnv: map[string]string{"BEACON_LOG_LEVEL": "INFO"},
	}
	cp, baseURL, metricsBase := startControlPlaneWithMetrics(t, cpCfg, controlPlaneStartAttempts)
	harness.CleanupControlPlane(t, cp)
	stdoutPath, stderrPath := cp.LogPaths()
	t.Logf("控制面已就绪：%s（日志：%s / %s）；抓取端点：%s/metrics", baseURL, stdoutPath, stderrPath, metricsBase)

	adminToken, err := harness.Login(baseURL, adminUser, adminPass, cp)
	if err != nil {
		t.Fatalf("管理员登录失败：%v", err)
	}

	// 独立 v2 namespace（复用既有引导 helper：建空间 → 注册身份 → 审批成 active）。
	accessToken, nsCode := createV2Namespace(t, baseURL, adminToken, cfg.Namespace, cp)
	ident := bp429RegisterIdentity(t, cp, baseURL, adminToken, accessToken)
	t.Logf("前置完成：namespace=%s source=%s identity=%s", nsCode, ident.ServerID, ident.IdentityID)
	return &bp429Env{
		cp: cp, baseURL: baseURL, adminToken: adminToken, stderrPath: stderrPath,
		namespace: nsCode, ident: ident,
	}
}

// bp429RemoveStaleDB 只清理指定用例自己的库文件（含 WAL / SHM）。
// 刻意不复用 removeStaleDB：那个 helper 会清目录下全部 *.db*，会误删并行运行的主压测库。
func bp429RemoveStaleDB(t *testing.T, dir, dbName string) {
	t.Helper()
	if err := bp429RemoveDBFiles(dir, dbName); err != nil {
		t.Fatalf("清理库文件失败：%v", err)
	}
}

// bp429CleanupDBFiles 是收尾用的非致命版本：删不掉只记日志（收尾失败不该让用例结果变红）。
func bp429CleanupDBFiles(t *testing.T, dir, dbName string) {
	t.Helper()
	if err := bp429RemoveDBFiles(dir, dbName); err != nil {
		t.Logf("收尾：清理库文件失败（可手工删除）：%v", err)
	}
}

// bp429RemoveDBFiles 删除某用例的库文件三件套（主库 / WAL / SHM），已不存在视为成功。
func bp429RemoveDBFiles(dir, dbName string) error {
	base := filepath.Join(dir, dbName)
	for _, path := range []string{base, base + "-wal", base + "-shm"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("删除 %s：%w", path, err)
		}
	}
	return nil
}

// bp429RemoveFile 删除单个文件（收尾用）；不存在或删不掉都不影响用例结果。
func bp429RemoveFile(path string) {
	_ = os.Remove(path)
}

// bp429RegisterIdentity 注册一个 v2 身份并审批成 active（复用既有引导 helper，走真实审批链路）。
func bp429RegisterIdentity(t *testing.T, cp *harness.ControlPlane, baseURL, adminToken, accessToken string) bp429Identity {
	t.Helper()
	serverID := "bp429-source"
	identityID := uuid.NewString() // v4，满足服务端 validUUID（UUIDv4 正则）
	bootID := uuid.NewString()
	registerV2Proxy(t, baseURL, accessToken, identityID, serverID, bootID, 25677, cp)
	activateV2Identity(t, baseURL, adminToken, identityID, serverID, cp)
	return bp429Identity{AccessToken: accessToken, IdentityID: identityID, BootID: bootID, ServerID: serverID}
}

// bp429SetAgentHeaders 给请求挂上 v2 agent 数据面鉴权所需的双 header（+ bootId 供陈旧判定）。
func bp429SetAgentHeaders(req *http.Request, ident bp429Identity) {
	req.Header.Set("X-Beacon-Token", ident.AccessToken)
	req.Header.Set("X-Beacon-Identity", ident.IdentityID)
	req.Header.Set("X-Beacon-Boot", ident.BootID)
}

// bp429Do 执行一次受 guard 保护的请求并读全响应体（请求层失败即 Fatal，不静默）。
// 读完立刻关掉原始 Body 以归还连接，再用可重读副本顶替，调用方仍可自行读取。
func bp429Do(t *testing.T, cp *harness.ControlPlane, req *http.Request) (*http.Response, []byte) {
	t.Helper()
	resp, err := harness.DoRequestWithGuard(req, bp429RequestTimeout, cp)
	if err != nil {
		t.Fatalf("%s %s 请求失败：%v", req.Method, req.URL.Path, err)
	}
	raw, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil {
		t.Fatalf("读 %s %s 响应体失败：%v（HTTP %d）", req.Method, req.URL.Path, readErr, resp.StatusCode)
	}
	if closeErr != nil {
		t.Fatalf("关闭 %s %s 响应体失败：%v", req.Method, req.URL.Path, closeErr)
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp, raw
}

// bp429ErrorCode 从统一错误体 {code,message,traceId} 中取出业务码。
func bp429ErrorCode(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析错误响应体失败（%q）：%v", bp429Snippet(raw), err)
	}
	return body.Code
}

// bp429Snippet 截断响应片段便于日志 / 失败信息阅读（不打印超大响应体）。
func bp429Snippet(raw []byte) string {
	const limit = 300
	text := string(bytes.TrimSpace(raw))
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
