//go:build e2e

package harness

import (
	"net"
	"strconv"
	"testing"
	"time"
)

// TestE2ETemplatesStartDirectoryRuntime launches the real Paper and Bungee
// topology. The mc-testkit process consumes both node templates at startup.
// A successful runtime identity from each agent proves that TabooLib loaded
// the template repositories and completed plugin bootstrap. The test observes
// generated runtime state instead of inspecting template files on disk.
func TestE2ETemplatesStartDirectoryRuntime(t *testing.T) {
	repoRoot, err := RepoRoot()
	if err != nil {
		t.Fatalf("定位仓库根失败：%v", err)
	}

	backendIdentity := AgentIdentityPath(BackendRunDir(repoRoot))
	proxyIdentity := AgentIdentityPath(ProxyRunDir(repoRoot))
	ClearStaleAgentIdentityFile(t, backendIdentity)
	ClearStaleAgentIdentityFile(t, proxyIdentity)

	backendPort := freeTCPPort(t)
	proxyPort := freeTCPPort(t)
	proc, err := StartGradleTask(repoRoot, ":agent-e2e:serveDirectory", []string{
		"-Pe2eMcPort=" + strconv.Itoa(backendPort),
		"-Pe2eProxyPort=" + strconv.Itoa(proxyPort),
		"-x", "detekt",
		"-x", "ktlintMainSourceSetCheck",
		"-x", "ktlintKotlinScriptCheck",
		"-x", "ktlintTestSourceSetCheck",
		"-x", "runKtlintCheckOverMainSourceSet",
		"-x", "runKtlintCheckOverTestSourceSet",
		"-x", "runKtlintCheckOverKotlinScripts",
		"-Pkotlin.incremental=false",
	}, nil, "e2e-template-runtime")
	if err != nil {
		t.Fatalf("启动真实 Paper/Bungee 拓扑失败：%v", err)
	}
	CleanupGradle(t, proc)

	const startupWait = 18 * time.Minute
	if _, err := WaitAgentIdentityID(backendIdentity, startupWait, proc); err != nil {
		t.Fatalf("Paper 运行时未生成 BeaconAgent 身份，模板依赖初始化失败：%v", err)
	}
	if _, err := WaitAgentIdentityID(proxyIdentity, startupWait, proc); err != nil {
		t.Fatalf("Bungee 运行时未生成 BeaconAgent 身份，模板依赖初始化失败：%v", err)
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("分配 E2E 临时端口失败：%v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
