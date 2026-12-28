package model

// 覆盖层枚举（落 VARCHAR + 应用层校验，不绑方言）。
const (
	ScopeGlobal = "global" // 全局层：跨大区默认
	ScopeGroup  = "group"  // 大区层
	ScopeZone   = "zone"   // 小区层
	ScopeServer = "server" // 子服层
)

// GlobalGroupCode 是 global 层 group_code 的占位保留字。
const GlobalGroupCode = "__GLOBAL__"

// IsValidScopeLevel 校验覆盖层取值。
func IsValidScopeLevel(level string) bool {
	switch level {
	case ScopeGlobal, ScopeGroup, ScopeZone, ScopeServer:
		return true
	default:
		return false
	}
}

// v2 server 类型。
const (
	ServerKindProxy   = "proxy"
	ServerKindBackend = "backend"
)

func IsValidServerKind(kind string) bool {
	switch kind {
	case ServerKindProxy, ServerKindBackend:
		return true
	default:
		return false
	}
}

// v2 agent 身份状态。
const (
	AgentIdentityStatusPending  = "pending"
	AgentIdentityStatusActive   = "active"
	AgentIdentityStatusRejected = "rejected"
	AgentIdentityStatusExpired  = "expired"
	AgentIdentityStatusDisabled = "disabled"
	AgentIdentityStatusConflict = "conflict"
	AgentIdentityStatusUnbound  = "unbound"
)

// agent 身份绑定来源。
const (
	AgentIdentityBindingSourceLegacyLocal   = "legacy_local"
	AgentIdentityBindingSourceAdminAssigned = "admin_assigned"
	// AgentIdentityBindingSourceMachineRegistered 是控制面经机器注册通道（FR-222）**预置**的身份来源。
	// 它标记「这行是 CP 推送替某台服预先建好的占位行」，而非真 agent 自己登记的身份：
	// 该路径不写 boot_id（真 agent 的 bootId 由插件生成并在注册时必填），故 boot_id 为空是其固有特征。
	// 用途：审批时据此识别占位行并自动让位，避免把「控制面自己造的壳」当成真身份要求人工解绑（FR-235）。
	AgentIdentityBindingSourceMachineRegistered = "machine_registered"
)

// IsValidAgentIdentityBindingSource 判断身份绑定来源是否属于受支持枚举。
func IsValidAgentIdentityBindingSource(source string) bool {
	switch source {
	case AgentIdentityBindingSourceLegacyLocal, AgentIdentityBindingSourceAdminAssigned, AgentIdentityBindingSourceMachineRegistered:
		return true
	default:
		return false
	}
}

func IsActiveAgentIdentityStatus(status string) bool {
	switch status {
	case AgentIdentityStatusPending, AgentIdentityStatusActive, AgentIdentityStatusDisabled, AgentIdentityStatusConflict:
		return true
	default:
		return false
	}
}

// v2 namespace 信任能力。
const (
	NamespaceTrustCapabilitySchedule  = "schedule"
	NamespaceTrustCapabilityMessage   = "message"
	NamespaceTrustCapabilityProxyLink = "proxy_link"
	NamespaceTrustCapabilityAgentOps  = "agent_ops"
)

func IsValidNamespaceTrustCapability(capability string) bool {
	switch capability {
	case NamespaceTrustCapabilitySchedule, NamespaceTrustCapabilityMessage, NamespaceTrustCapabilityAgentOps, NamespaceTrustCapabilityProxyLink:
		return true
	default:
		return false
	}
}

// v2 namespace 信任状态。
const (
	NamespaceTrustStatusActive  = "active"
	NamespaceTrustStatusRevoked = "revoked"
)

// v2 server 分配目标。
const (
	AssignmentTargetZone      = "zone"
	AssignmentTargetBCCluster = "bc_cluster"
)

// IsValidAssignmentTarget 校验 server 分配 / 换区目标类型取值。
func IsValidAssignmentTarget(kind string) bool {
	switch kind {
	case AssignmentTargetZone, AssignmentTargetBCCluster:
		return true
	default:
		return false
	}
}

// 管理面角色（落 VARCHAR + 应用层校验，不绑方言；FR-42，见 ADR-0026）。
const (
	RoleFull     = "full"     // 读写：等同现操作者，可访问全部 admin 端点
	RoleReadonly = "readonly" // 只读：仅可访问读端点（GET），任何写端点一律 403
)

