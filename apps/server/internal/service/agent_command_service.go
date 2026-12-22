package service

import (
	"errors"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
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
	if cmd == nil || cmd.Status != model.CommandStatusFetched {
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
		cmd.Status = model.CommandStatusFetched
		claimed = cmd
		return nil
	})
	return claimed, err
}

// ExpireStale 把陈旧（pending/fetched 超时）命令标 expired；由后台周期触发。
func (s *AgentCommandService) ExpireStale(before time.Time) (int64, error) {
	return s.repo.ExpireStale(before)
}

// commandBelongsToAgent 判断回传命令的归属是否正是当前回传的这台 agent。
//
// 为什么每个回传端点都必须比对：commandId 是自增小整数、完全可枚举，而 v1 数据面的 agent 共用
// 同一把共享 token——token 通过只说明「调用方是某台已接入的 agent」，不代表「它就是命令归属的那台」。
// 只按 commandId 处理的话，任一 agent 都能用猜到的 id 去推进别人的命令：把别人的重同步提前标 done、
// 把扫描清单 / 文件内容写进别人的命名空间、把别人的受管任务直接打成 failed（定向 DoS）。
// 因此归属必须与命令行的权威 namespace / serverId 逐项比对，不一致一律拒。
//
// 拒因统一用 ErrCommandNotFound（404）而非 403：403 等于确认「这条命令确实存在、只是不归你」，
// 可被用来枚举命令、探测他人实例是否存在；404 对「不存在」与「非归属」给同一答案，不泄露存在性。
// 身份字段为空按未绑定处理（同样拒）：否则零值身份会与 namespace / serverId 为空的命令行互相匹配，
// 把「没解析出身份」悄悄变成「放行」。
func commandBelongsToAgent(cmd *model.AgentCommand, identity agentauth.Identity) bool {
	if cmd == nil || identity.Namespace == "" || identity.ServerID == "" {
		return false
	}
	return cmd.NamespaceCode == identity.Namespace && cmd.ServerID == identity.ServerID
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

// markFailed 把命令从 fetched 迁移 failed（best-effort，CAS 失败仅告警）。
func (s *AgentCommandService) markFailed(id uint, reason string) {
	if _, e := s.repo.UpdateStatus(id, model.CommandStatusFetched, model.CommandStatusFailed,
		auditJSON(map[string]any{"error": reason})); e != nil {
		slog.Warn("标记命令失败态出错", "commandId", id, "原因", e)
	}
}
