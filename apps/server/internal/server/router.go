package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/render"
)

// Handlers 汇集各 HTTP 处理器，供路由装配（避免过长的位置参数）。
type Handlers struct {
	Namespace         *handler.NamespaceHandler
	Env               *handler.EnvHandler
	V2                *handler.V2ControlPlaneHandler
	V2Metrics         *handler.V2MetricsHandler
	V2Health          *handler.V2HealthHandler
	V2Sched           *handler.V2SchedHandler
	V2Connection      *handler.V2ConnectionHandler
	V2Message         *handler.V2MessageHandler
	V2Roster          *handler.V2RosterHandler
	V2ConnectionAdmin *handler.V2ConnectionAdminHandler
	V2MessageAdmin    *handler.V2MessageAdminHandler
	V2Archive         *handler.V2ArchiveHandler
	V2ConfigCenter    *handler.V2ConfigCenterHandler
	V2Assets          *handler.V2AssetsHandler
	V2AgentSettings   *handler.V2AgentSettingsHandler
	AgentSettings     *handler.AgentSettingsHandler
	Delivery          *handler.DeliveryAdminHandler
	DeliveryStream    *handler.DeliveryStreamHandler
	DeliveryAgent     *handler.DeliveryAgentHandler
	SchedDecision     *handler.SchedDecisionAdminHandler
	Config            *handler.ConfigHandler
	File              *handler.FileHandler
	OverrideSet       *handler.OverrideSetHandler
	Agent             *handler.AgentHandler
	Stream            *handler.StreamHandler
	Instance          *handler.InstanceHandler
	Topology          *handler.TopologyHandler
	Zone              *handler.ZoneHandler
	Scheduling        *handler.SchedulingHandler
	Audit             *handler.AuditHandler
	Alert             *handler.AlertHandler
	AlertEvent        *handler.AlertEventHandler
	Metric            *handler.MetricHandler
	System            *handler.SystemHandler
	Observability     *handler.ObservabilityHandler
	CommandObserve    *handler.CommandObserveHandler
	Update            *handler.UpdateHandler
	Auth              *handler.AuthHandler
	APIKey            *handler.APIKeyHandler
	MCPOAuth          *handler.MCPOAuthHandler
	MCPConfig         *handler.MCPConfigHandler
	MCPProtocol       *MCPProtocolHandler
	MCPInvocation     *handler.MCPInvocationHandler
	Approval          *handler.ApprovalHandler
	Notification      *handler.NotificationHandler
	Command           *handler.CommandHandler
	Browse            *handler.BrowseHandler
	Asset             *handler.AssetHandler
	FileSync          *handler.FileSyncHandler
	AgentLog          *handler.AgentLogHandler
	ReverseFetchTask  *handler.ReverseFetchTaskHandler
	ReverseFetchRule  *handler.ReverseFetchIgnoreRuleHandler
	Settings          *handler.SettingsHandler
	ReversibleOp      *handler.ReversibleOperationHandler
	// ConfigDeliveryExport 是配置下发数据导出（FR-285）：独立于 FR-284 组注册，
	// 关闭态下才是它的主要用途。nil = 不提供导出端点（测试装配可省）。
	ConfigDeliveryExport *handler.ConfigDeliveryExportHandler
	// HTTPMetrics 是 HTTP 层 RED 指标观察者（请求计数 + 时延直方图）；nil = no-op
	HTTPMetrics HTTPMetricsObserver
	Web         http.Handler
}

