package server

import (
	"context"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 作用于控制面自身和不可逆凭据的直执操作同样列为最高风险，生产模式隐藏并拒执。
var mcpOperationsCatalog = []mcpToolSpec{
	{Name: "beacon.system.status.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.observability.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.settings.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.settings.update", RiskLevel: MCPRiskCritical, AutomationOnly: true},
	{Name: "beacon.system.update.status", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.update.check", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.update.proxy-test", RiskLevel: MCPRiskLow},
	{Name: "beacon.system.update.cancel", RiskLevel: MCPRiskCritical, AutomationOnly: true},
	{Name: "beacon.credentials.api-key.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.credentials.api-key.revoke", RiskLevel: MCPRiskCritical, AutomationOnly: true},
	{Name: "beacon.archive.overview.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.archive.jobs.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.archive.jobs.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.archive.jobs.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.archive.jobs.cancel", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.archive.jobs.retry", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationArchiveJobRetry},
}

func (r *MCPToolRegistry) registerOperationsManagement(srv *mcp.Server, p auth.Principal) {
	if r.management.System != nil {
		mcpAddManagementTool(r, srv, p, "beacon.system.status.get", "查询控制面自身版本、运行资源和数据库连通状态", r.mcpSystemStatus)
	}
	if r.management.Observability != nil {
		mcpAddManagementTool(r, srv, p, "beacon.system.observability.get", "查看控制面连接池、长轮询、注册数和命令队列统计", r.mcpSystemObservability)
	}
	if r.settings != nil {
		mcpAddManagementTool(r, srv, p, "beacon.system.settings.list", "分页查询运维热改项与审批分类，不返回代理或通知地址", r.mcpSettingsList)
		mcpAddManagementTool(r, srv, p, "beacon.system.settings.update", "直接修改允许的普通热改项并写审计，高影响项请走审批工具", r.mcpSettingsUpdate)
	}
	if r.updates != nil {
		mcpAddManagementTool(r, srv, p, "beacon.system.update.status", "查询本机更新进度与可回退性，不触发下载", r.mcpUpdateStatus)
		mcpAddManagementTool(r, srv, p, "beacon.system.update.check", "检查固定正式发布源，仅返回版本和检查状态；可强制刷新缓存", r.mcpUpdateCheck)
		mcpAddManagementTool(r, srv, p, "beacon.system.update.proxy-test", "用已部署的代理检查固定发布源连通性，不接受地址", r.mcpProxyTest)
		mcpAddManagementTool(r, srv, p, "beacon.system.update.cancel", "请求取消当前更新下载；是否已停止请另查进度", r.mcpUpdateCancel)
	}
	if r.apiKeys != nil {
		mcpAddManagementTool(r, srv, p, "beacon.credentials.api-key.list", "分页读取管理密钥的标识、角色、期限和状态，不含凭据", r.mcpAPIKeyList)
		mcpAddManagementTool(r, srv, p, "beacon.credentials.api-key.revoke", "按管理密钥主键立即吊销并写审计", r.mcpAPIKeyRevoke)
	}
	if r.management.Archive != nil {
		mcpAddManagementTool(r, srv, p, "beacon.archive.overview.get", "查询归档目标可达性、各域保留时间和待归档量", r.mcpArchiveOverview)
		mcpAddManagementTool(r, srv, p, "beacon.archive.jobs.list", "按状态、模式和触发方式分页读取归档任务", r.mcpArchiveJobs)
		mcpAddManagementTool(r, srv, p, "beacon.archive.jobs.get", "查询归档任务进度和分页校验结果，不返回内部游标", r.mcpArchiveJob)
		mcpAddManagementTool(r, srv, p, "beacon.archive.jobs.create", "对显式指定的域创建 dry_run 预览或 execute 归档任务；受理不等于执行完成", r.mcpArchiveCreate)
		mcpAddManagementTool(r, srv, p, "beacon.archive.jobs.cancel", "请求取消待处理或运行中的归档任务", r.mcpArchiveCancel)
		if r.approvals != nil {
			mcpAddManagementTool(r, srv, p, "beacon.archive.jobs.retry", "为失败归档任务提交断点续跑审批申请，按原域和原截止时间恢复", r.mcpArchiveRetry)
		}
	}
}

type mcpOperationsIDInput struct {
	ID uint `json:"id"`
}

type mcpSettingsUpdateInput struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// 控制面配置是封闭白名单。普通直写不包含审批边界、诊断守卫、部署开关或目标地址。
func mcpSettingDirectAllowed(key string) bool {
	if service.SettingDangerous(key) {
		return false
	}
	switch key {
	case service.SettingMetricEnabled, service.SettingLogLevel, service.SettingIdentityConflictWindowSec,
		service.SettingArchiveBatchRows, service.SettingArchiveBatchIntervalMs, service.SettingArchiveVerifySampleSize, service.SettingArchiveColdQueryMaxDays:
		return true
	case service.SettingReverseFetchMaxFileBytes, service.SettingUndoWindowHours, service.SettingDeliveryBlobRetentionDays,
		service.SettingDeliveryBlobCapacityBytes, service.SettingDeliveryUploadConcurrency, service.SettingDeliveryDownloadConcurrency,
		service.SettingDeliveryCleanupIntervalMinutes, service.SettingDeliveryMinAgentVersion:
		return ConfigDeliveryFeatureEnabled()
	default:
		return false
	}
}

func (r *MCPToolRegistry) mcpSettingsList(_ context.Context, p auth.Principal, in mcpObservePageInput) (map[string]any, error) {
	if in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	canWrite := p.Role == model.MCPClientProfileAutomation && p.HasCapability(auth.CapabilityManagementDirect) &&
		p.HasCapability(auth.CapabilityApprovalRequest) && mcpToolDiscoverable("beacon.system.settings.update")
	rows := r.settings.List()
	items := make([]map[string]any, 0)
	for _, item := range mcpObservePage(rows, in.Page, in.PageSize) {
		view := map[string]any{
			"key": item.Key, "valueType": item.ValueType, "dangerous": service.SettingDangerous(item.Key),
			"directAllowed": canWrite && mcpSettingDirectAllowed(item.Key), "isStartup": item.IsStartup,
		}
		if item.Key == service.SettingUpdateProxyURL || item.Key == service.SettingAlertWebhookURL {
			view["configured"] = item.Value != ""
		} else {
			view["value"], view["default"], view["desc"] = redact.Desensitize(item.Value), redact.Desensitize(item.Default), item.Desc
		}
		items = append(items, view)
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) mcpSettingsUpdate(_ context.Context, p auth.Principal, in mcpSettingsUpdateInput) (map[string]any, error) {
	if !mcpSettingDirectAllowed(in.Key) || !p.HasCapability(auth.CapabilityApprovalRequest) {
		return nil, apperr.ErrSettingKeyNotAllowed
	}
	if err := r.settings.Update(in.Key, in.Value, p.AuditRef(), mcpClientIP); err != nil {
		return nil, err
	}
	return map[string]any{"key": in.Key, "updated": true}, nil
}

func (r *MCPToolRegistry) mcpAPIKeyList(_ context.Context, _ auth.Principal, in mcpObservePageInput) (map[string]any, error) {
	if in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	keys, err := r.apiKeys.List()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	items := make([]map[string]any, 0)
	for _, key := range mcpObservePage(keys, in.Page, in.PageSize) {
		status := "active"
		switch {
		case model.IsDeleted(key.DeletedAt):
			status = "revoked"
		case key.ExpiresAt != nil && now.After(*key.ExpiresAt):
			status = "expired"
		}
		items = append(items, map[string]any{
			"id": key.ID, "name": redact.Desensitize(key.Name), "role": key.Role, "status": status,
			"createdAt": key.CreatedAt, "expiresAt": key.ExpiresAt, "lastUsedAt": key.LastUsedAt,
		})
	}
	return map[string]any{"items": items, "total": len(keys)}, nil
}

func (r *MCPToolRegistry) mcpAPIKeyRevoke(_ context.Context, p auth.Principal, in mcpOperationsIDInput) (map[string]any, error) {
	if in.ID == 0 || !p.HasCapability(auth.CapabilityApprovalRequest) {
		return nil, apperr.ErrForbidden
	}
	if err := r.apiKeys.Revoke(in.ID, p.AuditRef(), mcpClientIP); err != nil {
		return nil, err
	}
	return map[string]any{"id": in.ID, "status": "revoked"}, nil
}

// 不返回运行环境的地址、下载地址、发布正文或网络错误原文。
func (r *MCPToolRegistry) mcpSystemStatus(_ context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	status := r.management.System.Status()
	return map[string]any{
		"version": status.Version, "startedAt": status.StartedAt, "uptimeSeconds": status.UptimeSeconds,
		"db": map[string]any{"connected": status.DB.Connected}, "onlineInstances": status.OnlineInstances,
		"samplerEnabled": status.SamplerEnabled, "cpuAvailable": status.CPUAvailable, "cpuPercent": status.CPUPercent,
		"configDeliveryEnabled": status.ConfigDeliveryEnabled, "configDeliveryReadOnly": status.ConfigDeliveryReadOnly,
		"runtime": map[string]any{"goroutines": status.Runtime.Goroutines, "heapAlloc": status.Runtime.HeapAlloc, "heapSys": status.Runtime.HeapSys},
	}, nil
}

// 两个观测入口共用同一口径：等待次数与时长在进程内按连接池累计，不代表当前积压。
func mcpDBPoolView(pool service.DBPoolStats, sampledAt time.Time) map[string]any {
	var avgWaitMs float64
	if pool.WaitCount > 0 {
		avgWaitMs = float64(pool.WaitDurationMs) / float64(pool.WaitCount)
	}
	return map[string]any{
		"maxOpenConnections": pool.MaxOpenConnections, "openConnections": pool.OpenConnections,
		"inUse": pool.InUse, "idle": pool.Idle, "waitCount": pool.WaitCount, "waitDurationMs": pool.WaitDurationMs,
		"waitScope": "process_lifetime", "avgWaitMs": avgWaitMs, "sampledAt": sampledAt.UTC().Format(time.RFC3339Nano),
	}
}

func (r *MCPToolRegistry) mcpSystemObservability(_ context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	sampledAt := time.Now().UTC()
	v := r.management.Observability.Snapshot()
	return map[string]any{
		"dbPool": mcpDBPoolView(v.DBPool, sampledAt),
		"longpoll": map[string]any{
			"config": v.Longpoll.Config, "file": v.Longpoll.File, "topology": v.Longpoll.Topology,
			"command": v.Longpoll.Command, "total": v.Longpoll.Total,
		},
		"registryTotal": v.RegistryTotal, "registryByStatus": v.RegistryByStatus, "commandByStatus": v.CommandByStatus,
		"metricWriteDiscarded": v.MetricWriteDiscarded,
	}, nil
}

type mcpUpdateCheckInput struct {
	Force bool `json:"force,omitempty"`
}

func (r *MCPToolRegistry) mcpUpdateCheck(ctx context.Context, p auth.Principal, in mcpUpdateCheckInput) (map[string]any, error) {
	view := r.updates.Check(ctx, in.Force, p.AuditRef(), mcpClientIP)
	out := map[string]any{
		"status": view.Status, "channel": view.Channel, "currentVersion": view.CurrentVersion, "latestVersion": view.LatestVersion,
		"hasUpdate": view.HasUpdate, "isDevBuild": view.IsDevBuild, "publishedAt": view.PublishedAt,
		"checkedAt": view.CheckedAt, "cacheExpiresAt": view.CacheExpiresAt,
	}
	if view.FailureReason != "" {
		out["failureReason"] = mcpUpdateFailureClass(view.FailureReason)
	}
	return out, nil
}

func (r *MCPToolRegistry) mcpUpdateStatus(_ context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	progress := r.updates.Status()
	out := map[string]any{"phase": progress.Phase, "percent": progress.Percent, "targetVersion": progress.TargetVersion, "rollbackAvailable": r.updates.RollbackAvailable()}
	if progress.Error != "" {
		out["error"] = mcpUpdateFailureClass(progress.Error)
	}
	return out, nil
}

func (r *MCPToolRegistry) mcpProxyTest(ctx context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	if err := r.updates.TestProxy(ctx); err != nil {
		return map[string]any{"ok": false, "message": mcpUpdateFailureClass(err.Error())}, nil
	}
	return map[string]any{"ok": true}, nil
}

func mcpUpdateFailureClass(message string) string {
	msg := strings.ToLower(message)
	switch {
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline"), strings.Contains(msg, "超时"):
		return "请求超时"
	case strings.Contains(msg, "proxy"), strings.Contains(msg, "代理"):
		return "代理连接异常"
	case strings.Contains(msg, "校验"), strings.Contains(msg, "checksum"):
		return "发布资产校验失败"
	default:
		return "更新服务异常，请在管理台查看脱敏诊断"
	}
}

func (r *MCPToolRegistry) mcpUpdateCancel(_ context.Context, p auth.Principal, _ struct{}) (map[string]any, error) {
	requested, err := r.updates.RequestMCPCancel(p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"cancelRequested": requested}, nil
}
