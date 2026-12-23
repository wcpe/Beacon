package handler

import (
	"net/http"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// SystemHandler 处理控制面自身状态 admin 请求（FR-33）：
// 版本 / 运行时长 / DB 连通 / 在线实例数 / 采样器状态 / Go 运行时资源。
type SystemHandler struct {
	svc *service.SystemService
}

// NewSystemHandler 构造处理器。
func NewSystemHandler(svc *service.SystemService) *SystemHandler {
	return &SystemHandler{svc: svc}
}

// dbStatusView 是数据库连通性对外视图。
type dbStatusView struct {
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

// runtimeStatsView 是 Go 运行时资源对外视图（字节单位由前端格式化）。
type runtimeStatsView struct {
	Goroutines int    `json:"goroutines"`
	HeapAlloc  uint64 `json:"heapAlloc"`
	HeapSys    uint64 `json:"heapSys"`
}

// systemStatusView 是控制面自身状态对外视图。
type systemStatusView struct {
	Version         string           `json:"version"`
	StartedAt       time.Time        `json:"startedAt"`
	UptimeSeconds   int64            `json:"uptimeSeconds"`
	DB              dbStatusView     `json:"db"`
	OnlineInstances int              `json:"onlineInstances"`
	SamplerEnabled  bool             `json:"samplerEnabled"`
	Runtime         runtimeStatsView `json:"runtime"`
	// CPUAvailable=false 表示进程 CPU% 采集失败、不可用；为 true 时 CPUPercent（[0,100]）才有意义。
	CPUAvailable bool    `json:"cpuAvailable"`
	CPUPercent   float64 `json:"cpuPercent"`
	// DevelopmentMode 报告项目级开发模式启动项是否开启。
	DevelopmentMode bool `json:"developmentMode"`
}

// Status 处理 GET /admin/v1/system/status：返回控制面自身状态快照。
func (h *SystemHandler) Status(w http.ResponseWriter, _ *http.Request) {
	st := h.svc.Status()
	render.WriteJSON(w, http.StatusOK, systemStatusView{
		Version:         st.Version,
		StartedAt:       st.StartedAt,
		UptimeSeconds:   st.UptimeSeconds,
		DB:              dbStatusView{Connected: st.DB.Connected, Error: st.DB.Error},
		OnlineInstances: st.OnlineInstances,
		SamplerEnabled:  st.SamplerEnabled,
		Runtime: runtimeStatsView{
			Goroutines: st.Runtime.Goroutines,
			HeapAlloc:  st.Runtime.HeapAlloc,
			HeapSys:    st.Runtime.HeapSys,
		},
		CPUAvailable:    st.CPUAvailable,
		CPUPercent:      st.CPUPercent, // 不可用时 service 已置 0；CPUAvailable=false 时前端展示「不可用」
		DevelopmentMode: st.DevelopmentMode,
	})
}
