// Package apperr 定义带业务码与 HTTP 状态的领域错误。
// 由 service 层产生、handler 层经 render 统一转换为对外错误响应体。
// 它是叶子包（不依赖其它内部包），供各层共用，避免反向依赖。
package apperr

import "net/http"

// Error 是带业务码与 HTTP 状态的领域错误。
type Error struct {
	// 业务码，如 NAMESPACE_CONFLICT
	Code string
	// 面向调用方的中文说明
	Message string
	// 对应的 HTTP 状态码
	Status int
}

// Error 实现 error 接口。
func (e *Error) Error() string { return e.Code + ": " + e.Message }

// New 构造一个业务错误。
func New(status int, code, message string) *Error {
	return &Error{Code: code, Message: message, Status: status}
}

// 预定义业务错误（按需新增，不预留未使用项）。
var (
	// ErrInvalidParam 参数错误。
	ErrInvalidParam = New(http.StatusBadRequest, "INVALID_PARAM", "参数错误")
	// Topology apply 使用 revision + digest 做乐观并发控制。
	ErrTopologyInvalid           = New(http.StatusBadRequest, "TOPOLOGY_INVALID", "拓扑契约不合法")
	ErrTopologyDigestMismatch    = New(http.StatusBadRequest, "TOPOLOGY_DIGEST_MISMATCH", "拓扑摘要与请求不一致")
	ErrTopologyRevisionConflict  = New(http.StatusConflict, "TOPOLOGY_REVISION_CONFLICT", "拓扑版本已变化，请重新预览后重试")
	ErrTopologyDrift             = New(http.StatusConflict, "TOPOLOGY_DRIFT", "拓扑与已发布版本不一致，请核对当前映射")
	ErrTopologyPlacement         = New(http.StatusConflict, "TOPOLOGY_PLACEMENT_CONFLICT", "服务器归属或状态不一致，请通过现有审批流程处理")
	ErrTopologyNamespaceMismatch = New(http.StatusBadRequest, "TOPOLOGY_NAMESPACE_MISMATCH", "拓扑 namespace 与目标 namespace 不一致")
	// ErrMCPClientNotFound MCP OAuth 客户端不存在或已不可操作。
	ErrNotFound          = New(http.StatusNotFound, "not_found", "资源不存在")
	ErrMCPClientNotFound = New(http.StatusNotFound, "MCP_CLIENT_NOT_FOUND", "MCP 客户端不存在")
	// ErrInvalidObservationScope 观测范围参数不是正整数。
	ErrInvalidObservationScope = New(http.StatusBadRequest, "invalid_observation_scope", "观测范围参数不合法")
	// ErrObservationScopeStale 指定的 env/namespace 已失效或二者映射不匹配。
	ErrObservationScopeStale = New(http.StatusConflict, "observation_scope_stale", "观测范围已失效，请刷新后重试")
	// ErrAmbiguousIdentifier 请求同时给出不一致的旧 name 与新 code。
	// 文案须自解释到「改哪里」：name 是历史兼容字段（取值等于 code），展示名走 displayName。
	// 该错误由环境、namespace、BC 集群、大区、小区五类创建共用（normalizeStableName），
	// 五者的 name/code/displayName 语义一致，故共用同一份指引。
	ErrAmbiguousIdentifier = New(http.StatusBadRequest, "AMBIGUOUS_IDENTIFIER",
		"name 与 code 不一致：name 是兼容旧字段，取值须与 code 完全相同；展示名请改用 displayName（或只传 code + displayName）")
	// ErrImmutableIdentifier 稳定业务标识不允许修改。
	ErrImmutableIdentifier = New(http.StatusBadRequest, "IMMUTABLE_IDENTIFIER", "稳定业务标识不允许修改")
	// ErrNamespaceConflict 同名环境已存在。
	ErrNamespaceConflict = New(http.StatusConflict, "NAMESPACE_CONFLICT", "同名环境已存在")
	// ErrNamespaceNotFound 环境不存在（改名 / 删除目标缺失，FR-53）。
	ErrNamespaceNotFound = New(http.StatusNotFound, "NAMESPACE_NOT_FOUND", "环境不存在")
	// ErrNamespaceHasInstances 环境下仍有已注册实例，禁删（FR-53 删除守卫①）。
	ErrNamespaceHasInstances = New(http.StatusConflict, "NAMESPACE_HAS_INSTANCES", "环境下仍有已注册实例，请先下线后再删除")
	// ErrNamespaceHasAssignments 环境下仍有已指派 zone，禁删（FR-53 删除守卫②）。
	ErrNamespaceHasAssignments = New(http.StatusConflict, "NAMESPACE_HAS_ASSIGNMENTS", "环境下仍有已指派的 zone，请先取消指派后再删除")
	// ErrNamespaceDeleteMigrated 旧 namespace 删除端点已迁移，禁止硬删。
	ErrNamespaceDeleteMigrated = New(http.StatusGone, "namespace_delete_migrated", "环境删除端点已迁移")
	// ErrNamespaceNotActive 目标环境不是 active 状态。
	ErrNamespaceNotActive = New(http.StatusConflict, "namespace_not_active", "环境当前不是 active 状态")
	// ErrNamespaceNotArchived 目标环境不是 archived 状态。
	ErrNamespaceNotArchived = New(http.StatusConflict, "namespace_not_archived", "环境当前不是 archived 状态")
	// ErrNamespaceArchived 环境已归档，不能参与运行路径。
	ErrNamespaceArchived = New(http.StatusConflict, "namespace_archived", "环境已归档，暂不可参与运行")
	// ErrNamespaceChildrenNotArchived 永久墓碑前所有子 server 必须先归档。
	ErrNamespaceChildrenNotArchived = New(http.StatusConflict, "namespace_children_not_archived", "环境下仍有未归档 server，不能永久删除")

	// ErrBCClusterConflict 同范围 BC 集群 code 已存在。
	ErrBCClusterConflict = New(http.StatusConflict, "BC_CLUSTER_CONFLICT", "同范围 BC 集群标识已存在")
	// ErrBCClusterNotFound BC 集群不存在。
	ErrBCClusterNotFound = New(http.StatusNotFound, "BC_CLUSTER_NOT_FOUND", "BC 集群不存在")
	// ErrBCClusterHasRegions 集群下仍有大区，禁删。
	ErrBCClusterHasRegions = New(http.StatusConflict, "BC_CLUSTER_HAS_REGIONS", "该 BC 集群下仍有大区，请先删除大区后再删除集群")
	// ErrBCClusterHasProxies 集群下仍有已分配代理，禁删。
	ErrBCClusterHasProxies = New(http.StatusConflict, "BC_CLUSTER_HAS_PROXIES", "该 BC 集群下仍有已分配的代理服，请先解除分配后再删除")
	// ErrRegionConflict 同范围大区 code 已存在。
	ErrRegionConflict = New(http.StatusConflict, "REGION_CONFLICT", "同范围大区标识已存在")
	// ErrRegionNotFound 大区不存在。
	ErrRegionNotFound = New(http.StatusNotFound, "REGION_NOT_FOUND", "大区不存在")
	// ErrRegionHasZones 大区下仍有小区，禁删。
	ErrRegionHasZones = New(http.StatusConflict, "REGION_HAS_ZONES", "该大区下仍有小区，请先删除小区后再删除大区")
	// ErrZoneConflict 同范围小区 code 已存在。
	ErrZoneConflict = New(http.StatusConflict, "ZONE_CONFLICT", "同范围小区标识已存在")
	// ErrZoneNotFound 小区不存在。
	ErrZoneNotFound = New(http.StatusNotFound, "ZONE_NOT_FOUND", "小区不存在")
	// ErrZoneHasServers 小区下仍有已分配子服，禁删。
	ErrZoneHasServers = New(http.StatusConflict, "ZONE_HAS_SERVERS", "该小区下仍有已分配的子服，请先解除分配后再删除")

	// ErrInvalidScope 覆盖层或其目标键不合法。
	ErrInvalidScope = New(http.StatusBadRequest, "INVALID_SCOPE", "覆盖层或目标键不合法")

	// ErrFileNotFound 文件不存在（文件同步等文件搬运场景）。
	ErrFileNotFound = New(http.StatusNotFound, "FILE_NOT_FOUND", "文件不存在")
	// ErrInvalidPath 相对路径不合法。
	ErrInvalidPath = New(http.StatusBadRequest, "INVALID_PATH", "文件路径不合法")
	// ErrCommandNotFound agent 命令不存在或已不可回传（过期 / 已完成 / 状态不符，FR-39）。
	ErrCommandNotFound = New(http.StatusNotFound, "COMMAND_NOT_FOUND", "命令不存在或已失效")
	// ErrAgentLogActive 该实例已有进行中的取日志命令，限速拒新建（FR-88，见 ADR-0040）。
	ErrAgentLogActive = New(http.StatusConflict, "AGENT_LOG_ACTIVE", "该实例已有进行中的取日志请求，请稍候")
	// ErrBrowseTimeout 文件浏览等待 agent 回传超时（agent 离线 / 未及时回传，FR-110，见 ADR-0049）。
	ErrBrowseTimeout = New(http.StatusGatewayTimeout, "BROWSE_TIMEOUT", "目标实例未在限期内返回浏览结果")
	// ErrBrowseTargetNotFound 文件浏览目标越权 / 非目录 / 非文本（agent 原语拒读，FR-110）。
	ErrBrowseTargetNotFound = New(http.StatusNotFound, "BROWSE_TARGET_NOT_FOUND", "浏览目标不存在或不可读")
	// ErrFileSyncTaskNotFound 文件同步任务不存在（FR-129/FR-131）。
	ErrFileSyncTaskNotFound = New(http.StatusNotFound, "FILE_SYNC_TASK_NOT_FOUND", "文件同步任务不存在")
	// ErrFileSyncTaskState 文件同步任务状态不允许当前操作（FR-131）。
	ErrFileSyncTaskState = New(http.StatusConflict, "FILE_SYNC_TASK_STATE", "文件同步任务状态不允许当前操作")
	// ErrFileSyncSourceInvalid 文件同步源实例不存在、离线或不是 bukkit（FR-129）。
	ErrFileSyncSourceInvalid = New(http.StatusBadRequest, "FILE_SYNC_SOURCE_INVALID", "文件同步源实例必须在线且为 bukkit")
	// ErrFileSyncTargetInvalid 文件同步目标实例不存在、离线或不是 bukkit（FR-131）。
	ErrFileSyncTargetInvalid = New(http.StatusBadRequest, "FILE_SYNC_TARGET_INVALID", "文件同步目标实例必须在线且为 bukkit")
	// ErrFileSyncNoTargets 文件同步目标为空（FR-131）。
	ErrFileSyncNoTargets = New(http.StatusBadRequest, "FILE_SYNC_NO_TARGETS", "文件同步目标不能为空")

	// ErrUnauthorized agent 端缺少或错误的 token。
	ErrUnauthorized = New(http.StatusUnauthorized, "UNAUTHORIZED", "缺少或非法的 token")
	// ErrAgentNotConfirmed agent 身份未人工确认（status≠active），禁止调数据面上报端点（v2 指标 / 调度，spec §4.2）。
	// 区别于 401（token / 身份非法）——已识别但未获准，故 403。code 用 agent 面小写下划线约定。
	ErrAgentNotConfirmed = New(http.StatusForbidden, "agent_not_confirmed", "agent 身份未确认，禁止上报")
	// ErrClockSkewTooLarge agent 上报时钟与控制面偏移超阈值（>5min），整批拒绝，倒逼校时（spec §4.2/§5.1）。
	ErrClockSkewTooLarge = New(http.StatusBadRequest, "clock_skew_too_large", "上报时钟与控制面偏移过大，请校时后重试")
	// ErrMetricsIngestBusy 指标写入队列已满，控制面过载保护，agent 保留缓冲重试不丢数据（spec §4.3/§5.1）。
	ErrMetricsIngestBusy = New(http.StatusTooManyRequests, "metrics_ingest_busy", "指标写入繁忙，请稍后重试")
	// ErrConnIngestBusy 连接明细写入队列已满，控制面过载保护，agent 退避后重报不丢数据（FR-145，spec §4.1/§5.1）。
	ErrConnIngestBusy = New(http.StatusTooManyRequests, "conn_ingest_busy", "连接明细写入繁忙，请稍后重试")
	// ErrPayloadTooLarge 消息 payload 超出上限（默认 64KB），发送请求被拒不截断（FR-150，spec §3.4/§5.1）。
	ErrPayloadTooLarge = New(http.StatusBadRequest, "payload_too_large", "消息 payload 超出大小上限")
	// ErrMessageCrossNamespaceNoTrust 跨 namespace 消息目标无 capability=message 信任，拒绝并记 failed（FR-149，spec §4.2）。
	ErrMessageCrossNamespaceNoTrust = New(http.StatusForbidden, "namespace_not_trusted", "跨环境消息目标未授信")
	// ErrSchedZoneNotFound 调度请求的目标 zone 在请求方 namespace 内不存在（FR-146，spec §4.6）。
	ErrSchedZoneNotFound = New(http.StatusNotFound, "zone_not_found", "目标 zone 不存在")
	// ErrSchedCrossNamespace 跨 namespace 调度请求默认拒绝（信任放行规则归 namespace 隔离域，FR-146，spec §4.6）。
	ErrSchedCrossNamespace = New(http.StatusForbidden, "cross_namespace", "禁止跨 namespace 调度请求")
	// ErrSchedAdmissionUnavailable 请求带了非空准入作用域，但本进程此刻没有自声明标签的读取真源
	// （FR-244）：**不能**当成"没有符合条件的候选"（那是稳定事实、会让调用方永久放弃），也不能
	// 忽略作用域照旧全量决策（那是静默放宽准入）；故按"当前状态、可重试"的 503 报出去。
	ErrSchedAdmissionUnavailable = New(http.StatusServiceUnavailable, "admission_unavailable",
		"准入作用域此刻判不了（自声明标签的读取真源未装配）")
	// ErrApprovalCrossNamespace 危险批量审批目标跨越 namespace，禁止隐式拆分或创建全局申请。
	ErrApprovalCrossNamespace = New(http.StatusForbidden, "cross_namespace", "禁止跨 namespace 批量审批请求")
	// ErrInvalidHealthWeights 健康权重配置校验不通过（权重非负 / good、bad 边界有序 / 等级阈值有序，FR-147，spec §4.4）。
	ErrInvalidHealthWeights = New(http.StatusBadRequest, "invalid_health_weights", "健康权重配置不合法")
	// ErrBadCredentials 管理台登录用户名或口令错误。
	ErrBadCredentials = New(http.StatusUnauthorized, "BAD_CREDENTIALS", "用户名或口令错误")
	// ErrAdminUnauthorized 管理台缺少或非法的登录令牌 / API 密钥（含过期 / 已吊销）。
	ErrAdminUnauthorized = New(http.StatusUnauthorized, "ADMIN_UNAUTHORIZED", "缺少或非法的登录令牌")
	// ErrForbidden 已认证但无权执行该操作（只读密钥访问写端点，FR-42，见 ADR-0026）。
	ErrForbidden = New(http.StatusForbidden, "FORBIDDEN", "只读密钥无权执行写操作")
	// ErrIdentityRejected 身份已被拒绝，需后台允许重新申请。
	ErrIdentityRejected = New(http.StatusForbidden, "identity_rejected", "身份已被拒绝，请先在后台允许重新申请")
	// ErrIdentityBindingMismatch identityId 与当前 namespace/serverId 绑定不一致。
	ErrIdentityBindingMismatch = New(http.StatusConflict, "identity_binding_mismatch", "身份绑定与当前 namespace 或 serverId 不一致")
	// ErrIdentityConflict 身份处于冲突态，需后台处置。
	ErrIdentityConflict = New(http.StatusConflict, "identity_conflict", "身份处于冲突态，请在后台处置")
	// ErrIdentityConflictLoser 冲突处置落败方 / 副本实例持续拒绝，附人工处理指引（FR-177，spec §4.5）。
	ErrIdentityConflictLoser = New(http.StatusConflict, "identity_conflict", "本实例身份已被判为副本，请删除本目录下 identity.yml 后按新身份重新接入，或直接下线本实例")
	// ErrConflictKeepBootInvalid 冲突处置指定保留的 bootId 不在冲突双方内（FR-177，spec §5.2；code 对齐 devmock）。
	ErrConflictKeepBootInvalid = New(http.StatusBadRequest, "boot_id_not_in_conflict", "保留的 bootId 不在冲突双方内")
	// ErrAgentStaleReregister 数据面上报携带陈旧 bootId（与权威 boot 不一致但未判冲突）→ 404 促 agent 重注册，
	// 喂养并发双实例往复检测（FR-177，spec §4.5）。选 404 而非 401：复用 agent 既有「404→重注册」路径，
	// 活着的旧实例被顶替后据此主动重注册触发往复转 conflict；已死旧实例收 404 不会重注册，故不误判单向切换。
	ErrAgentStaleReregister = New(http.StatusNotFound, "agent_stale_reregister", "boot 已过期或被顶替，请重新注册")
	// ErrServerIDPendingElsewhere 同 namespace/serverId 已有其他待确认身份。
	ErrServerIDPendingElsewhere = New(http.StatusConflict, "server_id_pending_elsewhere", "该 serverId 已有其他待确认身份")
	// ErrServerIDOccupied 同 namespace/serverId 已被其他有效身份占用。
	ErrServerIDOccupied = New(http.StatusConflict, "server_id_occupied", "该 serverId 已被其他身份占用")
	// ErrIllegalState 当前状态不允许该操作。
	ErrIllegalState = New(http.StatusConflict, "illegal_state", "当前状态不允许该操作")
	// ErrApprovalNotFound 审批请求不存在。
	ErrApprovalNotFound = New(http.StatusNotFound, "approval_not_found", "审批请求不存在")
	// ErrApprovalExpired 审批请求已过期。
	ErrApprovalExpired = New(http.StatusConflict, "approval_expired", "审批请求已过期")
	// ErrApprovalNotOwner 仅申请主体可撤回审批请求。
	ErrApprovalNotOwner = New(http.StatusForbidden, "approval_not_owner", "仅申请主体可撤回该审批请求")
	// ErrApprovalTerminal 审批请求已终结，不允许撤回或再次决策。
	ErrApprovalTerminal = New(http.StatusConflict, "approval_terminal", "审批请求已终结")
	// ErrApprovalReasonRequired 审批申请或拒绝必须填写原因。
	ErrApprovalReasonRequired = New(http.StatusBadRequest, "approval_reason_required", "审批原因不能为空")
	// ErrApprovalTargetChanged 审批冻结目标已变化。
	ErrApprovalTargetChanged = New(http.StatusConflict, "approval_target_changed", "审批目标已变化，请重新提审")
	// ErrServerNotActive 归档目标不是 active 状态。
	ErrServerNotActive = New(http.StatusConflict, "server_not_active", "server 当前不是 active 状态")
	// ErrServerNotArchived 恢复目标不是 archived 状态。
	ErrServerNotArchived = New(http.StatusConflict, "server_not_archived", "server 当前不是 archived 状态")
	// ErrServerArchived 服务器已归档，不能参与运行路径。
	ErrServerArchived = New(http.StatusConflict, "server_archived", "服务器已归档，暂不可参与运行")
	// ErrServerTombstoned 服务器已永久删除，不能参与任何路径。
	ErrServerTombstoned = New(http.StatusGone, "server_tombstoned", "服务器已永久删除，不能复用或恢复")
	// ErrTopologyTargetChanged 拓扑审批冻结目标已变化。
	ErrTopologyTargetChanged = New(http.StatusConflict, "topology_target_changed", "拓扑目标已变化，请重新提审")
	// ErrMachinePrincipalCannotDecide 机器主体不能批准或拒绝审批请求。
	ErrMachinePrincipalCannotDecide = New(http.StatusForbidden, "machine_principal_cannot_decide", "机器主体不能批准或拒绝审批请求")
	// ErrSensitiveAccessExpired 敏感内容访问授权已过期。
	ErrSensitiveAccessExpired = New(http.StatusGone, "sensitive_access_expired", "敏感内容访问授权已过期")
	// ErrSensitiveAccessConsumed 敏感内容访问授权已消费。
	ErrSensitiveAccessConsumed = New(http.StatusGone, "sensitive_access_consumed", "敏感内容访问授权已消费")
	// ErrSensitiveAccessWrongPrincipal 当前主体不是原申请主体。
	ErrSensitiveAccessWrongPrincipal = New(http.StatusForbidden, "sensitive_access_wrong_principal", "当前主体不能消费该敏感内容授权")
	// ErrSensitiveAccessNotFound 授权不存在或不属于该审批请求。
	// 与「已过期」同回 HTTP 410：两者对外语义都是「该凭据不可用」，故状态码不区分。
	// 但响应体 code 由 render 原样回写，仍用于区分处置方向（本码指向「重新提审」，
	// ErrSensitiveAccessExpired 指向「授权已失效」），并非靠同码隐藏存在性。
	// 保留 410 而非更细分的状态码即可：grantId 为 12 字节随机值，且该系列端点均需管理员鉴权，
	// 不存在实际枚举风险。
	ErrSensitiveAccessNotFound = New(http.StatusGone, "sensitive_access_not_found", "敏感内容访问授权不存在或已失效")
	// ErrSensitiveAccessTargetDrift 授权的冻结事实（操作 / 目标 / 内容哈希）与当前请求不符。
	// 独立成码（而非 ErrForbidden）：这不是权限问题，而是审批后目标发生漂移，须重新提审。
	ErrSensitiveAccessTargetDrift = New(http.StatusConflict, "sensitive_access_target_drift", "敏感内容授权目标已漂移，请重新提审")
	// ErrSensitiveAccessNotConsumed 授权仍处于未消费状态，调用方在消费正文前就推进了后续动作。
	// 报「顺序错误」而非「越权」或「已过期」，直接指明该先做什么。
	ErrSensitiveAccessNotConsumed = New(http.StatusConflict, "sensitive_access_not_consumed", "敏感内容授权尚未消费，请先读取正文")
	// ErrOperationRequiresApproval 当前操作必须先创建审批申请。
	ErrOperationRequiresApproval = New(http.StatusConflict, "operation_requires_approval", "该操作必须先提交审批申请")
	// ErrIdempotencyKeyReused 幂等键被不同冻结载荷复用。
	ErrIdempotencyKeyReused = New(http.StatusConflict, "idempotency_key_reused", "幂等键已被不同申请内容使用")
	// ErrIdempotencyKeyRequired 危险申请缺少 Idempotency-Key 头。
	// 单独成错（而非复用 ErrForbidden）：缺头是调用方漏传参数，与权限无关；
	// 复用泛化 403 会把人引向排查权限，方向完全错误。
	ErrIdempotencyKeyRequired = New(http.StatusBadRequest, "idempotency_key_required", "缺少 Idempotency-Key 请求头")
	// ErrHumanOnlyOperation 机器主体（API 密钥 / MCP）不能发起需人工负责的危险申请（FR-206）。
	ErrHumanOnlyOperation = New(http.StatusForbidden, "human_only_operation", "该操作仅人类主体可发起")
	// ErrReasonRequired 危险申请的提审入口缺少必填原因（申请人漏填）。
	// 与 ErrApprovalReasonRequired（"approval_reason_required"，审批人决策 / 拒绝时必填原因）是两个
	// 场景：前者失败在提审前，后者失败在对既有审批的决策上，调用方与处置方向都不同，故不复用同一码。
	ErrReasonRequired = New(http.StatusBadRequest, "reason_required", "缺少审批原因")
	// ErrRezoneRequired 已分配 server 改归属必须走换区工单。
	ErrRezoneRequired = New(http.StatusConflict, "rezone_required", "已分配 server 改归属必须走换区工单")
	// ErrRezoneNotAssigned 换区工单选中未分配 server（应走首次分配，FR-155）。
	ErrRezoneNotAssigned = New(http.StatusBadRequest, "not_assigned", "server 未分配，应走首次分配")
	// ErrDefaultEntryNotAssigned 未分配小区的 server 不能设为默认入口（FR-155）。
	ErrDefaultEntryNotAssigned = New(http.StatusConflict, "not_assigned", "未分配小区的 server 不能设为默认入口")
	// ErrAPIKeyNotFound API 密钥不存在（吊销 / 重置目标不存在或已吊销，FR-42）。
	ErrAPIKeyNotFound = New(http.StatusNotFound, "API_KEY_NOT_FOUND", "API 密钥不存在")
	// ErrCredentialSecretLost 凭据明文已不可领取（从不透露具体失败原因）。
	ErrCredentialSecretLost = New(http.StatusGone, "credential_secret_lost", "凭据明文已不可领取")
	// ErrIdentityRequired 注册缺少必要身份（serverId/namespace）。
	ErrIdentityRequired = New(http.StatusBadRequest, "IDENTITY_REQUIRED", "缺少必要的身份标识")
	// ErrDuplicateServerID 同 serverId 已有仍新鲜的不同地址实例在线。
	ErrDuplicateServerID = New(http.StatusConflict, "DUPLICATE_SERVER_ID", "serverId 冲突：已有不同地址实例在线")
	// ErrIdentityContractMismatch 表示 CoreLib/JM identity contract 与 Beacon 权威拓扑不一致。
	ErrIdentityContractMismatch = New(http.StatusConflict, "IDENTITY_CONTRACT_MISMATCH", "identity contract 与 Beacon 拓扑不一致")
	// ErrNotRegistered 心跳/上报时实例未注册。
	ErrNotRegistered = New(http.StatusNotFound, "NOT_REGISTERED", "实例未注册")
	// ErrStreamingUnsupported 当前 ResponseWriter 不支持流式刷写（无 http.Flusher），无法承载 SSE 推送。
	ErrStreamingUnsupported = New(http.StatusInternalServerError, "STREAMING_UNSUPPORTED", "服务端不支持流式推送")
	// ErrInternal 服务端内部错误（依赖未装配等编程/装配错误的兜底）。
	ErrInternal = New(http.StatusInternalServerError, "INTERNAL", "服务端内部错误")
	// ErrExportAuditUnavailable 导出审计落库失败——导出被失败关闭阻断，调用方可据此区分
	// 「导出本身坏了」与「审计暂不可用」：后者数据未发出，修复审计存储后可安全重试。
	ErrExportAuditUnavailable = New(http.StatusServiceUnavailable, "EXPORT_AUDIT_UNAVAILABLE", "导出审计暂不可用，导出未执行；请修复审计存储后重试")
	// ErrInstanceNotFound 实例不存在。
	ErrInstanceNotFound = New(http.StatusNotFound, "INSTANCE_NOT_FOUND", "实例不存在")
	// ErrAssignmentNotFound zone 指派不存在。
	ErrAssignmentNotFound = New(http.StatusNotFound, "ASSIGNMENT_NOT_FOUND", "zone 指派不存在")
	// ErrZoneNotAssignableToBC zone 仅供 bukkit 子服归派，不可分配给 BC 代理实例（FR-8/FR-35）。
	ErrZoneNotAssignableToBC = New(http.StatusBadRequest, "ZONE_NOT_ASSIGNABLE_TO_BC", "zone 不可分配给 BC 代理实例")
	// ErrZoneServerOnlineNonempty 服务器在线且有玩家，禁止变更其区归属（排空门硬闸，FR-71/ADR-0036）。
	ErrZoneServerOnlineNonempty = New(http.StatusConflict, "ZONE_SERVER_ONLINE_NONEMPTY", "服务器在线且有玩家，禁止变更其区归属；请先排空（drain 或等玩家离开）后再操作")
	// ErrZoneAssignmentMigrated V1 指派写端点（PUT/DELETE /admin/v1/zones/assignments）已迁移：其写的 zone_assignment
	// 表已退役（归属唯一真源 = server.zone_id，读方全部改读新真源），继续写入会「成功返回但无人认」。
	// 故写入口恒回 410 并引导改用 v2 分配 / 换区流程；只读端点（GET 列表 / 汇总 / 默认入口）保留不变。
	ErrZoneAssignmentMigrated = New(http.StatusGone, "zone_assignment_migrated", "V1 指派写端点已迁移，请改用 V2 管理台的分配 / 换区流程（POST /admin/v2/server-assignments、POST /admin/v2/server-rezones）")
	// ErrDrainNotFound 取消 drain 时该标记不存在（FR-10）。
	ErrDrainNotFound = New(http.StatusNotFound, "DRAIN_NOT_FOUND", "drain 标记不存在")
	// ErrInstanceOfflineRejected 实例已被主动下线，拒绝其注册接入（FR-49，区别于 NOT_REGISTERED / DUPLICATE_SERVER_ID）。
	ErrInstanceOfflineRejected = New(http.StatusForbidden, "INSTANCE_OFFLINE_REJECTED", "实例已被主动下线，禁止接入")
	// ErrOfflineNotFound 取消下线时该下线标记不存在（FR-49）。
	ErrOfflineNotFound = New(http.StatusNotFound, "OFFLINE_NOT_FOUND", "下线标记不存在")

	// ErrSettingKeyNotAllowed 设置 key 不在热改白名单内（写非白名单 / 启动 / 安全项一律拒，FR-61，见 ADR-0038）。
	ErrSettingKeyNotAllowed = New(http.StatusBadRequest, "SETTING_KEY_NOT_ALLOWED", "设置项不存在或不可热改")
	// ErrSettingValueInvalid 设置值非法（类型 / 范围 / 枚举校验不通过，FR-61）。
	ErrSettingValueInvalid = New(http.StatusBadRequest, "SETTING_VALUE_INVALID", "设置值不合法")
	// ErrSettingKeyNotDangerous 该设置项存在但非高影响项，不应走审批提审入口。
	// 单独成错（而非复用 ErrForbidden）：这是「选错入口」的调用方问题（400），与权限无关；
	// 普通更新走 PUT /admin/v1/settings/{key}。
	ErrSettingKeyNotDangerous = New(http.StatusBadRequest, "SETTING_KEY_NOT_DANGEROUS", "该设置项非高影响项，请走普通更新入口")
	// ErrOAuthInvalidRequest OAuth token 请求缺少必填参数（RFC 6749 §5.2，400 invalid_request）。
	// 与无效凭证（401 invalid_client）分开：前者是调用方漏传，后者才需核对 secret。
	ErrOAuthInvalidRequest = New(http.StatusBadRequest, "invalid_request", "缺少必填参数")
	// ErrOAuthInvalidScope 请求的 scope 超出该客户端 profile 允许范围（RFC 6749 §5.2，400 invalid_scope）。
	ErrOAuthInvalidScope = New(http.StatusBadRequest, "invalid_scope", "请求的 scope 超出允许范围")

	// ErrNoRollbackAvailable 无可回退的上一版本备份（.old 不存在，FR-120）。
	ErrNoRollbackAvailable = New(http.StatusConflict, "NO_ROLLBACK_AVAILABLE", "无可回退的上一版本")
	// ErrUpdateInProgress 已有一次在线更新进行中，拒绝并发触发（fix-1：apply 异步后并发守卫）。
	ErrUpdateInProgress = New(http.StatusConflict, "UPDATE_IN_PROGRESS", "已有更新正在进行中")

	// ErrSchedDecisionNotFound 调度决策记录在保留窗内不存在（FR-146，spec §5.2；code 对齐 devmock）。
	ErrSchedDecisionNotFound = New(http.StatusNotFound, "decision_not_found", "调度决策记录不存在")

	// ErrQueryGuardViolation 连接 / 消息列表查询未满足查询防护（无精确 ID 时须带 serverId/playerUuid + 时间范围 ≤168h，
	// FR-145，spec §4.3；code 对齐 devmock）。
	ErrQueryGuardViolation = New(http.StatusBadRequest, "query_guard_violation", "查询须携带精确 ID，或服务器/玩家过滤加不超过 168 小时的时间范围")
	// ErrConnectionNotFound 连接明细在保留窗内不存在（FR-145，spec §5.2；code 对齐 devmock）。
	ErrConnectionNotFound = New(http.StatusNotFound, "connection_not_found", "连接不存在")
	// ErrMessageNotFound 消息记录在保留窗内不存在（FR-149，spec §5.2；code 对齐 devmock）。
	ErrMessageNotFound = New(http.StatusNotFound, "message_not_found", "消息不存在")
	// ErrMCPInvocationNotFound 工具调用流水在保留窗内不存在（FR-240，spec §3.7）。
	// 非法 ID 与不存在共用同一 code：不区分二者以防探测。
	ErrMCPInvocationNotFound = New(http.StatusNotFound, "mcp_invocation_not_found", "工具调用流水不存在")
	// ErrPayloadReasonRequired 查看 payload 未填原因或原因超长（≤255 字，FR-150，spec §4.4；code 对齐 devmock）。
	ErrPayloadReasonRequired = New(http.StatusBadRequest, "missing_reason", "查看 payload 必须填写原因（≤255 字）")
	// ErrAlertEventNotFound 告警事件不存在（处理目标缺失，FR-157，见 ADR-0064）。
	ErrAlertEventNotFound = New(http.StatusNotFound, "ALERT_EVENT_NOT_FOUND", "告警事件不存在")
	// ErrNotificationNotFound 站内通知不存在（已读标记目标缺失）。
	ErrNotificationNotFound = New(http.StatusNotFound, "NOTIFICATION_NOT_FOUND", "通知不存在")
	// ErrAlertActionInvalid 告警处理动作不合法（仅允许 acknowledge / resolve，FR-157）。
	ErrAlertActionInvalid = New(http.StatusBadRequest, "ALERT_ACTION_INVALID", "告警处理动作不合法")

	// ErrArchiveJobRunning 已有归档任务在执行中，单飞拒绝并发创建 / 重试（FR-151，spec §4.3，见 ADR-0066）。
	ErrArchiveJobRunning = New(http.StatusConflict, "ARCHIVE_JOB_RUNNING", "已有归档任务在执行中，请稍后再试")
	// ErrArchiveJobNotFound 归档任务不存在（重试 / 取消 / 详情目标缺失，FR-151）。
	ErrArchiveJobNotFound = New(http.StatusNotFound, "ARCHIVE_JOB_NOT_FOUND", "归档任务不存在")
	// ErrArchiveJobState 归档任务当前状态不允许该操作（仅 failed 可重试、仅 pending/running 可取消，FR-151）。
	ErrArchiveJobState = New(http.StatusConflict, "ARCHIVE_JOB_STATE", "归档任务状态不允许该操作")
	// ErrArchiveUnavailable 归档库不可达，归档能力降级不可用（FR-151，spec §4.1，见 ADR-0066）。
	ErrArchiveUnavailable = New(http.StatusServiceUnavailable, "ARCHIVE_UNAVAILABLE", "归档库不可用，归档能力暂不可用")
	// ErrArchiveDomainInvalid 请求的归档域不在注册表内（FR-151，spec §3.1）。
	ErrArchiveDomainInvalid = New(http.StatusBadRequest, "ARCHIVE_DOMAIN_INVALID", "未知的归档域")

	// ErrEnvNotFound env 展示维度不存在（改名 / 删除 / 设置映射目标缺失，FR-178）。
	ErrEnvNotFound = New(http.StatusNotFound, "ENV_NOT_FOUND", "env 不存在")
	// ErrEnvConflict 同名 env 已存在（创建 / 改名撞名，FR-178）。
	ErrEnvConflict = New(http.StatusConflict, "ENV_CONFLICT", "同名 env 已存在")
	// ErrEnvNamespaceConflict 待映射 namespace 已归属其他 env（一个 namespace 至多属一个 env，FR-178，spec §4.1）。
	// 具体冲突方（namespace 名 + 占用 env 名）经 service 用同码 apperr.New 携带在 message 中，让运维看清冲突方。
	ErrEnvNamespaceConflict = New(http.StatusConflict, "ENV_NAMESPACE_CONFLICT", "存在已归属其他 env 的 namespace")
	// ErrEnvNamespaceNotFound 待映射 namespace 不存在（整体替换映射时校验，FR-178）。
	ErrEnvNamespaceNotFound = New(http.StatusBadRequest, "ENV_NAMESPACE_NOT_FOUND", "待映射 namespace 不存在")
)
