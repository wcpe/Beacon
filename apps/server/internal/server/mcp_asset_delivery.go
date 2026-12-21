package server

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

var mcpAssetDeliveryCatalog = []mcpToolSpec{
	{Name: "beacon.assets.index.search", RiskLevel: MCPRiskLow},
	{Name: "beacon.assets.scan-status.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.assets.index.compare", RiskLevel: MCPRiskLow},
	{Name: "beacon.assets.sensitive-rules.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.assets.index.rescan", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationAssetRescan},
	{Name: "beacon.assets.rescan.get", RiskLevel: MCPRiskLow, AutomationOnly: true},
	{Name: "beacon.assets.sensitive-rules.update", RiskLevel: MCPRiskCritical, AutomationOnly: true, OperationKind: authz.OperationAssetSensitiveRulesUpdate},
	// 即便仅返回摘要，实时预览和差异比较仍可能实际下发读取命令。
	{Name: "beacon.assets.preview.summary", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.assets.diff.summary", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.delivery.versions.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.delivery.rollback.records", RiskLevel: MCPRiskLow},
	{Name: "beacon.delivery.file-items.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.delivery.file-diff.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.delivery.order.withdraw", RiskLevel: MCPRiskHigh, AutomationOnly: true},
}

func (r *MCPToolRegistry) registerAssetDeliveryManagement(srv *mcp.Server, p auth.Principal) {
	if r.assets != nil {
		mcpAddManagementTool(r, srv, p, "beacon.assets.sensitive-rules.get", "读取全局资产敏感路径规则、当前版本和确认串", r.assetRulesRead)
		if r.approvals != nil {
			mcpAddManagementTool(r, srv, p, "beacon.assets.sensitive-rules.update", "提交全局敏感路径规则整体替换审批申请，空数组会关闭保护", r.assetRulesWrite)
		}
	}
	if r.reads.scope == nil {
		return
	}
	if r.management.AssetIndex != nil {
		mcpAddManagementTool(r, srv, p, "beacon.assets.index.search", "按空间、实例和索引条件分页搜索最新资产清单，不读取内容", r.assetIndexSearch)
		mcpAddManagementTool(r, srv, p, "beacon.assets.scan-status.list", "按命名空间和实例分页查看扫描时间、数量、体积及截断状态", r.assetScanStatus)
		mcpAddManagementTool(r, srv, p, "beacon.assets.index.compare", "比对同一空间的同路径清单，按哈希分组并分页列出成员与缺失实例", r.assetIndexCompare)
		if r.approvals != nil {
			mcpAddManagementTool(r, srv, p, "beacon.assets.index.rescan", "提交指定空间内最多 100 台服务器的索引重扫审批申请，不代表扫描已完成", r.assetRescanRequest)
			mcpAddManagementTool(r, srv, p, "beacon.assets.rescan.get", "按本人已执行的重扫申请号读取各服命令编号与离线标记，实际状态按命令查询", r.assetRescanReceipt)
		}
	}
	if r.assets != nil {
		mcpAddManagementTool(r, srv, p, "beacon.assets.preview.summary", "按清单路径或本客户端旧命令定位受管文件，读取并审计，仅返回大小、类型和截断标记，不返回正文", r.assetPreviewSummary)
		mcpAddManagementTool(r, srv, p, "beacon.assets.diff.summary", "对同空间两个受管资产执行审计比对，仅返回一致性和大小，不含文件正文", r.assetDiffSummary)
	}
	if r.orders != nil {
		r.registerAssetDeliveryOrders(srv, p)
	}
}

type mcpAssetPage struct {
	mcpAgentNamespace
	mcpTransferPage
	ServerID string `json:"serverId,omitempty"`
}

