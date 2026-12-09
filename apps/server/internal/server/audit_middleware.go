package server

import (
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
)

// adminAPIPrefixes 列出管理面各版本 API 的统一前缀。兜底审计推导资源词时按此集合剥前缀、
// 守护测试枚举写路由时按此集合判归属，使 /admin/v1 与 /admin/v2 走同一套兜底 + 防漂移机制。
var adminAPIPrefixes = []string{"/admin/v1/", "/admin/v2/"}

// trimAdminAPIPrefix 剥除 RoutePattern 命中的管理面 API 前缀（v1/v2 其一），未命中返回原串。
func trimAdminAPIPrefix(pattern string) string {
	for _, prefix := range adminAPIPrefixes {
		if strings.HasPrefix(pattern, prefix) {
			return strings.TrimPrefix(pattern, prefix)
		}
	}
	return pattern
}

// hasAdminAPIPrefix 判断路由是否归属任一管理面 API 前缀（供守护测试枚举写路由）。
func hasAdminAPIPrefix(route string) bool {
	for _, prefix := range adminAPIPrefixes {
		if strings.HasPrefix(route, prefix) {
			return true
		}
	}
	return false
}

// auditCreator 是兜底审计落库的最小依赖（仅追加一条），由 repository.AuditLogRepository 满足。
// 抽成接口便于中间件单测用内存假实现驱动，不连库。
type auditCreator interface {
	Create(entry *model.AuditLog) error
}

