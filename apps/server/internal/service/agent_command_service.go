package service

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// CommandNotifier 是命令待办唤醒的窄接口（由 ChangeNotifier 实现，可选注入；
// 未注入即建命令后不主动唤醒，命令留待 agent 重连时拉取或超时清理）。
type CommandNotifier interface {
	NotifyCommand(ns, serverID string)
}

// AgentCommandService 编排 server→agent 命令的共享生命周期（pending→fetched→done/failed/expired）。
// 具体业务命令（文件浏览 / 取日志 / 文件同步 / 拓扑目录重同步）由各领域服务复用同一命令仓库下发与回传。
type AgentCommandService struct {
	db        *gorm.DB
	repo      *repository.AgentCommandRepository
	auditRepo *repository.AuditLogRepository
	notifier  CommandNotifier
	approval  *ApprovalService
	grants    *SensitiveAccessGrantService
}

// NewAgentCommandService 构造服务。
func NewAgentCommandService(db *gorm.DB, repo *repository.AgentCommandRepository, auditRepo *repository.AuditLogRepository) *AgentCommandService {
	return &AgentCommandService{db: db, repo: repo, auditRepo: auditRepo}
}

// SetNotifier 注入命令待办唤醒器（启动时装配；未注入则建命令后不主动唤醒）。
func (s *AgentCommandService) SetNotifier(n CommandNotifier) { s.notifier = n }

// SetApprovalService 注入命令危险操作的统一审批入口。
func (s *AgentCommandService) SetApprovalService(approval *ApprovalService) { s.approval = approval }

// SetSensitiveAccessGrants 注入敏感内容访问授权服务。
func (s *AgentCommandService) SetSensitiveAccessGrants(grants *SensitiveAccessGrantService) {
	s.grants = grants
}

// ResultCommandType 返回命令结果回传所对应的类型；不存在或未拉取的命令统一按不存在处理。
func (s *AgentCommandService) ResultCommandType(commandID uint) (string, error) {
	cmd, err := s.repo.FindByID(commandID)
	if err != nil {
		return "", err
	}
	if cmd == nil || (cmd.Status != model.CommandStatusFetched &&
		(cmd.Type != model.CommandTypeBCDirectoryResync || (cmd.Status != model.CommandStatusDone && cmd.Status != model.CommandStatusFailed))) {
		return "", apperr.ErrCommandNotFound
	}
	if err := s.ensureCommandActive(cmd); err != nil {
		return "", err
	}
	return cmd.Type, nil
}

// FetchPending 取某 agent 最早一条 pending 命令并 CAS 迁移 fetched（供 agent 拉取）。
// 生命周期资格检查、查询和 CAS 领取在同一事务中完成；无 pending 或被并发取走返回 (nil, nil)。
func (s *AgentCommandService) FetchPending(ns, serverID string) (*model.AgentCommand, error) {
	return s.FetchForIdentity(ns, serverID, "")
}

func (s *AgentCommandService) FetchForIdentity(ns, serverID, identityID string) (*model.AgentCommand, error) {
	var claimed *model.AgentCommand
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := ensureServerActiveForNamespace(tx, ns, serverID); err != nil {
			return err
		}
		repo := s.repo.WithTx(tx)
		cmd, err := repo.FindOldestPending(ns, serverID)
		if err != nil || cmd == nil {
			return err
		}
		ok, err := repo.UpdateStatus(cmd.ID, model.CommandStatusPending, model.CommandStatusFetched, "")
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if cmd.Type == model.CommandTypeBCDirectoryResync && identityID != "" {
			if err := tx.Model(cmd).Update("claimed_identity_id", identityID).Error; err != nil {
				return err
			}
		}
		cmd.Status = model.CommandStatusFetched
		claimed = cmd
		return nil
	})
	return claimed, err
}

func CommandDeadline(cmd *model.AgentCommand) int64 {
	return cmd.CreatedAt.Add(commandStaleAfter).UnixMilli()
}

// ExpireStale 把陈旧（pending/fetched 超时）命令标 expired；由后台周期触发。
func (s *AgentCommandService) ExpireStale(before time.Time) (int64, error) {
	return s.repo.ExpireStale(before)
}

func (s *AgentCommandService) ensureCommandActive(cmd *model.AgentCommand) error {
	if cmd == nil {
		return apperr.ErrCommandNotFound
	}
	if err := ensureServerActiveForNamespace(s.db, cmd.NamespaceCode, cmd.ServerID); err != nil {
		if errors.Is(err, apperr.ErrServerArchived) {
			return apperr.ErrCommandNotFound
		}
		return err
	}
	return nil
}
