package handler

import (
	"encoding/json"
	"net/http"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// EnvHandler 处理 env 展示维度端点（FR-178，见 v2-zone-authority.md §5）。
// 仅做请求编解码与 service 调用，不含业务逻辑；错误统一经 render.WriteError 脱敏输出。
type EnvHandler struct {
	svc *service.EnvService
}

// NewEnvHandler 构造处理器。
func NewEnvHandler(svc *service.EnvService) *EnvHandler {
	return &EnvHandler{svc: svc}
}

// List 处理 GET /admin/v2/envs：先按关键字和主键筛选，再返回稳定分页与映射摘要。
func (h *EnvHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if len(q) == 0 {
		items, err := h.svc.List()
		if err != nil {
			render.WriteError(w, r, err)
			return
		}
		render.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
		return
	}
	id, err := optionalPositiveUintQuery(q, "id")
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	page, err := nonNegativeIntQuery(q.Get("page"))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	pageSize, err := nonNegativeIntQuery(q.Get("pageSize"))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	result, err := h.svc.ListPage(service.EnvListParams{Keyword: q.Get("keyword"), ID: id, Page: page, PageSize: pageSize})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"items": result.Items, "total": result.Total})
}

type envCreateRequest struct {
	Name        string `json:"name"`
	Code        string `json:"code"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
}

// Create 处理 POST /admin/v2/envs。
func (h *EnvHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req envCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	view, err := h.svc.CreateWithParams(service.CreateEnvParams{
		Name: req.Name, Code: req.Code, DisplayName: req.DisplayName, Description: req.Description,
		Operator: auth.Operator(r.Context()), ClientIP: clientIP(r),
	})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusCreated, view)
}

// envUpdateRequest 用指针区分「未传该字段」与「传空值」（PATCH 局部更新语义）。
type envUpdateRequest struct {
	Name        *string `json:"name"`
	Code        *string `json:"code"`
	DisplayName *string `json:"displayName"`
	Description *string `json:"description"`
}

// Update 处理 PATCH /admin/v2/envs/{id}：改 env 名 / 描述。
func (h *EnvHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := uintURLParam(r, "id")
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	var req envUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	view, err := h.svc.UpdateWithParams(id, req.Code, req.Name, req.DisplayName, req.Description, auth.Operator(r.Context()), clientIP(r))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, view)
}

// Delete 处理 DELETE /admin/v2/envs/{id}：删 env（映射级联删除）。
func (h *EnvHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := uintURLParam(r, "id")
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	if err := h.svc.Delete(id, auth.Operator(r.Context()), clientIP(r)); err != nil {
		render.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type envSetNamespacesRequest struct {
	NamespaceIDs    []uint  `json:"namespaceIds"`
	ExpectedVersion *string `json:"expectedVersion"`
}

// SetNamespaces 处理 PUT /admin/v2/envs/{id}/namespaces：整体替换 env→namespace 映射。
func (h *EnvHandler) SetNamespaces(w http.ResponseWriter, r *http.Request) {
	id, err := uintURLParam(r, "id")
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	var req envSetNamespacesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NamespaceIDs == nil {
		render.WriteError(w, r, apperr.ErrInvalidParam)
		return
	}
	var version string
	if req.ExpectedVersion != nil {
		version = *req.ExpectedVersion
		if version == "" {
			render.WriteError(w, r, apperr.ErrInvalidParam)
			return
		}
	}
	view, err := h.svc.SetNamespacesWithParams(service.SetNamespacesParams{
		ID: id, NamespaceIDs: req.NamespaceIDs, ExpectedVersion: version,
		Operator: auth.Operator(r.Context()), ClientIP: clientIP(r),
	})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, view)
}
