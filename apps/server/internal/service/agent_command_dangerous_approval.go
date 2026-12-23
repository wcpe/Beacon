package service

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// RegisterAgentCommandApprovalAdapters 注册命令危险操作审批适配器。
func RegisterAgentCommandApprovalAdapters(registry *authz.ApprovalRegistry, commands *AgentCommandService, grants *SensitiveAccessGrantService) {
	if registry == nil || commands == nil || grants == nil {
		return
	}
	registry.Register(authz.OperationAgentCommandFSBrowse, authz.RequireExecutionReceipt(agentBrowseApprovalAdapter{commands: commands, grants: grants}))
}

type agentBrowseApprovalAdapter struct {
	commands *AgentCommandService
	grants   *SensitiveAccessGrantService
}

func (agentBrowseApprovalAdapter) Execute(authz.ApprovalRequest, authz.Permit) error {
	return apperr.ErrForbidden
}

func (a agentBrowseApprovalAdapter) ExecuteInTx(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if permit.Operation() != authz.OperationAgentCommandFSBrowse {
		return nil, apperr.ErrForbidden
	}
	var payload browseApprovalPayload
	if json.Unmarshal(req.Payload, &payload) != nil {
		return nil, apperr.ErrInvalidParam
	}
	params := BrowseParams(payload)
	cmd, err := a.commands.applyRequestBrowseInTx(tx, params)
	if err != nil {
		return nil, err
	}
	grant, err := a.grants.WithTx(tx).CreatePending(req.RequestID, req.RequesterType, req.RequesterID, req.Operation.Kind, fmt.Sprintf("agent-command/%d", cmd.ID), req.PayloadHash)
	if err != nil {
		return nil, err
	}
	if err := tx.Create(&model.ApprovalExecutionReceipt{RequestID: req.RequestID, OperationKey: req.OperationKey, PayloadHash: req.PayloadHash, ResultRef: fmt.Sprintf("agent-sensitive-operation/%d/%s", cmd.ID, grant.GrantID)}).Error; err != nil {
		return nil, err
	}
	return func() {
		if a.commands.notifier != nil {
			a.commands.notifier.NotifyCommand(params.Namespace, params.ServerID)
		}
	}, nil
}

// RegisterAgentLogApprovalAdapter 注册实时日志命令审批适配器。
func RegisterAgentLogApprovalAdapter(registry *authz.ApprovalRegistry, logs *AgentLogService, grants *SensitiveAccessGrantService) {
	if registry == nil || logs == nil || grants == nil {
		return
	}
	registry.Register(authz.OperationAgentCommandTailLogs, authz.RequireExecutionReceipt(agentLogApprovalAdapter{logs: logs, grants: grants}))
}

type agentLogApprovalAdapter struct {
	logs   *AgentLogService
	grants *SensitiveAccessGrantService
}

func (agentLogApprovalAdapter) Execute(authz.ApprovalRequest, authz.Permit) error {
	return apperr.ErrForbidden
}

func (a agentLogApprovalAdapter) ExecuteInTx(tx *gorm.DB, req authz.ApprovalRequest, permit authz.Permit) (func(), error) {
	if permit.Operation() != authz.OperationAgentCommandTailLogs {
		return nil, apperr.ErrForbidden
	}
	var payload struct {
		Namespace string `json:"namespace"`
		ServerID  string `json:"serverId"`
		Operator  string `json:"operator"`
		ClientIP  string `json:"clientIP"`
	}
	if json.Unmarshal(req.Payload, &payload) != nil {
		return nil, apperr.ErrInvalidParam
	}
	cmd, err := a.logs.applyRequestTailLogsInTx(tx, payload.Namespace, payload.ServerID, payload.Operator, payload.ClientIP)
	if err != nil {
		return nil, err
	}
	if _, err := a.grants.WithTx(tx).CreatePending(req.RequestID, req.RequesterType, req.RequesterID, req.Operation.Kind, fmt.Sprintf("agent-command/%d", cmd.ID), req.PayloadHash); err != nil {
		return nil, err
	}
	if err := tx.Create(&model.ApprovalExecutionReceipt{RequestID: req.RequestID, OperationKey: req.OperationKey, PayloadHash: req.PayloadHash, ResultRef: "agent-command-" + fmt.Sprint(cmd.ID)}).Error; err != nil {
		return nil, err
	}
	return func() {
		if a.logs.notifier != nil {
			a.logs.notifier.NotifyCommand(payload.Namespace, payload.ServerID)
		}
	}, nil
}
