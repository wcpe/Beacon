package server

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpSyncCreate struct {
	mcpAgentNamespace
	SourceServerID          string `json:"sourceServerId"`
	Directory               string `json:"directory" jsonschema:"服务器根内相对目录，源与目标保持相同路径"`
	BatchSize               int    `json:"batchSize"`
	IntervalSec             int    `json:"intervalSec"`
	FailureThresholdPercent int    `json:"failureThresholdPercent"`
}

type mcpSyncPlan struct {
	mcpTransferTask
	TargetServerIDs []string `json:"targetServerIds"`
}

type mcpSyncEvents struct {
	mcpTransferTask
	AfterLogID uint `json:"afterLogId,omitempty" jsonschema:"不填返回最近一页；填写后按日志主键升序增量读取"`
	Limit      int  `json:"limit,omitempty" jsonschema:"每页上限 100"`
}

func (r *MCPToolRegistry) registerTransferSync(srv *mcp.Server, p auth.Principal) {
	sync := r.management.FileSync
	mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.list", "分页列出指定命名空间的文件同步任务及进度摘要", r.transferSyncList)
	mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.get", "按任务号查询源扫描、批次与目标进度，批次和目标分别分页，不含文件及日志正文", r.transferSyncGet)
	mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.events", "按事件游标查询同步进度记录，只回级别、批次、目标及时间，不返回日志正文", r.transferSyncEvents)
	mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.pause", "暂停后续同步批次，不打断已下发目标", r.transferSyncControl(sync.Pause, false))
	mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.terminate", "终止同步任务并跳过待下发目标，直接执行并审计", r.transferSyncControl(sync.Terminate, false))
	if r.v2 != nil {
		mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.create", "从在线子服的受限相对目录创建同步任务，下发源扫描命令", r.transferSyncCreate)
		mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.plan", "按目标实例标识分批规划同步，直接执行并审计", r.transferSyncPlan)
		mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.start", "启动已规划且源已就绪的同步任务，直接执行并审计", r.transferSyncControl(sync.Start, true))
		mcpAddManagementTool(r, srv, p, "beacon.transfer.file-sync.resume", "继续已暂停的同步任务，直接执行并审计", r.transferSyncControl(sync.Resume, true))
	}
}

func mcpSyncTaskView(task *model.FileSyncTask) map[string]any {
	view := map[string]any{"taskId": task.ID, "namespace": task.NamespaceCode, "sourceServerId": task.SourceServerID, "status": task.Status,
		"sourceCommandId": task.SourceCommandID, "sourceReady": task.SourceReady, "sourceFileCount": task.SourceFileCount, "sourceTotalBytes": task.SourceTotalBytes,
		"batchSize": task.BatchSize, "intervalSec": task.IntervalSec, "failureThresholdPercent": task.FailureThresholdPercent,
		"targetCount": task.TargetCount, "batchCount": task.BatchCount, "createdAt": task.CreatedAt, "updatedAt": task.UpdatedAt,
		"startedAt": task.StartedAt, "finishedAt": task.FinishedAt}
	if mcpSyncDirectoryAllowed(task.Directory) {
		view["directory"] = task.Directory
	}
	return view
}

func mcpSyncDirectoryAllowed(dir string) bool {
	clean, err := service.NormalizeFileSyncDirectory(dir)
	return err == nil && clean == dir && clean != "." && utf8.RuneCountInString(dir) <= 512 && strings.IndexFunc(dir, unicode.IsControl) < 0
}

func (r *MCPToolRegistry) transferSyncList(_ context.Context, _ auth.Principal, in mcpTransferList) (map[string]any, error) {
	ns, err := r.transferListNamespace(in.mcpAgentNamespace, in.mcpTransferPage)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.FileSync.List(ns, in.Status)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, mcpSyncTaskView(&rows[i]))
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) syncTask(in mcpTransferTask) (uint, *model.FileSyncTask, error) {
	id, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return 0, nil, err
	}
	task, err := r.management.FileSync.TaskInNamespace(ns, in.TaskID)
	return id, task, err
}