// IsValidRole 校验角色取值。
func IsValidRole(role string) bool {
	switch role {
	case RoleFull, RoleReadonly:
		return true
	default:
		return false
	}
}

// agent 命令类型（落 VARCHAR + 应用层校验，见 ADR-0027 / ADR-0040）。
const (
	// CommandTypeTailLogs 取日志：令 agent 读自身日志环形缓冲快照回传（FR-88，见 ADR-0040；不读任意磁盘文件）。
	CommandTypeTailLogs = "tail-logs"
	// CommandTypeBCDirectoryResync 令 BC 重新拉取受管 Bukkit 目录与大厅候选快照（FR-201）。
	CommandTypeBCDirectoryResync = "bc-directory-resync"
	// CommandTypeFsBrowse 只读文件浏览：令 agent 列目录 / 读子树 / 读单文件回传（FR-110，见 ADR-0049 决策 9；纯只读、不写盘）。
	CommandTypeFsBrowse = "fs-browse"
	// CommandTypeFileSyncSource 文件同步源扫描：令源 agent 扫描目录并通过数据面上传 blob。
	CommandTypeFileSyncSource = "file-sync-source"
	// CommandTypeFileSyncApply 文件同步目标应用：令目标 agent 拉取清单与变更 blob 后备份并覆盖。
	CommandTypeFileSyncApply = "file-sync-apply"
	// CommandTypeFileSyncRollback 文件同步回滚：令目标 agent 按备份点恢复目录。
	CommandTypeFileSyncRollback = "file-sync-rollback"
)

// 文件浏览操作（FR-110，落 command payload 的 op 字段 + 应用层校验，见 ADR-0049）。
const (
	BrowseOpList = "list" // 懒列某目录的直接子项（分页）
	BrowseOpTree = "tree" // 按需展开某子树（逐层有界）
	BrowseOpFile = "file" // 读单文本文件内容（受单文件上限）
)

// IsValidBrowseOp 校验文件浏览操作取值（FR-110）。
func IsValidBrowseOp(op string) bool {
	switch op {
	case BrowseOpList, BrowseOpTree, BrowseOpFile:
		return true
	default:
		return false
	}
}

// agent 命令生命周期状态（FR-39）。
const (
	CommandStatusPending = "pending" // 已建、待目标 agent 拉取
	CommandStatusFetched = "fetched" // 已被 agent 拉取、执行中
	CommandStatusDone    = "done"    // 执行完成
	CommandStatusFailed  = "failed"  // 执行 / 回传失败
	CommandStatusExpired = "expired" // 超时未完成（agent 离线等）
)

// IsValidCommandStatus 校验命令生命周期状态取值（FR-104 命令观测过滤校验用）。
func IsValidCommandStatus(s string) bool {
	switch s {
	case CommandStatusPending, CommandStatusFetched,
		CommandStatusDone, CommandStatusFailed, CommandStatusExpired:
		return true
	default:
		return false
	}
}

// 文件同步任务状态（FR-129/FR-131，落 VARCHAR + 应用层校验）。
const (
	FileSyncTaskStatusDraft         = "draft"
	FileSyncTaskStatusScanning      = "scanning"
	FileSyncTaskStatusCached        = "cached"
	FileSyncTaskStatusPlanned       = "planned"
	FileSyncTaskStatusRunning       = "running"
	FileSyncTaskStatusPaused        = "paused"
	FileSyncTaskStatusSucceeded     = "succeeded"
	FileSyncTaskStatusFailed        = "failed"
	FileSyncTaskStatusTerminated    = "terminated"
	FileSyncTaskStatusCircuitBroken = "circuit-broken"
)

// IsFileSyncTaskTerminal 判断文件同步任务是否已终结。
func IsFileSyncTaskTerminal(status string) bool {
	switch status {
	case FileSyncTaskStatusSucceeded, FileSyncTaskStatusFailed,
		FileSyncTaskStatusTerminated, FileSyncTaskStatusCircuitBroken:
		return true
	default:
		return false
	}
}

// 文件同步批次状态（FR-131，落 VARCHAR）。
const (
	FileSyncBatchStatusPending   = "pending"
	FileSyncBatchStatusRunning   = "running"
	FileSyncBatchStatusSucceeded = "succeeded"
	FileSyncBatchStatusFailed    = "failed"
	FileSyncBatchStatusSkipped   = "skipped"
)