// NewRouter 装配 HTTP 路由：agent API（挂 token）+ admin API（登录除外挂鉴权 + 只读拒写 + 写审计兜底）+ 内嵌前端（SPA 回退）。
// 中间件自外向内：HTTP 指标 → recover → traceId → 访问日志。admin 组内：鉴权（登录令牌 / API 密钥）→ 只读拒写裁决 → 写操作审计兜底（FR-72）。
func NewRouter(h Handlers, agentToken string, authn *auth.Authenticator, apiKeys APIKeyVerifier, audit auditCreator) http.Handler {
	// 配置下发能力开关（FR-284）：构造期读一次包级真源（与 MCP 工具过滤同源），
	// 后续全部注册判定都用它。只读一次故是启动项——运行期改配置不影响已装配的路由。
	configDelivery := ConfigDeliveryFeatureEnabled()
	// 关闭态只读网关（FR-285，spec §9.3）：只在能力关闭且开关开启时生效，见 configDeliveryReadOnlyActive。
	configDeliveryReadOnly := configDeliveryReadOnlyActive()
	r := chi.NewRouter()
	// HTTP 指标必须排在 recoverMiddleware 的**外层**：recover 捕获 panic 后用它自己那层的 w 写 500，
	// 只有外层包装器才看得到这次状态码写入，顺序反了会让 panic 产生的 500 静默漏计（详见 httpMetricsMiddleware 注释）。
	r.Use(httpMetricsMiddleware(h.HTTPMetrics), recoverMiddleware, traceMiddleware, accessLog)
	if h.MCPProtocol != nil {
		r.Get("/.well-known/oauth-protected-resource/admin/v2/mcp", h.MCPProtocol.Metadata)
		r.Get("/.well-known/oauth-authorization-server", h.MCPProtocol.AuthorizationServerMetadata)
		r.Post("/admin/v2/oauth/token", h.MCPProtocol.Token)
		// MCP Streamable HTTP：GET 建立 SSE 流、POST 发 JSON-RPC 请求；
		// 用显式方法注册避免 HandleFunc 注册全方法导致路由覆盖校验 panic。
		r.Get("/admin/v2/mcp", h.MCPProtocol.MCP)
		r.Post("/admin/v2/mcp", h.MCPProtocol.MCP)
	}

	var v2Auth AgentV2Authenticator
	if h.V2 != nil {
		v2Auth = h.V2
	}

	// agent 侧：注册与机器注册通道以共享 token 判定「受信内部调用方」；
	// 其余 v1 数据面端点要求 namespace token + 已确认身份，并把请求自报的
	// namespace / serverId 与 DB 权威身份比对（共享 token 已不是数据面的信任来源）。
	// 机器注册通道（FR-222）的判定依据也在此：命中共享 token 的请求被注入「受信内部调用方」标记，
	// 供 v1 注册 handler 决定是否直落 active（开关 mcp.allow-machine-register 另由部署配置注入）。
	r.Route("/beacon/v1/agent", func(r chi.Router) {
		r.Use(agentTokenMiddleware(agentToken, v2Auth))
		// 数据面挂载（FR-233，见 ADR-0084）：规范路径为 /data-plane/attach，语义=挂载数据面（非身份注册），
		// 与旧名 /register 同 handler。**必须留在本组内**：本组挂了 agentTokenMiddleware，FR-222 机器注册的
		// 「受信内部调用方」判定依赖它；移出该组或另起组会让机器注册分支静默失效。
		r.Post("/data-plane/attach", h.Agent.Register)
		// 兼容别名（FR-233）：旧路径保留一个版本周期，行为完全不变，但**仅它**回带 Deprecation / Link 头。
		// 头设在包装层（不进 handler），否则新路径也会带上。
		r.Post("/register", deprecatedAgentRegister(h.Agent.Register))
		r.Post("/heartbeat", h.Agent.Heartbeat)
		// 配置中心下发（FR-284）：配置下发能力关闭时**不注册**，请求落到 SPA 回退 / 404，
		// 而不是回 403——403 会暴露「这里曾有东西」。
		if configDelivery {
			r.Get("/config/effective", h.Agent.Effective)
		}
		// 单条 SSE 推送流（FR-24）：合并配置/文件树/覆盖集三条长轮询，只发变更通知 + 连接即对账
		r.Get("/stream", h.Stream.Stream)
		// 文件树下发 / 覆盖集下发（FR-284）：与配置中心同属配置下发能力，随总开关一并收敛。
		// 关闭时这几条端点根本不注册——agent 拉取配置时会拿到 404，
		// 表现为「能力不存在」而非「无权限」（403 会暴露这里曾有东西）。
		if configDelivery {
			r.Get("/files/manifest", h.File.Manifest)
			r.Get("/files/content", h.File.Content)
			// 三方插件文件覆盖兼容（FR-15）：投递适用覆盖集（目标根 + 受限重载命令 + 成员清单）与成员内容
			r.Get("/override-sets", h.File.OverrideManifest)
			r.Get("/override-sets/content", h.File.OverrideContent)
		}
		r.Post("/report", h.Agent.Report)
		// 节点自声明刷新（FR-243，见 ADR-0086）：运行期刷新**自己节点**的容量与自定义键值标签（窄写入面）。
		// **必须留在本组内**：本组挂了 agentTokenMiddleware，声明与其它数据面端点同属内网信任面。
		// 声明是只存不判的事实：自声明标签**仅在准入判定处被读**，不参与健康打分、不参与候选排序，
		// 也不进 `?tag.*=` 过滤真源；不写审计。
		r.Post("/declaration", h.Agent.Declaration)
		r.Get("/discovery", h.Agent.Discover)
		// 反向抓取命令（FR-39，见 ADR-0027）：拉本机待办命令 + 回传 plugins 文件集 ingest
		r.Get("/commands", h.Command.Pending)
		r.Post("/files/ingest", h.Command.Ingest)
		// 强制重同步命令结果回传（FR-91）：resync-config 命令无内容回传，仅推进命令 done / failed
		r.Post("/commands/result", h.Command.ReportResult)
		// 反向抓取受管任务·扫描回传（FR-58，见 ADR-0037）：回传只含元信息的扫描清单（无内容、永不失败）
		r.Post("/files/scan", h.ReverseFetchTask.Scan)
		// 反向抓取受管任务·错误回传（FR-87）：agent 执行 scan/submit 读盘失败回传错误，任务转 failed 记 lastError
		r.Post("/files/error", h.ReverseFetchTask.ReportError)
		// 取 agent 日志回传（FR-88，见 ADR-0040）：agent 回传自身脱敏日志环形缓冲快照，转存命令瞬态
		r.Post("/logs", h.AgentLog.Receive)
		// 文件浏览结果回传（FR-110，见 ADR-0049）：agent 回传列目录 / 子树 / 文件内容，转存命令瞬态、唤醒等待的 admin
		r.Post("/files/browse-result", h.Browse.BrowseResult)
		// 多级灰度文件同步数据面（ADR-0058）：命令通道只编排，文件内容走流式 HTTP。
		r.Post("/file-sync/{taskId}/manifest", h.FileSync.ReceiveManifest)
		r.Put("/file-sync/{taskId}/blobs/{hash}", h.FileSync.UploadBlob)
		r.Get("/file-sync/{taskId}/blobs/{hash}", h.FileSync.DownloadBlob)
		r.Post("/file-sync/{taskId}/targets/result", h.FileSync.TargetResult)
	})

	// 运维指标（Prometheus 文本格式）**不在此处挂载**：它已迁到独立监听端口（默认 127.0.0.1:8849），
	// 见 ADR-0090 与 cmd/beacon/main.go 的 metricsSrv。原先挂在本路由上的做法让抓取端点随主端口
	// （默认全网卡 `:8848`）一起暴露，且无法单独收敛——迁移后本端口不再提供 /metrics。

	if h.V2 != nil {
		// v2 agent 侧：namespace token 在注册 handler 内按库中哈希校验，未确认身份仅开放 register / registration。
		// 注意：本组不在 agentTokenMiddleware 之下，故共享 token（机器注册通道 FR-222 的判定依据）**不**流经此处；
		// 受信内部调用方的机器注册分支落在 v1 数据面挂载端点（FR-233 后规范路径 /beacon/v1/agent/data-plane/attach，
		// 旧名 /beacon/v1/agent/register 为兼容别名，见上方 /beacon/v1/agent 组）。
		r.Route("/beacon/v2/agent", func(r chi.Router) {
			r.Post("/register", h.V2.AgentRegister)
			r.Get("/registration", h.V2.AgentRegistration)
			// 指标上报（FR-144，见 §5.1）：挂 token↔namespace + identity 鉴权中间件（未确认 403）、
			// 注入权威身份供归属；接收端只校验 + 更内存窗口 + 异步入队，请求 goroutine 不碰 DB。
			if h.V2Metrics != nil {
				r.With(agentV2ReportMiddleware(h.V2)).Post("/metrics/report", h.V2Metrics.Report)
			}

			// P4b 挂载点：调度决策 agent 端点（FR-146，见 §5.1）：与指标上报同挂
			// token↔namespace + identity 鉴权中间件（未确认 403）；候选快照 / 在线决策 /
			// 降级补报全程纯内存 + 异步入库，请求 goroutine 不碰 DB。
			if h.V2Sched != nil {
				r.With(agentV2ReportMiddleware(h.V2)).Get("/schedule/candidates", h.V2Sched.Candidates)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/schedule/decide", h.V2Sched.Decide)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/schedule/report-local", h.V2Sched.ReportLocal)
			}

			// P5a 挂载点：连接明细采集 agent 端点（FR-145，见 §5.1）：与指标 / 调度上报同挂
			// token↔namespace + identity 鉴权中间件（未确认 403）；proxy 上报 open/close 事件，
			// 接收端只校验 + 更内存名册 + 异步入库，请求 goroutine 不碰 DB、队列满回 429。
			if h.V2Connection != nil {
				r.With(agentV2ReportMiddleware(h.V2)).Post("/connections/batch", h.V2Connection.Batch)
			}

			// P5a 挂载点：跨服消息 agent 端点（FR-149/150，见 §5.1、ADR-0063）：与采集面同挂鉴权中间件。
			// send 上行 / poll 长轮询下行 / ack 回执；寻址走内存名册、中转走内存队列、终态异步落库，请求 goroutine 不碰 DB。
			if h.V2Message != nil {
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/send", h.V2Message.Send)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/poll", h.V2Message.Poll)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/ack", h.V2Message.Ack)
			}

			// P5a 挂载点：玩家名册读端点（ADR-0063 决策 4）：与 /schedule/candidates 等同挂 token↔namespace +
			// identity 鉴权中间件（未确认 403）。返回**调用方所属 namespace** 的在线名册（玩家名 → serverId），
			// 供 agent 侧 roster() 门面取数并在本地做 zone / 服过滤；读全在控制面内存名册内完成、绝不碰 DB。
			// 抽成函数注册（内部 nil 守卫），避免本 v2 agent 组内联 if 累加触发 nestif。
			registerV2RosterAgentRoutes(r, h, h.V2)

			// P8 挂载点：文件资产清单上报（FR-163，见 §5.1）：与指标 / 连接采集面同挂 token↔namespace +
			// identity 鉴权中间件（未确认 403），注入权威身份归属清单；增量 / 全量分片入库走常规同步事务。
			// 抽成函数注册（内部 nil 守卫），避免本 v2 agent 组内联 if 累加触发 nestif。
			//
			// FR-284：文件资产与交付数据面同属配置下发能力，随总开关一并收敛——
			// 关闭时 agent 的发端点也不存在，避免「管理面关了、数据面还在收」的半开状态。
			// 整组抽成一次调用（内含开关判定与 nil 守卫）：把三条路由各自的 if 内联在这里
			// 会让本 v2 agent 组多出一层嵌套，也会让「哪些端点属于配置下发」散在三处。
			registerV2ConfigDeliveryAgentRoutes(r, h, configDelivery)
			// agent 运行配置拉取（FR-277）：与指标 / 调度面同挂 token↔namespace + identity 鉴权中间件
			// （未确认 403）。返回本机作用域的生效值（server 覆盖 namespace 级），服务端在此再挡
			// 一次禁止键（接入目标 / 接入凭据 / identity.*）并记审计——与 agent 侧 PushedConfigPolicy 双保险。
			// 注意：本端点返回的是 **agent 自身运行参数**（心跳间隔 / 并发位 / 超时等），
			// 不是游戏服配置内容，故不受 FR-284 配置下发开关影响——关掉配置下发后 agent 仍需受控运行。
			r.With(agentV2ReportMiddleware(h.V2)).Get("/settings", h.AgentSettings.Settings)
		})

		// P9 M2：交付流式数据面（FR-165，spec §5.3），抽函数注册以免累加 v2 agent 组嵌套复杂度。
		// FR-284：交付 blob 通道同属配置下发能力，随总开关一并收敛（判定在函数内，
		// 不在此处再套一层 if——本块的嵌套深度已到门禁上限）。
		registerV2DeliveryStreamRoutes(r, h, configDelivery)
	}

	// 管理台登录：签发令牌，自身不挂令牌中间件
	r.Post("/admin/v1/auth/login", h.Auth.Login)

	registerV2AdminRoutes := func() {
		r.Route("/admin/v2", func(r chi.Router) {
			r.Use(adminAuthMiddleware(authn, apiKeys))
			r.Use(readonlyWriteGuard)
			r.Use(auditWriteMiddleware(audit))

			r.Get("/namespaces", h.V2.ListNamespaces)
			r.Get("/namespaces/{id}/lifecycle-impact", h.V2.NamespaceLifecycleImpact)
			r.Get("/namespaces/{id}/permanent-deletion-impact", h.V2.NamespacePermanentDeletionImpact)
			r.Post("/namespaces", h.V2.CreateNamespace)
			r.Patch("/namespaces/{id}", h.V2.UpdateNamespace)
			r.Delete("/namespaces/{id}", h.V2.DeleteNamespace)
			r.Post("/namespaces/{id}/token/rotate", h.V2.RotateNamespaceToken)
			r.Post("/namespaces/{id}/bc-directory-resyncs", h.V2.NamespaceDirectoryResync)
			r.Get("/namespace-trusts", h.V2.ListNamespaceTrusts)
			r.Post("/namespace-trusts", h.V2.GrantNamespaceTrust)
			r.Post("/namespace-trusts/{id}/revoke", h.V2.RevokeNamespaceTrust)
			registerApprovalRoutes(r, h)
			registerNotificationRoutes(r, h)
			r.Post("/approval-requests", h.V2.CreateLifecycleApprovalRequest)
			if h.MCPOAuth != nil {
				r.Get("/mcp-clients", h.MCPOAuth.List)
				r.Post("/mcp-clients", h.MCPOAuth.Create)
				r.Get("/mcp-clients/{clientId}", h.MCPOAuth.Get)
				r.Post("/mcp-clients/{clientId}/rotate", h.MCPOAuth.Rotate)
				r.Post("/mcp-clients/{clientId}/enable", h.MCPOAuth.Enable)
				r.Post("/mcp-clients/{clientId}/revoke", h.MCPOAuth.Revoke)
			}
			// MCP 入口部署配置只读视图（启动项、无写入端点）：与 MCPOAuth 独立判空——
			// MCP 未启用时也要能返回 enabled=false，供管理台展示配置指引而非报错。
			if h.MCPConfig != nil {
				r.Get("/mcp/config", h.MCPConfig.Get)
			}
			// MCP 工具调用流水查询端点（FR-240，见 spec §3.7）：六维过滤 + 游标分页列表 / invocationId 直查详情。
			// 两个 GET 只读、走上面 adminAuthMiddleware + readonlyWriteGuard（readonly 可读、无新能力点），
			// 查询行为自身不落审计（auditWriteMiddleware 只兜底写方法，与既有全部只读 GET 一致）。
			if h.MCPInvocation != nil {
				r.Get("/mcp/invocations", h.MCPInvocation.List)
				r.Get("/mcp/invocations/{invocationId}", h.MCPInvocation.Detail)
			}

			// env 展示维度（FR-178，见 v2-zone-authority.md §5）：env 增删改 + 整体替换 env→namespace 映射。
			// env 是纯展示 / 过滤维度，不参与隔离 / 调度 / 配置作用域链；写端点由 EnvService 在事务内自记专项审计
			// （env.create / update / delete / set-namespaces），已登记 coveredWriteRoutes 使兜底跳过、避免双记。
			// 与 /admin/v2 各 handler 一致无条件注册（h.Env 仅请求期解引用，构造期取方法值安全）。
			r.Get("/envs", h.Env.List)
			r.Post("/envs", h.Env.Create)
			r.Patch("/envs/{id}", h.Env.Update)
			r.Delete("/envs/{id}", h.Env.Delete)
			r.Put("/envs/{id}/namespaces", h.Env.SetNamespaces)
			r.Get("/agent-identities", h.V2.ListAgentIdentities)
			r.Get("/agent-identities/{identityId}", h.V2.GetAgentIdentity)
			r.With(requireFullRole).Put("/agent-identities/{identityId}/endpoints/{endpointKey}", h.V2.SetAgentEndpointOverride)
			r.Post("/agent-identities/{identityId}/approve", h.V2.ApproveAgentIdentity)
			r.Post("/agent-identities/{identityId}/reject", h.V2.RejectAgentIdentity)
			r.Post("/agent-identities/{identityId}/allow-reapply", h.V2.AllowAgentIdentityReapply)
			r.Post("/agent-identities/{identityId}/disable", h.V2.DisableAgentIdentity)
			r.Post("/agent-identities/{identityId}/enable", h.V2.EnableAgentIdentity)
			r.Post("/agent-identities/{identityId}/unbind", h.V2.UnbindAgentIdentity)
			r.Post("/agent-identities/{identityId}/resolve-conflict", h.V2.ResolveAgentIdentityConflict)

			// 健康与指标管理端点（FR-147，见 §5.2）
			if h.V2Health != nil {
				// 集群聚合概览 / 单服时序（serverId 必填、step 服务端桶聚合、跨日并表）
				r.Get("/metrics/summary", h.V2Health.MetricsSummary)
				r.Get("/metrics/series", h.V2Health.MetricsSeries)
				// 当前健康列表（内存实时，分页 + 筛选）；快照回放为静态路由，先于 {serverId} 通配
				r.Get("/health", h.V2Health.ListHealth)
				r.Get("/health/snapshots", h.V2Health.ListHealthSnapshots)
				r.Get("/health/{serverId}", h.V2Health.GetHealthDetail)
				// 健康权重版本化配置：读当前 + 历史 / 全量替换热更（校验 → 镜像 + 新 rev + 审计）
				r.Get("/settings/health-weights", h.V2Health.GetHealthWeights)
				r.Put("/settings/health-weights", h.V2Health.PutHealthWeights)
			}

			r.Post("/bc-clusters", h.V2.CreateBCCluster)
			r.Patch("/bc-clusters/{id}", h.V2.UpdateBCCluster)
			r.Delete("/bc-clusters/{id}", h.V2.DeleteBCCluster)
			r.Post("/regions", h.V2.CreateRegion)
			r.Patch("/regions/{id}", h.V2.UpdateRegion)
			r.Delete("/regions/{id}", h.V2.DeleteRegion)
			r.Post("/zones", h.V2.CreateZone)
			r.Patch("/zones/{id}", h.V2.UpdateZone)
			r.Delete("/zones/{id}", h.V2.DeleteZone)
			// 区服结构树只读聚合（FR-155）
			r.Get("/zone-tree", h.V2.ZoneTree)
			r.Get("/servers", h.V2.ListServers)
			r.Get("/servers/{id}/lifecycle-impact", h.V2.ServerLifecycleImpact)
			r.Get("/servers/{id}/permanent-deletion-impact", h.V2.ServerPermanentDeletionImpact)
			r.Patch("/servers/{id}", h.V2.UpdateServer)
			// FR-227：server 键值标签（低风险直执 + 强审计）。
			r.Put("/servers/{serverId}/tags", h.V2.SetServerTags)
			r.Delete("/servers/{serverId}/tags/{key}", h.V2.DeleteServerTag)
			r.Post("/servers/{id}/bc-directory-resyncs", h.V2.ServerDirectoryResync)
			// 大厅集群独立于大区 / 小区；成员迁移由专用端点原子完成。
			r.Get("/lobby-clusters", h.V2.ListLobbyClusters)
			r.Get("/lobby-clusters/{id}", h.V2.GetLobbyCluster)
			// 共享游戏池与大厅集群并列（FR-281）：前者是跨区共享的游戏服池，后者是 BC 首次落脚的入口大厅。
			r.Get("/shared-pools", h.V2.ListSharedPools)
			r.Get("/shared-pools/{id}", h.V2.GetSharedPool)
			r.Post("/server-placement-transfers", h.V2.TransferServerPlacement)
			r.Post("/server-assignments", h.V2.AssignServers)
			// 换区工单（FR-155）：已分配 server 改归属，解绑重确认编排
			r.Post("/server-rezones", h.V2.RezoneServers)
			// server 排空标记（业务 serverId）与默认入口（行数字 id）；chi 同段参数名须一致，统一用 serverRef
			r.Put("/servers/{serverRef}/draining", h.V2.SetServerDraining)
			r.Put("/servers/{serverRef}/default-entry", h.V2.SetServerDefaultEntry)

			// P4b 挂载点：调度决策管理端点（FR-146，见 §5.2）：决策记录跨日分页查询 /
			// 概览聚合 / 单条详情（静态 summary 置于 {traceId} 前，chi 静态路由本就优先，此处仅为可读性）。
			if h.SchedDecision != nil {
				r.Get("/sched-decisions", h.SchedDecision.List)
				r.Get("/sched-decisions/summary", h.SchedDecision.Summary)
				r.Get("/sched-decisions/{traceId}", h.SchedDecision.Detail)
			}

			// 连接明细管理面查询端点（FR-145，见 spec §5.2）：connId 直查或条件游标分页 / 单条详情 / 时间桶聚合。
			// 静态 stats 置于 {connId} 前（chi 静态路由本就优先，此处仅为可读性）。查询防护见 §4.3。
			if h.V2ConnectionAdmin != nil {
				r.Get("/connections", h.V2ConnectionAdmin.List)
				r.Get("/connections/stats", h.V2ConnectionAdmin.Stats)
				r.Get("/connections/{connId}", h.V2ConnectionAdmin.Detail)
			}

			// 跨服消息管理面查询端点（FR-149/150，见 spec §5.2）：messageId/correlationId 直查或条件游标分页 /
			// 详情（hops + 关联摘要）/ 异常链路聚合（/topology 数据源）/ payload 受控查看（权限点 message.payload.view：
			// 按 content.read 直执，凭 management.read 能力判定——readonly 具该能力即放行，不再按角色拦写方法）
			// + 必填原因 + 先审计后返回。列表与详情永不含 payload。
			// payload 端点由 service 自记 message.payload.view 专项审计（detail 不含 payload）。
			if h.V2MessageAdmin != nil {
				r.Get("/messages", h.V2MessageAdmin.List)
				r.Get("/messages/stats", h.V2MessageAdmin.Stats)
				r.Get("/messages/{messageId}", h.V2MessageAdmin.Detail)
				r.Post("/messages/{messageId}/payload", h.V2MessageAdmin.Payload)
				r.Post("/messages/{messageId}/payload/approval-requests", h.V2MessageAdmin.RequestPayloadApproval)
				r.Post("/sensitive-access-grants/{grantId}/consume", h.V2MessageAdmin.ConsumePayloadGrant)
			}

			// 热冷归档管理面端点（FR-153，见 spec §5、ADR-0066）：总览 / 建任务 / 列表 / 详情 / 重试 / 取消。
			// 写端点（建 / 重试 / 取消）为 POST，readonly 经上面 readonlyWriteGuard 403；创建 / 重试 / 取消的
			// 专项审计由 ArchiveService 在事务内自记（archive.job-create / -retry / -cancel），与其它 v2 写端点自审一致。
			// 与 /admin/v1 各 handler 一致无条件注册（V2Archive 在 main.go 恒构造；handler 仅请求期解引用），
			// 静态 overview / jobs 置于 {id} 前（chi 静态路由本就优先，此处仅为可读性）。
			r.Get("/archive/overview", h.V2Archive.Overview)
			r.Post("/archive/jobs", h.V2Archive.CreateJob)
			r.Get("/archive/jobs", h.V2Archive.ListJobs)
			r.Get("/archive/jobs/{id}", h.V2Archive.GetJob)
			r.Post("/archive/jobs/{id}/retry", h.V2Archive.RetryJob)
			r.Post("/archive/jobs/{id}/cancel", h.V2Archive.CancelJob)

			// 配置中心 V2（FR-160/161，spec §5 全 17 端点）：文件 CRUD / 回收站 / 五层作用域版本链 /
			// 有效解析 / diff / 校验。写端点专项审计由 ConfigCenterService 在事务内自记并登记 coveredWriteRoutes；
			// validate 为只读校验（POST 方法），按 spec §4.4 刻意不落库不审计，登记覆盖集使兜底跳过。
			// 静态 /config-files/trash 置于 {id} 前（chi 静态路由本就优先，此处仅为可读性）。
			//
			// FR-284：以下四组（配置中心 / 文件资产 / 交付变更单 / 覆盖集的管理面）全部随总开关收敛。
			// 关闭时整组不注册——**必须在注册期跳过**而非注册后再拒：后者要回 403 才能表达拒绝，
			// 而 403 会暴露「这里曾有东西」；不注册则天然落到 SPA 回退 / 404。
			// 抽成一次函数调用，避免把四十余条路由各自包一层 if（会触发 nestif 门禁、也易漏）。
			if configDelivery {
				registerV2ConfigDeliveryAdminRoutes(r, h)
			} else if configDeliveryReadOnly {
				// FR-285 只读网关：关闭态仍可查历史（spec §9.3），但只注册 GET（见函数注释）。
				registerV2ConfigDeliveryReadOnlyRoutes(r, h)
			}

			// agent 运行配置下发（FR-277）：读某作用域生效值（含来源）+ 批量写入 / 撤销。
			// 写端点由 AgentSettingsService 在事务内逐键自记 agent-settings.update 专项审计，
			// 已登记 coveredWriteRoutes 使兜底跳过、避免双记；二次确认串由 service 校验。
			r.Get("/agent-settings", h.V2AgentSettings.List)
			r.Put("/agent-settings", h.V2AgentSettings.Put)
		})
	}
	if h.V2 != nil {
		registerV2AdminRoutes()
	}

	// admin 侧：除登录外一律校验身份（登录令牌 / API 密钥），再经只读拒写裁决
	r.Route("/admin/v1", func(r chi.Router) {
		r.Use(adminAuthMiddleware(authn, apiKeys))
		r.Use(readonlyWriteGuard)
		// 写操作审计兜底（FR-72，增强 FR-7）：挂在鉴权 + 只读拒写之后（context 已有 operator、被拒写请求不进入兜底）。
		// 对尚无专项审计的写端点补记一条，命中覆盖集合的端点跳过避免双记；detail 不含请求体，落库失败只 WARN 不阻断。
		r.Use(auditWriteMiddleware(audit))
		// 登出：仅记审计（令牌无状态、服务端无会话可吊销），故挂在鉴权中间件内以取认证身份
		r.Post("/auth/logout", h.Auth.Logout)
		r.Get("/namespaces", h.Namespace.List)
		r.Post("/namespaces", h.Namespace.Create)
		// 环境改名 / 删除（FR-53）：写方法，readonly 角色经 readonlyWriteGuard 403；删除带在用数据守卫
		r.Put("/namespaces/{code}", h.Namespace.Update)
		r.Delete("/namespaces/{code}", h.Namespace.Delete)

		// 配置下发三组 legacy 能力（FR-284）：配置中心 / 文件树托管 / 覆盖集。
		// 开关关闭时整组不注册，请求落 SPA 回退 / 404（不是 403——403 会暴露这里曾有东西）。
		// 内容与开关引入前逐字相同，故开启状态下行为与现状一致。
		if configDelivery {
			registerV1ConfigDeliveryRoutes(r, h)
		} else if configDeliveryReadOnly {
			// FR-285 只读网关：关闭态保留 GET（审计追溯），所有 POST/PUT/DELETE 依旧 404。
			registerV1ConfigDeliveryReadOnlyRoutes(r, h)
		}

		// 配置下发数据导出（FR-285，spec §9.1）：**独立于业务路由**，不随配置下发开关消失——
		// 它正是「关闭后把历史搬去 JM」的主要通道，若也随开关关闭就失去了存在意义。
		// 单条 POST，全局仅此一处；不由 registerV1ConfigDeliveryRoutes 承载。
		if h.ConfigDeliveryExport != nil {
			r.Post("/export/config-delivery", h.ConfigDeliveryExport.Export)
		}

		// 实例与健康
		r.Get("/instances", h.Instance.List)
		// 主动下线标记列表（FR-49）：静态路由置于 {serverId} 前以免被通配吞掉
		r.Get("/instances/offline", h.Instance.ListOffline)
		r.Get("/instances/{serverId}", h.Instance.Get)
		// per-server 有效配置变更时间线（FR-80）：该服覆盖链各 config 项发布历史按时间倒序，只读
		r.Get("/instances/{serverId}/config-timeline", h.Instance.ConfigTimeline)
		// 主动下线（FR-49）：落 DB 拒绝态 + 移出可用集；DELETE 取消下线。二者为写方法，readonly 密钥经 readonlyWriteGuard 403
		r.Post("/instances/{serverId}/offline", h.Instance.Offline)
		r.Delete("/instances/{serverId}/offline", h.Instance.Online)
		// 取 agent 脱敏日志与受限文件浏览均按 content.read 直执；service 在正文返回前写元数据审计。
		r.Post("/instances/{serverId}/logs", h.AgentLog.Request)
		r.Get("/instances/{serverId}/logs", h.AgentLog.Get)
		r.Post("/instances/{serverId}/logs/grants/{grantId}/consume", h.AgentLog.ConsumeApproved)
		// 强制重同步仍需审批（FR-91）。
		r.Post("/instances/{serverId}/resync", h.Command.Resync)
		r.Get("/instances/{serverId}/browse", h.Browse.Browse)
		r.Post("/instances/{serverId}/browse", h.Browse.Request)
		r.Post("/instances/{serverId}/browse/grants/{grantId}/consume", h.Browse.ConsumeApproved)
		// 在线实例反向抓取·受管任务（FR-58，重定义旧一次性端点，见 ADR-0037）：建扫描任务 + 下发 scan 命令（写，readonly 403）
		r.Post("/instances/{serverId}/reverse-fetch", h.ReverseFetchTask.CreateScanTask)
		// 受管任务台 / 审核台（FR-58）：查 / 列任务（读）+ 提交选定集 / 取消（写，readonly 403）
		r.Get("/reverse-fetch/tasks", h.ReverseFetchTask.ListTasks)
		r.Get("/reverse-fetch/tasks/{id}", h.ReverseFetchTask.GetTask)
		r.Post("/reverse-fetch/tasks/{id}/submit", h.ReverseFetchTask.SubmitTask)
		r.Post("/reverse-fetch/tasks/{id}/cancel", h.ReverseFetchTask.CancelTask)
		// 冲突 diff 审核（FR-59）：冲突清单 / 逐文件 diff（读）+ resolve 落库（写，readonly 403）
		r.Get("/reverse-fetch/tasks/{id}/conflicts", h.ReverseFetchTask.ListConflicts)
		r.Get("/reverse-fetch/tasks/{id}/conflicts/diff", h.ReverseFetchTask.ConflictDiff)
		r.Post("/reverse-fetch/tasks/{id}/conflicts/grants/{grantId}/consume", h.ReverseFetchTask.ConsumeApprovedConflictDiff)
		r.Post("/reverse-fetch/tasks/{id}/resolve", h.ReverseFetchTask.Resolve)
		// 持久忽略规则（FR-59）：列规则（读）+ 建 / 删（写，readonly 403）
		r.Get("/reverse-fetch/ignore-rules", h.ReverseFetchRule.List)
		r.Post("/reverse-fetch/ignore-rules", h.ReverseFetchRule.Create)
		r.Delete("/reverse-fetch/ignore-rules/{id}", h.ReverseFetchRule.Delete)
		// 按需拓印回写（FR-46）：触发与确认均只创建审批申请，worker 才下发命令或落库。
		r.Post("/instances/{serverId}/imprint", h.Command.Imprint)
		r.Get("/imprints/{commandId}", h.Command.ImprintStatus)
		r.Get("/imprints/{commandId}/diff", h.Command.ImprintDiff)
		r.Post("/imprints/{commandId}/diff/grants/{grantId}/consume", h.Command.ConsumeApprovedImprint)
		r.Post("/imprints/{commandId}/confirm", h.Command.ConfirmImprint)

		// 多级灰度文件同步中心（FR-129/FR-131）：任务真源 + 目标规划 + 控制动作 + 管理台 SSE。
		r.Get("/file-sync/tasks", h.FileSync.List)
		r.Post("/file-sync/tasks", h.FileSync.Create)
		r.Get("/file-sync/tasks/{id}", h.FileSync.Get)
		r.Post("/file-sync/tasks/{id}/plan", h.FileSync.Plan)
		r.Post("/file-sync/tasks/{id}/start", h.FileSync.Start)
		r.Post("/file-sync/tasks/{id}/pause", h.FileSync.Pause)
		r.Post("/file-sync/tasks/{id}/resume", h.FileSync.Resume)
		r.Post("/file-sync/tasks/{id}/terminate", h.FileSync.Terminate)
		r.Get("/file-sync/tasks/{id}/events", h.FileSync.Events)

		// 集群拓扑（FR-37）：bc→bukkit 真实连线 + 大区/zone 分组，读内存注册表快照
		r.Get("/topology", h.Topology.Topology)

		// 健康告警站内信（FR-28）
		r.Get("/alerts", h.Alert.List)
		// 告警历史 / 事件信息流（FR-89，见 ADR-0041）：持久化的告警事件按类型/级别/环境/时间过滤分页查询
		r.Get("/alert-events", h.AlertEvent.List)
		// 告警事件处理工作流（FR-157，见 ADR-0064）：确认 / 标记已处理（写方法，readonly 经 readonlyWriteGuard 403）；
		// service 内在事务中更新 status/handledBy/handledAt/handleNote 并写专项审计（含操作者 / 事件 id / 动作 / 原因）。
		r.Post("/alert-events/{id}/handle", h.AlertEvent.Handle)
		// 告警按筛选批量处理（FR-229）：对当前筛选命中的全部 open 条目一条 UPDATE + 一条批量审计。
		r.Post("/alert-events/handle", h.AlertEvent.HandleBatch)
		// 告警详情聚合（FR-230）：内嵌该服近期状态（健康真源）+ 该服告警时间线（alert_event）。
		r.Get("/alert-events/{id}/context", h.AlertEvent.Context)
		// 告警人工分级覆盖（FR-231）：升降级别 + 落审计。
		r.Post("/alert-events/{id}/level", h.AlertEvent.OverrideLevel)

		// zone 分配：列表 / 汇总为只读端点，保留（读退役表 zone_assignment，生产恒空，仅历史回显）；
		// 两个写端点已迁移，恒回 410 并引导改用 v2 分配 / 换区流程（归属唯一真源 = server.zone_id，
		// 见 handler.ZoneHandler.Assign / Unassign）。保留路由而非删除，让旧客户端拿到明确的迁移指引。
		r.Get("/zones/assignments", h.Zone.ListAssignments)
		r.Put("/zones/assignments", h.Zone.Assign)
		r.Delete("/zones/assignments", h.Zone.Unassign)
		// 小区默认入口只读列表（FR-48）：真源为 v2 server.is_default_entry（ADR-0067）。
		// v1 写端点已移除（从未有 UI 调用者、写的表无人消费即静默失效陷阱）；写走 v2 分配 / toggle 端点。
		r.Get("/zones/default-entry", h.Zone.ListDefaultEntries)
		r.Get("/zones", h.Zone.Summary)

		// 流量调度（FR-10）：落位建议（query-only）+ drain 标记，控制面只给决策不执行玩家连接（ADR-0017）
		r.Get("/scheduling/placement", h.Scheduling.Placement)
		r.Get("/scheduling/drains", h.Scheduling.ListDrains)
		r.Put("/scheduling/drains", h.Scheduling.Drain)
		r.Delete("/scheduling/drains", h.Scheduling.Undrain)

		// 审计
		r.Get("/audits", h.Audit.List)
		// 审计活动聚合（FR-73）：窗口内计数 / 成功率 / 按动作分布 / 每日趋势；静态路由置于 /audits 之后
		r.Get("/audits/analytics", h.Audit.Analytics)
		// 审计导出（FR-84）：复用 List 过滤（含 detailKeyword），按 format=csv|json 流式全量导出
		r.Get("/audits/export", h.Audit.Export)

		// 管理面 API 密钥（FR-42，见 ADR-0026）：只读角色 + 运行时创建/吊销/重置
		// 创建/吊销/重置为写方法，readonly 角色经 readonlyWriteGuard 一律 403
		r.Get("/api-keys", h.APIKey.List)
		r.Post("/api-keys", h.APIKey.Create)
		r.Delete("/api-keys/{id}", h.APIKey.Revoke)
		r.Post("/api-keys/{id}/reset", h.APIKey.Reset)

		// 负载指标看板（FR-32，见 ADR-0023）：当前快照聚合 + 历史趋势；仅负载数字、不含名单
		if h.Metric != nil {
			r.Get("/metrics/summary", h.Metric.Summary)
			r.Get("/metrics/trend", h.Metric.Trend)
		}

		// 控制面自身状态页眉（FR-33）：版本/运行时长/DB 连通/在线实例数/采样器状态 + Go 运行时资源
		r.Get("/system/status", h.System.Status)

		// 控制面自观测页（FR-82）：DB 连接池/长轮询挂起/注册表规模/命令队列深度，只读、控制面进程内部运行态
		r.Get("/system/observability", h.Observability.Observability)

		// 命令观测 / 审查（FR-104，增强 FR-17/FR-82）：观测控制面↔agent 控制命令的双向生命周期。
		// 只读 GET（full/readonly 皆可见，无需 readonlyWriteGuard，但仍走鉴权链）：
		// 列表（按 namespace/serverId/type/status/时间过滤 + 分页）+ 聚合（计数 + 趋势）。
		r.Get("/commands", h.CommandObserve.List)
		// 静态子路由置于 /commands 之后（无 {id} 通配冲突，此处仅为可读性分组）
		r.Get("/commands/analytics", h.CommandObserve.Analytics)

		// 控制面在线更新（FR-99，见 ADR-0044）：检查（只读、服务端缓存 + ?force 刷新）/ 状态（读内存进度）/ 触发应用。
		// POST 为写方法，readonly 经 readonlyWriteGuard 403，审计复用 system.update-apply（已登记 FR-72 覆盖集）。
		// 与其它写端点一致无条件注册（handler 仅请求期解引用，构造期不调用）。
		r.Get("/system/update-check", h.Update.Check)
		r.Get("/system/update", h.Update.Status)
		// 代理连通测试（FR-124，只读诊断）：用已配 update.proxy-url 试连 GitHub，回 {ok, message?}。
		r.Get("/system/proxy-test", h.Update.ProxyTest)
		r.Post("/system/update", h.Update.Apply)
		// 取消进行中的更新下载（FR-125）：写方法，readonly 经 readonlyWriteGuard 403，核心于下载中断时审计 system.update-cancel。
		r.Post("/system/update/cancel", h.Update.Cancel)
		// 手动回滚到上一版本（FR-120）：写方法，readonly 经 readonlyWriteGuard 403，审计 system.update-rollback（已登记 FR-72 覆盖集）。
		r.Post("/system/rollback", h.Update.Rollback)

		// 运维设置 store（FR-61，见 ADR-0038）：列全部热改项（读）+ 改单项（写，readonly 403，入审计）。
		// 与其它写端点一致无条件注册（handler 仅请求期解引用），PUT 已登记 FR-72 覆盖集。
		r.Get("/settings", h.Settings.List)
		r.Put("/settings/{key}", h.Settings.Update)

		// 配置操作级撤回子系统（FR-116，见 ADR-0051）：列可逆操作账目（读，供工作台操作日志）+
		// 撤回单条（写，幂等）。撤回有写副作用（回滚版本指针 / 软删受管项 + 唤醒重推 + 入审计），
		// 故显式挂 requireFullRole 挡 readonly（403）；撤回已在 service 内记 config.undo-* 专项审计（兜底审计中间件只覆盖写方法，无双记）。
		if h.ReversibleOp != nil {
			r.Get("/reversible-operations", h.ReversibleOp.List)
			r.With(requireFullRole).Post("/reversible-operations/{id}/undo", h.ReversibleOp.Undo)
		}
	})

	// 运行时诊断（pprof）：注册在 NotFound 之前，且自带管理面鉴权 + full 角色守卫，
	// 避免重演「请求落到 SPA 回退、拿到 200 + index.html 被误当成转储」的取证失灵。
	registerDebugRoutes(r, authn, apiKeys)

	if err := ValidateAdminRouteCoverage(r); err != nil {
		panic(err)
	}

	// 非 API、非静态文件的路径交给内嵌前端（含 SPA history 回退）。
	// API 前缀（/admin/、/beacon/）下的未匹配路径**不得**落 SPA：后者回 200 + index.html，
	// API 调用方会把 HTML 当成功响应解析（配置下发关闭后未注册的写端点正是经这里暴露过该缺陷，
	// FR-284/285 spec 要求的是 404 语义）。对 API 前缀一律回真正的 404 JSON。
	r.NotFound(apiAwareNotFound(h.Web))
	// 关闭态只读网关的方法不匹配必须回 404 而不是 chi 默认的 405（FR-285，spec §9.3）。
	// 详见 readOnlyGatewayMethodNotAllowed 的说明——这是本改动里最容易被忽略的一处语义细节。
	if configDeliveryReadOnly {
		r.MethodNotAllowed(readOnlyGatewayMethodNotAllowed(apiAwareNotFound(h.Web)))
	}
	return r
}