func (r *MCPToolRegistry) transferSyncGet(_ context.Context, _ auth.Principal, in mcpTransferDetail) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	if _, _, err := r.syncTask(in.mcpTransferTask); err != nil {
		return nil, err
	}
	task, batches, targets, _, err := r.management.FileSync.Get(in.TaskID)
	if err != nil {
		return nil, err
	}
	view := mcpSyncTaskView(task)
	start, end := mcpPageBounds(in.Page, in.PageSize, len(batches))
	batchPage := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		b := &batches[i]
		batchPage = append(batchPage, map[string]any{"batchId": b.ID, "batchNo": b.BatchNo, "status": b.Status,
			"plannedCount": b.PlannedCount, "successCount": b.SuccessCount, "failedCount": b.FailedCount})
	}
	start, end = mcpPageBounds(in.Page, in.PageSize, len(targets))
	targetPage := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		item := &targets[i]
		targetPage = append(targetPage, map[string]any{"serverId": item.ServerID, "batchNo": item.BatchNo, "status": item.Status,
			"commandId": item.CommandID, "hasBackup": item.BackupPath != "", "bytesTotal": item.BytesTotal, "bytesDone": item.BytesDone,
			"currentFileCount": item.CurrentFileCount, "changedFileCount": item.ChangedFileCount, "skippedFileCount": item.SkippedFileCount})
	}
	view["batches"], view["targets"] = batchPage, targetPage
	return view, nil
}

func (r *MCPToolRegistry) transferSyncEvents(_ context.Context, _ auth.Principal, in mcpSyncEvents) (map[string]any, error) {
	_, ns, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, err
	}
	if in.Limit < 0 {
		return nil, apperr.ErrInvalidParam
	}
	rows, err := r.management.FileSync.EventPage(ns, in.TaskID, in.AfterLogID, normalizedMCPPageSize(in.Limit))
	if err != nil {
		return nil, err
	}
	cursor := in.AfterLogID
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		e := &rows[i]
		items = append(items, map[string]any{"logId": e.ID, "batchId": e.BatchID, "serverId": e.ServerID, "level": e.Level, "createdAt": e.CreatedAt})
		cursor = e.ID
	}
	return map[string]any{"taskId": in.TaskID, "items": items, "nextAfterLogId": cursor}, nil
}

func (r *MCPToolRegistry) transferSyncCreate(_ context.Context, caller auth.Principal, in mcpSyncCreate) (map[string]any, error) {
	id, ns, err := r.agentTarget(mcpAgentTarget{mcpAgentNamespace: in.mcpAgentNamespace, ServerID: in.SourceServerID})
	if err != nil {
		return nil, err
	}
	if !mcpSyncDirectoryAllowed(in.Directory) {
		return nil, apperr.ErrInvalidPath
	}
	if in.BatchSize > 10000 || in.IntervalSec > 86400 {
		return nil, apperr.ErrInvalidParam
	}
	if err := r.v2.CheckAgentTargetActive(id, in.SourceServerID); err != nil {
		return nil, err
	}
	task, err := r.management.FileSync.CreateTask(service.CreateFileSyncTaskParams{Namespace: ns, SourceServerID: in.SourceServerID,
		Directory: in.Directory, BatchSize: in.BatchSize, IntervalSec: in.IntervalSec, FailureThresholdPercent: in.FailureThresholdPercent,
		Operator: caller.AuditRef(), ClientIP: mcpClientIP})
	if err != nil {
		return nil, err
	}
	return mcpSyncTaskView(task), nil
}

func (r *MCPToolRegistry) transferSyncPlan(_ context.Context, caller auth.Principal, in mcpSyncPlan) (map[string]any, error) {
	id, task, err := r.syncTask(in.mcpTransferTask)
	if err != nil {
		return nil, err
	}
	if len(in.TargetServerIDs) == 0 || len(in.TargetServerIDs) > 10000 {
		return nil, apperr.ErrInvalidParam
	}
	for _, target := range in.TargetServerIDs {
		if target == "" || target != strings.TrimSpace(target) || utf8.RuneCountInString(target) > 128 {
			return nil, apperr.ErrInvalidParam
		}
	}
	if err := r.management.FileSync.CheckTransferTargets(id, task, in.TargetServerIDs); err != nil {
		return nil, err
	}
	planned, err := r.management.FileSync.PlanTargets(task.ID, in.TargetServerIDs, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return mcpSyncTaskView(planned), nil
}

type mcpSyncAction func(uint, string, string) (*model.FileSyncTask, error)

func (r *MCPToolRegistry) transferSyncControl(action mcpSyncAction, dispatch bool) func(context.Context, auth.Principal, mcpTransferTask) (map[string]any, error) {
	return func(_ context.Context, caller auth.Principal, in mcpTransferTask) (map[string]any, error) {
		id, task, err := r.syncTask(in)
		if err != nil {
			return nil, err
		}
		// 暂停和终止是止损动作；启动和继续会下发命令，须检查现有计划的生命周期。
		if dispatch {
			if !mcpSyncDirectoryAllowed(task.Directory) {
				return nil, apperr.ErrInvalidPath
			}
			if err := r.management.FileSync.CheckTransferTargets(id, task, nil); err != nil {
				return nil, err
			}
		}
		result, err := action(task.ID, caller.AuditRef(), mcpClientIP)
		if err != nil {
			return nil, err
		}
		return mcpSyncTaskView(result), nil
	}
}
