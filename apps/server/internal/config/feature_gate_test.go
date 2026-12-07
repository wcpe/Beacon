package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestConfigDeliveryFeatureDefaultsToDisabled 锁定 FR-284 最关键的一条：
// `features.config-delivery.enabled` 的默认值必须是 **false**。
//
// 这条默认值是分层收口的落点——若哪次改动把它变成 true，只用 JM 的团队会重新
// 拥有一套并行真源（Beacon 也在收配置），而双写问题不会立刻表现为报错，只会缓慢漂移。
// 因此把「默认关」当成硬约束钉在测试里，而不是靠注释提醒。
func TestConfigDeliveryFeatureDefaultsToDisabled(t *testing.T) {
	setAuthEnv(t)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("加载默认配置应成功，却报错: %v", err)
	}
	if cfg.Features.ConfigDelivery.Enabled {
		t.Fatal("配置下发能力默认必须关闭（features.config-delivery.enabled 默认 false）")
	}
}

// TestConfigDeliveryFeatureEnvOverride 验证开关可经环境变量打开（容器 / e2e 的常规做法）。
func TestConfigDeliveryFeatureEnvOverride(t *testing.T) {
	setAuthEnv(t)
	t.Setenv("BEACON_FEATURE_CONFIG_DELIVERY_ENABLED", "true")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("加载配置应成功，却报错: %v", err)
	}
	if !cfg.Features.ConfigDelivery.Enabled {
		t.Fatal("环境变量 BEACON_FEATURE_CONFIG_DELIVERY_ENABLED=true 应打开配置下发能力")
	}
}

// TestConfigDeliveryFeatureFromYAML 验证 yaml 文件里的嵌套键与结构体标签对齐。
//
// 单独覆盖这条：`features.config-delivery.enabled` 是两级嵌套，标签写错（如 config_delivery）
// 时 yaml 会**静默忽略**未知键，表现为「配了但不生效」——最难排查的一类。
func TestConfigDeliveryFeatureFromYAML(t *testing.T) {
	setAuthEnv(t)
	path := filepath.Join(t.TempDir(), "config.yml")
	body := "features:\n  config-delivery:\n    enabled: true\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("写临时配置失败: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("加载配置应成功，却报错: %v", err)
	}
	if !cfg.Features.ConfigDelivery.Enabled {
		t.Fatal("yaml 中的 features.config-delivery.enabled=true 未生效（检查结构体 yaml 标签）")
	}
}

// TestConfigDeliveryReadOnlyGatewayDefaultsToEnabled 锁定 FR-285 的默认值（spec §9.3「默认 true」）。
//
// 为什么默认必须是 true：保留只读的**唯一**动机是审计追溯。若默认关掉，迁移半年后想查历史
// 就得重启并把能力整体打开——那段窗口里写路径也一并复活，反而比默认开更危险。
func TestConfigDeliveryReadOnlyGatewayDefaultsToEnabled(t *testing.T) {
	setAuthEnv(t)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("加载默认配置应成功，却报错: %v", err)
	}
	if !cfg.Features.ConfigDelivery.ReadOnlyGateway {
		t.Fatal("关闭态只读网关默认必须开启（features.config-delivery.read-only-gateway 默认 true）")
	}
}

// TestConfigDeliveryReadOnlyGatewayFromEnv 验证 read-only-gateway 可经环境变量**关掉**。
//
// 这条单独覆盖 env 路径：本项默认 true，若用 Getenv（空串视同未设）而非 LookupEnv 实现，
// 运维就永远无法经 env 把它关掉——而容器部署恰恰只经 env 配置。
func TestConfigDeliveryReadOnlyGatewayFromEnv(t *testing.T) {
	setAuthEnv(t)
	t.Setenv("BEACON_FEATURE_CONFIG_DELIVERY_READ_ONLY_GATEWAY", "false")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("加载配置应成功，却报错: %v", err)
	}
	if cfg.Features.ConfigDelivery.ReadOnlyGateway {
		t.Fatal("环境变量 BEACON_FEATURE_CONFIG_DELIVERY_READ_ONLY_GATEWAY=false 应关掉只读网关")
	}
}

// 并锁住「它可独立于 enabled 配置」这条语义（合规场景要显式彻底不可达）。
func TestConfigDeliveryReadOnlyGatewayFromYAML(t *testing.T) {
	setAuthEnv(t)
	path := filepath.Join(t.TempDir(), "config.yml")
	body := "features:\n  config-delivery:\n    read-only-gateway: false\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("写临时配置失败: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("加载配置应成功，却报错: %v", err)
	}
	if cfg.Features.ConfigDelivery.ReadOnlyGateway {
		t.Fatal("yaml 中的 features.config-delivery.read-only-gateway=false 未生效（检查结构体 yaml 标签）")
	}
	// 只写 read-only-gateway 时 enabled 仍取默认 false——两者互不牵连
	if cfg.Features.ConfigDelivery.Enabled {
		t.Error("未配置 enabled 时应保持默认关闭，不受 read-only-gateway 影响")
	}
}