type mcpAssetSearch struct {
	mcpAssetPage
	PathPrefix string `json:"pathPrefix,omitempty"`
	Name       string `json:"name,omitempty" jsonschema:"文件名子串，须搭配其他索引条件"`
	Ext        string `json:"ext,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
}

type mcpAssetCompare struct {
	mcpAgentNamespace
	mcpTransferPage
	Path      string   `json:"path"`
	ZoneID    uint     `json:"zoneId,omitempty"`
	ServerIDs []string `json:"serverIds,omitempty" jsonschema:"与 zoneId 二选一；两者均省略为本空间全部实例"`
}

func (r *MCPToolRegistry) assetPage(in mcpAgentNamespace, page mcpTransferPage) (uint, error) {
	if err := mcpAgentPageCheck(page.Page, page.PageSize); err != nil {
		return 0, err
	}
	id, _, err := r.agentNamespace(in)
	return id, err
}

func (r *MCPToolRegistry) assetIndexSearch(_ context.Context, _ auth.Principal, in mcpAssetSearch) (map[string]any, error) {
	id, err := r.assetPage(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	if len(in.PathPrefix) > 512 || len(in.Name) > 512 || len(in.Ext) > 32 || in.SHA256 != "" && service.AssetDigest(in.SHA256) == "" {
		return nil, apperr.ErrInvalidParam
	}
	res, err := r.management.AssetIndex.Search(service.AssetSearchParams{NamespaceID: id, ServerID: in.ServerID, PathPrefix: in.PathPrefix, Name: in.Name, Ext: in.Ext, SHA256: in.SHA256,
		Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for i := range res.Items {
		item := &res.Items[i]
		view := map[string]any{"namespaceId": id, "serverId": item.ServerID, "size": item.Size, "isText": item.IsText, "mtimeMs": item.MtimeMs, "scannedAt": item.ScannedAt}
		if service.ManagedAssetPath(item.Path) {
			view["path"], view["sha256"] = item.Path, service.AssetDigest(item.SHA256)
		} else {
			view["restricted"] = true
		}
		items = append(items, view)
	}
	return map[string]any{"items": items, "total": res.Total}, nil
}

func (r *MCPToolRegistry) assetScanStatus(_ context.Context, _ auth.Principal, in mcpAssetPage) (map[string]any, error) {
	id, err := r.assetPage(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	res, err := r.management.AssetIndex.ScanStatus(service.ScanStatusParams{NamespaceID: id, ServerID: in.ServerID, Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, map[string]any{"namespaceId": id, "serverId": item.ServerID, "manifestDigest": service.AssetDigest(item.ManifestDigest), "fileCount": item.FileCount,
			"totalSize": item.TotalSize, "truncated": item.Truncated, "scannedAt": item.ScannedAt, "scanDurationMs": item.ScanDurationMs})
	}
	return map[string]any{"items": items, "total": res.Total}, nil
}

func (r *MCPToolRegistry) assetIndexCompare(_ context.Context, _ auth.Principal, in mcpAssetCompare) (map[string]any, error) {
	id, err := r.assetPage(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	if !service.ManagedAssetPath(in.Path) || len(in.ServerIDs) > 100 || in.ServerIDs != nil && (len(in.ServerIDs) == 0 || in.ZoneID != 0) {
		return nil, apperr.ErrInvalidParam
	}
	for _, serverID := range in.ServerIDs {
		if serverID == "" || strings.TrimSpace(serverID) != serverID || utf8.RuneCountInString(serverID) > 64 {
			return nil, apperr.ErrInvalidParam
		}
	}
	res, err := r.management.AssetIndex.Compare(service.CompareParams{NamespaceID: id, Path: in.Path, ZoneID: in.ZoneID, ServerIDs: in.ServerIDs})
	if err != nil {
		return nil, err
	}
	// 分组与缺失都按成员分页，避免一个多数派组就塞满几千条记录。
	total := len(res.Missing)
	for _, group := range res.Groups {
		total += len(group.Servers)
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, total)
	items := make([]map[string]any, 0, end-start)
	index := 0
	for _, group := range res.Groups {
		for _, member := range group.Servers {
			if index >= start && index < end {
				items = append(items, map[string]any{"serverId": member.ServerID, "missing": false, "sha256": service.AssetDigest(group.SHA256), "groupSize": len(group.Servers), "size": group.Size, "mtimeMs": member.MtimeMs, "scannedAt": member.ScannedAt})
			}
			index++
		}
	}
	for _, serverID := range res.Missing {
		if index >= start && index < end {
			items = append(items, map[string]any{"serverId": serverID, "missing": true})
		}
		index++
	}
	return map[string]any{"namespaceId": id, "path": in.Path, "total": total, "groupCount": len(res.Groups), "missingCount": len(res.Missing), "items": items}, nil
}

type mcpAssetRescan struct {
	mcpAgentNamespace
	mcpTransferApproval
	ServerIDs []string `json:"serverIds"`
	Force     bool     `json:"force,omitempty"`
}

type mcpAssetRescanReceipt struct {
	mcpAgentNamespace
	RequestID string `json:"approvalRequestId"`
}

func mcpAssetRequest(caller auth.Principal, in mcpTransferApproval) service.MCPAssetRequest {
	return service.MCPAssetRequest{Caller: caller, Reason: in.Reason, IdempotencyKey: in.IdempotencyKey}
}

func mcpAssetTicket(req model.ApprovalRequest, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"approvalRequestId": req.RequestID, "status": req.Status, "operation": req.OperationKind}, nil
}

func (r *MCPToolRegistry) assetRescanRequest(_ context.Context, caller auth.Principal, in mcpAssetRescan) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	nsID, _, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	return mcpAssetTicket(r.management.AssetIndex.RequestMCPAssetRescan(r.approvals, mcpAssetRequest(caller, in.mcpTransferApproval), in.EnvID,
		service.RescanParams{NamespaceID: nsID, ServerIDs: in.ServerIDs, Force: in.Force}))
}

func (r *MCPToolRegistry) assetRescanReceipt(_ context.Context, caller auth.Principal, in mcpAssetRescanReceipt) (map[string]any, error) {
	id, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.AssetIndex.MCPRescanResults(r.approvals, caller, id, ns, in.RequestID)
	if err != nil {
		return nil, err
	}
	offline := 0
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if row.Offline {
			offline++
		}
		items = append(items, map[string]any{"serverId": row.ServerID, "commandId": row.CommandID, "offline": row.Offline})
	}
	return map[string]any{"namespaceId": id, "approvalRequestId": in.RequestID, "dispatched": len(rows) - offline, "offline": offline, "items": items}, nil
}
