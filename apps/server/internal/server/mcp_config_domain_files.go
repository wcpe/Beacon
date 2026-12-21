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

func (r *MCPToolRegistry) registerLegacyFiles(srv *mcp.Server, p auth.Principal) {
	if r.files != nil {
		mcpAddManagementTool(r, srv, p, "beacon.files.list", "分页列出旧版托管文件元数据，可按已托管相对路径过滤", r.mcpLegacyFiles)
		mcpAddManagementTool(r, srv, p, "beacon.files.get", "按文件主键查询托管信息与当前版本，不返回正文", r.mcpLegacyFile)
		mcpAddManagementTool(r, srv, p, "beacon.files.revisions.list", "分页列出指定托管文件的修订元数据", r.mcpLegacyFileRevisions)
		mcpAddManagementTool(r, srv, p, "beacon.files.revisions.get", "按托管文件主键和版本号取修订信息，不返回正文", r.mcpLegacyFileRevision)
	}
	if r.management.FileEffective != nil {
		mcpAddManagementTool(r, srv, p, "beacon.files.effective", "分页预览指定目标的旧版文件合并摘要与整文件标志", r.mcpLegacyFileEffective)
	}
	if r.overrides != nil {
		mcpAddManagementTool(r, srv, p, "beacon.override-sets.list", "分页列出指定空间覆盖集摘要", r.mcpLegacyOverrides)
		mcpAddManagementTool(r, srv, p, "beacon.override-sets.get", "按主键查询覆盖集元数据，不返回重载命令", r.mcpLegacyOverride)
		mcpAddManagementTool(r, srv, p, "beacon.override-sets.create", "在指定插件相对目录创建无重载命令的覆盖集；后续变更须经发布审批", r.mcpLegacyOverrideCreate)
		mcpAddManagementTool(r, srv, p, "beacon.override-sets.revisions.list", "分页查看覆盖集修订链，不回显命令或清单正文", r.mcpLegacyOverrideRevisions)
		mcpAddManagementTool(r, srv, p, "beacon.override-sets.dry-run", "只读预览已托管覆盖集的受限成员相对路径与重载标志", r.mcpLegacyOverridePreview)
	}
}

type mcpLegacyFileFilters struct {
	mcpLegacyFilters
	Path string `json:"path,omitempty"`
}

type mcpLegacyOverrideCreateInput struct {
	mcpScopeInput
	Group       string `json:"group,omitempty"`
	ScopeLevel  string `json:"scopeLevel"`
	ScopeTarget string `json:"scopeTarget,omitempty"`
	Name        string `json:"name"`
	TargetRoot  string `json:"targetRoot"`
	Comment     string `json:"comment,omitempty"`
}

func mcpLegacyFileSummary(row model.FileObject) map[string]any {
	return map[string]any{"id": row.ID, "namespace": row.NamespaceCode, "group": row.GroupCode, "path": row.Path, "scopeLevel": row.ScopeLevel, "scopeTarget": row.ScopeTarget, "version": row.Version, "currentRevision": row.CurrentRevision, "enabled": row.Enabled, "wholeFileOverride": row.WholeFileOverride, "updatedAt": row.UpdatedAt}
}

func (r *MCPToolRegistry) mcpLegacyFiles(_ context.Context, _ auth.Principal, in mcpLegacyFileFilters) (map[string]any, error) {
	q, err := r.mcpLegacyQuery(in.mcpLegacyFilters)
	if err != nil {
		return nil, err
	}
	page, err := r.files.Metadata(q, in.Path)
	if err != nil {
		return nil, err
	}
	return mcpLegacyPage(page, mcpLegacyFileSummary), nil
}

func (r *MCPToolRegistry) mcpLegacyFile(_ context.Context, _ auth.Principal, in mcpLegacyTarget) (map[string]any, error) {
	q, err := r.mcpLegacyTargetQuery(in, mcpConfigPaging{PageSize: 1})
	if err != nil {
		return nil, err
	}
	page, err := r.files.Metadata(q, "")
	if err != nil {
		return nil, err
	}
	if len(page.Items) != 1 {
		return nil, apperr.ErrFileNotFound
	}
	return mcpLegacyFileSummary(page.Items[0]), nil
}

func (r *MCPToolRegistry) mcpLegacyFileRevisions(_ context.Context, _ auth.Principal, in mcpLegacyHistory) (map[string]any, error) {
	q, err := r.mcpLegacyTargetQuery(in.mcpLegacyTarget, in.mcpConfigPaging)
	if err != nil {
		return nil, err
	}
	page, err := r.files.RevisionMetadata(q, 0)
	return mcpLegacyRevisionResult(page, err, false)
}

