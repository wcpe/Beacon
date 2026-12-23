package server

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func (r *MCPToolRegistry) registerConfigLegacyManagement(srv *mcp.Server, p auth.Principal) {
	if r.configs != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.list", "按空间、分组、配置名与作用域分页查询旧版配置摘要", r.mcpLegacyConfigs)
		mcpAddManagementTool(r, srv, p, "beacon.config.get", "按主键查看旧版配置版本、范围和敏感标志，不返回正文", r.mcpLegacyConfig)
		mcpAddManagementTool(r, srv, p, "beacon.config.create", "在指定空间新建旧版配置并首次发布，直接执行且写审计", r.mcpLegacyConfigCreate)
		mcpAddManagementTool(r, srv, p, "beacon.config.revisions.list", "分页查看旧版配置修订链，不返回正文", r.mcpLegacyConfigRevisions)
		mcpAddManagementTool(r, srv, p, "beacon.config.revisions.get", "按旧版配置主键与版本号查看修订元数据", r.mcpLegacyConfigRevision)
		mcpAddManagementTool(r, srv, p, "beacon.config.diff", "比较同一非敏感旧版配置的两次修订，只返回是否有变化", r.mcpLegacyConfigDiff)
		if r.management.Gray != nil {
			mcpAddManagementTool(r, srv, p, "beacon.config.gray.abort", "中止旧版配置灰度，不改变稳定版本", r.mcpLegacyGrayAbort)
		}
	}
	if r.management.Gray != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.gray.list", "分页查询活跃灰度摘要，只返回目标数，不返回名单", r.mcpLegacyGrays)
	}
	if r.management.Effective != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.effective", "预览旧版配置的合并来源和删除键数量，不返回正文", r.mcpLegacyEffective)
	}
	if r.management.Impact != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.impact", "按旧版覆盖层预览受影响的在线服务器，结果分页", r.mcpLegacyImpact)
	}
	if r.management.Reversible != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.reversible.list", "分页列出指定空间的可逆操作状态，不返回反向快照", r.mcpLegacyReversible)
		mcpAddManagementTool(r, srv, p, "beacon.config.reversible.undo", "在指定空间按账目主键执行撤回，重复请求幂等", r.mcpLegacyUndo)
	}
	r.registerLegacyFiles(srv, p)
}

type mcpLegacyTarget struct {
	mcpScopeInput
	ID uint `json:"id"`
}

type mcpLegacyHistory struct {
	mcpLegacyTarget
	mcpConfigPaging
}

type mcpLegacyRevision struct {
	mcpLegacyTarget
	Version int64 `json:"version"`
}

type mcpLegacyFilters struct {
	mcpPageInput
	Group      string `json:"group,omitempty"`
	ScopeLevel string `json:"scopeLevel,omitempty"`
}

type mcpLegacyConfigFilters struct {
	mcpLegacyFilters
	DataID string `json:"dataId,omitempty"`
}

