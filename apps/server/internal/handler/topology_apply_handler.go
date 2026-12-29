package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

type TopologyApplyHandler struct {
	svc *service.TopologyApplyService
}

func NewTopologyApplyHandler(svc *service.TopologyApplyService) *TopologyApplyHandler {
	return &TopologyApplyHandler{svc: svc}
}

type topologyApplyRequest struct {
	NamespaceID      uint              `json:"namespaceId"`
	ExpectedRevision *uint64           `json:"expectedRevision"`
	ExpectedDigest   *string           `json:"expectedDigest"`
	Revision         uint64            `json:"revision"`
	SourcePath       string            `json:"sourcePath"`
	SourceCommit     string            `json:"sourceCommit"`
	ManifestDigest   string            `json:"manifestDigest"`
	Manifest         topology.Manifest `json:"manifest"`
}

// Current 读取发布版本及数据库映射，供审批前和发布后对账。
func (h *TopologyApplyHandler) Current(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	result, err := h.svc.Current(r.Context(), r.URL.Query().Get("namespace"))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, result)
}

// Apply 只接受管理面写密钥。浏览器登录态不能直接提交控制器的发布请求。
func (h *TopologyApplyHandler) Apply(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.FromContext(r.Context())
	if !ok || principal.StableKind() != auth.PrincipalKindAPIKey || principal.Role != model.RoleFull || !principal.HasCapability(auth.CapabilityManagementDirect) {
		render.WriteError(w, r, apperr.ErrForbidden)
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	var req topologyApplyRequest
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.ExpectedRevision == nil || req.ExpectedDigest == nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	result, err := h.svc.Apply(r.Context(), service.ApplyTopologyParams{
		NamespaceID: req.NamespaceID, Revision: req.Revision, SourcePath: req.SourcePath, SourceCommit: req.SourceCommit,
		ExpectedRevision: *req.ExpectedRevision, ExpectedDigest: *req.ExpectedDigest,
		ManifestDigest: req.ManifestDigest, Manifest: req.Manifest,
		Operator: principal.AuditRef(), ClientIP: clientIP(r),
	})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, result)
}