// 文件同步目标状态（FR-131，落 VARCHAR）。
const (
	FileSyncTargetStatusPending      = "pending"
	FileSyncTargetStatusManifesting  = "manifesting"
	FileSyncTargetStatusBackingUp    = "backing-up"
	FileSyncTargetStatusTransferring = "transferring"
	FileSyncTargetStatusApplying     = "applying"
	FileSyncTargetStatusSucceeded    = "succeeded"
	FileSyncTargetStatusFailed       = "failed"
	FileSyncTargetStatusSkipped      = "skipped"
)

// 文件同步日志级别（FR-129，落 VARCHAR）。
const (
	FileSyncLogLevelInfo  = "info"
	FileSyncLogLevelWarn  = "warn"
	FileSyncLogLevelError = "error"
)

// 审计动作（动词点分命名）。
const (
	ActionInstanceRegister = "instance.register"
	ActionInstanceAttach   = "instance.attach"
	ActionInstanceOffline  = "instance.offline"
	// 取消主动下线（FR-49，清除 server_offline 拒绝态使实例可重新接入）
	ActionInstanceOnline = "instance.online"
	ActionZoneAssign     = "zone.assign"
	ActionZoneMove       = "zone.move"
	ActionZoneUnassign   = "zone.unassign"
	// 小区默认入口（FR-48，每 zone 唯一指定默认入口 serverId，供 BC 设默认/fallback 服）
	ActionZoneSetDefaultEntry   = "zone.set-default-entry"
	ActionZoneClearDefaultEntry = "zone.clear-default-entry"
	// 取 agent 日志（FR-88，见 ADR-0040）：admin 触发命令在线实例回传自身脱敏日志（detail 仅 commandId/serverId，不含日志内容）
	ActionInstanceTailLogs = "instance.tail-logs"
	// ActionInstanceTailLogsRead 是「读取已回传日志正文」的独立动作（detail 仅 commandId/serverId/status/lineCount）。
	// 与触发动作 ActionInstanceTailLogs 分开，审计页才能按 action 过滤「谁读过正文」。
	ActionInstanceTailLogsRead = "instance.tail-logs-read"
	// BC 受管目录立即重同步（FR-201）：单 BC 与 namespace 两种触发作用域。
	ActionInstanceBCDirectoryResync  = "instance.bc-directory-resync"
	ActionNamespaceBCDirectoryResync = "namespace.bc-directory-resync"
	// 文件浏览（FR-110，见 ADR-0049）：admin 触发命令在线实例列目录 / 读子树 / 读单文件（detail 仅 commandId/op/path，绝不含文件内容）
	ActionFileBrowse = "file.browse"
	// ActionFileBrowseRead 是「读取已回传浏览正文」的独立动作（detail 仅 commandId/serverId/op/path/bytes）。
	// 与触发动作 ActionFileBrowse 分开，审计页才能按 action 过滤「谁读过正文」。
	ActionFileBrowseRead = "file.browse-read"
	// 多级灰度文件同步（FR-129/FR-131）：detail 仅记任务 / 批次 / 目标摘要，不含文件内容
	ActionFileSyncCreate    = "file-sync.create"
	ActionFileSyncPlan      = "file-sync.plan"
	ActionFileSyncStart     = "file-sync.start"
	ActionFileSyncPause     = "file-sync.pause"
	ActionFileSyncResume    = "file-sync.resume"
	ActionFileSyncTerminate = "file-sync.terminate"
	// 流量调度（FR-10，drain 排空 / 维护标记，见 ADR-0017）
	ActionSchedulingDrain   = "scheduling.drain"
	ActionSchedulingUndrain = "scheduling.undrain"
	// 环境（namespace）写操作（FR-7/FR-30；改名 / 删除补全见 FR-53）
	ActionNamespaceCreate = "namespace.create"
	ActionNamespaceUpdate = "namespace.update"
	ActionNamespaceDelete = "namespace.delete"
	// ActionNamespaceTokenRotate 轮换 namespace 接入 token（FR-238）：新明文仅返回一次，旧 token 即时失效。
	ActionNamespaceTokenRotate     = "namespace.token-rotate"
	ActionNamespaceArchive         = "namespace.archive"
	ActionNamespaceRestore         = "namespace.restore"
	ActionNamespacePermanentDelete = "namespace.permanent_delete"
	// 第二版 namespace 互通信任。
	ActionNamespaceTrustGrant  = "namespace_trust.grant"
	ActionNamespaceTrustRevoke = "namespace_trust.revoke"
	// 第二版 agent 身份状态机。
	ActionIdentityRegistered      = "identity.registered"
	ActionIdentityApproved        = "identity.approved"
	ActionIdentityRejected        = "identity.rejected"
	ActionIdentityExpired         = "identity.expired"
	ActionIdentityDisabled        = "identity.disabled"
	ActionIdentityEnabled         = "identity.enabled"
	ActionIdentityUnbound         = "identity.unbound"
	ActionIdentityConflict        = "identity.conflict_detected"
	ActionIdentityConflictResolve = "identity.conflict_resolved"
	ActionIdentityAddressChanged  = "identity.address_changed"
	ActionIdentityReapplyAllowed  = "identity.reapply_allowed"
	ActionIdentityForceRebind     = "identity.rebind_with_force_unbind"
	ActionIdentityLegacyMigrated  = "identity.legacy_migrated"
	// ActionIdentityPreplacedYielded 是控制面预置的占位空壳在审批时自动让位（FR-235）：
	// 与人工触发的 ActionIdentityForceRebind 区分开——后者是人的强制操作，前者是控制面
	// 让出自己预先占位的壳，无需人工干预。审计需能分辨「谁让的位」，故独立动作名。
	ActionIdentityPreplacedYielded = "identity.preplaced_yielded"
	// ActionIdentityMachineRegistered 是机器注册（FR-222，见 specs/internal-trust-channel.md §3.4）：
	// 受信内部调用方经共享 token 提交的注册意图，无论开关是否开启都记一条——开启时记「已直落 active」，
	// 关闭时记「已提交待人工审批」。detail 含 serverId / lastAddr / 调用来源 IP。
	ActionIdentityMachineRegistered = "identity.machine_registered"
	// 第二版区服权威结构。
	ActionBCClusterCreate  = "bc_cluster.create"
	ActionBCClusterUpdate  = "bc_cluster.update"
	ActionBCClusterDelete  = "bc_cluster.delete"
	ActionRegionCreate     = "region.create"
	ActionRegionUpdate     = "region.update"
	ActionRegionDelete     = "region.delete"
	ActionZoneCreate       = "zone.create"
	ActionZoneUpdate       = "zone.update"
	ActionZoneDelete       = "zone.delete"
	ActionServerUpdate     = "server.update"
	ActionServerTagUpdated = "server.tag_updated"
	ActionServerAssign     = "server.assign"
	ActionServerUnassign   = "server.unassign"
	ActionServerRezoneInit = "zone.rezone.initiated"
	ActionServerRezoneDone = "zone.rezone.completed"
	// 第二版 server 排空标记切换（区服权威域，收编自调度域；消费方为调度 schedulable 判定）
	ActionServerSetDraining = "server.set-draining"
	// server 生命周期归档与恢复（FR-215）。
	ActionServerArchive         = "server.archive"
	ActionServerRestore         = "server.restore"
	ActionServerPermanentDelete = "server.permanent_delete"
	// 第二版 env 展示维度（FR-178，见 v2-zone-authority.md §3.4/§4.1）：env 增删改与整体替换 env→namespace 映射。
	// env 是纯展示 / 过滤维度，不参与隔离 / 调度 / 配置作用域链；detail 仅记 env 名 / 映射 namespace id 列表。
	ActionEnvCreate        = "env.create"
	ActionEnvUpdate        = "env.update"
	ActionEnvDelete        = "env.delete"
	ActionEnvSetNamespaces = "env.set-namespaces"
	// 管理面登录 / 登出（FR-7/FR-30，operator 取认证身份，detail 不含口令 / 令牌）
	ActionAuthLogin  = "auth.login"
	ActionAuthLogout = "auth.logout"
	// 管理面 API 密钥（FR-42，运行时创建/吊销/重置，明文不入审计 detail，见 ADR-0026）
	ActionAPIKeyCreate = "apikey.create"
	ActionAPIKeyRevoke = "apikey.revoke"
	ActionAPIKeyReset  = "apikey.reset"
	// 统一审批请求（FR-206）：提审 / 通过 / 驳回 / 执行失败全链路审计，detail 仅记元数据与原因。
	ActionApprovalRequest = "approval.request"
	ActionApprovalApprove = "approval.approve"
	ActionApprovalReject  = "approval.reject"
	// 后台清理器把到期 pending 迁移为 expired（detail 注 sweeper 来源与 expiresAt；惰性过期不写本条）。
	ActionApprovalExpire = "approval.expire"
	// 开发策略受理不是人工或机器审批决定。
	ActionApprovalDevelopmentAccept = "approval.development.accept"
	ActionApprovalDevelopmentResult = "approval.development.result"
	// ActionApprovalView 是 MCP 运维排障查看全局审批队列/详情的审计（需填写查看理由）。
	ActionApprovalView = "approval.view"
	// 运维设置更新（FR-61，热改项真源由 config.yml 移到 DB store，detail 仅记 key + 新值、绝不含密钥，见 ADR-0038）
	ActionSettingsUpdate = "settings.update"
	// 控制面在线更新·检查（FR-97，见 ADR-0044）：按渠道查 Release 比对当前版本，detail 含渠道 / 目标版本 / 有无可用更新
	ActionSystemUpdateCheck = "system.update-check"
	// 控制面在线更新·应用（FR-97/FR-119）：下载 + 校验 + 落位 pending 成功，请求主进程自替换换二进制重启，detail 含目标版本
	ActionSystemUpdateApply = "system.update-apply"
	// 控制面在线更新·失败（FR-97）：任一阶段失败保留旧二进制不退，detail 含目标版本 / 失败原因（不含敏感）
	ActionSystemUpdateFailed = "system.update-failed"
	// 控制面手动回滚（FR-120）：回退到上一版本（.old），detail 记请求回退
	ActionSystemUpdateRollback = "system.update-rollback"
	// 控制面在线更新·取消（FR-125）：运维主动中断进行中的下载（或关停取消），detail 记目标版本 / 已取消
	ActionSystemUpdateCancel = "system.update-cancel"
	// 记录 MCP 发起者的取消意图；实际中断由更新核心单独记录。
	ActionSystemUpdateCancelRequest = "system.update-cancel-request"
	// 健康权重配置热更（FR-147，spec §4.4）：detail 记新配置 json（不含任何凭据）
	ActionHealthWeightsUpdate = "health-weights.update"
	// 消息 payload 查看（FR-150，spec §4.4）：直读前写元数据审计，detail 只记 messageId/哈希/大小，绝不含 payload 内容
	ActionMessagePayloadView = "message.payload.view"
	// 告警事件处理（FR-157，见 ADR-0064）：确认 / 标记已处理，detail 记事件 id / 动作 / 处置说明（不含凭据）
	ActionAlertEventAcknowledge = "alert-event.acknowledge"
	ActionAlertEventResolve     = "alert-event.resolve"
	// ActionAlertEventBatchHandled 是按筛选批量处理的专项审计（FR-229：一条含条件 + 命中数 + 操作者）。
	ActionAlertEventBatchHandled = "alert-event.batch_handled"
	// ActionNotificationReadAll 是通知中心「全部已读」的专项审计（detail 记命中行数与操作者）；
	// 单条已读为低敏感操作不逐条审计。
	ActionNotificationReadAll = "notification.read-all"
	// ActionNotificationView 是 MCP 只读查看通知摘要/未读数的审计（detail 记范围、筛选与必填理由）。
	ActionNotificationView = "notification.view"
	// ActionDiagnosticView 是 MCP 查看控制面日志/错误/任务失败/运行时诊断及排障明细的审计。
	ActionDiagnosticView = "diagnostic.view"
	// ActionAlertEventLevelOverridden 是人工升降告警级别的专项审计（FR-231：含新旧级别 + 操作者）。
	ActionAlertEventLevelOverridden = "alert-event.level_overridden"
	// 热冷归档任务（FR-151，见 ADR-0066）：创建（含 dry-run）/ 完成 / 失败 / 重试 / 取消，detail 记任务 id / 模式 / 域（不含数据内容）
	ActionArchiveJobCreate   = "archive.job-create"
	ActionArchiveJobComplete = "archive.job-complete"
	ActionArchiveJobFailed   = "archive.job-failed"
	ActionArchiveJobRetry    = "archive.job-retry"
	ActionArchiveJobCancel   = "archive.job-cancel"
	// agent 运行配置下发（FR-277）：控制面按作用域写 / 撤销 agent 运行参数，逐键一条，
	// detail 记作用域 + 键 + 新值 + 操作类型（upsert / delete）。
	ActionAgentSettingsUpdate = "agent-settings.update"
	// agent 拉取端点拒发禁止键（FR-277，系统动作，actor=agent:<identityId>）：
	// 库里出现了按 agent 侧 PushedConfigPolicy 不得下发的键（接入目标 / 接入凭据 / 身份），
	// 服务端挡在返回之前并留证——这是「控制面被误用或被攻破」的信号，必须可追溯。
	ActionAgentSettingsRejected = "agent-settings.rejected"
)

