package server

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpReverseList struct {
	mcpTransferList
	ServerID string `json:"serverId,omitempty"`
}

type mcpReverseScan struct {
	mcpAgentTarget
	mcpTransferApproval
	Scope  string `json:"scope" jsonschema:"落库层级：group 或 server"`
	Group  string `json:"group"`
	Target string `json:"target,omitempty" jsonschema:"仅 server 层必填，指定目标实例"`
}

type mcpReverseSubmit struct {
	mcpTransferTask
	mcpTransferApproval
	SelectedPaths        []string `json:"selectedPaths" jsonschema:"必须是本次扫描清单中的配置相对路径"`
	ConfirmOverThreshold bool     `json:"confirmOverThreshold,omitempty"`
}

type mcpReverseConsume struct {
	mcpTransferTask
	RequestID string `json:"approvalRequestId" jsonschema:"本客户端提交选定文件时取得的申请编号"`
}

type mcpReverseDecision struct {
	Path        string `json:"path"`
	Action      string `json:"action" jsonschema:"keep 保留已有文件，overwrite 覆盖"`
	ReviewedMD5 string `json:"reviewedMd5,omitempty" jsonschema:"覆盖时须回填已授权摘要的 fetchedMd5"`
}

type mcpReverseResolve struct {
	mcpTransferTask
	mcpTransferApproval
	Decisions []mcpReverseDecision `json:"decisions" jsonschema:"每个冲突路径恰好一条决定"`
}

func (r *MCPToolRegistry) registerTransferReverse(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.list", "按命名空间、实例和状态分页列出反向抓取任务", r.transferReverseList)
	if r.management.IgnoreRules != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.get", "查询任务进度、命令号和分页扫描清单，含忽略与超限标记，不含文件正文", r.transferReverseGet)
	}
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.conflicts", "分页列出任务冲突的相对路径，不含差异正文", r.transferConflicts)
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.cancel", "取消非终态抓取任务并清除暂存，直接执行并审计", r.transferCancel)
	if r.approvals == nil {
		return
	}
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.consume", "凭原提交申请编号一次消费全部冲突的差异摘要，只回路径、大小、版本和自审摘要，不含正文", r.transferConsumeConflicts)
	if r.v2 == nil {
		return
	}
	if r.management.Instances != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.scan", "提交在线实例反向抓取扫描审批申请，执行后才创建任务", r.transferScan)
	}
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.submit", "提交反向抓取选定集审批申请，冻结清单和超限确认", r.transferSubmit)
	mcpAddManagementTool(r, srv, p, "beacon.transfer.reverse-fetch.resolve", "提交已消费授权的逐文件冲突处置审批申请", r.transferResolve)
}

func mcpReverseView(task *model.ReverseFetchTask) map[string]any {
	return map[string]any{"taskId": task.ID, "namespace": task.NamespaceCode, "serverId": task.ServerID,
		"scope": task.Scope, "group": task.GroupCode, "target": task.ScopeTarget, "status": task.Status,
		"scanCommandId": task.ScanCommandID, "submitCommandId": task.SubmitCommandID, "totalFiles": task.TotalFiles,
		"selectedCount": task.SelectedCount, "overThresholdCount": task.OverThresholdCount, "skippedCount": task.SkippedCount,
		"createdAt": task.CreatedAt, "updatedAt": task.UpdatedAt}
}

func (r *MCPToolRegistry) reverseTask(in mcpTransferTask, active bool) (*model.ReverseFetchTask, error) {
	nsID, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	task, err := r.management.ReverseFetch.Get(in.TaskID)
	if err != nil {
		return nil, err
	}
	if task.NamespaceCode != ns {
		return nil, apperr.ErrReverseFetchTaskNotFound
	}
	if active {
		if err := r.v2.CheckAgentTargetActive(nsID, task.ServerID); err != nil {
			return nil, err
		}
		if task.Scope == model.ScopeServer && task.ScopeTarget != task.ServerID {
			if err := r.v2.CheckAgentTargetActive(nsID, task.ScopeTarget); err != nil {
				return nil, err
			}
		}
	}
	return task, nil
}

func (r *MCPToolRegistry) transferReverseList(_ context.Context, _ auth.Principal, in mcpReverseList) (map[string]any, error) {
	ns, err := r.transferListNamespace(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.ReverseFetch.List(ns, in.ServerID, in.Status)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, mcpReverseView(&rows[i]))
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) transferReverseGet(_ context.Context, _ auth.Principal, in mcpTransferDetail) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	task, err := r.reverseTask(in.mcpTransferTask, false)
	if err != nil {
		return nil, err
	}
	files, selected, err := service.TransferManifest(task)
	if err != nil {
		return nil, err
	}
	rules, err := r.management.IgnoreRules.MatchActive(task.NamespaceCode, task.Scope, task.GroupCode, task.ScopeTarget)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(files))
	items := make([]map[string]any, 0, end-start)
	for _, file := range files[start:end] {
		entry := map[string]any{"size": file.Size, "isText": file.IsText, "overThreshold": file.OverThreshold,
			"selected": selected[file.Path], "ignoredByRule": service.IgnoredByRules(file.Path, rules)}
		if mcpManagedTransferPath(file.Path) {
			entry["path"] = file.Path
		} else {
			entry["restricted"] = true
		}
		items = append(items, entry)
	}
	view := mcpReverseView(task)
	view["files"], view["manifestCount"] = items, len(files)
	return view, nil
}

