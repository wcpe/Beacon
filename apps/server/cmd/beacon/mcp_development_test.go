package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/config"
)

func TestMCPDevelopmentStartup(t *testing.T) {
	oldLog, oldProduction, oldDecide := slog.Default(), auth.MCPProductionModeEnabled(), auth.MCPApprovalDecideEnabled()
	t.Cleanup(func() {
		slog.SetDefault(oldLog)
		auth.SetMCPProductionMode(oldProduction)
		auth.SetMCPApprovalDecide(oldDecide)
	})
	for _, cfg := range []config.MCPConfig{
		{DevelopmentMode: true}, {Enabled: true}, {Enabled: true, ProductionMode: true},
		{Enabled: true, DevelopmentMode: true}, {Enabled: true, DevelopmentMode: true, AllowApprovalDecide: true},
	} {
		var logs bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		registry := authz.NewApprovalRegistry()
		configureMCPApprovalPolicy(cfg, registry)
		active := cfg.Enabled && cfg.DevelopmentMode
		warned := strings.Contains(logs.String(), "WARN") && strings.Contains(logs.String(), "MCP 开发免审已开启")
		if registry.MCPDevelopmentEnabled() != active || warned != active || auth.MCPApprovalDecideEnabled() != cfg.AllowApprovalDecide || auth.MCPProductionModeEnabled() != cfg.ProductionMode {
			t.Fatalf("启动策略或警告与配置不一致：%+v，%s", cfg, logs.String())
		}
	}
}
