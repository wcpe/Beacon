package server

import (
	"context"
	"strconv"
	"strings"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpConfigFileTarget struct {
	mcpScopeInput
	FileID uint `json:"fileId"`
}

type mcpConfigChainTarget struct {
	mcpConfigFileTarget
	ScopeLevel string `json:"scopeLevel"`
	ScopeRefID uint   `json:"scopeRefId"`
}

type mcpConfigTrashInput struct {
	mcpPageInput
	Keyword string `json:"keyword,omitempty"`
}

type mcpConfigPaging struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"pageSize,omitempty"`
}

type mcpConfigScopesInput struct {
	mcpConfigFileTarget
	mcpConfigPaging
}

type mcpConfigVersionsInput struct {
	mcpConfigChainTarget
	mcpConfigPaging
}

type mcpConfigVersionInput struct {
	mcpScopeInput
	VersionID uint `json:"versionId"`
}

type mcpConfigValidateInput struct {
	mcpConfigFileTarget
	ScopeLevel string `json:"scopeLevel"`
	Content    string `json:"content"`
}

type mcpConfigEffectiveInput struct {
	mcpConfigFileTarget
	ServerRef   string `json:"serverRef,omitempty"`
	ZoneID      uint   `json:"zoneId,omitempty"`
	RegionID    uint   `json:"regionId,omitempty"`
	BCClusterID uint   `json:"bcClusterId,omitempty"`
}

type mcpConfigDiffInput struct {
	mcpConfigFileTarget
	Left  string `json:"left"`
	Right string `json:"right"`
}

func (r *MCPToolRegistry) mcpConfigFileOwner(in mcpConfigFileTarget) (uint, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return 0, err
	}
	id := scope.NamespaceIDs[0]
	return id, r.management.ConfigCenter.CheckConfigFileScope(id, in.FileID)
}

func (r *MCPToolRegistry) mcpConfigChainGuard(in mcpConfigChainTarget) error {
	ns, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget)
	if err != nil {
		return err
	}
	return r.management.ConfigCenter.CheckConfigScope(ns, in.ScopeLevel, in.ScopeRefID)
}

func mcpConfigFileSummary(file *service.ConfigFileView) map[string]any {
	return map[string]any{"id": file.ID, "namespaceId": file.NamespaceID, "name": file.Name, "format": file.Format, "hasSchema": file.SchemaJSON != nil, "sensitivePathCount": len(file.SensitivePaths), "createdAt": file.CreatedAt, "updatedAt": file.UpdatedAt}
}

func (r *MCPToolRegistry) mcpConfigFileGet(_ context.Context, _ auth.Principal, in mcpConfigFileTarget) (map[string]any, error) {
	if _, err := r.mcpConfigFileOwner(in); err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.GetFileDetail(in.FileID)
	if err != nil {
		return nil, err
	}
	view := mcpConfigFileSummary(&out.ConfigFileView)
	view["scopeCount"] = len(out.Scopes)
	return view, nil
}

func (r *MCPToolRegistry) mcpConfigTrashList(_ context.Context, _ auth.Principal, in mcpConfigTrashInput) (map[string]any, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.ListTrash(service.ConfigFileListQuery{NamespaceID: scope.NamespaceIDs[0], Keyword: in.Keyword, Page: mcpConfigPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(out.Items))
	for _, file := range out.Items {
		items = append(items, map[string]any{"id": file.ID, "namespaceId": file.NamespaceID, "name": file.Name, "format": file.Format, "deletedAt": file.DeletedAt})
	}
	return map[string]any{"items": items, "total": out.Total}, nil
}

func (r *MCPToolRegistry) mcpConfigScopesList(_ context.Context, _ auth.Principal, in mcpConfigScopesInput) (map[string]any, error) {
	if _, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget); err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.GetScopes(in.FileID)
	if err != nil {
		return nil, err
	}
	return mcpConfigPageView(out.Scopes, in.Page, in.PageSize, func(row service.ConfigScopeSummaryView) map[string]any {
		return map[string]any{"scopeLevel": row.ScopeLevel, "scopeRefId": row.ScopeRefID, "headVersionNo": row.HeadVersionNo, "isRemoval": row.IsRemoval, "updatedAt": row.UpdatedAt}
	}), nil
}

func (r *MCPToolRegistry) mcpConfigVersionsList(_ context.Context, _ auth.Principal, in mcpConfigVersionsInput) (map[string]any, error) {
	if err := r.mcpConfigChainGuard(in.mcpConfigChainTarget); err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.ListVersions(in.FileID, in.ScopeLevel, in.ScopeRefID, mcpConfigPage(in.Page), normalizedMCPPageSize(in.PageSize))
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(out.Items))
	for _, v := range out.Items {
		items = append(items, map[string]any{"versionId": v.VersionID, "versionNo": v.VersionNo, "basedOnVersionId": v.BasedOnVersionID, "isRemoval": v.IsRemoval, "createdAt": v.CreatedAt})
	}
	return map[string]any{"items": items, "total": out.Total}, nil
}

func (r *MCPToolRegistry) mcpConfigVersionGet(_ context.Context, _ auth.Principal, in mcpConfigVersionInput) (map[string]any, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	v, err := r.management.ConfigCenter.ScopedVersionMetadata(scope.NamespaceIDs[0], in.VersionID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"versionId": v.ID, "fileId": v.ConfigFileID, "scopeLevel": v.ScopeLevel, "scopeRefId": v.ScopeRefID, "versionNo": v.VersionNo, "isRemoval": v.IsRemoval, "basedOnVersionId": v.BasedOnVersionID, "createdAt": v.CreatedAt}, nil
}

func (r *MCPToolRegistry) mcpConfigValidate(_ context.Context, _ auth.Principal, in mcpConfigValidateInput) (map[string]any, error) {
	if _, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget); err != nil {
		return nil, err
	}
	if !model.IsValidConfigScopeLevel(in.ScopeLevel) {
		return nil, apperr.ErrConfigScopeMismatch
	}
	out, err := r.management.ConfigCenter.ValidateContent(in.FileID, in.ScopeLevel, in.Content)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"fileId": in.FileID, "scopeLevel": in.ScopeLevel, "valid": out.Valid, "errorCount": len(out.Errors)}, nil
}

func (r *MCPToolRegistry) mcpConfigEffective(_ context.Context, _ auth.Principal, in mcpConfigEffectiveInput) (map[string]any, error) {
	ns, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget)
	if err != nil {
		return nil, err
	}
	count := 0
	for _, specified := range []bool{in.ServerRef != "", in.ZoneID != 0, in.RegionID != 0, in.BCClusterID != 0} {
		if specified {
			count++
		}
	}
	if count > 1 {
		return nil, apperr.ErrInvalidParam
	}
	if in.ServerRef != "" {
		if err := r.management.ConfigCenter.CheckConfigServerRef(ns, in.ServerRef); err != nil {
			return nil, err
		}
	}
	out, err := r.management.ConfigCenter.Effective(in.FileID, service.ConfigEffectiveTarget{ServerRef: in.ServerRef, ZoneID: in.ZoneID, RegionID: in.RegionID, BCClusterID: in.BCClusterID})
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	layers := make([]map[string]any, 0, len(out.Layers))
	for _, layer := range out.Layers {
		layers = append(layers, map[string]any{"scopeLevel": layer.ScopeLevel, "scopeRefId": layer.ScopeRefID, "contributing": layer.Contributing, "headVersionNo": layer.HeadVersionNo})
	}
	return map[string]any{"fileId": in.FileID, "keyCount": len(out.Provenance), "deletedKeyCount": len(out.DeletedKeys), "layers": layers}, nil
}

// 原差异服务将不存在的链解释为空侧；这里先校验显式引用，不让跨空间引用悄然变成空配置。
func (r *MCPToolRegistry) mcpConfigDiffGuard(ns, fileID uint, side string) error {
	parts := strings.Split(side, ":")
	if len(parts) == 2 && parts[0] == "version" {
		id, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil || id == 0 {
			return apperr.ErrInvalidParam
		}
		v, err := r.management.ConfigCenter.ScopedVersionMetadata(ns, uint(id))
		if err != nil || v.ConfigFileID != fileID {
			return apperr.ErrConfigVersionNotFound
		}
		return nil
	}
	if len(parts) != 3 || (parts[0] != "scope" && parts[0] != "effective") {
		return apperr.ErrInvalidParam
	}
	if parts[0] == "effective" && parts[1] == model.ConfigScopeServer {
		return r.management.ConfigCenter.CheckConfigServerRef(ns, parts[2])
	}
	ref, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil || ref == 0 {
		return apperr.ErrInvalidParam
	}
	return r.management.ConfigCenter.CheckConfigScope(ns, parts[1], uint(ref))
}

func (r *MCPToolRegistry) mcpConfigDiff(_ context.Context, _ auth.Principal, in mcpConfigDiffInput) (map[string]any, error) {
	ns, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget)
	if err != nil {
		return nil, err
	}
	for _, side := range []string{in.Left, in.Right} {
		if err := r.mcpConfigDiffGuard(ns, in.FileID, side); err != nil {
			return nil, err
		}
	}
	out, err := r.management.ConfigCenter.Diff(in.FileID, in.Left, in.Right)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"fileId": in.FileID, "added": len(out.Added), "removed": len(out.Removed), "changed": len(out.Changed)}, nil
}