func (r *MCPToolRegistry) transferScan(_ context.Context, caller auth.Principal, in mcpReverseScan) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	if err := mcpTransferLayer(in.Scope, in.Group, in.Target); err != nil {
		return nil, err
	}
	nsID, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	if _, err := r.management.Instances.RequireRegistered(ns, in.ServerID); err != nil {
		return nil, err
	}
	if in.Scope == model.ScopeServer {
		if err := r.v2.CheckAgentTargetActive(nsID, in.Target); err != nil {
			return nil, err
		}
	}
	return mcpTransferTicket(r.management.ReverseFetch.RequestCreateScanApproval(ns, in.ServerID, in.Scope, in.Group, in.Target,
		in.Reason, in.IdempotencyKey, caller.AuditRef(), mcpClientIP, caller))
}

func (r *MCPToolRegistry) transferSubmit(_ context.Context, caller auth.Principal, in mcpReverseSubmit) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	if len(in.SelectedPaths) == 0 || len(in.SelectedPaths) > service.MaxImportFiles {
		return nil, apperr.ErrInvalidParam
	}
	for _, path := range in.SelectedPaths {
		if !mcpManagedTransferPath(path) {
			return nil, apperr.ErrInvalidPath
		}
	}
	task, err := r.reverseTask(in.mcpTransferTask, true)
	if err != nil {
		return nil, err
	}
	ticket, err := r.management.ReverseFetch.RequestSubmitApproval(task.ID, in.SelectedPaths, in.ConfirmOverThreshold,
		in.Reason, in.IdempotencyKey, caller.AuditRef(), mcpClientIP, caller)
	var domain *apperr.Error
	if errors.As(err, &domain) && domain.Code == apperr.ErrOverThresholdNotConfirmed.Code {
		return nil, apperr.ErrOverThresholdNotConfirmed
	}
	return mcpTransferTicket(ticket, err)
}

func (r *MCPToolRegistry) transferCancel(_ context.Context, caller auth.Principal, in mcpTransferTask) (map[string]any, error) {
	if _, err := r.reverseTask(in, false); err != nil {
		return nil, err
	}
	task, err := r.management.ReverseFetch.Cancel(in.TaskID, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return mcpReverseView(task), nil
}

func (r *MCPToolRegistry) transferConflicts(_ context.Context, _ auth.Principal, in mcpTransferDetail) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	task, err := r.reverseTask(in.mcpTransferTask, false)
	if err != nil {
		return nil, err
	}
	paths, err := r.management.ReverseFetch.Conflicts(task.ID)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(paths))
	for _, path := range paths[start:end] {
		if !mcpManagedTransferPath(path) {
			return nil, apperr.ErrInvalidPath
		}
	}
	return map[string]any{"taskId": task.ID, "conflicts": paths[start:end], "total": len(paths)}, nil
}

func (r *MCPToolRegistry) transferConsumeConflicts(_ context.Context, caller auth.Principal, in mcpReverseConsume) (map[string]any, error) {
	task, err := r.reverseTask(in.mcpTransferTask, false)
	if err != nil {
		return nil, err
	}
	grant, err := r.transferGrant(in.RequestID, caller)
	if err != nil {
		return nil, err
	}
	// 一份授权只消费一次；先验证受管路径和上限，不截断审核凭据导致剩余冲突无法处置。
	paths, err := r.management.ReverseFetch.Conflicts(task.ID)
	if err != nil {
		return nil, err
	}
	if len(paths) > service.MaxImportFiles {
		return nil, apperr.ErrTooManyFiles
	}
	for _, path := range paths {
		if !mcpManagedTransferPath(path) {
			return nil, apperr.ErrInvalidPath
		}
	}
	bundle, err := r.management.ReverseFetch.ConsumeApprovedConflictDiff(grant, task.ID, caller)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(bundle.Items))
	for i := range bundle.Items {
		item := &bundle.Items[i]
		items = append(items, map[string]any{"path": item.Path, "fetchedMd5": item.FetchedMD5, "existingVersion": item.Version,
			"fetchedBytes": len(item.FetchedContent), "existingBytes": len(item.ExistingContent), "differs": item.ExistingMD5 != item.FetchedMD5})
	}
	return map[string]any{"taskId": task.ID, "items": items, "total": len(items)}, nil
}

func (r *MCPToolRegistry) transferResolve(_ context.Context, caller auth.Principal, in mcpReverseResolve) (map[string]any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	task, err := r.reverseTask(in.mcpTransferTask, true)
	if err != nil {
		return nil, err
	}
	if len(in.Decisions) == 0 || len(in.Decisions) > service.MaxImportFiles {
		return nil, apperr.ErrInvalidParam
	}
	decisions := make([]service.ResolveDecision, 0, len(in.Decisions))
	for _, d := range in.Decisions {
		if !mcpManagedTransferPath(d.Path) || (d.Action == service.ResolveActionKeep && d.ReviewedMD5 != "") {
			return nil, apperr.ErrInvalidParam
		}
		decisions = append(decisions, service.ResolveDecision{Path: d.Path, Action: d.Action, ReviewedMD5: d.ReviewedMD5})
	}
	return mcpTransferTicket(r.management.ReverseFetch.RequestResolveApproval(task.ID, decisions, in.Reason, in.IdempotencyKey, caller.AuditRef(), mcpClientIP, caller))
}