// coveredWriteRoutes 是「已被专项审计覆盖的写路由」集中清单（method + chi RoutePattern），
// 覆盖 /admin/v1 与 /admin/v2 两鉴权组。命中清单的写请求由各 service 在事务内自记领域审计，
// 兜底中间件不再补记，避免双记。
// 维护约定：新增「自带专项审计」的写端点须把其 (method, pattern) 加入本集合；
// 新增「无专项审计」的写端点不必登记，会被中间件自动兜底（前缀 v1/v2 均正确推导）。
var coveredWriteRoutes = map[string]struct{}{
	// 登出（auth.logout）
	"POST /admin/v1/auth/logout": {},
	// 环境创建 / 更新与已迁移的删除端点（namespace.create / update；删除不产生审计）
	"POST /admin/v1/namespaces":          {},
	"PUT /admin/v1/namespaces/{code}":    {},
	"DELETE /admin/v1/namespaces/{code}": {},
	// 配置中心（config.create / publish / delete / rollback / gray-* / batch delete|disable|enable）
	"POST /admin/v1/configs":                   {},
	"PUT /admin/v1/configs/{id}":               {},
	"DELETE /admin/v1/configs/{id}":            {},
	"POST /admin/v1/configs/{id}/rollback":     {},
	"POST /admin/v1/configs/{id}/gray":         {},
	"POST /admin/v1/configs/{id}/gray/promote": {},
	"DELETE /admin/v1/configs/{id}/gray":       {},
	// 敏感配置正文申请由 ApprovalService 记审批审计；消费与 grant 状态迁移同事务自记摘要审计。
	"POST /admin/v1/configs/{id}/plaintext/approval-requests":        {},
	"POST /admin/v1/configs/{id}/plaintext/grants/{grantId}/consume": {},
	// 批量删除 / 禁用 / 启用（FR-74：service 在事务内逐项自记专项审计）
	"POST /admin/v1/configs/batch": {},
	// 文件树托管（file.create / import / publish / delete / rollback / batch delete|disable|enable）
	"POST /admin/v1/files":               {},
	"POST /admin/v1/files/import":        {},
	"PUT /admin/v1/files/{id}":           {},
	"DELETE /admin/v1/files/{id}":        {},
	"POST /admin/v1/files/{id}/rollback": {},
	// 批量删除 / 禁用 / 启用（FR-74：service 在事务内逐项自记专项审计）
	"POST /admin/v1/files/batch": {},
	// 三方覆盖集（override-set.create / publish / delete / rollback）
	"POST /admin/v1/override-sets":               {},
	"PUT /admin/v1/override-sets/{id}":           {},
	"DELETE /admin/v1/override-sets/{id}":        {},
	"POST /admin/v1/override-sets/{id}/rollback": {},
	// 实例下线 / 反向抓取 / 拓印（instance.offline / online，file.reverse-fetch-scan / imprint-fetch / imprint）
	"POST /admin/v1/instances/{serverId}/offline":       {},
	"DELETE /admin/v1/instances/{serverId}/offline":     {},
	"POST /admin/v1/instances/{serverId}/reverse-fetch": {},
	"POST /admin/v1/instances/{serverId}/imprint":       {},
	// 日志命令创建、日志查询与浏览命令/结果读取均由 service 写专项审计，detail 仅含目标和计数。
	"POST /admin/v1/instances/{serverId}/logs":                            {},
	"POST /admin/v1/instances/{serverId}/logs/grants/{grantId}/consume":   {},
	"POST /admin/v1/instances/{serverId}/browse":                          {},
	"POST /admin/v1/instances/{serverId}/browse/grants/{grantId}/consume": {},
	// 强制重同步触发（FR-91：instance.resync，service 在事务内自记专项审计，detail 不含内容）
	"POST /admin/v1/instances/{serverId}/resync":  {},
	"POST /admin/v1/imprints/{commandId}/confirm": {},
	// 已批准拓印正文的一次性消费：只更新 grant，不向审计写入正文或路径内容。
	"POST /admin/v1/imprints/{commandId}/diff/grants/{grantId}/consume": {},
	// 多级灰度文件同步中心（FR-129/FR-131：service 在事务内自记专项审计，detail 不含文件内容）
	"POST /admin/v1/file-sync/tasks":                {},
	"POST /admin/v1/file-sync/tasks/{id}/plan":      {},
	"POST /admin/v1/file-sync/tasks/{id}/start":     {},
	"POST /admin/v1/file-sync/tasks/{id}/pause":     {},
	"POST /admin/v1/file-sync/tasks/{id}/resume":    {},
	"POST /admin/v1/file-sync/tasks/{id}/terminate": {},
	// 配置下发数据导出（FR-285，spec §9.2）：service 在写出响应前自记 export.config-delivery 专项审计
	// （含导出分组 / 行数 / 字节数，绝不含配置正文），故兜底跳过防双记。
	"POST /admin/v1/export/config-delivery": {},
	// 反向抓取受管任务·提交选定 / 取消（FR-58：file.reverse-fetch-submit / cancel，各在事务内或服务内自记专项审计）
	"POST /admin/v1/reverse-fetch/tasks/{id}/submit": {},
	"POST /admin/v1/reverse-fetch/tasks/{id}/cancel": {},
	// 已批准冲突正文的一次性消费：只推进授权状态，兜底审计不得记录正文。
	"POST /admin/v1/reverse-fetch/tasks/{id}/conflicts/grants/{grantId}/consume": {},
	// 反向抓取冲突审核 resolve + 持久忽略规则建 / 删（FR-59：file.reverse-fetch-ingest / ignore-rule-add / -remove，服务内自记专项审计）
	"POST /admin/v1/reverse-fetch/tasks/{id}/resolve":  {},
	"POST /admin/v1/reverse-fetch/ignore-rules":        {},
	"DELETE /admin/v1/reverse-fetch/ignore-rules/{id}": {},
	// zone 分配：v1 指派写端点已迁移为 410（apperr.ErrZoneAssignmentMigrated，不再写退役表、也不自记审计），
	// 保留登记仅因「/admin/v1 组下注册的写路由必须在本覆盖集合内」（见 TestAuditCoveredRoutesMatchRegisteredWriteRoutes）；
	// v1 默认入口写端点已移除（ADR-0067，写走 v2 分配 / toggle）
	"PUT /admin/v1/zones/assignments":    {},
	"DELETE /admin/v1/zones/assignments": {},
	// 流量调度（scheduling.drain / undrain）
	"PUT /admin/v1/scheduling/drains":    {},
	"DELETE /admin/v1/scheduling/drains": {},
	// 管理面 API 密钥（apikey.create / revoke / reset；明文绝不入 detail）
	"POST /admin/v1/api-keys":            {},
	"DELETE /admin/v1/api-keys/{id}":     {},
	"POST /admin/v1/api-keys/{id}/reset": {},
	// 运维设置更新（FR-61：settings.update，service 内事务自记专项审计，detail 仅 key + 新值）
	"PUT /admin/v1/settings/{key}": {},
	// 控制面在线更新触发（FR-99：更新核心自记 system.update-apply / system.update-failed 专项审计，detail 含目标版本）
	"POST /admin/v1/system/update": {},
	// 控制面在线更新取消（FR-125：取消进行中下载，更新核心于下载中断时自记 system.update-cancel 专项审计）
	"POST /admin/v1/system/update/cancel": {},
	// 控制面手动回滚（FR-120：更新核心自记 system.update-rollback 专项审计，detail 记请求回退）
	"POST /admin/v1/system/rollback": {},
	// 告警事件处理（FR-157：alert-event.acknowledge / resolve，service 在事务内自记专项审计，detail 记状态 + 处置说明）
	"POST /admin/v1/alert-events/{id}/handle": {},
	// 告警按筛选批量处理（FR-229，alert-event.batch_handled；service 在事务内一条 UPDATE + 一条批量审计）
	"POST /admin/v1/alert-events/handle": {},
	// 告警人工分级覆盖（FR-231，alert-event.level_overridden；service 在事务内自记专项审计）
	"POST /admin/v1/alert-events/{id}/level": {},

	// —— /admin/v2 控制面：各域写端点一律在 service 事务内自记专项审计，登记于此使兜底跳过、避免双记 ——
	// 环境创建与已迁移的删除端点（namespace.create；删除不产生审计）
	"POST /admin/v2/namespaces":        {},
	"PATCH /admin/v2/namespaces/{id}":  {},
	"DELETE /admin/v2/namespaces/{id}": {},
	// token 轮换（FR-238）：service 在事务内写 namespace.token-rotate 专项审计，故由本清单接管、不走兜底。
	"POST /admin/v2/namespaces/{id}/token/rotate": {},
	// BC 受管目录立即重同步（namespace / instance.bc-directory-resync）
	"POST /admin/v2/namespaces/{id}/bc-directory-resyncs": {},
	// 环境信任授予 / 撤销（namespace-trust.grant / revoke）
	"POST /admin/v2/namespace-trusts":             {},
	"POST /admin/v2/namespace-trusts/{id}/revoke": {},
	// 统一审批请求（FR-206/207）：提审 / 批准 / 驳回 / 撤回均由 ApprovalService 自记专项审计。
	// 创建端点 POST /admin/v2/approval-requests 经 CreateLifecycleApprovalRequest → requestApproval →
	// ApprovalService.Request 在事务内自记 ActionApprovalRequest，登记于此使兜底跳过、避免双记。
	"POST /admin/v2/approval-requests": {},
	// 批量拒绝逐条走 service.Reject（每条自记 approval.reject 专项审计），登记于此使兜底跳过、避免双记。
	"POST /admin/v2/approval-requests/batch-reject":                         {},
	"POST /admin/v2/approval-requests/{requestId}/approve":                  {},
	"POST /admin/v2/approval-requests/{requestId}/reject":                   {},
	"POST /admin/v2/approval-requests/{requestId}/withdraw":                 {},
	"POST /admin/v2/approval-requests/{requestId}/credential-secret/redeem": {},
	"POST /admin/v2/approvals/{id}/approve":                                 {},
	"POST /admin/v2/approvals/{id}/reject":                                  {},
	"POST /admin/v2/approvals/{id}/withdraw":                                {},
	"POST /admin/v2/approvals/{id}/credential-secret/redeem":                {},
	// env 展示维度增删改 + 整体替换映射（FR-178：env.create / update / delete / set-namespaces，service 事务内自记专项审计）
	"POST /admin/v2/envs":                {},
	"PATCH /admin/v2/envs/{id}":          {},
	"DELETE /admin/v2/envs/{id}":         {},
	"PUT /admin/v2/envs/{id}/namespaces": {},
	// agent 身份状态机（identity.approve / reject / allow-reapply / disable / enable / unbind / conflict_resolved）
	"POST /admin/v2/agent-identities/{identityId}/approve":          {},
	"POST /admin/v2/agent-identities/{identityId}/reject":           {},
	"POST /admin/v2/agent-identities/{identityId}/allow-reapply":    {},
	"POST /admin/v2/agent-identities/{identityId}/disable":          {},
	"POST /admin/v2/agent-identities/{identityId}/enable":           {},
	"POST /admin/v2/agent-identities/{identityId}/unbind":           {},
	"POST /admin/v2/agent-identities/{identityId}/resolve-conflict": {},
	// endpoint 覆盖（identity.endpoint_override_changed）
	"PUT /admin/v2/agent-identities/{identityId}/endpoints/{endpointKey}": {},
	// 区服权威节点创建 / 删除（bc-cluster.create/delete、region.create/delete、zone.create/delete）
	"POST /admin/v2/bc-clusters":        {},
	"PATCH /admin/v2/bc-clusters/{id}":  {},
	"DELETE /admin/v2/bc-clusters/{id}": {},
	"POST /admin/v2/regions":            {},
	"PATCH /admin/v2/regions/{id}":      {},
	"DELETE /admin/v2/regions/{id}":     {},
	"POST /admin/v2/zones":              {},
	"PATCH /admin/v2/zones/{id}":        {},
	"DELETE /admin/v2/zones/{id}":       {},
	// 区服归属编排（server-assignment.assign / rezone、server draining / default-entry）
	"POST /admin/v2/server-assignments":                {},
	"POST /admin/v2/server-rezones":                    {},
	"PATCH /admin/v2/servers/{id}":                     {},
	"PUT /admin/v2/servers/{serverRef}/draining":       {},
	"PUT /admin/v2/servers/{serverRef}/default-entry":  {},
	"POST /admin/v2/servers/{id}/bc-directory-resyncs": {},
	// server 键值标签（FR-227，server.tag_updated；service 在事务内自记专项审计）
	"PUT /admin/v2/servers/{serverId}/tags":          {},
	"DELETE /admin/v2/servers/{serverId}/tags/{key}": {},
	// 大厅成员迁移（lobby_cluster.member.assign / move_in / move_out / unassign）
	"POST /admin/v2/server-placement-transfers": {},
	// 健康权重版本化配置全量替换（health-weights.update，service 在事务内自记专项审计）
	"PUT /admin/v2/settings/health-weights": {},
	// agent 运行配置批量下发 / 撤销（FR-277：agent-settings.update，service 在事务内逐键自记专项审计，
	// detail 记作用域 + 键 + 新值 + previousValue + 操作类型）
	"PUT /admin/v2/agent-settings": {},
	// 跨服消息 payload 直读由 MessagePayloadService 先写元数据审计再返回，detail 不含 payload 正文。
	"POST /admin/v2/messages/{messageId}/payload":                   {},
	"POST /admin/v2/messages/{messageId}/payload/approval-requests": {},
	"POST /admin/v2/sensitive-access-grants/{grantId}/consume":      {},
	// 归档任务创建 / 重试 / 取消（FR-153，service 事务内自记 archive.job-create/-retry/-cancel 专项审计）
	"POST /admin/v2/archive/jobs":             {},
	"POST /admin/v2/archive/jobs/{id}/retry":  {},
	"POST /admin/v2/archive/jobs/{id}/cancel": {},
	// 配置中心 V2（FR-160/161）：写端点由 ConfigCenterService 在事务内自记
	// config.file.create/update/trash/restore/purge、config.version.save/rollback、config.scope.remove 专项审计
	"POST /admin/v2/config-files":                                         {},
	"PATCH /admin/v2/config-files/{id}":                                   {},
	"DELETE /admin/v2/config-files/{id}":                                  {},
	"POST /admin/v2/config-files/{id}/restore":                            {},
	"POST /admin/v2/config-files/{id}/purge":                              {},
	"POST /admin/v2/config-files/{id}/versions":                           {},
	"POST /admin/v2/config-versions/{versionId}/rollback":                 {},
	"DELETE /admin/v2/config-files/{id}/scopes/{scopeLevel}/{scopeRefId}": {},
	// 配置实时校验（spec §4.4）：POST 语义的只读校验，刻意不落库不审计——登记于此使兜底跳过、显式放行
	"POST /admin/v2/config-files/{id}/validate": {},
	// 文件资产批量重扫（FR-163：asset.rescan，AssetService 在事务内自记专项审计，detail 记目标 serverId + force）
	"POST /admin/v2/assets/rescan": {},
	// 文件资产内容预览 / diff / 敏感规则修改（FR-164）：service 内自记 asset.preview / asset.diff /
	// asset.sensitive_rule_update 专项审计（detail 绝不含文件内容）；直读兼容端点均由 service 自记，避免兜底双记。
	"POST /admin/v2/assets/preview/approval-requests":          {},
	"POST /admin/v2/assets/preview/grants/{grantId}/consume":   {},
	"POST /admin/v2/assets/pair-read/approval-requests":        {},
	"POST /admin/v2/assets/pair-read/grants/{grantId}/consume": {},
	"POST /admin/v2/assets/preview":                            {},
	"POST /admin/v2/assets/diff":                               {},
	"PUT /admin/v2/assets/sensitive-rules":                     {},
	// 交付编排变更单 M1（FR-162/168）：写端点由 Delivery 两服务在事务内自记 delivery.order.create /
	// update / delete / submit / withdraw / approve / reject 专项审计（detail 必含 orderId、绝不含文件内容）
	"POST /admin/v2/change-orders":                {},
	"PATCH /admin/v2/change-orders/{id}":          {},
	"DELETE /admin/v2/change-orders/{id}":         {},
	"POST /admin/v2/change-orders/{id}/diff-scan": {},
	"POST /admin/v2/change-orders/{id}/submit":    {},
	"POST /admin/v2/change-orders/{id}/withdraw":  {},
	"POST /admin/v2/change-orders/{id}/approve":   {},
	"POST /admin/v2/change-orders/{id}/reject":    {},
	// M3 灰度编排控制操作：各在 service 层写专项审计（start/pause/resume/cancel/batch_confirm），兜底跳过防双记。
	"POST /admin/v2/change-orders/{id}/pause":                     {},
	"POST /admin/v2/change-orders/{id}/resume":                    {},
	"POST /admin/v2/change-orders/{id}/cancel":                    {},
	"POST /admin/v2/change-orders/{id}/batches/{batchNo}/confirm": {},
	"POST /admin/v2/change-orders/{id}/rollback":                  {},
	"POST /admin/v2/change-orders/{id}/rollback/finish":           {},
	"POST /admin/v2/change-orders/{id}/rollback/targets":          {},
	// 通知中心（PR-C）：read-all 由 NotificationService 事务内自记 notification.read-all 专项审计；
	// 单条已读为低敏感高频操作、刻意不逐条审计（与 config-files/validate 同口径，登记于此显式放行、兜底跳过）。
	"POST /admin/v2/notifications/{id}/read": {},
	"POST /admin/v2/notifications/read-all":  {},
}

