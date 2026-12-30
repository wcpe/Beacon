package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// ServingHandler 处理节点业务状态上报和受管发布动作。
type ServingHandler struct{ svc *service.ServingService }

func NewServingHandler(svc *service.ServingService) *ServingHandler { return &ServingHandler{svc: svc} }

func decodeServing(w http.ResponseWriter, r *http.Request, out any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || !uniqueServingFields(raw) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(out) == nil && decoder.Decode(new(any)) == io.EOF
}

// 状态和命令都是扁平对象。重复键不能用最后一个值覆盖非零计数或目标。
func uniqueServingFields(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		key := strings.ToLower(name)
		if err != nil || !ok || seen[key] || decoder.Decode(new(json.RawMessage)) != nil {
			return false
		}
		seen[key] = true
	}
	return true
}

// 关门和计数缺字段、显式 null 均不能当成业务确认。
type servingReportBody struct {
	RunID            string  `json:"runId"`
	Sequence         uint64  `json:"sequence"`
	OperationID      *string `json:"operationId"`
	Ready            *bool   `json:"ready"`
	AdmissionsClosed *bool   `json:"admissionsClosed"`
	Players          *int    `json:"players"`
	ActiveRooms      *int    `json:"activeRooms"`
	Reservations     *int    `json:"reservations"`
	PendingWrites    *int    `json:"pendingWrites"`
}

func (h *ServingHandler) Report(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := agentauth.FromContext(r.Context())
	boot := r.Header.Get("X-Beacon-Boot")
	if !ok || boot == "" {
		render.WriteError(w, r, apperr.ErrUnauthorized)
		return
	}
	var body servingReportBody
	if !decodeServing(w, r, &body) || body.OperationID == nil || body.Ready == nil || body.AdmissionsClosed == nil ||
		body.Players == nil || body.ActiveRooms == nil || body.Reservations == nil || body.PendingWrites == nil {
		h.svc.Invalidate(id, boot)
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	reply, err := h.svc.Report(r.Context(), id, boot, service.ServingReport{
		RunID: body.RunID, Sequence: body.Sequence, OperationID: *body.OperationID, Ready: *body.Ready, AdmissionsClosed: *body.AdmissionsClosed,
		Players: *body.Players, ActiveRooms: *body.ActiveRooms, Reservations: *body.Reservations, PendingWrites: *body.PendingWrites,
	})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, reply)
}

func (h *ServingHandler) Status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	if len(q["namespace"]) != 1 || len(q["serverId"]) != 1 {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	status, err := h.svc.Status(r.Context(), q.Get("namespace"), q.Get("serverId"))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, status)
}

func (h *ServingHandler) Drain(w http.ResponseWriter, r *http.Request)  { h.change(w, r, false) }
func (h *ServingHandler) Resume(w http.ResponseWriter, r *http.Request) { h.change(w, r, true) }

func (h *ServingHandler) change(w http.ResponseWriter, r *http.Request, resume bool) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.FromContext(r.Context())
	if !ok || actor.StableKind() != auth.PrincipalKindAPIKey || actor.Role != model.RoleFull || !actor.HasCapability(auth.CapabilityManagementDirect) {
		render.WriteError(w, r, apperr.ErrForbidden)
		return
	}
	var p service.ServingCommand
	if !decodeServing(w, r, &p) {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	status, err := h.svc.ChangeDrain(r.Context(), p, resume, actor.AuditRef(), clientIP(r))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, status)
}
