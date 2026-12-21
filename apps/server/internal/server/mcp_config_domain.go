package server

import (
	"context"
	"errors"
	"math"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 配置中心的定稿链与旧配置的发布链是两个独立资源，只有前者使用 files、versions 子域。
var mcpConfigDomainCatalog = []mcpToolSpec{
	{Name: "beacon.config.files.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.files.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.trash.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.scopes.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.versions.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.versions.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.files.validate", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.files.effective", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.files.diff", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.files.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.files.update", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.versions.save", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.scopes.remove", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.files.trash", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationConfigFileTrash},
	{Name: "beacon.config.files.restore", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationConfigFileRestore},
	{Name: "beacon.config.files.purge", RiskLevel: MCPRiskCritical, AutomationOnly: true, OperationKind: authz.OperationConfigFilePurge},
	{Name: "beacon.config.versions.rollback", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationConfigVersionRollback},

	// 旧版按业务动作单独登记，已有发布、批量和文件创建申请继续使用原适配器。
	{Name: "beacon.config.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.revisions.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.revisions.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.diff", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.gray.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.gray.abort", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.config.effective", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.impact", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.reversible.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.config.reversible.undo", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.files.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.files.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.files.revisions.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.files.revisions.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.files.effective", RiskLevel: MCPRiskLow},
	{Name: "beacon.override-sets.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.override-sets.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.override-sets.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.override-sets.revisions.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.override-sets.dry-run", RiskLevel: MCPRiskLow},
}

func (r *MCPToolRegistry) registerConfigDomainManagement(srv *mcp.Server, p auth.Principal) {
	if r.reads.scope == nil {
		return
	}
	if r.management.ConfigCenter != nil {
		mcpAddManagementTool(r, srv, p, "beacon.config.files.list", "按 namespaceId 分页列出第二版配置文件摘要，可按服务器与关键字过滤", r.mcpConfigFilesList)
		mcpAddManagementTool(r, srv, p, "beacon.config.files.get", "获取第二版文件元数据与链数，不回显说明、模式或敏感路径", r.mcpConfigFileGet)
		mcpAddManagementTool(r, srv, p, "beacon.config.trash.list", "分页列出第二版配置回收站中的文件", r.mcpConfigTrashList)
		mcpAddManagementTool(r, srv, p, "beacon.config.scopes.list", "分页查看第二版配置文件的各作用域链头与撤销状态", r.mcpConfigScopesList)
		mcpAddManagementTool(r, srv, p, "beacon.config.versions.list", "按文件和作用域分页查看第二版定稿历史及基线版本主键", r.mcpConfigVersionsList)
		mcpAddManagementTool(r, srv, p, "beacon.config.versions.get", "按第二版版本主键查看所属文件、作用域和来源，不返回正文", r.mcpConfigVersionGet)
		mcpAddManagementTool(r, srv, p, "beacon.config.files.validate", "校验第二版配置语法与模式，只回校验结果和错误数，不写入版本", r.mcpConfigValidate)
		mcpAddManagementTool(r, srv, p, "beacon.config.files.effective", "预览定稿合并层及键数，服务器、小区、大区或集群至多指定一项，省略为命名空间基线", r.mcpConfigEffective)
		mcpAddManagementTool(r, srv, p, "beacon.config.files.diff", "统计第二版配置键差异，两侧分别为 version:版本主键、scope:层:主键 或 effective:层:目标", r.mcpConfigDiff)
		r.registerConfigCenterWrites(srv, p)
	}
	r.registerConfigLegacyManagement(srv, p)
}

// 文件与修订链均须显式指定数值主键的字符串形式，环境只作交集约束，不推定默认空间。
func (r *MCPToolRegistry) mcpConfigScope(in mcpScopeInput) (service.ObservationScope, error) {
	return r.reads.scope.ResolveConfigNamespace(in.EnvID, in.NamespaceID)
}

// 结构化内容解析器的错误可能夹带原文或键值，仅返回固定业务错误。
func mcpConfigContentError(err error) error {
	var schema *service.ConfigSchemaViolationError
	if errors.As(err, &schema) {
		return apperr.ErrConfigSchemaViolation
	}
	var domain *apperr.Error
	if errors.As(err, &domain) {
		for _, safe := range []*apperr.Error{apperr.ErrInvalidParam, apperr.ErrConfigSyntaxInvalid, apperr.ErrConfigSensitivePlaceholderInvalid, apperr.ErrConfigSchemaViolation, apperr.ErrConfigScopeMismatch} {
			if domain.Code == safe.Code {
				return safe
			}
		}
	}
	return err
}

// 限制极大页码，避免偏移量乘法溢出后回绕首页。
func mcpConfigPage(page int) int { return min(normalizedMCPPage(page), math.MaxInt/100) }

func mcpConfigPageView[T any](rows []T, page, size int, project func(T) map[string]any) map[string]any {
	start, end := mcpPageBounds(mcpConfigPage(page), size, len(rows))
	items := make([]map[string]any, 0, end-start)
	for _, row := range rows[start:end] {
		items = append(items, project(row))
	}
	return map[string]any{"items": items, "total": len(rows)}
}

type mcpConfigFileListInput struct {
	mcpPageInput
	Keyword   string `json:"keyword,omitempty"`
	ServerRef string `json:"serverRef,omitempty"`
}

func (r *MCPToolRegistry) mcpConfigFilesList(_ context.Context, _ auth.Principal, in mcpConfigFileListInput) (map[string]any, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if in.ServerRef != "" {
		if err := r.management.ConfigCenter.CheckConfigServerRef(scope.NamespaceIDs[0], in.ServerRef); err != nil {
			return nil, err
		}
	}
	out, err := r.management.ConfigCenter.ListFiles(service.ConfigFileListQuery{NamespaceID: scope.NamespaceIDs[0], Keyword: in.Keyword, ServerRef: in.ServerRef, Page: mcpConfigPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(out.Items))
	for _, item := range out.Items {
		items = append(items, map[string]any{"id": item.ID, "namespaceId": item.NamespaceID, "name": item.Name, "format": item.Format, "contributingLayerCount": item.ContributingLayerCount, "updatedAt": item.UpdatedAt})
	}
	return map[string]any{"items": items, "total": out.Total}, nil
}