// specialActionVerbs 是 RoutePattern 末段静态词到审计动词的特例映射；
// 命中则动词取该词，否则按 HTTP 方法映射（见 methodVerb）。
var specialActionVerbs = map[string]string{
	"rollback":      "rollback",
	"offline":       "offline",
	"drains":        "drain",
	"reset":         "reset",
	"promote":       "promote",
	"confirm":       "confirm",
	"reverse-fetch": "reverse-fetch",
	"imprint":       "imprint",
	"gray":          "gray",
}

// auditWriteMiddleware 兜底审计中间件（FR-72，增强 FR-7）：对 /admin/v1、/admin/v2 下尚无专项审计的写端点，
// 在 handler 执行后补记一条 audit_log（operator + action + target + result + clientIP）。
// 兜底审计 detail 一律不含请求体（敏感豁免）；落库失败只记 WARN、绝不阻断主响应（旁路语义）。
func auditWriteMiddleware(creator auditCreator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 读方法直接放行、不记。
			if !isWriteMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			// 包装捕获状态码，供 result 判定。
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)

			pattern := chi.RouteContext(r.Context()).RoutePattern()
			// 已被专项审计覆盖的写路由：专项审计已记，跳过兜底避免双记。
			if _, covered := coveredWriteRoutes[r.Method+" "+pattern]; covered {
				return
			}
			recordWriteAudit(creator, r, pattern, sw.status)
		})
	}
}

