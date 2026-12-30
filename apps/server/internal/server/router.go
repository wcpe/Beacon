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
	Serving           *handler.ServingHandler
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
	V2AgentSettings   *handler.V2AgentSettingsHandler
	AgentSettings     *handler.AgentSettingsHandler
	SchedDecision     *handler.SchedDecisionAdminHandler
	Agent             *handler.AgentHandler
	Stream            *handler.StreamHandler
	Instance          *handler.InstanceHandler
	Topology          *handler.TopologyHandler
	TopologyApply     *handler.TopologyApplyHandler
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
	FileSync          *handler.FileSyncHandler
	AgentLog          *handler.AgentLogHandler
	Settings          *handler.SettingsHandler
	// HTTPMetrics 是 HTTP 层 RED 指标观察者（请求计数 + 时延直方图）；nil = no-op
	HTTPMetrics HTTPMetricsObserver
	Web         http.Handler
}

// NewRouter 装配 HTTP 路由：agent API（挂 token）+ admin API（登录除外挂鉴权 + 只读拒写 + 写审计兜底）+ 内嵌前端（SPA 回退）。
// 中间件自外向内：HTTP 指标 → recover → traceId → 访问日志。admin 组内：鉴权（登录令牌 / API 密钥）→ 只读拒写裁决 → 写操作审计兜底（FR-72）。
func NewRouter(h Handlers, agentToken string, authn *auth.Authenticator, apiKeys APIKeyVerifier, audit auditCreator) http.Handler {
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
		// 单条 SSE 推送流（FR-24）：合并配置/文件树/覆盖集三条长轮询，只发变更通知 + 连接即对账
		r.Get("/stream", h.Stream.Stream)
		r.Post("/report", h.Agent.Report)
		// 节点自声明刷新（FR-243，见 ADR-0086）：运行期刷新**自己节点**的容量与自定义键值标签（窄写入面）。
		// **必须留在本组内**：本组挂了 agentTokenMiddleware，声明与其它数据面端点同属内网信任面。
		// 声明是只存不判的事实：自声明标签**仅在准入判定处被读**，不参与健康打分、不参与候选排序，
		// 也不进 `?tag.*=` 过滤真源；不写审计。
		r.Post("/declaration", h.Agent.Declaration)
		r.Get("/discovery", h.Agent.Discover)
		// agent 共享命令通道（FR-39）：拉本机待办命令 + 命令结果回传
		r.Get("/commands", h.Command.Pending)
		r.Post("/commands/result", h.Command.ReportResult)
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
			registerServingAgentRoutes(r, h)
			r.Get("/registration", h.V2.AgentRegistration)
			r.With(agentV2ReportMiddleware(h.V2)).Post("/proxy-links/snapshot", h.V2.ProxyLinkSnapshot)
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
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/send-idempotent", h.V2Message.SendIdempotent)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/poll", h.V2Message.Poll)
				r.With(agentV2ReportMiddleware(h.V2)).Post("/messages/ack", h.V2Message.Ack)
			}

			// P5a 挂载点：玩家名册读端点（ADR-0063 决策 4）：与 /schedule/candidates 等同挂 token↔namespace +
			// identity 鉴权中间件（未确认 403）。返回**调用方所属 namespace** 的在线名册（玩家名 → serverId），
			// 供 agent 侧 roster() 门面取数并在本地做 zone / 服过滤；读全在控制面内存名册内完成、绝不碰 DB。
			// 抽成函数注册（内部 nil 守卫），避免本 v2 agent 组内联 if 累加触发 nestif。
			registerV2RosterAgentRoutes(r, h, h.V2)

			// agent 运行配置拉取（FR-277）：与指标 / 调度面同挂 token↔namespace + identity 鉴权中间件
			// （未确认 403）。返回本机作用域的生效值（server 覆盖 namespace 级），服务端在此再挡
			// 一次禁止键（接入目标 / 接入凭据 / identity.*）并记审计——与 agent 侧 PushedConfigPolicy 双保险。
			// 注意：本端点返回的是 **agent 自身运行参数**（心跳间隔 / 并发位 / 超时等），
			// 不是游戏服配置内容，故不受 FR-284 配置下发开关影响——关掉配置下发后 agent 仍需受控运行。
			r.With(agentV2ReportMiddleware(h.V2)).Get("/settings", h.AgentSettings.Settings)
		})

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
			r.Get("/bc-clusters/{id}/proxy-links", h.V2.ProxyLinkViews)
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
			if h.Serving != nil {
				r.Get("/serving/status", h.Serving.Status)
				r.Post("/serving/drain", h.Serving.Drain)
				r.Post("/serving/resume", h.Serving.Resume)
			}
			if h.TopologyApply != nil {
				r.Get("/topology/current", h.TopologyApply.Current)
				r.Post("/topology/apply", h.TopologyApply.Apply)
			}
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

		// 实例与健康
		r.Get("/instances", h.Instance.List)
		// 主动下线标记列表（FR-49）：静态路由置于 {serverId} 前以免被通配吞掉
		r.Get("/instances/offline", h.Instance.ListOffline)
		r.Get("/instances/{serverId}", h.Instance.Get)
		// 主动下线（FR-49）：落 DB 拒绝态 + 移出可用集；DELETE 取消下线。二者为写方法，readonly 密钥经 readonlyWriteGuard 403
		r.Post("/instances/{serverId}/offline", h.Instance.Offline)
		r.Delete("/instances/{serverId}/offline", h.Instance.Online)
		// 取 agent 脱敏日志与受限文件浏览均按 content.read 直执；service 在正文返回前写元数据审计。
		r.Post("/instances/{serverId}/logs", h.AgentLog.Request)
		r.Get("/instances/{serverId}/logs", h.AgentLog.Get)
		r.Post("/instances/{serverId}/logs/grants/{grantId}/consume", h.AgentLog.ConsumeApproved)
		r.Get("/instances/{serverId}/browse", h.Browse.Browse)
		r.Post("/instances/{serverId}/browse", h.Browse.Request)
		r.Post("/instances/{serverId}/browse/grants/{grantId}/consume", h.Browse.ConsumeApproved)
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

func registerServingAgentRoutes(r chi.Router, h Handlers) {
	if h.Serving != nil {
		r.With(agentV2ReportMiddleware(h.V2)).Post("/serving/report", h.Serving.Report)
	}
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