// apiAwareNotFound 包装 SPA 回退：API 前缀路径回 404 JSON，其余维持 SPA history 回退。
//
// 为什么按前缀而不是按 Accept 头区分：浏览器导航与 API 客户端都可能带任意 Accept，
// 而路径前缀是本服务路由结构的稳定事实（/admin/v1、/admin/v2、/beacon/ 全是 API），
// 按前缀判定没有误判面。段边界匹配防止误吞 /administrator 这类非 API 路径。
func apiAwareNotFound(web http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r.URL.Path) {
			render.WriteError(w, r, apperr.ErrNotFound)
			return
		}
		web.ServeHTTP(w, r)
	}
}

// isAPIPath 判定路径是否落在本服务的 API 前缀内（段边界匹配）。
func isAPIPath(path string) bool {
	for _, prefix := range []string{"/admin/", "/beacon/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	// 无前缀的精确 API 根（当前不存在，防御未来注册 /admin 裸根）
	return path == "/admin" || path == "/beacon"
}

// configDeliveryReadOnlyPathPrefixes 是关闭态只读网关覆盖的路径前缀（FR-285）。
//
// 与 registerV1/V2ConfigDeliveryReadOnlyRoutes 注册的路径同源：那边决定「哪些 GET 存在」，
// 这里决定「哪些路径上的方法不匹配应回 404」。两处必须一起改，故紧邻放置并互相引用。
var configDeliveryReadOnlyPathPrefixes = []string{
	"/admin/v1/configs",
	"/admin/v1/files",
	"/admin/v1/override-sets",
	"/admin/v2/config-files",
	"/admin/v2/config-versions",
	"/admin/v2/assets",
	"/admin/v2/change-orders",
}

// readOnlyGatewayMethodNotAllowed 构造关闭态的方法不匹配处理器（FR-285，spec §9.3）。
//
// 为什么需要它：chi 在「路径存在但方法不匹配」时回 405 并带 Allow 头。关闭态下我们只注册了
// GET，于是 `POST /admin/v1/configs` 会得到 **405 + `Allow: GET`**——这比 403 更露骨地告诉
// 调用方「这个资源存在，而且你会写它，只是现在不让」。spec §5.1 / §9.3 要求的是 **404**：
// 关闭的能力应当与从未实现过一样。
//
// 判定必须**限定在这些前缀内**：其它路径上的 405 是真实且有意义的语义
// （例如 MCP 端点只接受 POST，GET /admin/v2/mcp 回 405 是协议要求，且有测试钉着）。
// 全局改 405 → 404 会把这些行为一并破坏。
//
// 非本前缀的写方法请求（即 `Allow` 里没有调用方所用方法的路径）一律转交 SPA 回退，
// 与「路由根本没注册」时的观感完全一致。
func readOnlyGatewayMethodNotAllowed(notFound http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isWriteMethod(r.Method) && matchesConfigDeliveryReadOnlyPath(r.URL.Path) {
			// 刻意不写 Allow 头：它由 chi 提前写入，继续保留就等于把 405 的信息泄露成 404 的壳。
			w.Header().Del("Allow")
			notFound.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// matchesConfigDeliveryReadOnlyPath 判断路径是否落在只读网关前缀内（按段边界匹配）。
//
// 按段边界而不是裸前缀：`/admin/v1/files` 不能把 `/admin/v1/file-sync/tasks` 一起吞掉——
// 后者有真实写端点、且**不属于**配置下发能力（文件搬运与配置真源是两回事）。
func matchesConfigDeliveryReadOnlyPath(path string) bool {
	for _, prefix := range configDeliveryReadOnlyPathPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// agentRegisterSuccessorPath 是 FR-233 更名后的规范路径，供旧路径的 Link 响应头指向后继版本。
const agentRegisterSuccessorPath = "/beacon/v1/agent/data-plane/attach"

// deprecatedAgentRegister 把 v1 注册 handler 包成兼容别名（FR-233，见 ADR-0084）：
// 旧路径 /beacon/v1/agent/register 与规范路径 /beacon/v1/agent/data-plane/attach 共用同一个 handler，
// 运行时行为逐字不变，只在旧路径的响应上追加两个声明性响应头：
//   - Deprecation: true —— 告知调用方该路径已废弃；
//   - Link: <规范路径>; rel="successor-version" —— 指向后继版本路径。
//
// 头必须在包装层设置而非 handler 内：handler 同时服务新路径，写进 handler 会让新路径也带上废弃声明。
// 旧客户端忽略未知响应头即可，故该变更为非破坏性（ADR-0084「约束与迁移」）。
func deprecatedAgentRegister(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Deprecation", "true")
		w.Header().Set("Link", "<"+agentRegisterSuccessorPath+`>; rel="successor-version"`)
		next(w, r)
	}
}

// registerV1ConfigDeliveryRoutes 注册管理面 v1 的配置下发三组 legacy 端点（FR-284）：
// 配置中心（/configs*）/ 文件树托管（/files*）/ 覆盖集（/override-sets*）。
//
// 只有配置下发开关开启时才被调用（见 NewRouter 的 if configDelivery）。内容与开关引入前逐字相同，
// 只是整体搬进本函数，故开启状态下行为与现状完全一致；关闭时这三组**根本不注册**，
// 请求落 SPA 回退 / 404 —— 刻意不回 403，因为 403 会暴露「这里曾有东西」。
//
// 注意不包含（它们与配置下发是两回事）：
//   - /instances/{serverId}/config-timeline：实例维度的配置变更时间线，属「历史追溯」只读视图；
//     按 spec §9.3 的取向保留可查（关闭写路径、保留审计追溯能力）。
//   - /reverse-fetch/*、/file-sync/*、/imprints/*：文件搬运与反向抓取，不产出配置真源。
func registerV1ConfigDeliveryRoutes(r chi.Router, h Handlers) {
	// 配置中心
	r.Get("/configs", h.Config.List)
	r.Post("/configs", h.Config.Create)
	// 有效配置只读预览（FR-22）：chi 静态路由优先于 {id} 通配（与注册顺序无关），此处置前仅为可读性
	r.Get("/configs/effective", h.Config.Effective)
	// 配置灰度 / Beta 列活跃灰度（FR-9，静态路由，与 effective 同理优先于 {id}）
	r.Get("/configs/gray", h.Config.ListGray)
	// 发布影响面预览（FR-79）：按 scope + zone_assignment + 注册表算受影响在线子服集合（静态路由置于 {id} 前）
	r.Get("/configs/impact", h.Config.Impact)
	// 批量删除 / 禁用 / 启用（FR-74，一事务原子）：静态路由置于 {id} 前以免被通配吞掉
	r.Post("/configs/batch", h.Config.Batch)
	r.Get("/configs/{id}", h.Config.Get)
	r.Post("/configs/{id}/plaintext/approval-requests", h.Config.RequestSensitivePlaintextApproval)
	r.Post("/configs/{id}/plaintext/grants/{grantId}/consume", h.Config.ConsumeSensitivePlaintextGrant)
	r.Put("/configs/{id}", h.Config.Publish)
	r.Delete("/configs/{id}", h.Config.Delete)
	r.Get("/configs/{id}/revisions", h.Config.ListRevisions)
	r.Get("/configs/{id}/revisions/{version}", h.Config.GetRevision)
	r.Post("/configs/{id}/rollback", h.Config.Rollback)
	r.Get("/configs/{id}/diff", h.Config.Diff)
	// 配置灰度 / Beta（FR-9）：发布灰度 / 晋升 / 中止（见 ADR-0021）
	r.Post("/configs/{id}/gray", h.Config.PublishGray)
	r.Post("/configs/{id}/gray/promote", h.Config.PromoteGray)
	r.Delete("/configs/{id}/gray", h.Config.AbortGray)

	// 文件树托管（通道B）
	r.Get("/files", h.File.List)
	r.Post("/files", h.File.Create)
	// 有效文件树只读预览（FR-45）：逐文件合并结果 + 逐键来源，静态路由置于 {id} 前以免被通配吞掉
	r.Get("/files/effective", h.File.Effective)
	// 配置导入（FR-38）：把一份目录批量上传到某组（multipart，静态路由置于 {id} 前以免被通配吞掉）
	r.Post("/files/import", h.File.Import)
	// 批量删除 / 禁用 / 启用（FR-74，一事务原子）：静态路由置于 {id} 前以免被通配吞掉
	r.Post("/files/batch", h.File.Batch)
	r.Get("/files/{id}", h.File.Get)
	r.Put("/files/{id}", h.File.Publish)
	r.Delete("/files/{id}", h.File.Delete)
	r.Get("/files/{id}/revisions", h.File.ListRevisions)
	r.Get("/files/{id}/revisions/{version}", h.File.GetRevision)
	r.Post("/files/{id}/rollback", h.File.Rollback)

	// 三方插件文件覆盖兼容：覆盖集 CRUD/发布/历史/回滚 + 发布前 dry-run 只读预览（FR-15）
	r.Get("/override-sets", h.OverrideSet.List)
	r.Post("/override-sets", h.OverrideSet.Create)
	r.Get("/override-sets/{id}", h.OverrideSet.Get)
	r.Put("/override-sets/{id}", h.OverrideSet.Publish)
	r.Delete("/override-sets/{id}", h.OverrideSet.Delete)
	r.Get("/override-sets/{id}/revisions", h.OverrideSet.ListRevisions)
	r.Post("/override-sets/{id}/rollback", h.OverrideSet.Rollback)
	r.Get("/override-sets/{id}/dry-run", h.OverrideSet.DryRun)
}

// registerV2ConfigDeliveryAdminRoutes 注册配置下发四组能力的管理面端点（FR-284 收敛后的唯一挂载点）。
//
// 只有配置下发开关开启时才被调用（见 NewRouter 的 if configDelivery）；关闭时四条都不注册，
// 请求落 SPA 回退 / 404 —— 刻意不回 403，因为 403 会暴露「这里曾有东西」。
//
// 内容与 FR-284 之前的无条件注册**逐字相同**，只是整体搬进本函数，故开启状态下行为与现状完全一致：
//   - 配置中心 V2（FR-160/161）
//   - 文件资产索引 + 内容预览 / diff / 敏感规则（FR-163/164）
//   - 交付编排变更单（FR-162 及后续 M3 / FR-167 / FR-270 / FR-271）
//
// 各子组仍保留自己的 nil 守卫（registerV2AssetsAdminRoutes / registerV2DeliveryAdminRoutes 内部），
// 因为它们在测试装配里可能未注入；config-center 与 asset 的 handler 在 main.go 恒构造，故直接注册。
func registerV2ConfigDeliveryAdminRoutes(r chi.Router, h Handlers) {
	// 配置中心 V2：文件 CRUD / 回收站 / 五层作用域版本链 / 有效解析 / diff / 校验。
	// 写端点专项审计由 ConfigCenterService 在事务内自记并登记 coveredWriteRoutes；
	// validate 为只读校验（POST 方法），按 spec §4.4 刻意不落库不审计，登记覆盖集使兜底跳过。
	// 静态 /config-files/trash 置于 {id} 前（chi 静态路由本就优先，此处仅为可读性）。
	r.Get("/config-files/trash", h.V2ConfigCenter.Trash)
	r.Get("/config-files", h.V2ConfigCenter.List)
	r.Post("/config-files", h.V2ConfigCenter.Create)
	r.Get("/config-files/{id}", h.V2ConfigCenter.Get)
	r.Patch("/config-files/{id}", h.V2ConfigCenter.Patch)
	r.Delete("/config-files/{id}", h.V2ConfigCenter.Delete)
	r.Post("/config-files/{id}/restore", h.V2ConfigCenter.Restore)
	r.Post("/config-files/{id}/purge", h.V2ConfigCenter.Purge)
	r.Get("/config-files/{id}/scopes", h.V2ConfigCenter.Scopes)
	r.Delete("/config-files/{id}/scopes/{scopeLevel}/{scopeRefId}", h.V2ConfigCenter.RemoveScope)
	r.Get("/config-files/{id}/versions", h.V2ConfigCenter.ListVersions)
	r.Post("/config-files/{id}/versions", h.V2ConfigCenter.SaveVersion)
	r.Post("/config-files/{id}/validate", h.V2ConfigCenter.Validate)
	r.Get("/config-files/{id}/effective", h.V2ConfigCenter.Effective)
	r.Get("/config-files/{id}/diff", h.V2ConfigCenter.Diff)
	r.Get("/config-versions/{versionId}", h.V2ConfigCenter.GetVersion)
	r.Post("/config-versions/{versionId}/rollback", h.V2ConfigCenter.Rollback)

	// 文件资产索引管理面（FR-163，见 §5.2）：搜索 / 每服概要 / 跨服比对（只读 GET）+ 批量重扫下发（POST 写）。
	// rescan 为写方法，readonly 经 readonlyWriteGuard 403；其 asset.rescan 专项审计由 AssetService 在事务内自记，
	// 已登记 coveredWriteRoutes 使兜底审计跳过、避免双记。
	registerV2AssetsAdminRoutes(r, h)
	// 文件资产内容预览 / diff / 敏感规则（FR-164，见 spec §5.2）：控制面不存文件内容，preview/diff 经命令
	// 下发向 agent 现取。preview/diff 为 POST（有建命令 / 唤醒 agent 写副作用），按 content.read 直执、
	// 凭 management.read 能力判定（readonly 具该能力即放行），service 内在成功读取后自记
	// asset.preview / asset.diff 专项审计（先审计后返回，detail 绝不含文件内容）。
	// 敏感规则读写底层设置项 assets.sensitive-path-patterns（/settings 不重复暴露），PUT 自记 asset.sensitive_rule_update。
	// 三个写端点登记 coveredWriteRoutes 使兜底审计跳过、避免双记。
	r.Post("/assets/preview/approval-requests", h.Asset.RequestPreviewApproval)
	r.Post("/assets/preview/grants/{grantId}/consume", h.Asset.ConsumePreviewGrant)
	r.Post("/assets/pair-read/approval-requests", h.Asset.RequestPairReadApproval)
	r.Post("/assets/pair-read/grants/{grantId}/consume", h.Asset.ConsumePairReadGrant)
	r.Post("/assets/preview", h.Asset.Preview)
	r.Post("/assets/diff", h.Asset.Diff)
	r.Get("/assets/sensitive-rules", h.Asset.GetSensitiveRules)
	r.Put("/assets/sensitive-rules", h.Asset.PutSensitiveRules)

	// 交付编排 V2 变更单（FR-162，spec §5.1；M1：组单 / 差异扫描 / 影响预览 / 审批链路 + 读端点）。
	// 写端点专项审计由 Delivery 两服务在事务内自记（delivery.order.*）并登记 coveredWriteRoutes。
	registerV2DeliveryAdminRoutes(r, h)
}

// registerV1ConfigDeliveryReadOnlyRoutes 注册管理面 v1 的**关闭态只读网关**（FR-285，spec §9.3）。
//
// 只在 `features.config-delivery.enabled=false` 且 `read-only-gateway=true` 时调用（见 NewRouter）。
// 与 registerV1ConfigDeliveryRoutes 的区别只有一条：**这里只注册 GET**。
//
// 为什么保留只读：审计追溯（spec §9.3 原文）——半年后查「这个配置当时是谁改的」仍要能查。
// 而写路径必须彻底消失，所以这里逐条列 GET 而不是「注册全组再拦写方法」：
// 后者依赖中间件的判定正确性，一旦哪天加了新的写方法或调整了 isWriteMethod，就会漏掉一条。
// 逐条列 GET 的代价是维护两份路径清单，收益是「只读」成为**结构事实**而非运行时约定。
//
// 刻意**不含**：
//   - `GET /admin/v1/instances/{serverId}/config-timeline`：它本来就不在配置下发组内（属历史追溯只读视图），
//     由外层无条件注册，无需在此重复。
//   - 任何触发命令下发 / 唤醒 agent 的端点（如 reverse-fetch 的 GET）：它们有真实写副作用。
func registerV1ConfigDeliveryReadOnlyRoutes(r chi.Router, h Handlers) {
	// 配置中心（含历史版本与 diff：正是追溯要看的）
	r.Get("/configs", h.Config.List)
	r.Get("/configs/effective", h.Config.Effective)
	r.Get("/configs/gray", h.Config.ListGray)
	r.Get("/configs/impact", h.Config.Impact)
	r.Get("/configs/{id}", h.Config.Get)
	r.Get("/configs/{id}/revisions", h.Config.ListRevisions)
	r.Get("/configs/{id}/revisions/{version}", h.Config.GetRevision)
	r.Get("/configs/{id}/diff", h.Config.Diff)

	// 文件树托管
	r.Get("/files", h.File.List)
	r.Get("/files/effective", h.File.Effective)
	r.Get("/files/{id}", h.File.Get)
	r.Get("/files/{id}/revisions", h.File.ListRevisions)
	r.Get("/files/{id}/revisions/{version}", h.File.GetRevision)

	// 覆盖集（dry-run 是纯预览、无落盘无命令，属只读）
	r.Get("/override-sets", h.OverrideSet.List)
	r.Get("/override-sets/{id}", h.OverrideSet.Get)
	r.Get("/override-sets/{id}/revisions", h.OverrideSet.ListRevisions)
	r.Get("/override-sets/{id}/dry-run", h.OverrideSet.DryRun)
}

// registerV2ConfigDeliveryReadOnlyRoutes 注册管理面 v2 的关闭态只读网关（FR-285，spec §9.3）。
//
// 与 registerV2ConfigDeliveryAdminRoutes 的关系同 v1：只挑 GET，且**必须**逐条挑——
// 该组里存在「GET 但有写副作用」的端点（`/change-orders/{id}/items/{itemId}/file-diff`
// 会建 asset-read 命令并唤醒 agent），一律不在此注册。
func registerV2ConfigDeliveryReadOnlyRoutes(r chi.Router, h Handlers) {
	// 配置中心 V2：文件 / 回收站 / 作用域 / 版本链 / 有效解析 / diff。
	// 注意差集：trash 是回收站列表（只读），removeScope 是 DELETE 不在网关内。
	r.Get("/config-files/trash", h.V2ConfigCenter.Trash)
	r.Get("/config-files", h.V2ConfigCenter.List)
	r.Get("/config-files/{id}", h.V2ConfigCenter.Get)
	r.Get("/config-files/{id}/scopes", h.V2ConfigCenter.Scopes)
	r.Get("/config-files/{id}/versions", h.V2ConfigCenter.ListVersions)
	r.Get("/config-files/{id}/effective", h.V2ConfigCenter.Effective)
	r.Get("/config-files/{id}/diff", h.V2ConfigCenter.Diff)
	r.Get("/config-versions/{versionId}", h.V2ConfigCenter.GetVersion)

	// 文件资产索引（只读搜索 / 扫描概要 / 跨服比对）；rescan 是 POST，不在网关内。
	registerV2AssetsAdminReadOnlyRoutes(r, h)

	// 交付变更单只读面：单据 / 影响预览 / 目标 / 观察窗 / 事件 / 回滚记录 / 已交付版本。
	// 刻意不含 file-diff（GET 但有写副作用）与全部动作端点（submit / approve / rollback / ...）。
	registerV2DeliveryAdminReadOnlyRoutes(r, h)

	// 敏感规则读取（读的是「哪些路径算敏感」这一策略事实，不含任何文件内容）。
	r.Get("/assets/sensitive-rules", h.Asset.GetSensitiveRules)
}

// registerV2AssetsAdminReadOnlyRoutes 注册文件资产索引的只读子集（FR-285）；V2Assets 未装配则跳过。
func registerV2AssetsAdminReadOnlyRoutes(r chi.Router, h Handlers) {
	if h.V2Assets == nil {
		return
	}
	r.Get("/assets", h.V2Assets.Search)
	r.Get("/assets/scan-status", h.V2Assets.ScanStatus)
	r.Get("/assets/compare", h.V2Assets.Compare)
}

// registerV2DeliveryAdminReadOnlyRoutes 注册交付变更单的只读子集（FR-285）；Delivery 未装配则跳过。
func registerV2DeliveryAdminReadOnlyRoutes(r chi.Router, h Handlers) {
	if h.Delivery == nil {
		return
	}
	r.Get("/change-orders", h.Delivery.List)
	// 静态 delivered-versions 置于 {id} 前（chi 静态路由本就优先，此处仅为可读性）
	r.Get("/change-orders/delivered-versions", h.Delivery.DeliveredVersions)
	r.Get("/change-orders/{id}", h.Delivery.Get)
	r.Get("/change-orders/{id}/impact", h.Delivery.Impact)
	r.Get("/change-orders/{id}/targets", h.Delivery.Targets)
	r.Get("/change-orders/{id}/observe", h.Delivery.Observe)
	r.Get("/change-orders/{id}/events", h.Delivery.Events)
	r.Get("/change-orders/{id}/rollback-records", h.Delivery.RollbackRecords)
}

// registerV2RosterAgentRoutes 注册玩家名册读端点（GET /beacon/v2/agent/player-roster，见 ADR-0063 决策 4）：
// 与 /schedule/candidates 等 agent 数据面端点同挂 token↔namespace + identity 鉴权中间件（未确认 403），
// 归属 namespace 一律以注入的权威身份为准、不读请求参数；名册读取全在内存名册内完成、绝不碰 DB。
// V2Roster 未装配则跳过；抽成独立函数（内部 nil 守卫）使 /beacon/v2/agent 组不因内联 if 累加触发 nestif。
//
// authn 显式作参数（生产传 h.V2，本组已在 h.V2 != nil 之下）：路由测试据此注入桩身份，
// 装配与生产完全同一条链路（真实路径 + 真实中间件 + 真实 handler），无需起 DB。
func registerV2RosterAgentRoutes(r chi.Router, h Handlers, authn AgentV2ReportAuthenticator) {
	if h.V2Roster == nil {
		return
	}
	r.With(agentV2ReportMiddleware(authn)).Get("/player-roster", h.V2Roster.PlayerRoster)
}

// registerV2AssetsAgentRoutes 注册文件资产 agent 面清单上报（FR-163，见 §5.1）；V2Assets 未装配则跳过。
// 抽成独立函数使 /beacon/v2/agent 组不因内联 if 累加触发 nestif；挂 v2 上报鉴权中间件（未确认 403）。
func registerV2AssetsAgentRoutes(r chi.Router, h Handlers) {
	if h.V2Assets == nil {
		return
	}
	r.With(agentV2ReportMiddleware(h.V2)).Post("/assets/manifest", h.V2Assets.Manifest)
}

// registerV2ConfigDeliveryAgentRoutes 注册配置下发能力的 v2 agent 数据面端点（FR-284）。
//
// 只在总开关开启时才被调用（调用处传 configDelivery）。关闭时这四条端点根本不注册——
// 让「这台控制面没有配置下发能力」成为 agent 可直接观测到的事实（404），
// 而不是一个会持续重试失败的模糊状态。
//
// 抽成函数的原因见调用处注释：内联三条 if 会让 /beacon/v2/agent 组多一层嵌套（触发 nestif 门禁），
// 也会让「哪些端点属于配置下发」散落在文件不同位置。
func registerV2ConfigDeliveryAgentRoutes(r chi.Router, h Handlers, enabled bool) {
	if !enabled {
		return
	}
	registerV2AssetsAgentRoutes(r, h)
	// 文件资产内容回传（FR-164，见 spec §5.1）：agent 读单文本文件回传供预览 / diff；
	// 与采集面同挂 token↔namespace + identity 鉴权中间件（未确认 403），归属以注入的权威身份为准；
	// 内容转存内存中继唤醒等待的 admin，**绝不落库**。
	r.With(agentV2ReportMiddleware(h.V2)).Post("/assets/content", h.Asset.ReceiveContent)
	// P9 M2 挂载点：交付数据面 agent 面清单拉取 / 阶段回执（FR-165，spec §5.2）：同挂鉴权中间件。
	registerV2DeliveryAgentRoutes(r, h)
}

// registerV2AssetsAdminRoutes 注册文件资产管理面端点（FR-163，见 §5.2）；V2Assets 未装配则跳过。
// 搜索 / 概要 / 比对为只读 GET；rescan 为写方法（readonly 经 readonlyWriteGuard 403，自审计已登记 coveredWriteRoutes）。
func registerV2AssetsAdminRoutes(r chi.Router, h Handlers) {
	if h.V2Assets == nil {
		return
	}
	r.Get("/assets", h.V2Assets.Search)
	r.Get("/assets/scan-status", h.V2Assets.ScanStatus)
	r.Get("/assets/compare", h.V2Assets.Compare)
	r.Post("/assets/rescan", h.V2Assets.Rescan)
}

// registerV2DeliveryStreamRoutes 注册交付流式数据面（FR-165，spec §5.3）：sha256 内容寻址 blob 的
// HEAD/PUT/GET+Range，同挂 agent 双 header 鉴权中间件注入权威身份；blob 归属校验在服务层。未装配则跳过。
//
// FR-284：本组属于配置下发能力，enabled=false 时整组不注册（判定收在函数内，
// 使调用处不必再套一层 if——v2 agent 块的嵌套深度已到 nestif 门禁上限）。
func registerV2DeliveryStreamRoutes(r chi.Router, h Handlers, enabled bool) {
	if !enabled || h.DeliveryStream == nil || h.V2 == nil {
		return
	}
	r.Route("/beacon/v2/stream/delivery", func(r chi.Router) {
		r.Use(agentV2ReportMiddleware(h.V2))
		r.Head("/blobs/{sha256}", h.DeliveryStream.Head)
		r.Put("/blobs/{sha256}", h.DeliveryStream.Upload)
		r.Get("/blobs/{sha256}", h.DeliveryStream.Download)
	})
}

// registerV2DeliveryAgentRoutes 注册交付数据面 agent 面端点（FR-165，spec §5.2）：清单拉取 / 阶段回执；
// 同挂 token↔namespace + identity 鉴权中间件（未确认 403），归属校验在服务层。DeliveryAgent 未装配则跳过。
func registerV2DeliveryAgentRoutes(r chi.Router, h Handlers) {
	if h.DeliveryAgent == nil {
		return
	}
	r.With(agentV2ReportMiddleware(h.V2)).Get("/delivery/orders/{id}/upload-manifest", h.DeliveryAgent.UploadManifest)
	r.With(agentV2ReportMiddleware(h.V2)).Get("/delivery/orders/{id}/manifest", h.DeliveryAgent.Manifest)
	r.With(agentV2ReportMiddleware(h.V2)).Post("/delivery/orders/{id}/result", h.DeliveryAgent.Result)
}

// registerV2DeliveryAdminRoutes 注册交付编排变更单管理面端点（FR-162，spec §5.1 的 M1 子集）；
// Delivery 未装配则跳过。静态 diff-scan / impact 等在 {itemId} 通配前（chi 静态路由本就优先，此处仅为可读性）。
// file-diff 是 GET 但带写副作用（建 asset-read 命令 / 唤醒 agent / 记查看审计），显式挂 requireFullRole 挡 readonly。
func registerV2DeliveryAdminRoutes(r chi.Router, h Handlers) {
	if h.Delivery == nil {
		return
	}
	r.Get("/change-orders", h.Delivery.List)
	r.Post("/change-orders", h.Delivery.Create)
	r.Get("/change-orders/{id}", h.Delivery.Get)
	r.Patch("/change-orders/{id}", h.Delivery.Patch)
	// 删除 draft 单为高风险（spec §4.8.1：权限 + 原因 + 二次确认）：显式挂 requireFullRole 表达 full-only
	// （DELETE 写方法本已被 readonlyWriteGuard 挡 readonly，此处与 start / cancel / rollback 一致显式声明高风险）。
	r.With(requireFullRole).Delete("/change-orders/{id}", h.Delivery.Delete)
	r.Post("/change-orders/{id}/diff-scan", h.Delivery.DiffScan)
	r.Get("/change-orders/{id}/impact", h.Delivery.Impact)
	r.Post("/change-orders/{id}/submit", h.Delivery.Submit)
	r.Post("/change-orders/{id}/withdraw", h.Delivery.Withdraw)
	r.Post("/change-orders/{id}/approve", h.Delivery.Approve)
	r.Post("/change-orders/{id}/reject", h.Delivery.Reject)
	// M3 灰度编排高风险操作（spec §4.8.1 高级：权限 + 原因 + 二次确认）：显式挂 requireFullRole 挡 readonly。
	r.With(requireFullRole).Post("/change-orders/{id}/pause", h.Delivery.Pause)
	r.With(requireFullRole).Post("/change-orders/{id}/resume", h.Delivery.Resume)
	r.With(requireFullRole).Post("/change-orders/{id}/cancel", h.Delivery.Cancel)
	r.With(requireFullRole).Post("/change-orders/{id}/batches/{batchNo}/confirm", h.Delivery.ConfirmBatch)
	// 整单回滚（FR-167，spec §4.8.1 高级：权限 + 原因 + 高摩擦确认）：显式挂 requireFullRole 挡 readonly。
	r.With(requireFullRole).Post("/change-orders/{id}/rollback", h.Delivery.Rollback)
	r.With(requireFullRole).Post("/change-orders/{id}/rollback/finish", h.Delivery.RollbackFinish)
	// 目标级（子集）回滚（FR-270）与回滚记录 / 交付版本读模型（FR-271）。
	r.With(requireFullRole).Post("/change-orders/{id}/rollback/targets", h.Delivery.RollbackTargets)
	r.Get("/change-orders/{id}/rollback-records", h.Delivery.RollbackRecords)
	r.Get("/change-orders/delivered-versions", h.Delivery.DeliveredVersions)
	r.Get("/change-orders/{id}/targets", h.Delivery.Targets)
	r.Get("/change-orders/{id}/observe", h.Delivery.Observe)
	r.Get("/change-orders/{id}/events", h.Delivery.Events)
	r.With(requireFullRole).Get("/change-orders/{id}/items/{itemId}/file-diff", h.Delivery.FileDiff)
}