// recordWriteAudit 组装并落一条兜底审计；落库失败只记 WARN，不影响已发回的主响应。
func recordWriteAudit(creator auditCreator, r *http.Request, pattern string, status int) {
	action, targetType, targetRef := deriveAuditTarget(r, pattern)
	entry := &model.AuditLog{
		Operator:   auth.Operator(r.Context()),
		Action:     action,
		TargetType: targetType,
		TargetRef:  targetRef,
		Result:     resultOf(status),
		ClientIP:   serverClientIP(r),
		// detail 留空：兜底审计仅记元数据，绝不写请求体（敏感豁免）。
	}
	if err := creator.Create(entry); err != nil {
		slog.Warn("兜底写审计落库失败", "动作", action, "对象", targetType+"/"+targetRef,
			"路径", r.URL.Path, "原因", err, "traceId", render.TraceID(r.Context()))
	}
}

// deriveAuditTarget 由 HTTP 方法与 chi RoutePattern 推导 (action, targetType, targetRef)，纯函数便于单测。
// 资源词 = 前缀后首个静态段单数化；动词 = 末段特例映射或方法映射；targetRef = 路径参数值或退回资源词。
func deriveAuditTarget(r *http.Request, pattern string) (action, targetType, targetRef string) {
	resource := singularize(firstResourceSegment(pattern))
	verb := deriveVerb(r.Method, pattern)
	action = resource + "." + verb
	targetType = resource
	targetRef = pathParamsRef(r)
	if targetRef == "" {
		targetRef = resource
	}
	return action, targetType, targetRef
}

