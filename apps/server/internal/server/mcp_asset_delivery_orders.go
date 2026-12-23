package server

import (
	"context"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpDeliveryVersionsInput struct {
	mcpAgentNamespace
	ServerIDs []string `json:"serverIds" jsonschema:"指定空间内的实例标识，最多 100 项"`
}

type mcpScopedDeliveryOrder struct {
	mcpAgentNamespace
	OrderID uint `json:"orderId"`
}

type mcpDeliveryHistoryPage struct {
	mcpScopedDeliveryOrder
	mcpTransferPage
}

type mcpDeliveryRecordPage struct {
	mcpDeliveryHistoryPage
	TargetPage     int `json:"targetPage,omitempty" jsonschema:"每个回滚动作内的目标页码"`
	TargetPageSize int `json:"targetPageSize,omitempty" jsonschema:"每个回滚动作最多返回 100 台目标"`
}

type mcpDeliveryManifestDiff struct {
	mcpScopedDeliveryOrder
	ItemID   uint   `json:"itemId" jsonschema:"从文件变更项分页列表取得"`
	ServerID string `json:"serverId" jsonschema:"明确指定本单的一个目标服"`
}

type mcpDeliverySubmitWithdrawal struct {
	mcpScopedDeliveryOrder
	RequestID string `json:"approvalRequestId" jsonschema:"本客户端提交变更单时取得的审批申请编号"`
}

func (r *MCPToolRegistry) registerAssetDeliveryOrders(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.delivery.versions.list", "按空间和指定实例查询当前生效且未回滚的交付单及时间", r.deliveryCurrentVersions)
	mcpAddManagementTool(r, srv, p, "beacon.delivery.rollback.records", "分页查询回滚记录及逐台结果，不返回自由文本原因和错误详情", r.deliveryRollbackHistory)
	mcpAddManagementTool(r, srv, p, "beacon.delivery.file-items.list", "分页查询变更单受管文件项的稳定标识、相对路径和计划动作", r.deliveryFileItemsPage)
	if r.reads.deliveryDiff != nil {
		mcpAddManagementTool(r, srv, p, "beacon.delivery.file-diff.get", "按变更单、文件项和指定目标比较清单元数据，不下发读取命令或返回正文", r.deliveryFileComparison)
	}
	if r.approvals != nil && p.HasCapability(auth.CapabilityApprovalWithdrawOwn) {
		mcpAddManagementTool(r, srv, p, "beacon.delivery.order.withdraw", "撤回本客户端提交的待审变更单申请，返回审批终态和真实单据状态", r.deliverySubmissionWithdraw)
	}
}

func (r *MCPToolRegistry) scopedDeliveryOrder(in mcpScopedDeliveryOrder) (*service.ChangeOrderDetailView, error) {
	if in.NamespaceID == "" || in.OrderID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	order, ok := r.mcpDeliveryOrderDetail(mcpScopeInput{EnvID: in.EnvID, NamespaceID: in.NamespaceID}, in.OrderID)
	if !ok {
		return nil, apperr.ErrChangeOrderNotFound
	}
	return order, nil
}

func (r *MCPToolRegistry) deliveryCurrentVersions(_ context.Context, _ auth.Principal, in mcpDeliveryVersionsInput) (map[string]any, error) {
	id, _, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	if len(in.ServerIDs) == 0 || len(in.ServerIDs) > 100 {
		return nil, apperr.ErrInvalidParam
	}
	res, err := r.orders.DeliveredVersions(in.ServerIDs, id)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, map[string]any{"serverId": item.ServerID, "orderId": item.OrderID, "activatedAt": item.ActivatedAt})
	}
	return map[string]any{"namespaceId": id, "items": items}, nil
}

