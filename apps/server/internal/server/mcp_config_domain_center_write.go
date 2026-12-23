package server

import (
	"context"
	"io/fs"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpConfigCreateFileInput struct {
	mcpScopeInput
	Name           string   `json:"name"`
	Format         string   `json:"format"`
	Description    string   `json:"description,omitempty"`
	SchemaJSON     string   `json:"schemaJson,omitempty"`
	SensitivePaths []string `json:"sensitivePaths,omitempty"`
}

type mcpConfigUpdateFileInput struct {
	mcpConfigFileTarget
	Description    *string  `json:"description,omitempty"`
	SchemaJSON     *string  `json:"schemaJson,omitempty"`
	SensitivePaths []string `json:"sensitivePaths,omitempty"`
	Reason         string   `json:"reason,omitempty"`
}

type mcpConfigSaveInput struct {
	mcpConfigChainTarget
	Content          string `json:"content"`
	Remark           string `json:"remark,omitempty"`
	BasedOnVersionID *uint  `json:"basedOnVersionId,omitempty"`
}

type mcpConfigRemoveInput struct {
	mcpConfigChainTarget
	Reason string `json:"reason"`
}

type mcpConfigApprovalInput struct {
	mcpScopeInput
	IdempotencyKey string `json:"idempotencyKey"`
	Reason         string `json:"reason"`
}

type mcpConfigFileApprovalInput struct {
	mcpConfigApprovalInput
	FileID uint `json:"fileId"`
}

type mcpConfigPurgeInput struct {
	mcpConfigFileApprovalInput
	ConfirmName string `json:"confirmName"`
}

type mcpConfigRollbackInput struct {
	mcpConfigApprovalInput
	VersionID uint `json:"versionId"`
}

func (r *MCPToolRegistry) registerConfigCenterWrites(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.config.files.create", "在指定空间创建第二版配置文件元数据，不直接发布", r.mcpConfigFileCreate)
	mcpAddManagementTool(r, srv, p, "beacon.config.files.update", "修改第二版配置说明、校验模式或敏感路径；修改敏感路径须说明原因", r.mcpConfigFileUpdate)
	mcpAddManagementTool(r, srv, p, "beacon.config.versions.save", "追加定稿，不发布；非空链必须提供当前链头 basedOnVersionId", r.mcpConfigSave)
	mcpAddManagementTool(r, srv, p, "beacon.config.scopes.remove", "撤销指定作用域的贡献，追加撤销版本并审计原因", r.mcpConfigRemove)
	if r.approvals == nil {
		return
	}
	center := r.management.ConfigCenter
	mcpAddManagementTool(r, srv, p, "beacon.config.files.trash", "提交移入配置回收站审批申请，保留版本链", r.mcpConfigFileRequest(center.RequestFileTrash))
	mcpAddManagementTool(r, srv, p, "beacon.config.files.restore", "提交恢复回收站配置文件审批申请", r.mcpConfigFileRequest(center.RequestFileRestore))
	mcpAddManagementTool(r, srv, p, "beacon.config.files.purge", "提交永久清除配置文件及全部版本审批申请，需准确确认文件名", r.mcpConfigFilePurge)
	mcpAddManagementTool(r, srv, p, "beacon.config.versions.rollback", "提交按历史版本追加第二版定稿审批申请，原因作为回退备注，不直接发布", r.mcpConfigVersionRollback)
}

func (r *MCPToolRegistry) mcpConfigFileCreate(_ context.Context, caller auth.Principal, in mcpConfigCreateFileInput) (map[string]any, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	if in.Name == "." || !fs.ValidPath(in.Name) || strings.ContainsAny(in.Name, "\\:\x00\r\n") {
		return nil, apperr.ErrInvalidPath
	}
	file, err := r.management.ConfigCenter.CreateFile(service.CreateConfigFileRequest{NamespaceID: scope.NamespaceIDs[0], Name: in.Name, Format: in.Format, Description: in.Description, SchemaJSON: in.SchemaJSON, SensitivePaths: in.SensitivePaths}, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return mcpConfigFileSummary(file), nil
}

func (r *MCPToolRegistry) mcpConfigFileUpdate(_ context.Context, caller auth.Principal, in mcpConfigUpdateFileInput) (map[string]any, error) {
	if _, err := r.mcpConfigFileOwner(in.mcpConfigFileTarget); err != nil {
		return nil, err
	}
	if in.Description == nil && in.SchemaJSON == nil && in.SensitivePaths == nil {
		return nil, apperr.ErrInvalidParam
	}
	file, err := r.management.ConfigCenter.UpdateFile(in.FileID, service.UpdateConfigFileRequest{Description: in.Description, SchemaJSON: in.SchemaJSON, SensitivePaths: in.SensitivePaths, HasSensitive: in.SensitivePaths != nil, Reason: in.Reason}, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return mcpConfigFileSummary(file), nil
}

func (r *MCPToolRegistry) mcpConfigSave(_ context.Context, caller auth.Principal, in mcpConfigSaveInput) (map[string]any, error) {
	if err := r.mcpConfigChainGuard(in.mcpConfigChainTarget); err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.SaveVersion(in.FileID, service.SaveVersionRequest{ScopeLevel: in.ScopeLevel, ScopeRefID: in.ScopeRefID, Content: in.Content, Remark: in.Remark, BasedOnVersionID: in.BasedOnVersionID}, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"fileId": in.FileID, "versionId": out.VersionID, "versionNo": out.VersionNo}, nil
}

func (r *MCPToolRegistry) mcpConfigRemove(_ context.Context, caller auth.Principal, in mcpConfigRemoveInput) (map[string]any, error) {
	if err := r.mcpConfigChainGuard(in.mcpConfigChainTarget); err != nil {
		return nil, err
	}
	out, err := r.management.ConfigCenter.RemoveScopeContribution(in.FileID, in.ScopeLevel, in.ScopeRefID, in.Reason, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"fileId": in.FileID, "versionId": out.VersionID, "versionNo": out.VersionNo, "isRemoval": out.IsRemoval}, nil
}

func (r *MCPToolRegistry) mcpConfigApproval(caller auth.Principal, in mcpConfigApprovalInput) (service.ConfigCenterApprovalInput, error) {
	scope, err := r.mcpConfigScope(in.mcpScopeInput)
	if err != nil {
		return service.ConfigCenterApprovalInput{}, err
	}
	return service.ConfigCenterApprovalInput{NamespaceID: scope.NamespaceIDs[0], EnvID: in.EnvID, Reason: in.Reason, IdempotencyKey: in.IdempotencyKey, Caller: caller}, nil
}

func mcpCenterApprovalTicket(req model.ApprovalRequest, err error) (map[string]any, error) {
	if err != nil {
		return nil, mcpConfigContentError(err)
	}
	return map[string]any{"approvalRequestId": req.RequestID, "status": req.Status, "operationKey": req.OperationKey, "fileId": req.ResourceID}, nil
}

type configCenterFileRequest func(*service.ApprovalService, service.ConfigCenterApprovalInput, uint) (model.ApprovalRequest, error)

func (r *MCPToolRegistry) mcpConfigFileRequest(request configCenterFileRequest) func(context.Context, auth.Principal, mcpConfigFileApprovalInput) (map[string]any, error) {
	return func(_ context.Context, caller auth.Principal, in mcpConfigFileApprovalInput) (map[string]any, error) {
		params, err := r.mcpConfigApproval(caller, in.mcpConfigApprovalInput)
		if err != nil {
			return nil, err
		}
		return mcpCenterApprovalTicket(request(r.approvals, params, in.FileID))
	}
}

func (r *MCPToolRegistry) mcpConfigFilePurge(_ context.Context, caller auth.Principal, in mcpConfigPurgeInput) (map[string]any, error) {
	params, err := r.mcpConfigApproval(caller, in.mcpConfigApprovalInput)
	if err != nil {
		return nil, err
	}
	return mcpCenterApprovalTicket(r.management.ConfigCenter.RequestFilePurge(r.approvals, params, in.FileID, in.ConfirmName))
}

func (r *MCPToolRegistry) mcpConfigVersionRollback(_ context.Context, caller auth.Principal, in mcpConfigRollbackInput) (map[string]any, error) {
	params, err := r.mcpConfigApproval(caller, in.mcpConfigApprovalInput)
	if err != nil {
		return nil, err
	}
	return mcpCenterApprovalTicket(r.management.ConfigCenter.RequestVersionRollback(r.approvals, params, in.VersionID))
}