type mcpLegacyConfigCreateInput struct {
	mcpScopeInput
	DataID      string `json:"dataId"`
	Group       string `json:"group,omitempty"`
	ScopeLevel  string `json:"scopeLevel"`
	ScopeTarget string `json:"scopeTarget,omitempty"`
	Format      string `json:"format"`
	Content     string `json:"content"`
	Comment     string `json:"comment,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
}

type mcpLegacyDiffInput struct {
	mcpLegacyTarget
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type mcpLegacyEffectiveInput struct {
	mcpPageInput
	ServerID string `json:"serverId,omitempty"`
	Group    string `json:"group,omitempty"`
	Zone     string `json:"zone,omitempty"`
}

type mcpLegacyImpactInput struct {
	mcpPageInput
	Group       string `json:"group,omitempty"`
	ScopeLevel  string `json:"scopeLevel"`
	ScopeTarget string `json:"scopeTarget,omitempty"`
}

type mcpLegacyReversibleInput struct {
	mcpPageInput
	OpType string `json:"opType,omitempty"`
	Status string `json:"status,omitempty"`
}

func (r *MCPToolRegistry) mcpLegacyNamespace(in mcpScopeInput) (string, error) {
	scope, err := r.mcpConfigScope(in)
	if err != nil {
		return "", err
	}
	return scope.NamespaceCodes[0], nil
}

func (r *MCPToolRegistry) mcpLegacyQuery(in mcpLegacyFilters) (service.ConfigMetadataQuery, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return service.ConfigMetadataQuery{}, err
	}
	if in.ScopeLevel != "" && !model.IsValidScopeLevel(in.ScopeLevel) {
		return service.ConfigMetadataQuery{}, apperr.ErrInvalidScope
	}
	return service.ConfigMetadataQuery{Namespace: ns, ScopeLevel: in.ScopeLevel, Group: in.Group, Page: mcpConfigPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize)}, nil
}

func (r *MCPToolRegistry) mcpLegacyTargetQuery(in mcpLegacyTarget, page mcpConfigPaging) (service.ConfigMetadataQuery, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return service.ConfigMetadataQuery{}, err
	}
	if in.ID == 0 {
		return service.ConfigMetadataQuery{}, apperr.ErrInvalidParam
	}
	return service.ConfigMetadataQuery{Namespace: ns, ID: in.ID, Page: mcpConfigPage(page.Page), PageSize: normalizedMCPPageSize(page.PageSize)}, nil
}

func mcpLegacyPage[T any](page service.ConfigMetadataPage[T], project func(T) map[string]any) map[string]any {
	items := make([]map[string]any, 0, len(page.Items))
	for _, row := range page.Items {
		items = append(items, project(row))
	}
	return map[string]any{"items": items, "total": page.Total}
}

func mcpRevisionSummary(row service.RevisionMetadata) map[string]any {
	return map[string]any{"revisionId": row.ID, "version": row.Version, "sourceRevision": row.SourceRevision, "createdAt": row.CreatedAt}
}

func mcpLegacyRevisionResult(page service.ConfigMetadataPage[service.RevisionMetadata], err error, single bool) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	if len(page.Items) == 0 && (single || page.Total == 0) {
		return nil, apperr.ErrRevisionNotFound
	}
	if single {
		return mcpRevisionSummary(page.Items[0]), nil
	}
	return mcpLegacyPage(page, mcpRevisionSummary), nil
}

func mcpLegacyConfigSummary(row model.ConfigItem) map[string]any {
	return map[string]any{"id": row.ID, "namespace": row.NamespaceCode, "dataId": row.DataID, "group": row.GroupCode, "scopeLevel": row.ScopeLevel, "scopeTarget": row.ScopeTarget, "format": row.Format, "enabled": row.Enabled, "sensitive": row.Sensitive, "version": row.Version, "currentRevision": row.CurrentRevision, "updatedAt": row.UpdatedAt}
}

func (r *MCPToolRegistry) mcpLegacyConfigs(_ context.Context, _ auth.Principal, in mcpLegacyConfigFilters) (map[string]any, error) {
	q, err := r.mcpLegacyQuery(in.mcpLegacyFilters)
	if err != nil {
		return nil, err
	}
	out, err := r.configs.Metadata(q, in.DataID)
	if err != nil {
		return nil, err
	}
	return mcpLegacyPage(out, mcpLegacyConfigSummary), nil
}

func (r *MCPToolRegistry) mcpLegacyConfig(_ context.Context, _ auth.Principal, in mcpLegacyTarget) (map[string]any, error) {
	q, err := r.mcpLegacyTargetQuery(in, mcpConfigPaging{PageSize: 1})
	if err != nil {
		return nil, err
	}
	out, err := r.configs.Metadata(q, "")
	if err != nil {
		return nil, err
	}
	if len(out.Items) != 1 {
		return nil, apperr.ErrConfigNotFound
	}
	return mcpLegacyConfigSummary(out.Items[0]), nil
}

func (r *MCPToolRegistry) mcpLegacyConfigCreate(_ context.Context, caller auth.Principal, in mcpLegacyConfigCreateInput) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if err := r.configs.CheckLegacyTarget(ns, in.ScopeLevel, in.Group, in.ScopeTarget); err != nil {
		return nil, err
	}
	out, err := r.configs.Create(service.CreateConfigParams{Namespace: ns, DataID: in.DataID, Group: in.Group, ScopeLevel: in.ScopeLevel, ScopeTarget: in.ScopeTarget, Format: in.Format, Content: in.Content, Sensitive: in.Sensitive, Comment: in.Comment, Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return mcpLegacyConfigSummary(*out), nil
}

func (r *MCPToolRegistry) mcpLegacyConfigRevisions(_ context.Context, _ auth.Principal, in mcpLegacyHistory) (map[string]any, error) {
	q, err := r.mcpLegacyTargetQuery(in.mcpLegacyTarget, in.mcpConfigPaging)
	if err != nil {
		return nil, err
	}
	page, err := r.configs.RevisionMetadata(q, 0)
	return mcpLegacyRevisionResult(page, err, false)
}

func (r *MCPToolRegistry) mcpLegacyConfigRevision(_ context.Context, _ auth.Principal, in mcpLegacyRevision) (map[string]any, error) {
	if in.Version <= 0 {
		return nil, apperr.ErrInvalidParam
	}
	q, err := r.mcpLegacyTargetQuery(in.mcpLegacyTarget, mcpConfigPaging{PageSize: 1})
	if err != nil {
		return nil, err
	}
	page, err := r.configs.RevisionMetadata(q, in.Version)
	return mcpLegacyRevisionResult(page, err, true)
}

func (r *MCPToolRegistry) mcpLegacyConfigDiff(_ context.Context, _ auth.Principal, in mcpLegacyDiffInput) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	changed, err := r.configs.DiffSummary(ns, in.ID, in.From, in.To)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"id": in.ID, "fromVersion": in.From, "toVersion": in.To, "changed": changed}, nil
}

func (r *MCPToolRegistry) mcpLegacyGrays(_ context.Context, _ auth.Principal, in mcpPageInput) (map[string]any, error) {
	q, err := r.mcpLegacyQuery(mcpLegacyFilters{mcpPageInput: in})
	if err != nil {
		return nil, err
	}
	page, err := r.management.Gray.Metadata(q)
	if err != nil {
		return nil, err
	}
	return mcpLegacyPage(page, func(row model.ConfigGray) map[string]any {
		return map[string]any{"id": row.ID, "configId": row.ConfigItemID, "format": row.Format, "cohortSize": len(service.DecodeCohortList(row.Cohort)), "updatedAt": row.UpdatedAt}
	}), nil
}

func (r *MCPToolRegistry) mcpLegacyGrayAbort(ctx context.Context, caller auth.Principal, in mcpLegacyTarget) (map[string]any, error) {
	if _, err := r.mcpLegacyConfig(ctx, caller, in); err != nil {
		return nil, err
	}
	if err := r.management.Gray.Abort(in.ID, caller.AuditRef(), "", mcpClientIP); err != nil {
		return nil, err
	}
	return map[string]any{"configId": in.ID, "active": false}, nil
}

func (r *MCPToolRegistry) mcpLegacyEffective(_ context.Context, _ auth.Principal, in mcpLegacyEffectiveInput) (map[string]any, error) {
	if strings.TrimSpace(in.Group) == "" && strings.TrimSpace(in.ServerID) == "" {
		return nil, apperr.ErrInvalidParam
	}
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	out, err := r.management.Effective.ResolveWithProvenance(ns, in.ServerID, in.Group, in.Zone)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	if out.HasSensitive {
		return nil, apperr.ErrOperationRequiresApproval
	}
	view := mcpConfigPageView(out.Items, in.Page, in.PageSize, func(row service.ProvenancedItem) map[string]any {
		return map[string]any{"dataId": row.DataID, "format": row.Format, "keyCount": len(row.Sources), "deletedKeyCount": len(row.Deletions)}
	})
	view["namespace"], view["group"], view["zone"] = out.Namespace, out.Group, out.Zone
	return view, nil
}

func (r *MCPToolRegistry) mcpLegacyImpact(_ context.Context, _ auth.Principal, in mcpLegacyImpactInput) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if !model.IsValidScopeLevel(in.ScopeLevel) || ((in.ScopeLevel == model.ScopeGroup || in.ScopeLevel == model.ScopeZone) && in.Group == "") || ((in.ScopeLevel == model.ScopeZone || in.ScopeLevel == model.ScopeServer) && in.ScopeTarget == "") {
		return nil, apperr.ErrInvalidScope
	}
	out, err := r.management.Impact.Resolve(ns, in.ScopeLevel, in.Group, in.ScopeTarget)
	if err != nil {
		return nil, err
	}
	return mcpConfigPageView(out.Affected, in.Page, in.PageSize, func(id string) map[string]any { return map[string]any{"namespace": ns, "serverId": id} }), nil
}

func mcpUndoSummary(op model.ReversibleOperation) map[string]any {
	return map[string]any{"id": op.ID, "namespace": op.NamespaceCode, "opType": op.OpType, "scope": op.Scope, "scopeTarget": op.ScopeTarget, "status": op.Status, "createdAt": op.CreatedAt, "reversedAt": op.ReversedAt, "reversible": op.Status == model.ReversibleStatusReversible}
}

func (r *MCPToolRegistry) mcpLegacyReversible(_ context.Context, _ auth.Principal, in mcpLegacyReversibleInput) (map[string]any, error) {
	q, err := r.mcpLegacyQuery(mcpLegacyFilters{mcpPageInput: in.mcpPageInput})
	if err != nil {
		return nil, err
	}
	page, err := r.management.Reversible.Metadata(q, in.OpType, in.Status)
	if err != nil {
		return nil, err
	}
	return mcpLegacyPage(page, mcpUndoSummary), nil
}

func (r *MCPToolRegistry) mcpLegacyUndo(_ context.Context, caller auth.Principal, in mcpLegacyTarget) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	out, err := r.management.Reversible.UndoInNamespace(ns, in.ID, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return mcpUndoSummary(*out), nil
}
