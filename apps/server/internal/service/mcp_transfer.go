package service

import (
	"encoding/json"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// TransferManifest 只解码扫描清单和已选集合，不读取冲突暂存的文件内容。
func TransferManifest(task *model.ReverseFetchTask) ([]ScanFile, map[string]bool, error) {
	var manifest scanManifest
	if task.Manifest != "" && json.Unmarshal([]byte(task.Manifest), &manifest) != nil {
		return nil, nil, apperr.ErrInternal
	}
	var paths []string
	if task.SelectedPaths != "" && json.Unmarshal([]byte(task.SelectedPaths), &paths) != nil {
		return nil, nil, apperr.ErrInternal
	}
	selected := make(map[string]bool, len(paths))
	for _, path := range paths {
		selected[path] = true
	}
	return manifest.Files, selected, nil
}

// RuleInNamespace 只允许在已明确的命名空间内按主键定位活跃规则。
func (s *ReverseFetchIgnoreRuleService) RuleInNamespace(namespace string, id uint) (*model.ReverseFetchIgnoreRule, error) {
	rule, err := s.ruleRepo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if rule == nil || rule.NamespaceCode != namespace {
		return nil, apperr.ErrConfigNotFound
	}
	return rule, nil
}

// ImprintProgress 拓印查询必须核对命令模式而非只判断命令类型，不暴露命令载荷和暂存内容。
func (s *AgentCommandService) ImprintProgress(namespace, serverID string, commandID uint) (*AgentCommandProgress, error) {
	cmd, err := s.GetImprintCommand(commandID)
	if err != nil {
		return nil, err
	}
	if cmd.NamespaceCode != namespace || cmd.ServerID != serverID {
		return nil, apperr.ErrCommandNotFound
	}
	return &AgentCommandProgress{ID: cmd.ID, Type: cmd.Type, Status: cmd.Status, CreatedAt: cmd.CreatedAt, UpdatedAt: cmd.UpdatedAt}, nil
}

// RequireReviewedImprint 在 MCP 请求确认前核对原主体已消费该命令的授权，避免把自行提供的摘要当作授权凭据。
func (s *AgentCommandService) RequireReviewedImprint(commandID uint, caller auth.Principal) error {
	cmd, _, err := s.requireReadyImprint(commandID)
	if err != nil {
		return err
	}
	return s.grants.RequireConsumedCommandGrant(commandID, caller, authz.OperationAgentCommandImprint, reverseFetchSHA256(cmd.ImprintContent), time.Now().UTC())
}

// TaskInNamespace 在加载目标和事件前先验证同步任务归属。
func (s *FileSyncService) TaskInNamespace(namespace string, taskID uint) (*model.FileSyncTask, error) {
	task, err := s.requireTask(taskID)
	if err != nil {
		return nil, err
	}
	if task.NamespaceCode != namespace {
		return nil, apperr.ErrFileSyncTaskNotFound
	}
	return task, nil
}

// CheckTransferTargets 批量复核运行资格，防止规划后归档的实例被启动或继续动作重新下发。
// 传入目标时检查新计划；未传时只核对当前待派发计划。暂停和终止不请求派发。
func (s *FileSyncService) CheckTransferTargets(namespaceID uint, task *model.FileSyncTask, proposed []string) error {
	ns, err := findNamespaceByID(s.db, namespaceID)
	if err != nil {
		return err
	}
	if task == nil || task.NamespaceCode != ns.Code {
		return apperr.ErrFileSyncTaskNotFound
	}
	if err := ensureNamespaceRuntimeActive(ns); err != nil {
		return err
	}
	ids := append([]string{task.SourceServerID}, proposed...)
	if proposed == nil {
		rows, err := s.repo.ListTargets(task.ID)
		if err != nil {
			return err
		}
		for i := range rows {
			if rows[i].Status == model.FileSyncTargetStatusPending {
				ids = append(ids, rows[i].ServerID)
			}
		}
	}
	var servers []model.Server
	if err := s.db.Select("lifecycle").Where("namespace_id = ? AND server_id IN ?", namespaceID, ids).Find(&servers).Error; err != nil {
		return err
	}
	for i := range servers {
		if !isServerActive(&servers[i]) {
			return apperr.ErrServerArchived
		}
	}
	return nil
}

// EventPage 复用管理台事件流的持久回放游标；不挂起 MCP 请求等待后续事件。
func (s *FileSyncService) EventPage(namespace string, taskID, afterLogID uint, limit int) ([]model.FileSyncLog, error) {
	if _, err := s.TaskInNamespace(namespace, taskID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > fileSyncMaxLogTail {
		return nil, apperr.ErrInvalidParam
	}
	return s.repo.ListLogsAfter(taskID, afterLogID, limit)
}
