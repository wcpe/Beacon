package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestMCPConfigProductionModeDefaultsOffAndParsesYAML 验证生产模式开关（FR-237）：
// 默认关闭（零值，行为与既有完全一致），且 yaml 键 production-mode 可被正确解析。
func TestMCPConfigProductionModeDefaultsOffAndParsesYAML(t *testing.T) {
	if Default().MCP.ProductionMode {
		t.Fatal("MCP 生产模式必须默认关闭")
	}
	var cfg Config
	if err := yaml.Unmarshal([]byte("mcp:\n  production-mode: true\n"), &cfg); err != nil {
		t.Fatalf("解析 mcp.production-mode 失败: %v", err)
	}
	if !cfg.MCP.ProductionMode {
		t.Fatal("mcp.production-mode: true 未被解析为开启")
	}
}

func TestMCPConfigEnabledRequiresHTTPSBaseAndTrustedProxy(t *testing.T) {
	valid := validMCPConfigBase()
	valid.MCP = MCPConfig{Enabled: true, PublicBaseURL: "https://beacon.example", TrustedProxyCIDRs: []string{"192.0.2.0/24"}}
	if err := valid.validate(); err != nil {
		t.Fatalf("合法 MCP 配置不应失败: %v", err)
	}
	for _, candidate := range []MCPConfig{{Enabled: true, PublicBaseURL: "http://beacon.example", TrustedProxyCIDRs: []string{"192.0.2.0/24"}}, {Enabled: true, PublicBaseURL: "https://beacon.example/admin", TrustedProxyCIDRs: []string{"192.0.2.0/24"}}, {Enabled: true, PublicBaseURL: "https://beacon.example"}} {
		cfg := validMCPConfigBase()
		cfg.MCP = candidate
		if err := cfg.validate(); err == nil {
			t.Fatalf("不安全 MCP 配置必须失败关闭: %+v", candidate)
		}
	}
}

func TestDevelopmentModeLoad(t *testing.T) {
	setAuthEnv(t)
	const env = "BEACON_DEVELOPMENT_MODE"
	t.Setenv(env, "")
	if err := os.Unsetenv(env); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load("")
	if err != nil || cfg.DevelopmentMode || cfg.MCPDevelopmentModeEnabled() {
		t.Fatalf("开发模式必须默认关闭：%+v，%v", cfg, err)
	}
	path := filepath.Join(t.TempDir(), "config.yml")
	const body = "development-mode: true\nmcp:\n  enabled: true\n  public-base-url: https://beacon.example\n  trusted-proxy-cidrs: [192.0.2.0/24]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || !cfg.DevelopmentMode || !cfg.MCPDevelopmentModeEnabled() || cfg.MCP.AllowApprovalDecide || cfg.MCP.AllowMachineRegister {
		t.Fatalf("配置文件应启用全局开发模式并派生 MCP 免审：%+v，%v", cfg, err)
	}
	t.Setenv(env, "false")
	cfg, err = Load(path)
	if err != nil || cfg.DevelopmentMode || cfg.MCPDevelopmentModeEnabled() {
		t.Fatalf("环境变量应显式关闭全局开发模式：%+v，%v", cfg, err)
	}
	t.Setenv(env, "true")
	cfg, err = Load("")
	if err != nil || !cfg.DevelopmentMode || cfg.MCPDevelopmentModeEnabled() {
		t.Fatalf("MCP 未启用时即使全局开发模式开启也不生效：%+v，%v", cfg, err)
	}
}

func TestDevelopmentModeInvalid(t *testing.T) {
	setAuthEnv(t)
	const env = "BEACON_DEVELOPMENT_MODE"
	for _, value := range []string{"", "maybe", "falsee"} {
		t.Run("环境变量="+value, func(t *testing.T) {
			t.Setenv(env, value)
			if _, err := Load(""); err == nil || !strings.Contains(err.Error(), env) {
				t.Fatalf("非法环境变量应拒绝启动并指出变量名，实际 %v", err)
			}
		})
	}
	for _, value := range []string{"maybe", "null", "yes", "\"true\""} {
		var cfg Config
		if err := yaml.Unmarshal([]byte("development-mode: "+value+"\n"), &cfg); err == nil {
			t.Errorf("开发模式不接受隐式或非法布尔值 %q", value)
		}
	}
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("mcp:\n  production-mode: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(env, "true")
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "production-mode") || !strings.Contains(err.Error(), "development-mode") {
		t.Fatalf("模式互斥应在环境变量生效后校验，即使入口未启用，实际 %v", err)
	}
}

func TestLegacyMCPDevelopmentModeRejected(t *testing.T) {
	setAuthEnv(t)
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("mcp:\n  development-mode: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "development-mode") {
		t.Fatalf("旧 mcp.development-mode 应提示迁移，实际 %v", err)
	}
	if err := os.Unsetenv("BEACON_DEVELOPMENT_MODE"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEACON_MCP_DEVELOPMENT_MODE", "true")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "BEACON_DEVELOPMENT_MODE") {
		t.Fatalf("旧环境变量应提示迁移，实际 %v", err)
	}
}

func validMCPConfigBase() Config {
	cfg := Default()
	cfg.Auth.Password = "test-password"
	cfg.Auth.Secret = "test-secret"
	return cfg
}