// Server 生命周期状态。
const (
	ServerLifecycleActive     = "active"
	ServerLifecycleArchived   = "archived"
	ServerLifecycleTombstoned = "tombstoned"
)

// Namespace 生命周期状态。
const (
	NamespaceLifecycleActive     = "active"
	NamespaceLifecycleArchived   = "archived"
	NamespaceLifecycleTombstoned = "tombstoned"
)

// 审计对象类型。
const (
	TargetTypeInstance       = "instance"
	TargetTypeZone           = "zone"
	TargetTypeNamespace      = "namespace"
	TargetTypeNamespaceTrust = "namespace-trust"
	TargetTypeIdentity       = "agent-identity"
	TargetTypeServer         = "server"
	TargetTypeBCCluster      = "bc-cluster"
	TargetTypeRegion         = "region"
	// 认证会话（登录 / 登出）的审计对象类型
	TargetTypeAuth = "auth"
	// 管理面 API 密钥的审计对象类型
	TargetTypeAPIKey = "apikey"
	// MCP OAuth 客户端的审计对象类型
	TargetTypeMCPClient = "mcp-client"
	// 统一审批请求的审计对象类型
	TargetTypeApprovalRequest = "approval-request"
	// agent 命令（FR-39 反向抓取）的审计对象类型
	TargetTypeCommand = "command"
	// 多级灰度文件同步任务（FR-129/FR-131）的审计对象类型
	TargetTypeFileSyncTask = "file-sync-task"
	// 运维设置（FR-61）的审计对象类型
	TargetTypeSettings = "settings"
	// 控制面在线更新（FR-97）的审计对象类型：目标是控制面自身二进制，见 ADR-0044
	TargetTypeSystem = "system"
	// 健康权重配置（FR-147）的审计对象类型
	TargetTypeHealthWeights = "health-weights"
	// 跨服消息（FR-150 payload 查看）的审计对象类型
	TargetTypeMessage = "message"
	// 告警事件（FR-157）处理工作流的审计对象类型
	TargetTypeAlertEvent = "alert-event"
	// 站内通知（通知中心）的审计对象类型（TargetRef=read-all）
	TargetTypeNotification = "notification"
	// 热冷归档任务（FR-151）的审计对象类型
	TargetTypeArchiveJob = "archive-job"
	// env 展示维度（FR-178）的审计对象类型
	TargetTypeEnv = "env"
	// agent 运行配置（FR-277）的审计对象类型（TargetRef=作用域 + 键，如 prod/lobby-1/delivery.config-reload-timeout-ms）
	TargetTypeAgentSetting = "agent-setting"
)

