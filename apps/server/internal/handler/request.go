package handler

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
)

// 批量操作动作（FR-74）：配置项 / 文件对象批量端点共用。
const (
	batchActionDelete  = "delete"
	batchActionDisable = "disable"
	batchActionEnable  = "enable"
)

// MaxBatchIDs 是单次批量端点 ids 数量上限（FR-74）：超限即 400，护栏防异常巨大提交。
// 与 service.MaxImportFiles=2000 同口径（批量删除 / 置态与多文件导入同量级）。
const MaxBatchIDs = 2000

// batchRequest 是批量端点的统一请求体（FR-74）：动作 + 目标 id 集合。
type batchRequest struct {
	Action string `json:"action"`
	IDs    []uint `json:"ids"`
	Reason string `json:"reason"`
}

// decodeBatchRequest 解析并校验批量请求体：非法 JSON / 非法 action / 空 ids / 超 MaxBatchIDs 一律 INVALID_PARAM（400）。
func decodeBatchRequest(r *http.Request) (batchRequest, error) {
	var req batchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return batchRequest{}, apperr.ErrInvalidParam
	}
	switch req.Action {
	case batchActionDelete, batchActionDisable, batchActionEnable:
	default:
		return batchRequest{}, apperr.ErrInvalidParam
	}
	if len(req.IDs) == 0 || len(req.IDs) > MaxBatchIDs {
		return batchRequest{}, apperr.ErrInvalidParam
	}
	return req, nil
}

// longpollSettingMaxHoldMs 是长轮询挂起上限设置 key（与 service.SettingsService 同字面值，FR-61）。
const longpollSettingMaxHoldMs = "longpoll.max-hold-ms"

// longpollSettings 是长轮询对运维设置的窄读依赖（由 service.SettingsService 实现，FR-61）。
// 各挂起点每请求读 longpoll.max-hold-ms 即热生效，不再启动期固定。
type longpollSettings interface {
	GetInt(key string) int
}

// resolveHoldTimeout 解析本次长轮询挂起时长：取 min(客户端 timeoutMs, 服务端上限)。
// 服务端上限从设置 store 读（热生效）；客户端 timeoutMs 为空 / 非法 / 非正则忽略，按服务端上限。
func resolveHoldTimeout(settings longpollSettings, clientTimeoutMs string) time.Duration {
	timeout := time.Duration(settings.GetInt(longpollSettingMaxHoldMs)) * time.Millisecond
	if v, err := strconv.Atoi(clientTimeoutMs); err == nil && v > 0 {
		if d := time.Duration(v) * time.Millisecond; d < timeout {
			timeout = d
		}
	}
	return timeout
}

// clientIP 提取请求来源 IP：优先 X-Forwarded-For 首跳、其次 X-Real-IP，再退回 RemoteAddr 的 host。
// 供审计 client_ip 落库（内网控制面，信任前置代理透传的来源头；无代理时即 TCP 对端 IP）。
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// 多级代理时取第一跳（最初客户端）
		if i := strings.IndexByte(xff, ','); i >= 0 {
			return clampClientIP(strings.TrimSpace(xff[:i]))
		}
		return clampClientIP(strings.TrimSpace(xff))
	}
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		return clampClientIP(xrip)
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// clampClientIP 把来源头截到 client_ip 列宽（64）以内：来源头是调用方可控输入，
// 不截断时长头会让严格模式 MySQL 拒写审计行——审计被静默吞掉而操作照常完成（CWE-778）。
func clampClientIP(ip string) string {
	// 先落有效 UTF-8：来源头是攻击方可控的任意字节，非法 UTF-8 本身就会被
	// utf8mb4 严格模式拒写；再按 rune 截断——直接按字节切会把多字节字符拦腰
	// 切断，同样产出非法 UTF-8，两个坑都踩了审计就还是落不了库。
	ip = strings.ToValidUTF8(ip, "")
	if utf8.RuneCountInString(ip) > 64 {
		r := []rune(ip)
		return string(r[:64])
	}
	return ip
}

// parseID 解析路径参数 {id}。
func parseID(r *http.Request) (uint, error) {
	n, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		return 0, apperr.ErrInvalidParam
	}
	return uint(n), nil
}

// wantsEventStream 判客户端是否请求 SSE（Accept 含 text/event-stream）。
func wantsEventStream(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}