func (r *MCPToolRegistry) deliveryRollbackHistory(_ context.Context, _ auth.Principal, in mcpDeliveryRecordPage) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	if err := mcpAgentPageCheck(in.TargetPage, in.TargetPageSize); err != nil {
		return nil, err
	}
	if _, err := r.scopedDeliveryOrder(in.mcpScopedDeliveryOrder); err != nil {
		return nil, err
	}
	res, err := r.orders.RollbackRecords(in.OrderID)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(res.Items))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		item := &res.Items[i]
		lo, hi := mcpPageBounds(in.TargetPage, in.TargetPageSize, len(item.Targets))
		targets := make([]map[string]any, 0, hi-lo)
		for _, target := range item.Targets[lo:hi] {
			targets = append(targets, map[string]any{"serverId": target.ServerID, "result": target.Result})
		}
		items = append(items, map[string]any{"recordId": item.ID, "kind": item.Kind, "configRolledBack": item.ConfigRolledBack, "targetCount": item.TargetCount, "createdAt": item.CreatedAt, "targets": targets})
	}
	return map[string]any{"orderId": in.OrderID, "items": items, "total": len(res.Items)}, nil
}

func (r *MCPToolRegistry) deliveryFileItemsPage(_ context.Context, _ auth.Principal, in mcpDeliveryHistoryPage) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	order, err := r.scopedDeliveryOrder(in.mcpScopedDeliveryOrder)
	if err != nil {
		return nil, err
	}
	var files []*service.ChangeOrderItemView
	for i := range order.Items {
		item := &order.Items[i]
		if item.Kind == model.ChangeItemKindFileDiff {
			files = append(files, item)
		}
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(files))
	items := make([]map[string]any, 0, end-start)
	for _, file := range files[start:end] {
		view := map[string]any{"itemId": file.ID}
		if service.ManagedChangeFile(file) {
			view["path"], view["action"], view["sizeBytes"] = *file.Path, *file.Action, file.SizeBytes
		} else {
			view["restricted"] = true
		}
		items = append(items, view)
	}
	return map[string]any{"orderId": order.ID, "items": items, "total": len(files)}, nil
}

func (r *MCPToolRegistry) deliveryFileComparison(_ context.Context, _ auth.Principal, in mcpDeliveryManifestDiff) (map[string]any, error) {
	order, err := r.scopedDeliveryOrder(in.mcpScopedDeliveryOrder)
	if err != nil {
		return nil, err
	}
	res, err := r.reads.deliveryDiff.CompareDeliveryFileMetadata(order.NamespaceID, in.OrderID, in.ItemID, in.ServerID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"orderId": in.OrderID, "itemId": in.ItemID, "serverId": in.ServerID, "changeType": res.ChangeType, "binary": res.Binary,
		"differs": res.Differs, "sourcePresent": res.SourcePresent, "targetPresent": res.TargetPresent, "sourceBytes": res.SourceBytes, "targetBytes": res.TargetBytes}, nil
}

func (r *MCPToolRegistry) deliverySubmissionWithdraw(_ context.Context, caller auth.Principal, in mcpDeliverySubmitWithdrawal) (map[string]any, error) {
	order, err := r.scopedDeliveryOrder(in.mcpScopedDeliveryOrder)
	if err != nil {
		return nil, err
	}
	if order.Status != model.ChangeOrderStatusPendingApproval {
		return nil, apperr.ErrIllegalState
	}
	// 旧直接撤回服务已停用。只处理本人提交的这张单的审批，不从单号猜测可撤回的申请。
	req, err := r.approvals.Detail(in.RequestID, caller)
	if err != nil {
		return nil, err
	}
	if req.OperationKind != authz.OperationDeliveryApprove || req.ResourceType != model.TargetTypeChangeOrder || req.ResourceID != strconv.FormatUint(uint64(order.ID), 10) || req.NamespaceID == nil || *req.NamespaceID != order.NamespaceID {
		return nil, apperr.ErrForbidden
	}
	withdrawn, err := r.approvals.Withdraw(req.RequestID, caller, mcpClientIP)
	if err != nil {
		return nil, err
	}
	updated, err := r.orders.Get(order.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"orderId": order.ID, "status": updated.Status, "approvalRequestId": withdrawn.RequestID, "approvalStatus": withdrawn.Status}, nil
}
