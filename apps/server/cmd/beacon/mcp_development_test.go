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
	cases := []struct {
		name            string
		cfg             config.MCPConfig
		developmentMode bool
	}{
		{"仅全局开发模式", config.MCPConfig{}, true},
		{"MCP 启用未开开发模式", config.MCPConfig{Enabled: true}, false},
		{"MCP 生产模式", config.MCPConfig{Enabled: true, ProductionMode: true}, false},
		{"全局开发模式与 MCP 启用", config.MCPConfig{Enabled: true}, true},
		{"全局开发模式与 MCP 审批决定", config.MCPConfig{Enabled: true, AllowApprovalDecide: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			registry := authz.NewApprovalRegistry()
			configureMCPApprovalPolicy(tc.cfg, tc.developmentMode, registry)
			logDevelopmentMode(tc.developmentMode)
			active := tc.cfg.DevelopmentModeEnabled(tc.developmentMode)
			warnedMCP := strings.Contains(logs.String(), "WARN") && strings.Contains(logs.String(), "MCP 开发免审已开启")
			warnedGlobal := strings.Contains(logs.String(), "WARN") && strings.Contains(logs.String(), "全局开发模式已开启")
			if registry.MCPDevelopmentEnabled() != active || warnedMCP != active || warnedGlobal != tc.developmentMode || auth.MCPApprovalDecideEnabled() != tc.cfg.AllowApprovalDecide || auth.MCPProductionModeEnabled() != tc.cfg.ProductionMode {
				t.Fatalf("启动策略或警告与配置不一致：%+v，开发模式=%v，%s", tc.cfg, tc.developmentMode, logs.String())
			}
		})
	}
}