// 审计结果。
const (
	ResultOK   = "ok"
	ResultFail = "fail"
)

// 告警事件类型（FR-89，落 VARCHAR + 应用层校验，见 ADR-0041）。
// health-transition / identity-conflict / publish-fail 均已有真实触发点；
// backend-unreachable 仍是预置枚举取值，供将来在对应发生处接入告警扇出时复用。
const (
	AlertEventTypeHealthTransition   = "health-transition"   // 实例健康状态异常转移（degraded/lost/offline）
	AlertEventTypeIdentityConflict   = "identity-conflict"   // 并发身份冲突（Q4，FR-177）：同 identityId 交替 bootId 判并发双实例，转 conflict 冻结
	AlertEventTypeBackendUnreachable = "backend-unreachable" // 后端不可达（预留枚举，当前无触发点）
)

// 告警事件严重级别（FR-89，落 VARCHAR + 应用层校验，见 ADR-0041）。
const (
	AlertLevelInfo     = "info"
	AlertLevelWarning  = "warning"
	AlertLevelCritical = "critical"
)

// 告警事件处理状态（FR-157，落 VARCHAR + 应用层校验，见 ADR-0064）。
// open=待处理（新告警默认，计入健康 activeAlerts）；acknowledged=已确认；resolved=已处理（终态）。
// 存量加列前的历史行由启动迁移回填 resolved（属过去已闭事件，不计入当前活跃）。
const (
	AlertEventStatusOpen         = "open"
	AlertEventStatusAcknowledged = "acknowledged"
	AlertEventStatusResolved     = "resolved"
	// AutoResolveOperator 是实例恢复自动消解时写入的 handled_by，供 UI 区分「系统自动消解」vs「人工已处理」（FR-232）。
	AutoResolveOperator = "system"
)