// firstResourceSegment 取 RoutePattern 剥除管理面前缀（/admin/v1 或 /admin/v2）后的首个路径段（如 configs / instances）。
func firstResourceSegment(pattern string) string {
	trimmed := trimAdminAPIPrefix(pattern)
	if i := strings.IndexByte(trimmed, '/'); i >= 0 {
		trimmed = trimmed[:i]
	}
	return trimmed
}

// deriveVerb 推导审计动词：RoutePattern 末段静态词命中特例映射则用之，否则按方法映射。
func deriveVerb(method, pattern string) string {
	if last := lastStaticSegment(pattern); last != "" {
		if v, ok := specialActionVerbs[last]; ok {
			return v
		}
	}
	return methodVerb(method)
}

// lastStaticSegment 取 RoutePattern 最后一个非路径参数（非 {..}）静态段。
func lastStaticSegment(pattern string) string {
	segs := strings.Split(strings.Trim(pattern, "/"), "/")
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		if s != "" && !strings.HasPrefix(s, "{") {
			return s
		}
	}
	return ""
}

// methodVerb 把写方法映射为通用动词。
func methodVerb(method string) string {
	switch method {
	case http.MethodPost:
		return "create"
	case http.MethodPut, http.MethodPatch:
		return "update"
	case http.MethodDelete:
		return "delete"
	default:
		return "write"
	}
}

// pathParamsRef 取 chi 路径参数值按出现顺序用 / 拼接（如 {id} → 实际 id），无参数返回空串。
func pathParamsRef(r *http.Request) string {
	rc := chi.RouteContext(r.Context())
	if rc == nil {
		return ""
	}
	vals := rc.URLParams.Values
	nonEmpty := make([]string, 0, len(vals))
	for _, v := range vals {
		if v != "" {
			nonEmpty = append(nonEmpty, v)
		}
	}
	return strings.Join(nonEmpty, "/")
}

// singularize 把资源词单数化（仅去结尾 's'），用于由复数路由段得对象类型 / 动作前缀。
func singularize(word string) string {
	if len(word) > 1 && strings.HasSuffix(word, "s") {
		return word[:len(word)-1]
	}
	return word
}

// resultOf 把响应状态码映射为审计结果：2xx → ok，否则 fail。
func resultOf(status int) string {
	if status >= 200 && status < 300 {
		return model.ResultOK
	}
	return model.ResultFail
}

// serverClientIP 在 server 包内提取来源 IP，与 handler 侧口径一致：
// X-Forwarded-For 首跳 → X-Real-IP → RemoteAddr 的 host。
func serverClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		return xrip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
