package handler

import (
	"encoding/json"
	"net/http"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/render"
)

func (h *V2ControlPlaneHandler) ProxyLinkViews(w http.ResponseWriter, r *http.Request) {
	id, err := uintURLParam(r, "id")
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	links, err := h.svc.ProxyLinkViews(id)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"items": links})
}

func (h *V2ControlPlaneHandler) ProxyLinkSnapshot(w http.ResponseWriter, r *http.Request) {
	identity, ok := agentauth.FromContext(r.Context())
	if !ok {
		render.WriteError(w, r, apperr.ErrUnauthorized)
		return
	}
	var body struct {
		Version int               `json:"version"`
		Applied map[string]string `json:"applied"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&body); err != nil || body.Version != 1 {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	snapshot, err := h.svc.ProxyLinksFor(identity)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	h.svc.RecordProxyLinks(identity, snapshot, body.Applied)
	render.WriteJSON(w, http.StatusOK, snapshot)
}
