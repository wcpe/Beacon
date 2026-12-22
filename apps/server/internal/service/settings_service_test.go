package service

import (
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// TestUpdateRejectsNonWhitelistKey 白名单外 key 写被拒（启动 / 安全项绝不进 store，FR-61）。
func TestUpdateRejectsNonWhitelistKey(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	for _, key := range []string{"http-addr", "auth.password", "agent-token", "database.dsn", "database.max-open-conns", "database.max-idle-conns", "不存在的key"} {
		if err := svc.Update(key, "x", "admin", "127.0.0.1"); err != apperr.ErrSettingKeyNotAllowed {
			t.Fatalf("非白名单 key %q 应被拒 ErrSettingKeyNotAllowed，实际 %v", key, err)
		}
	}
}

// TestUpdateValidatesValue Update 校验类型 / 范围 / 枚举：非法值拒、合法值过。
func TestUpdateValidatesValue(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	bad := []struct {
		key, value string
	}{
		{SettingHealthTTLSec, "abc"},             // int 解析失败
		{SettingHealthTTLSec, "0"},               // 低于下界
		{SettingHealthTTLSec, "999999999"},       // 高于上界
		{SettingMetricEnabled, "yesno"},          // bool 解析失败
		{SettingLogLevel, "TRACE"},               // 枚举外
		{SettingReverseFetchMaxFileBytes, "0"},   // 低于下界（1KB）
		{SettingUpdateChannel, "beta"},           // 渠道枚举外（仅 stable）
		{SettingUpdateChannel, "prerelease"},     // 历史值仅可启动迁移，运行期不得再写入
		{SettingUpdateAutoCheckEnabled, "on"},    // bool 解析失败
		{SettingUpdateCheckIntervalHours, "0"},   // 低于下界（1）
		{SettingUpdateCheckIntervalHours, "169"}, // 高于上界（168）
	}
	for _, c := range bad {
		if err := applySettingUpdateForTest(svc, c.key, c.value, "admin", "127.0.0.1"); err != apperr.ErrSettingValueInvalid {
			t.Fatalf("%s=%q 应被拒 ErrSettingValueInvalid，实际 %v", c.key, c.value, err)
		}
	}
	good := []struct{ key, value string }{
		{SettingHealthTTLSec, "45"},
		{SettingMetricEnabled, "false"},
		{SettingLogLevel, "DEBUG"},
		{SettingAlertWebhookURL, ""},             // URL 允许空（动态停用 webhook）
		{SettingUpdateChannel, "stable"},         // 稳定版在线更新唯一允许的渠道
		{SettingUpdateAutoCheckEnabled, "false"}, // bool 合法
		{SettingUpdateCheckIntervalHours, "1"},   // 下界
		{SettingUpdateCheckIntervalHours, "168"}, // 上界
	}
	for _, c := range good {
		if err := applySettingUpdateForTest(svc, c.key, c.value, "admin", "127.0.0.1"); err != nil {
			t.Fatalf("%s=%q 应通过，实际 %v", c.key, c.value, err)
		}
	}
}

// TestUpdateWritesAudit Update 入审计 settings.update，detail 仅 key + 新值（不含密钥）。
func TestUpdateWritesAudit(t *testing.T) {
	svc, db := newTestSettingsService(t)
	if err := applySettingUpdateForTest(svc, SettingHealthTTLSec, "45", "alice", "203.0.113.1"); err != nil {
		t.Fatalf("更新应成功，实际 %v", err)
	}
	var logs []model.AuditLog
	if err := db.Where("action = ?", model.ActionSettingsUpdate).Find(&logs).Error; err != nil {
		t.Fatalf("查审计失败: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("应有 1 条 settings.update 审计，实际 %d", len(logs))
	}
	got := logs[0]
	if got.Operator != "alice" || got.TargetType != model.TargetTypeSettings || got.TargetRef != SettingHealthTTLSec {
		t.Fatalf("审计 operator/target 不符：%s %s/%s", got.Operator, got.TargetType, got.TargetRef)
	}
	if got.ClientIP != "203.0.113.1" || got.Result != model.ResultOK {
		t.Fatalf("审计 clientIp/result 不符：%s/%s", got.ClientIP, got.Result)
	}
	if !strings.Contains(got.Detail, "45") || !strings.Contains(got.Detail, SettingHealthTTLSec) {
		t.Fatalf("审计 detail 应含 key + 新值，实际 %q", got.Detail)
	}
}

// TestCacheReadAndRefresh 缓存读取：缺则取默认，Update 后即刷新缓存（不重读 DB）。
func TestCacheReadAndRefresh(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	// 空 store：读走白名单默认（与 config 默认一致）。
	if got := svc.GetInt(SettingHealthTTLSec); got != config.Default().Health.TTLSec {
		t.Fatalf("空 store 应取默认 ttl=%d，实际 %d", config.Default().Health.TTLSec, got)
	}
	// Update 后缓存即刷新。
	if err := applySettingUpdateForTest(svc, SettingHealthTTLSec, "77", "admin", ""); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if got := svc.GetInt(SettingHealthTTLSec); got != 77 {
		t.Fatalf("Update 后缓存应刷新为 77，实际 %d", got)
	}
	// bool / string 同理。
	if err := svc.Update(SettingMetricEnabled, "false", "admin", ""); err != nil {
		t.Fatalf("更新 metric.enabled 失败: %v", err)
	}
	if svc.GetBool(SettingMetricEnabled) {
		t.Fatal("Update metric.enabled=false 后 GetBool 应为 false")
	}
}

// TestSeedFromConfigOnlyFillsMissing 首启种子：store 缺该 key 才用 config 值填，已有不覆盖。
func TestSeedFromConfigOnlyFillsMissing(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	// 预先把 ttl 改为 99（模拟运维已改过）。
	if err := applySettingUpdateForTest(svc, SettingHealthTTLSec, "99", "admin", ""); err != nil {
		t.Fatalf("预设失败: %v", err)
	}
	// 用一个 ttl=30 的 config 跑种子：已有 99 不应被覆盖。
	cfg := config.Default()
	cfg.Health.TTLSec = 30
	cfg.Health.DegradedAfterSec = 11
	if err := svc.SeedFromConfig(cfg); err != nil {
		t.Fatalf("种子失败: %v", err)
	}
	if got := svc.GetInt(SettingHealthTTLSec); got != 99 {
		t.Fatalf("已有 key 不应被 config 覆盖，应保持 99，实际 %d", got)
	}
	// 缺的 key（degraded-after）应被 config 值填充。
	if got := svc.GetInt(SettingHealthDegradedAfterSec); got != 11 {
		t.Fatalf("缺的 key 应被 config 值 11 填充，实际 %d", got)
	}
}

// 首启按文件填入阈值（含合法的零值），之后仅审批成功才能更新，重启不得被文件覆盖。
func TestOpsThresholdSettings(t *testing.T) {
	cfg := config.Default()
	if err := yaml.Unmarshal([]byte("alert:\n  health-repeat-interval-sec: 0\nconnection:\n  clock-skew-warn-sec: 1\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key       string
		seed, max int
		invalid   []string
	}{
		{"alert.health-repeat-interval-sec", 0, 86400, []string{"-1", "86401", "0.5"}},
		{"connection.clock-skew-warn-sec", 1, 86399, []string{"0", "86400", "x"}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			svc, db := newTestSettingsService(t)
			if svc.GetInt(tc.key) != 300 || !SettingDangerous(tc.key) {
				t.Fatal("阈值默认应为 300 秒且需要审批")
			}
			if err := svc.SeedFromConfig(cfg); err != nil || svc.GetInt(tc.key) != tc.seed {
				t.Fatalf("未使用文件提供的首启种子 %d：%v", tc.seed, err)
			}
			if err := svc.Update(tc.key, "60", "admin", ""); err != apperr.ErrForbidden {
				t.Fatalf("高影响设置应拒绝直接写，实际 %v", err)
			}
			for _, value := range tc.invalid {
				if err := applySettingUpdateForTest(svc, tc.key, value, "admin", ""); err != apperr.ErrSettingValueInvalid || svc.GetInt(tc.key) != tc.seed {
					t.Fatalf("越界或非整数值 %q 不应修改设置，实际 %v", value, err)
				}
			}
			for _, value := range []int{tc.seed, tc.max} {
				if err := applySettingUpdateForTest(svc, tc.key, strconv.Itoa(value), "admin", ""); err != nil || svc.GetInt(tc.key) != value {
					t.Fatalf("审批执行后应立即读到边界值 %d：%v", value, err)
				}
			}
			var count int64
			if err := db.Model(&model.AuditLog{}).Where("action = ? AND target_ref = ?", model.ActionSettingsUpdate, tc.key).Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("仅两次合法更新应写审计，实际 %d：%v", count, err)
			}
			restarted, err := NewSettingsService(db, svc.repo, svc.auditRepo)
			if err != nil {
				t.Fatal(err)
			}
			if err := restarted.SeedFromConfig(cfg); err != nil || restarted.GetInt(tc.key) != tc.max {
				t.Fatalf("重启后应保留审批生效值：%v", err)
			}
		})
	}
}

// TestSeedFromConfigNormalizesLegacyUpdateChannel 首次种子即将旧更新渠道归一为 stable，并同步缓存、API 视图与持久化值。
func TestSeedFromConfigNormalizesLegacyUpdateChannel(t *testing.T) {
	svc, db := newTestSettingsService(t)
	cfg := config.Default()
	cfg.Update.Channel = "prerelease"

	if err := svc.SeedFromConfig(cfg); err != nil {
		t.Fatalf("首次种子失败: %v", err)
	}
	if got := svc.GetString(SettingUpdateChannel); got != "stable" {
		t.Fatalf("首次种子后内存渠道应为 stable，实际 %q", got)
	}

	var apiValue string
	for _, view := range svc.List() {
		if view.Key == SettingUpdateChannel {
			apiValue = view.Value
			break
		}
	}
	if apiValue != "stable" {
		t.Fatalf("首次种子后 API 渠道应为 stable，实际 %q", apiValue)
	}

	row, err := repository.NewSettingRepository(db).Get(SettingUpdateChannel)
	if err != nil {
		t.Fatalf("查询首次种子渠道失败: %v", err)
	}
	if row.Value != "stable" {
		t.Fatalf("首次种子渠道必须持久化为 stable，实际 %q", row.Value)
	}
}

// TestListCoversAllHotKeys List 列出全部热改项，isStartup 恒 false、带默认 + 说明。
func TestListCoversAllHotKeys(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	views := svc.List()
	if len(views) != len(settingsWhitelist) {
		t.Fatalf("List 应覆盖全部 %d 个热改项，实际 %d", len(settingsWhitelist), len(views))
	}
	// 44 项 = ADR-0038 的 12 项 + FR-98 新增 update.proxy-url + FR-101 新增 update 渠道/自动检查/检查周期 3 项
	// + FR-116 新增 undo.window-hours（配置操作可撤回时间窗）+ FR-151 新增 13 个 archive.* 策略键（见 ADR-0066）
	// + FR-177 新增 identity.conflict-window-sec（并发身份冲突检测窗口）
	// + FR-162 新增 delivery.approver-separation-enabled（变更单审批职责分离开关）。
	// + FR-165 新增 5 项交付数据面参数（blob 保留 / 容量 / 上传下载并发 / 清理间隔）。
	// + FR-240 新增 archive.retention-days.mcp-invocation（MCP 工具调用流水保留期）。
	// + FR-232 新增 alert.orphan-timeout-hours（失联孤儿告警自动关闭阈值，真机降噪）。
	// + 新增 archive.retention-days.alert-event（告警事件表纳入归档域，仅归档 resolved 行）。
	// + FR-264 新增 delivery.min-agent-version（交付能力最低 agent 版本守卫下限）。
	// + P0 死锁防回归新增 debug.lock-db-guard-enabled（锁内 DB 访问运行时守卫开关）。
	// + FR-302 新增失联重复提醒间隔与连接钟差告警阈值。
	if len(views) != 44 {
		t.Fatalf("热改白名单应为 44 项，实际 %d", len(views))
	}
	for _, v := range views {
		if v.IsStartup {
			t.Fatalf("热改项 %s 的 isStartup 应恒 false", v.Key)
		}
		if v.Desc == "" || v.ValueType == "" {
			t.Fatalf("热改项 %s 应带类型与说明", v.Key)
		}
	}
}

// TestLegacyUpdateChannelMigratesPersistently 启动时将预发布或非法旧渠道写回 stable，后续重启不再消费非正式渠道。
func TestLegacyUpdateChannelMigratesPersistently(t *testing.T) {
	for _, legacyChannel := range []string{"prerelease", "nightly"} {
		t.Run(legacyChannel, func(t *testing.T) {
			db := newTestSettingsDB(t)
			repo := repository.NewSettingRepository(db)
			auditRepo := repository.NewAuditLogRepository(db)
			if _, err := repo.Upsert(SettingUpdateChannel, legacyChannel, model.SettingValueTypeString); err != nil {
				t.Fatalf("预置旧渠道失败: %v", err)
			}

			svc, err := NewSettingsService(db, repo, auditRepo)
			if err != nil {
				t.Fatalf("装配设置服务失败: %v", err)
			}
			if got := svc.GetString(SettingUpdateChannel); got != "stable" {
				t.Fatalf("内存渠道应迁移为 stable，实际 %q", got)
			}
			row, err := repo.Get(SettingUpdateChannel)
			if err != nil {
				t.Fatalf("查询迁移后的渠道失败: %v", err)
			}
			if row.Value != "stable" {
				t.Fatalf("迁移必须持久化为 stable，实际 %q", row.Value)
			}
		})
	}
}

// TestAutoCheckDisabledPersistsForPollingConsumer 验证关闭自动检查后，缓存、API 视图与重启读取均保持 false，供前端停止轮询。
func TestAutoCheckDisabledPersistsForPollingConsumer(t *testing.T) {
	svc, db := newTestSettingsService(t)
	if err := applySettingUpdateForTest(svc, SettingUpdateAutoCheckEnabled, "false", "admin", ""); err != nil {
		t.Fatalf("关闭自动检查失败: %v", err)
	}
	if svc.GetBool(SettingUpdateAutoCheckEnabled) {
		t.Fatal("关闭后缓存值应为 false")
	}

	var apiValue string
	for _, view := range svc.List() {
		if view.Key == SettingUpdateAutoCheckEnabled {
			apiValue = view.Value
			break
		}
	}
	if apiValue != "false" {
		t.Fatalf("关闭后 API 值应为 false，实际 %q", apiValue)
	}

	reloaded, err := NewSettingsService(db, repository.NewSettingRepository(db), repository.NewAuditLogRepository(db))
	if err != nil {
		t.Fatalf("重载设置服务失败: %v", err)
	}
	if reloaded.GetBool(SettingUpdateAutoCheckEnabled) {
		t.Fatal("重启读取后自动检查仍应关闭")
	}
}

// TestUpdateSettingsDefaults FR-101 三个更新设置项默认值正确（空 store 取白名单默认）：
// channel=stable、auto-check-enabled=true、check-interval-hours=6。
func TestUpdateSettingsDefaults(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	if got := svc.GetString(SettingUpdateChannel); got != "stable" {
		t.Fatalf("update.channel 默认应为 stable，实际 %q", got)
	}
	if got := svc.GetBool(SettingUpdateAutoCheckEnabled); !got {
		t.Fatal("update.auto-check-enabled 默认应为 true")
	}
	if got := svc.GetInt(SettingUpdateCheckIntervalHours); got != 6 {
		t.Fatalf("update.check-interval-hours 默认应为 6，实际 %d", got)
	}
	// List 中也应见这三项，且带类型与说明。
	wantKeys := map[string]bool{
		SettingUpdateChannel: false, SettingUpdateAutoCheckEnabled: false, SettingUpdateCheckIntervalHours: false,
	}
	for _, v := range svc.List() {
		if _, ok := wantKeys[v.Key]; ok {
			wantKeys[v.Key] = true
			if v.Desc == "" || v.ValueType == "" {
				t.Fatalf("更新设置项 %s 应带类型与说明", v.Key)
			}
		}
	}
	for k, seen := range wantKeys {
		if !seen {
			t.Fatalf("List 应包含更新设置项 %s", k)
		}
	}
}

// TestLogLevelUpdatePersists log.level 更新落库 + 缓存（SetLevel 调用见 settings_loglevel_test）。
func TestLogLevelUpdatePersists(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	if err := svc.Update(SettingLogLevel, "WARN", "admin", ""); err != nil {
		t.Fatalf("更新 log.level 失败: %v", err)
	}
	if got := svc.GetString(SettingLogLevel); got != "WARN" {
		t.Fatalf("log.level 缓存应为 WARN，实际 %q", got)
	}
}

// TestSeedThenConfigChangeIgnored 已 seed 后改 config 不影响运行值（store 为热改项真源，FR-61）。
func TestSeedThenConfigChangeIgnored(t *testing.T) {
	svc, _ := newTestSettingsService(t)
	cfg := config.Default()
	cfg.Health.TTLSec = 30
	if err := svc.SeedFromConfig(cfg); err != nil {
		t.Fatalf("首次种子失败: %v", err)
	}
	if got := svc.GetInt(SettingHealthTTLSec); got != 30 {
		t.Fatalf("首启种子后应为 30，实际 %d", got)
	}
	// 模拟运维改了 config.yml 的热改项后再次启动（store 已有 → 以 store 为准）。
	cfg.Health.TTLSec = 60
	if err := svc.SeedFromConfig(cfg); err != nil {
		t.Fatalf("二次种子失败: %v", err)
	}
	if got := svc.GetInt(SettingHealthTTLSec); got != 30 {
		t.Fatalf("已 seed 后改 config 不应影响运行值，应仍为 30，实际 %d", got)
	}
}

// TestUpsertBumpsVersion 仓库 Upsert 乐观锁：每次更新 version+1。
func TestUpsertBumpsVersion(t *testing.T) {
	_, db := newTestSettingsService(t)
	repo := repository.NewSettingRepository(db)
	first, err := repo.Upsert(SettingHealthTTLSec, "30", model.SettingValueTypeInt)
	if err != nil {
		t.Fatalf("首次 Upsert 失败: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("首次插入 version 应为 1，实际 %d", first.Version)
	}
	second, err := repo.Upsert(SettingHealthTTLSec, "45", model.SettingValueTypeInt)
	if err != nil {
		t.Fatalf("二次 Upsert 失败: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("更新后 version 应为 2，实际 %d", second.Version)
	}
	if second.Value != "45" {
		t.Fatalf("更新后值应为 45，实际 %q", second.Value)
	}
}
