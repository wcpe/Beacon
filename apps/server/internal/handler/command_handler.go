package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// CommandHandler 处理 server→agent 共享命令通道（agent 拉待办命令 + 结果回传）。
type CommandHandler struct {
	svc        *service.AgentCommandService
	reportAuth commandReportAuthenticator
}

type commandReportAuthenticator interface {
	AuthenticateAgentReport(token, identityID, bootID, addr string) (agentauth.Identity, error)
	ReceiveDirectoryResyncResult(identity agentauth.Identity, commandID uint, ok bool, reason string) error
}

// NewCommandHandler 构造处理器。
func NewCommandHandler(svc *service.AgentCommandService) *CommandHandler {
	return &CommandHandler{svc: svc}
}

// SetReportAuthenticator 注入 v2 目录重同步回执的权威身份校验器。
func (h *CommandHandler) SetReportAuthenticator(authn commandReportAuthenticator) {
	h.reportAuth = authn
}

// commandView 是命令对外视图（不含 payload / 结果细节，对齐前端 AgentCommandView）。
type commandView struct {
	ID        uint   `json:"id"`
	Namespace string `json:"namespace"`
	ServerID  string `json:"serverId"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func toCommandView(c *model.AgentCommand) commandView {
	return commandView{
		ID: c.ID, Namespace: c.NamespaceCode, ServerID: c.ServerID,
		Type: c.Type, Status: c.Status,
		CreatedAt: c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: c.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// commandResultRequest 是 agent 回传命令执行结果的请求体。
type commandResultRequest struct {
	CommandID uint   `json:"commandId"`
	OK        bool   `json:"ok"`
	Reason    string `json:"reason"`
}

// ReportResult 处理 POST /beacon/v1/agent/commands/result：接收 agent 回传的 bc-directory-resync 命令执行结果，
// 推进命令 done / failed。与其它 agent 端点同属 agentToken 防误连信任面；无内容回传，仅推进命令生命周期。
//
// 必须绑定身份：回传只带 commandId，共享 token 下任一 agent 都能凭猜测的 commandId 把别人的命令
// 提前推进 done / 打成 failed。归属校验在 service 层完成——commandId 可枚举，只有 service 层拿到身份
// 才能回答「这条命令是不是这台 agent 的」。
func (h *CommandHandler) ReportResult(w http.ResponseWriter, r *http.Request) {
	var req commandResultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	identity, ok := authenticateAgentReport(w, r, h.reportAuth)
	if !ok {
		return
	}
	commandType, err := h.svc.ResultCommandType(req.CommandID)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	if commandType != model.CommandTypeBCDirectoryResync {
		render.WriteError(w, r, apperr.ErrCommandNotFound)
		return
	}
	if err := h.reportAuth.ReceiveDirectoryResyncResult(identity, req.CommandID, req.OK, req.Reason); err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// agentCommandResponse 是 agent 拉待办命令的响应（含执行参考载荷）。
type agentCommandResponse struct {
	ID      uint            `json:"id"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// Pending 处理 GET /beacon/v1/agent/commands：返回该 agent 最早 pending 命令并 CAS 标 fetched；无则 204。
//
// 必须绑定身份：拉取即消费（CAS 标 fetched），共享 token 下若认 query 自报归属，
// 任一 agent 只要报别人的 serverId 就能**抢走**别人的待办命令——真 agent 再也拉不到，
// 且拿到 payload 里的一次性执行参考载荷。故先把 query 归属收敛到 DB 权威身份。
func (h *CommandHandler) Pending(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// 入参契约不变：namespace / serverId 必须显式给出（缺参仍是 400 INVALID_PARAM）。
	if q.Get("namespace") == "" || q.Get("serverId") == "" {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	identity, ok := authenticateAgentReport(w, r, h.reportAuth)
	if !ok {
		return
	}
	ns, serverID, ok := bindAgentTarget(w, r, identity, q.Get("namespace"), q.Get("serverId"))
	if !ok {
		return
	}
	cmd, err := h.svc.FetchPending(ns, serverID)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	if cmd == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// 库内 payload 原文逐字透传；空载荷兜底为空对象保证响应仍是合法 JSON。
	payload := cmd.Payload
	if payload == "" {
		payload = "{}"
	}
	render.WriteJSON(w, http.StatusOK, agentCommandResponse{ID: cmd.ID, Type: cmd.Type, Payload: json.RawMessage(payload)})
}

// parseUintParam 解析指定名的无符号整型路由参数；非法即写 INVALID_PARAM 并返回 ok=false。
// 与 parseID（仅 {id}）平行——拓印端点用 {commandId} 以免与文件 {id} 路由相撞。
func parseUintParam(w http.ResponseWriter, r *http.Request, name string) (uint, bool) {
	n, err := strconv.ParseUint(chi.URLParam(r, name), 10, 64)
	if err != nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return 0, false
	}
	return uint(n), true
}