func (r *MCPToolRegistry) mcpLegacyFileRevision(_ context.Context, _ auth.Principal, in mcpLegacyRevision) (map[string]any, error) {
	if in.Version <= 0 {
		return nil, apperr.ErrInvalidParam
	}
	q, err := r.mcpLegacyTargetQuery(in.mcpLegacyTarget, mcpConfigPaging{PageSize: 1})
	if err != nil {
		return nil, err
	}
	page, err := r.files.RevisionMetadata(q, in.Version)
	return mcpLegacyRevisionResult(page, err, true)
}

func (r *MCPToolRegistry) mcpLegacyFileEffective(_ context.Context, _ auth.Principal, in mcpLegacyEffectiveInput) (map[string]any, error) {
	if strings.TrimSpace(in.Group) == "" && strings.TrimSpace(in.ServerID) == "" {
		return nil, apperr.ErrInvalidParam
	}
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	out, err := r.management.FileEffective.ResolveWithProvenance(ns, in.ServerID, in.Group, in.Zone)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	view := mcpConfigPageView(out.Files, in.Page, in.PageSize, func(row service.EffectiveFileWithProvenance) map[string]any {
		return map[string]any{"path": row.Path, "wholeFile": row.WholeFile, "sourceCount": len(row.Sources), "deletedKeyCount": len(row.Deletions)}
	})
	view["namespace"], view["group"], view["zone"] = out.Namespace, out.Group, out.Zone
	return view, nil
}

func mcpLegacyOverrideSummary(row model.FileOverrideSet) map[string]any {
	return map[string]any{"id": row.ID, "namespace": row.NamespaceCode, "name": row.Name, "group": row.GroupCode, "scopeLevel": row.ScopeLevel, "scopeTarget": row.ScopeTarget, "targetRoot": row.TargetRoot, "mode": row.Mode, "hasReloadCommand": row.ReloadCommand != "", "version": row.Version, "enabled": row.Enabled, "updatedAt": row.UpdatedAt}
}

func (r *MCPToolRegistry) mcpLegacyOverrides(_ context.Context, _ auth.Principal, in mcpLegacyFilters) (map[string]any, error) {
	q, err := r.mcpLegacyQuery(in)
	if err != nil {
		return nil, err
	}
	rows, err := r.overrides.ScopedList(q.Namespace, q.Group, q.ScopeLevel)
	if err != nil {
		return nil, err
	}
	return mcpConfigPageView(rows, q.Page, q.PageSize, mcpLegacyOverrideSummary), nil
}

func (r *MCPToolRegistry) mcpLegacyOverride(_ context.Context, _ auth.Principal, in mcpLegacyTarget) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if in.ID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	row, err := r.overrides.Get(in.ID)
	if err != nil {
		return nil, err
	}
	if row.NamespaceCode != ns {
		return nil, apperr.ErrOverrideSetNotFound
	}
	return mcpLegacyOverrideSummary(*row), nil
}

func (r *MCPToolRegistry) mcpLegacyOverrideCreate(_ context.Context, caller auth.Principal, in mcpLegacyOverrideCreateInput) (map[string]any, error) {
	ns, err := r.mcpLegacyNamespace(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if err := r.overrides.CheckLegacyTarget(ns, in.ScopeLevel, in.Group, in.ScopeTarget); err != nil {
		return nil, err
	}
	row, err := r.overrides.Create(service.CreateOverrideSetParams{Namespace: ns, Name: in.Name, Group: in.Group, ScopeLevel: in.ScopeLevel, ScopeTarget: in.ScopeTarget, TargetRoot: in.TargetRoot, Comment: in.Comment, Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, err
	}
	return mcpLegacyOverrideSummary(*row), nil
}

func (r *MCPToolRegistry) mcpLegacyOverrideRevisions(_ context.Context, _ auth.Principal, in mcpLegacyHistory) (map[string]any, error) {
	q, err := r.mcpLegacyTargetQuery(in.mcpLegacyTarget, in.mcpConfigPaging)
	if err != nil {
		return nil, err
	}
	page, err := r.overrides.RevisionMetadata(q)
	return mcpLegacyRevisionResult(page, err, false)
}

func (r *MCPToolRegistry) mcpLegacyOverridePreview(ctx context.Context, caller auth.Principal, in mcpLegacyHistory) (map[string]any, error) {
	if _, err := r.mcpLegacyOverride(ctx, caller, in.mcpLegacyTarget); err != nil {
		return nil, err
	}
	out, err := r.overrides.DryRun(in.ID)
	if err != nil {
		return nil, err
	}
	view := mcpConfigPageView(out.MemberPaths, in.Page, in.PageSize, func(path string) map[string]any { return map[string]any{"path": path} })
	view["id"], view["targetRoot"], view["hasReloadCommand"] = in.ID, out.TargetRoot, out.ReloadCommand != ""
	return view, nil
}
