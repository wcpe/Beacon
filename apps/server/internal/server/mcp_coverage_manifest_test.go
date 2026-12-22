package server

// 只用于核对的业务映射，不参与运行时授权。路径以完整的方法和模板登记；
// 同义入口可映射同一工具，带操作分支的入口必须显式列出每个对应工具。
// 修改领域接口时，须同时核对本清单、授权描述符和真实 SDK 的调用结果。
var mcpCoverageRouteGroups = []mcpCoverageRouteGroup{
	{Status: "catalog_only", Domain: "兼容目录", Reason: "授权目录残留 GET 变体，但真实 handler 只装配 POST；保留差异以防目录继续漂移，不计入已覆盖路由。", Tools: nil, Keys: []string{
		"GET /admin/v1/reverse-fetch/tasks/{id}/conflicts/grants/{grantId}/consume",
	}},
	{Status: "catalog_only", Domain: "兼容目录", Reason: "授权目录残留 PATCH 变体，但真实 router 只装配 PUT；保留差异以防目录继续漂移，不计入已覆盖路由。", Tools: nil, Keys: []string{
		"PATCH /admin/v1/namespaces/{code}",
	}},
	{Status: "covered", Domain: "Agent", Reason: "agent.command.imprint 按在线实例和受管相对配置路径申请拓印，审批执行后才创建命令与待激活授权。", Tools: []string{"beacon.transfer.imprint.request"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/imprint",
	}},
	{Status: "covered", Domain: "Agent", Reason: "以命名空间和实例复合定位，返回心跳、运行状态、容量和归属摘要，排除地址和任意元数据。", Tools: []string{"beacon.agent.instances.get"}, Keys: []string{
		"GET /admin/v1/instances/{serverId}",
	}},
	{Status: "covered", Domain: "Agent", Reason: "取消主动下线，仅解除注册拒绝态，不将未重连实例报为在线。", Tools: []string{"beacon.agent.instances.online"}, Keys: []string{
		"DELETE /admin/v1/instances/{serverId}/offline",
	}},
	{Status: "covered", Domain: "Agent", Reason: "实例配置历史独立于交付开关；按覆盖链分页返回版本、作用域和时间，不返回正文与备注。", Tools: []string{"beacon.agent.instances.config-timeline"}, Keys: []string{
		"GET /admin/v1/instances/{serverId}/config-timeline",
	}},
	{Status: "covered", Domain: "Agent", Reason: "按显式空间、在线实例和目标层申请受管扫描；绑定 agent.command.reverse_scan，由审批执行器创建任务与扫描命令。", Tools: []string{"beacon.transfer.reverse-fetch.scan"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/reverse-fetch",
	}},
	{Status: "covered", Domain: "Agent", Reason: "按环境映射、命名空间及实例标签先收窄再分页，返回运行摘要。", Tools: []string{"beacon.agent.instances.list"}, Keys: []string{
		"GET /admin/v1/instances",
	}},
	{Status: "covered", Domain: "Agent", Reason: "按空间与实例主动下线，复用持久拒绝态、注册表移除、告警消解及审计。", Tools: []string{"beacon.agent.instances.offline"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/offline",
	}},
	{Status: "covered", Domain: "Agent", Reason: "按观测范围分页查询持久下线标记，不返回自由文本原因。", Tools: []string{"beacon.agent.offline.list"}, Keys: []string{
		"GET /admin/v1/instances/offline",
	}},
	{Status: "covered", Domain: "Agent内容", Reason: "依据 ADR-0093 直接请求已注册实例日志并专项审计，返回命令号供轮询；旧 tail_logs 审批仅保留历史回放。", Tools: []string{"beacon.agent.logs.request", "beacon.agent.commands.get"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/logs",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "agent.command.imprint.confirm 要求原主体已消费授权，保留自审摘要、目标覆盖层和源实例关系校验，落库结果由原票自查。", Tools: []string{"beacon.transfer.imprint.confirm"}, Keys: []string{
		"POST /admin/v1/imprints/{commandId}/confirm",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "agent.command.reverse_resolve 保留原主体消费记录、逐项保留或覆盖、自审摘要、冻结版本和事务回执校验。", Tools: []string{"beacon.transfer.reverse-fetch.resolve"}, Keys: []string{
		"POST /admin/v1/reverse-fetch/tasks/{id}/resolve",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "agent.command.reverse_submit 冻结任务、清单、选定集和超限确认，原执行器创建提交命令及待激活授权。", Tools: []string{"beacon.transfer.reverse-fetch.submit"}, Keys: []string{
		"POST /admin/v1/reverse-fetch/tasks/{id}/submit",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "仅冲突审核态可分页查看受管配置相对路径，不返回正文。", Tools: []string{"beacon.transfer.reverse-fetch.conflicts"}, Keys: []string{
		"GET /admin/v1/reverse-fetch/tasks/{id}/conflicts",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "只允许取消本空间非终态任务，状态比较、暂存清理和专项审计同事务提交。", Tools: []string{"beacon.transfer.reverse-fetch.cancel"}, Keys: []string{
		"POST /admin/v1/reverse-fetch/tasks/{id}/cancel",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "在指定空间按源实例及状态筛选后分页列出任务进度和命令编号，不返回暂存内容。", Tools: []string{"beacon.transfer.reverse-fetch.list"}, Keys: []string{
		"GET /admin/v1/reverse-fetch/tasks",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "复用精确匹配和前缀匹配规则的校验、入库及同事务审计。", Tools: []string{"beacon.transfer.ignore-rules.create"}, Keys: []string{
		"POST /admin/v1/reverse-fetch/ignore-rules",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "强制重同步审批申请与 MCP 工具对应。", Tools: []string{"beacon.agent.server.resync"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/resync",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "按主键核对规则所属空间后软删，保留并发保护及审计。", Tools: []string{"beacon.transfer.ignore-rules.delete"}, Keys: []string{
		"DELETE /admin/v1/reverse-fetch/ignore-rules/{id}",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "按任务主键和空间读取状态及分页扫描清单，保留选定、忽略与超限标记，不返回提交正文。", Tools: []string{"beacon.transfer.reverse-fetch.get"}, Keys: []string{
		"GET /admin/v1/reverse-fetch/tasks/{id}",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "按空间、大区或单服范围分页查询活跃忽略规则，仅展示受管相对路径或前缀。", Tools: []string{"beacon.transfer.ignore-rules.list"}, Keys: []string{
		"GET /admin/v1/reverse-fetch/ignore-rules",
	}},
	{Status: "covered", Domain: "Agent命令", Reason: "按空间、实例、命令号核对拓印模式，返回状态与时间而不含命令载荷和磁盘内容。", Tools: []string{"beacon.transfer.imprint.get"}, Keys: []string{
		"GET /admin/v1/imprints/{commandId}",
	}},
	{Status: "covered", Domain: "Agent设置", Reason: "两级写入与撤销共用领域校验及确认串；普通键整批直写，含高危键整批按显式幂等键交原审批执行器，身份和接入键禁止写入。", Tools: []string{"beacon.agent.settings.update", "beacon.agent.settings.update-dangerous"}, Keys: []string{
		"PUT /admin/v2/agent-settings",
	}},
	{Status: "covered", Domain: "Agent设置", Reason: "读取命名空间默认和单服覆盖两级作用域的确认串、逐键来源和危险标记；仅回显受控数值和布尔值。", Tools: []string{"beacon.agent.settings.get"}, Keys: []string{
		"GET /admin/v2/agent-settings",
	}},
	{Status: "covered", Domain: "MCP自查", Reason: "本人只查自身调用，运维排障可按理由查看全局流水；不返回参数正文或来源地址，查看全局记录需写审计。", Tools: []string{"beacon.invocations.own.list", "beacon.invocations.list"}, Keys: []string{
		"GET /admin/v2/mcp/invocations",
	}},
	{Status: "covered", Domain: "交付", Reason: "以原事件流的持久日志游标回放最近或新增事件，仅返回级别、目标、批次与时间；无无限连接或日志正文。", Tools: []string{"beacon.transfer.file-sync.events"}, Keys: []string{
		"GET /admin/v1/file-sync/tasks/{id}/events",
	}},
	{Status: "covered", Domain: "交付", Reason: "变更单分页摘要与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.list"}, Keys: []string{
		"GET /admin/v2/change-orders",
	}},
	{Status: "covered", Domain: "交付", Reason: "变更单回滚申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.rollback"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/rollback",
	}},
	{Status: "covered", Domain: "交付", Reason: "变更单详情仅返回摘要与计数，与 MCP 投影一致。", Tools: []string{"beacon.delivery.order.get"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}",
	}},
	{Status: "covered", Domain: "交付", Reason: "回滚结束申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.rollback.finish"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/rollback/finish",
	}},
	{Status: "covered", Domain: "交付", Reason: "失败批次继续申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.resume"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/resume",
	}},
	{Status: "covered", Domain: "交付", Reason: "差异重扫直执与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.diff-scan"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/diff-scan",
	}},
	{Status: "covered", Domain: "交付", Reason: "影响预览分页与 MCP 工具一致。", Tools: []string{"beacon.delivery.impact.get"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/impact",
	}},
	{Status: "covered", Domain: "交付", Reason: "批次确认申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.batch.confirm"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/batches/{batchNo}/confirm",
	}},
	{Status: "covered", Domain: "交付", Reason: "指定空间内最多 100 台实例，查询已激活且未回滚的当前交付单号和时间；无记录不伪造版本。", Tools: []string{"beacon.delivery.versions.list"}, Keys: []string{
		"GET /admin/v2/change-orders/delivered-versions",
	}},
	{Status: "covered", Domain: "交付", Reason: "按明确目标集计算批次，复核空间、生命周期及在线子服资格，直接执行并审计。", Tools: []string{"beacon.transfer.file-sync.plan"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks/{id}/plan",
	}},
	{Status: "covered", Domain: "交付", Reason: "按空间及状态分页读取文件同步任务，不混入配置交付工具。", Tools: []string{"beacon.transfer.file-sync.list"}, Keys: []string{
		"GET /admin/v1/file-sync/tasks",
	}},
	{Status: "covered", Domain: "交付", Reason: "按空间和变更单分页列出历史回滚记录与逐台结果，保留配置回退事实，不回显自由文本原因或错误。", Tools: []string{"beacon.delivery.rollback.records"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/rollback-records",
	}},
	{Status: "covered", Domain: "交付", Reason: "提交变更单审批与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.submit"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/submit",
	}},
	{Status: "covered", Domain: "交付", Reason: "旧直撤服务已停用。按本人提交申请号核对空间、变更单与提交操作，调用统一撤回入口，审批终态回调同事务回草稿并审计。", Tools: []string{"beacon.delivery.order.withdraw"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/withdraw",
	}},
	{Status: "covered", Domain: "交付", Reason: "校验在线子服与服务器根内相对目录，直接建同步任务、扫描命令并记审计。", Tools: []string{"beacon.transfer.file-sync.create"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks",
	}},
	{Status: "covered", Domain: "交付", Reason: "核实任务归属后展示源就绪状态、分批计划、逐目标传输进度及事件摘要，不返回备份路径或错误正文。", Tools: []string{"beacon.transfer.file-sync.get", "beacon.transfer.file-sync.events"}, Keys: []string{
		"GET /admin/v1/file-sync/tasks/{id}",
	}},
	{Status: "covered", Domain: "交付", Reason: "沿用 file-sync.task.resume 直执语义，复核计划及生命周期后继续已暂停任务。", Tools: []string{"beacon.transfer.file-sync.resume"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks/{id}/resume",
	}},
	{Status: "covered", Domain: "交付", Reason: "沿用 file-sync.task.start 直执语义，源须就绪且任务已规划，派发前检查目标生命周期。", Tools: []string{"beacon.transfer.file-sync.start"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks/{id}/start",
	}},
	{Status: "covered", Domain: "交付", Reason: "目标分页与 MCP 工具一致。", Tools: []string{"beacon.delivery.targets.list"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/targets",
	}},
	{Status: "covered", Domain: "交付", Reason: "目标子集回滚申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.rollback"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/rollback/targets",
	}},
	{Status: "covered", Domain: "交付", Reason: "直接暂停后续批次，保留领域状态校验和事务审计。", Tools: []string{"beacon.transfer.file-sync.pause"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks/{id}/pause",
	}},
	{Status: "covered", Domain: "交付", Reason: "终止本空间非终态同步任务，跳过待下发目标并记录专项审计。", Tools: []string{"beacon.transfer.file-sync.terminate"}, Keys: []string{
		"POST /admin/v1/file-sync/tasks/{id}/terminate",
	}},
	{Status: "covered", Domain: "交付", Reason: "草稿删除申请与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.delete"}, Keys: []string{
		"DELETE /admin/v2/change-orders/{id}",
	}},
	{Status: "covered", Domain: "交付", Reason: "草稿组单直执与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.create"}, Keys: []string{
		"POST /admin/v2/change-orders",
	}},
	{Status: "covered", Domain: "交付", Reason: "草稿编辑直执与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.update"}, Keys: []string{
		"PATCH /admin/v2/change-orders/{id}",
	}},
	{Status: "covered", Domain: "交付", Reason: "观察窗序列与 MCP 工具一致。", Tools: []string{"beacon.delivery.observe.get"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/observe",
	}},
	{Status: "covered", Domain: "交付", Reason: "进度事件摘要与 MCP 工具一致。", Tools: []string{"beacon.delivery.events.list"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/events",
	}},
	{Status: "covered", Domain: "交付", Reason: "进行中变更单取消直执与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.cancel"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/cancel",
	}},
	{Status: "covered", Domain: "交付", Reason: "进行中变更单暂停直执与 MCP 工具一致。", Tools: []string{"beacon.delivery.order.pause"}, Keys: []string{
		"POST /admin/v2/change-orders/{id}/pause",
	}},
	{Status: "covered", Domain: "元数据", Reason: "同一空间表，旧版 code、name 对应稳定编码和展示名；显式 lifecycleStatus=all 可查完整旧目录。", Tools: []string{"beacon.metadata.namespaces.list"}, Keys: []string{
		"GET /admin/v1/namespaces",
	}},
	{Status: "covered", Domain: "元数据", Reason: "复用数据库分页，先冻结观察范围再筛选、统计、排序和分页，不投影接入凭据。", Tools: []string{"beacon.metadata.namespaces.list"}, Keys: []string{
		"GET /admin/v2/namespaces",
	}},
	{Status: "covered", Domain: "凭据治理", Reason: "按 ADR-0079 凭据止损语义直执，按主键吊销并同事务审计；自动化专属，生产模式隐藏并拒执。", Tools: []string{"beacon.credentials.api-key.revoke"}, Keys: []string{
		"DELETE /admin/v1/api-keys/{id}",
	}},
	{Status: "covered", Domain: "凭据治理", Reason: "按页返回管理密钥的主键、名称、角色、生命周期和时间，不返回密钥、前缀或哈希。", Tools: []string{"beacon.credentials.api-key.list"}, Keys: []string{
		"GET /admin/v1/api-keys",
	}},
	{Status: "covered", Domain: "历史", Reason: "决策元数据增加小区、失败原因、权重版本及冷热分页，保留按范围、时间、服务器和结果筛选。", Tools: []string{"beacon.history.scheduling-decisions.list"}, Keys: []string{
		"GET /admin/v2/sched-decisions",
	}},
	{Status: "covered", Domain: "历史", Reason: "命令历史元数据按范围过滤后分页；分析另用聚合工具，日志、拓印和命令结果正文不输出。", Tools: []string{"beacon.history.commands.list", "beacon.history.commands.analytics"}, Keys: []string{
		"GET /admin/v1/commands",
	}},
	{Status: "covered", Domain: "历史", Reason: "按冻结空间集合聚合有界时间窗内的消息类型或异常链路；分组再分页，不返回消息正文。", Tools: []string{"beacon.history.messages.stats"}, Keys: []string{
		"GET /admin/v2/messages/stats",
	}},
	{Status: "covered", Domain: "历史", Reason: "按消息标识查询范围内元数据、脱敏跳点和同范围关联记录，省略节点地址、玩家与正文。", Tools: []string{"beacon.history.messages.get"}, Keys: []string{
		"GET /admin/v2/messages/{messageId}",
	}},
	{Status: "covered", Domain: "历史", Reason: "按连接号定位日表并核对观测范围，返回时序、会话状态与后端切换摘要，不含断开原文。", Tools: []string{"beacon.history.connections.get"}, Keys: []string{
		"GET /admin/v2/connections/{connId}",
	}},
	{Status: "covered", Domain: "历史", Reason: "时间范围、复合服务器定位、状态和断开分类筛选，冷热游标分页；单号直查走独立工具。只开放连接元数据，不开放玩家及地址。", Tools: []string{"beacon.history.connections.list", "beacon.history.connections.get"}, Keys: []string{
		"GET /admin/v2/connections",
	}},
	{Status: "covered", Domain: "历史", Reason: "补充消息类型、状态、目标、跨域、关联号、复合选服与冷热游标，按消息号直查走详情。仅返回元数据。", Tools: []string{"beacon.history.messages.list", "beacon.history.messages.get"}, Keys: []string{
		"GET /admin/v2/messages",
	}},
	{Status: "covered", Domain: "历史", Reason: "连接历史聚合与 MCP 工具一致。", Tools: []string{"beacon.history.connections.stats"}, Keys: []string{
		"GET /admin/v2/connections/stats",
	}},
	{Status: "covered", Domain: "告警", Reason: "单条告警处置与 MCP 直执工具一致，仍受观察范围与原因约束。", Tools: []string{"beacon.alerts.events.handle"}, Keys: []string{
		"POST /admin/v1/alert-events/{id}/handle",
	}},
	{Status: "covered", Domain: "告警", Reason: "告警事件摘要分页与 MCP 工具一致，detail 不透出。", Tools: []string{"beacon.alerts.events.list"}, Keys: []string{
		"GET /admin/v1/alert-events",
	}},
	{Status: "covered", Domain: "告警", Reason: "复用站内信通道，按环境和空间过滤后分页返回状态变化，不含地址、私有通知内容。", Tools: []string{"beacon.alerts.inbox.list"}, Keys: []string{
		"GET /admin/v1/alerts",
	}},
	{Status: "covered", Domain: "告警", Reason: "批量告警处置与 MCP 直执工具一致，只影响 open 行。", Tools: []string{"beacon.alerts.events.batch-handle"}, Keys: []string{
		"POST /admin/v1/alert-events/handle",
	}},
	{Status: "covered", Domain: "告警", Reason: "核对事件所属空间并限定同名服的健康事实，返回状态和有界时间线，省略结构化正文。", Tools: []string{"beacon.alerts.events.context"}, Keys: []string{
		"GET /admin/v1/alert-events/{id}/context",
	}},
	{Status: "covered", Domain: "告警", Reason: "自动化角色对指定范围内事件调用领域改级服务，同事务写审计。", Tools: []string{"beacon.alerts.events.set-level"}, Keys: []string{
		"POST /admin/v1/alert-events/{id}/level",
	}},
	{Status: "covered", Domain: "命令", Reason: "按范围和有界时间窗先过滤再聚合状态、类型、服务器与每日命令量。", Tools: []string{"beacon.history.commands.analytics"}, Keys: []string{
		"GET /admin/v1/commands/analytics",
	}},
	{Status: "covered", Domain: "审批", Reason: "仅允许撤回当前 MCP client 自己仍处于 pending 的申请。", Tools: []string{"beacon.approvals.own.withdraw"}, Keys: []string{
		"POST /admin/v2/approval-requests/{requestId}/withdraw",
		"POST /admin/v2/approvals/{id}/withdraw",
	}},
	{Status: "covered", Domain: "审批", Reason: "仅在 allow-approval-decide 显式开启且 automation profile 下发现；服务层仍校验主体。", Tools: []string{"beacon.approvals.approve"}, Keys: []string{
		"POST /admin/v2/approval-requests/{requestId}/approve",
		"POST /admin/v2/approvals/{id}/approve",
	}},
	{Status: "covered", Domain: "审批", Reason: "仅在 allow-approval-decide 显式开启且 automation profile 下发现；服务层仍校验主体。", Tools: []string{"beacon.approvals.reject"}, Keys: []string{
		"POST /admin/v2/approval-requests/{requestId}/reject",
		"POST /admin/v2/approvals/{id}/reject",
	}},
	{Status: "covered", Domain: "审计", Reason: "有界时间窗内按动作与日期聚合审计成功、失败数量，不透出审计正文。", Tools: []string{"beacon.audit.events.analytics"}, Keys: []string{
		"GET /admin/v1/audits/analytics",
	}},
	{Status: "covered", Domain: "审计", Reason: "脱敏审计分页摘要与 MCP 工具一致。", Tools: []string{"beacon.audit.events.list"}, Keys: []string{
		"GET /admin/v1/audits",
	}},
	{Status: "covered", Domain: "归档", Reason: "MCP 按 archive.job.retry 提交申请，冻结原失败任务和检查点；执行器复核状态与单飞后，事务内恢复、写审计和回执，提交后才唤醒。", Tools: []string{"beacon.archive.jobs.retry"}, Keys: []string{
		"POST /admin/v2/archive/jobs/{id}/retry",
	}},
	{Status: "covered", Domain: "归档", Reason: "仅投影归档目标模式、可达性及各域保留期、水位、最近任务，不返回数据库名或连接信息。", Tools: []string{"beacon.archive.overview.get"}, Keys: []string{
		"GET /admin/v2/archive/overview",
	}},
	{Status: "covered", Domain: "归档", Reason: "按任务号读取状态、分页工作项、计数和校验结论，不回传内部游标、数据内容或底层异常。", Tools: []string{"beacon.archive.jobs.get"}, Keys: []string{
		"GET /admin/v2/archive/jobs/{id}",
	}},
	{Status: "covered", Domain: "归档", Reason: "按状态、模式及触发来源筛选归档任务，分页返回状态及时间，不回传原始错误。", Tools: []string{"beacon.archive.jobs.list"}, Keys: []string{
		"GET /admin/v2/archive/jobs",
	}},
	{Status: "covered", Domain: "归档", Reason: "由自动化角色指定明确域列表和 dry_run 或 execute，沿用单飞、审计与校验后清理；返回受理状态，后续按任务号查询。", Tools: []string{"beacon.archive.jobs.create"}, Keys: []string{
		"POST /admin/v2/archive/jobs",
	}},
	{Status: "covered", Domain: "归档", Reason: "调用归档服务取消指定任务，同事务写审计，返回取消中或已取消的实际状态。", Tools: []string{"beacon.archive.jobs.cancel"}, Keys: []string{
		"POST /admin/v2/archive/jobs/{id}/cancel",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "action=permanent-delete 与管理面永久删除影响查询共用领域校验。", Tools: []string{"beacon.lifecycle.server.impact"}, Keys: []string{
		"GET /admin/v2/servers/{id}/permanent-deletion-impact",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "以单服迁移审批覆盖大厅及共享池，补复合定位、受理时校验和执行时冻结目标复核。", Tools: []string{"beacon.topology.server.transfer-placement"}, Keys: []string{
		"POST /admin/v2/server-placement-transfers",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "区服结构树摘要与 MCP 工具一致。", Tools: []string{"beacon.topology.zone-tree.get"}, Keys: []string{
		"GET /admin/v2/zone-tree",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "启用直执；取消复用原审批，按命名空间和服务器行主键冻结目标，拒绝含糊裸键。", Tools: []string{"beacon.topology.server.enable-draining", "beacon.topology.server.disable-draining"}, Keys: []string{
		"PUT /admin/v2/servers/{serverRef}/draining",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "复用同一拓扑服务返回空间、节点、连线与分组，按 MCP 敏感投影要求排除网络地址。", Tools: []string{"beacon.topology.snapshot.get"}, Keys: []string{
		"GET /admin/v1/topology",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.bc-clusters.create"}, Keys: []string{
		"POST /admin/v2/bc-clusters",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.bc-clusters.delete"}, Keys: []string{
		"DELETE /admin/v2/bc-clusters/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.bc-clusters.update"}, Keys: []string{
		"PATCH /admin/v2/bc-clusters/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.regions.create"}, Keys: []string{
		"POST /admin/v2/regions",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.regions.delete"}, Keys: []string{
		"DELETE /admin/v2/regions/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.regions.update"}, Keys: []string{
		"PATCH /admin/v2/regions/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.server.set-default-entry"}, Keys: []string{
		"PUT /admin/v2/servers/{serverRef}/default-entry",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.servers.rezone"}, Keys: []string{
		"POST /admin/v2/server-rezones",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.zones.create"}, Keys: []string{
		"POST /admin/v2/zones",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.zones.delete"}, Keys: []string{
		"DELETE /admin/v2/zones/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "拓扑管理路由与 MCP 显式工具对应。", Tools: []string{"beacon.topology.zones.update"}, Keys: []string{
		"PATCH /admin/v2/zones/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按复合目标幂等删除指定标签，并返回键缺席状态。", Tools: []string{"beacon.topology.server.tags.delete"}, Keys: []string{
		"DELETE /admin/v2/servers/{serverId}/tags/{key}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按池主键验证观察范围后查看共享池摘要及按关键字、状态筛选的成员页。", Tools: []string{"beacon.topology.shared-pools.get"}, Keys: []string{
		"GET /admin/v2/shared-pools/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按池主键验证观察范围后查看大厅摘要及按关键字、状态筛选的成员页。", Tools: []string{"beacon.topology.lobby-clusters.get"}, Keys: []string{
		"GET /admin/v2/lobby-clusters/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按空间加服务器业务名增改标签，保留未传键并原子审计，不透传标签值正文。", Tools: []string{"beacon.topology.server.tags.set"}, Keys: []string{
		"PUT /admin/v2/servers/{serverId}/tags",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按空间和服务器行主键只修改展示名，保留服务器业务标识。", Tools: []string{"beacon.topology.server.update"}, Keys: []string{
		"PATCH /admin/v2/servers/{id}",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按空间和服务器行主键触发单服目录同步，沿用在线、已确认身份、重复命令及审计守卫。", Tools: []string{"beacon.topology.server.resync-directory"}, Keys: []string{
		"POST /admin/v2/servers/{id}/bc-directory-resyncs",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按观察范围在汇总前收窄共享池，支持就绪状态与分页。", Tools: []string{"beacon.topology.shared-pools.list"}, Keys: []string{
		"GET /admin/v2/shared-pools",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "按观察范围在汇总前收窄大厅池，支持就绪状态与分页。", Tools: []string{"beacon.topology.lobby-clusters.list"}, Keys: []string{
		"GET /admin/v2/lobby-clusters",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "普通区服分配用原批量审批；大厅和共享池按领域语义每台独立迁移、独立审批。", Tools: []string{"beacon.topology.servers.assign", "beacon.topology.server.transfer-placement"}, Keys: []string{
		"POST /admin/v2/server-assignments",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "服务器分页摘要与 MCP 工具一致。", Tools: []string{"beacon.topology.servers.list"}, Keys: []string{
		"GET /admin/v2/servers",
	}},
	{Status: "covered", Domain: "拓扑", Reason: "空间和服务器行主键共同限定后读取生命周期预览。", Tools: []string{"beacon.lifecycle.server.impact"}, Keys: []string{
		"GET /admin/v2/servers/{id}/lifecycle-impact",
	}},
	{Status: "covered", Domain: "文件", Reason: "逐一映射删除、禁用、启用三个分支，经既有领域审批适配器执行。", Tools: []string{"beacon.files.batch.delete", "beacon.files.batch.disable", "beacon.files.batch.enable"}, Keys: []string{
		"POST /admin/v1/files/batch",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "action=permanent-delete 复用永久删除专用预览的同一领域查询。", Tools: []string{"beacon.lifecycle.namespace.impact"}, Keys: []string{
		"GET /admin/v2/namespaces/{id}/permanent-deletion-impact",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "任一端、方向、状态和能力先筛后分页；只投影双方标识、状态及时间，不回传备注正文。", Tools: []string{"beacon.trust.namespace.list"}, Keys: []string{
		"GET /admin/v2/namespace-trusts",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "兼容创建只建立空间、配套大厅与共享池并审计；明确返回仍须人工签发接入令牌。", Tools: []string{"beacon.metadata.namespaces.create"}, Keys: []string{
		"POST /admin/v1/namespaces",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按 ID、关键字分页列环境和版本；精确环境可分页取完整映射并识别当前页是否完整。", Tools: []string{"beacon.metadata.envs.list"}, Keys: []string{
		"GET /admin/v2/envs",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按主键只改展示字段，不改稳定编码，不覆盖映射版本。", Tools: []string{"beacon.metadata.envs.update"}, Keys: []string{
		"PATCH /admin/v2/envs/{id}",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按主键核验归属后更新展示名和说明，归档空间拒写。", Tools: []string{"beacon.metadata.namespaces.update"}, Keys: []string{
		"PATCH /admin/v2/namespaces/{id}",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按主键解散分组并级联移除映射，不删除空间。", Tools: []string{"beacon.metadata.envs.delete"}, Keys: []string{
		"DELETE /admin/v2/envs/{id}",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按信任行主键与必填原因直接撤销并刷新信任快照，授予仍使用独立审批。", Tools: []string{"beacon.trust.namespace.revoke"}, Keys: []string{
		"POST /admin/v2/namespace-trusts/{id}/revoke",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按显式空间触发目录同步，返回各结果计数与有界命令摘要，受理不等于执行完成。", Tools: []string{"beacon.topology.namespace.resync-directory"}, Keys: []string{
		"POST /admin/v2/namespaces/{id}/bc-directory-resyncs",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "按空间主键与动作读取脱敏归档及恢复影响，不改变生命周期。", Tools: []string{"beacon.lifecycle.namespace.impact"}, Keys: []string{
		"GET /admin/v2/namespaces/{id}/lifecycle-impact",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "旧版改名与新版修改展示名同义；显式空间主键定位并可核对原 code，不允许改编码。", Tools: []string{"beacon.metadata.namespaces.update"}, Keys: []string{
		"PUT /admin/v1/namespaces/{code}",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "显式完整集合替换，支持版本条件；占用、失效目标和并发冲突原子拒绝。", Tools: []string{"beacon.metadata.envs.set-namespaces"}, Keys: []string{
		"PUT /admin/v2/envs/{id}/namespaces",
	}},
	{Status: "covered", Domain: "空间与集群", Reason: "调用环境创建服务，稳定编码、展示名、说明及事务审计沿用管理面语义。", Tools: []string{"beacon.metadata.envs.create"}, Keys: []string{
		"POST /admin/v2/envs",
	}},
	{Status: "covered", Domain: "系统", Reason: "先审计真实 MCP 取消请求人，再通知对应更新任务；cancelRequested 只表示请求已发出，实际中断仍由更新核心记录。", Tools: []string{"beacon.system.update.cancel"}, Keys: []string{
		"POST /admin/v1/system/update/cancel",
	}},
	{Status: "covered", Domain: "系统", Reason: "分页读取热改项及危险性分类，代理和通知地址仅标识是否已配置，不公开启动项与凭据。", Tools: []string{"beacon.system.settings.list"}, Keys: []string{
		"GET /admin/v1/settings",
	}},
	{Status: "covered", Domain: "系统", Reason: "只允许部署配置的代理检查固定正式发布源，不接收自定义地址，只返回连通性与受控失败类别。", Tools: []string{"beacon.system.update.proxy-test"}, Keys: []string{
		"GET /admin/v1/system/proxy-test",
	}},
	{Status: "covered", Domain: "系统", Reason: "只查询固定稳定版发布源，复用服务缓存并支持强制刷新，不下载、不触发升级，不回传发布正文及地址。", Tools: []string{"beacon.system.update.check"}, Keys: []string{
		"GET /admin/v1/system/update-check",
	}},
	{Status: "covered", Domain: "系统", Reason: "普通热改项按受控白名单直执并写强审计；高影响键仍按原操作提审。审批分权、内部调试和启动项不向 MCP 开放，交付键受能力开关限制。", Tools: []string{"beacon.system.settings.update", "beacon.system.settings.update-dangerous"}, Keys: []string{
		"PUT /admin/v1/settings/{key}",
	}},
	{Status: "covered", Domain: "系统", Reason: "系统高危操作审批申请与 MCP 工具对应。", Tools: []string{"beacon.system.update.apply"}, Keys: []string{
		"POST /admin/v1/system/update",
	}},
	{Status: "covered", Domain: "系统", Reason: "系统高危操作审批申请与 MCP 工具对应。", Tools: []string{"beacon.system.update.rollback"}, Keys: []string{
		"POST /admin/v1/system/rollback",
	}},
	{Status: "covered", Domain: "系统", Reason: "读取进程内更新阶段、进度及可回退状态，不返回地址、凭据或原始错误。", Tools: []string{"beacon.system.update.status"}, Keys: []string{
		"GET /admin/v1/system/update",
	}},
	{Status: "covered", Domain: "系统", Reason: "读取连接池、长轮询、注册表、命令队列和丢弃计数的控制面快照；同源派生受控日志、近期错误、任务失败与运行时诊断摘要（均需理由与审计）。", Tools: []string{"beacon.system.observability.get", "beacon.system.logs.recent", "beacon.system.errors.recent", "beacon.system.tasks.failures", "beacon.system.runtime.diagnostic"}, Keys: []string{
		"GET /admin/v1/system/observability",
	}},
	{Status: "covered", Domain: "系统", Reason: "返回版本、资源、运行时间、数据库连通性及能力开关，不回传连接地址或数据库异常原文。", Tools: []string{"beacon.system.status.get"}, Keys: []string{
		"GET /admin/v1/system/status",
	}},
	{Status: "covered", Domain: "观测", Reason: "V1 历史样本先按空间集合和服务器过滤，再以原窗口规则降采样。", Tools: []string{"beacon.metrics.legacy.trend"}, Keys: []string{
		"GET /admin/v1/metrics/trend",
	}},
	{Status: "covered", Domain: "观测", Reason: "仅接受唯一空间内的服务器或复合选服，返回健康分、因子和权重版本。", Tools: []string{"beacon.metrics.health.get"}, Keys: []string{
		"GET /admin/v2/health/{serverId}",
	}},
	{Status: "covered", Domain: "观测", Reason: "复用 V1 在线注册事实和聚合算法，冻结空间后汇总，分页返回服务器计数。", Tools: []string{"beacon.metrics.legacy.summary"}, Keys: []string{
		"GET /admin/v1/metrics/summary",
	}},
	{Status: "covered", Domain: "观测", Reason: "实时健康分页摘要与 MCP 工具一致。", Tools: []string{"beacon.metrics.health.list"}, Keys: []string{
		"GET /admin/v2/health",
	}},
	{Status: "covered", Domain: "观测", Reason: "指标聚合摘要与 MCP 工具一致。", Tools: []string{"beacon.metrics.summary.get"}, Keys: []string{
		"GET /admin/v2/metrics/summary",
	}},
	{Status: "covered", Domain: "观测", Reason: "按唯一空间与服务器查询健康快照，支持有界冷热范围和分页。", Tools: []string{"beacon.metrics.health.snapshots"}, Keys: []string{
		"GET /admin/v2/health/snapshots",
	}},
	{Status: "covered", Domain: "观测", Reason: "有界指标时序与 MCP 工具一致。", Tools: []string{"beacon.metrics.series.query"}, Keys: []string{
		"GET /admin/v2/metrics/series",
	}},
	{Status: "covered", Domain: "观测", Reason: "自动化角色完整替换权重，沿用校验、设置镜像、版本、同事务强审计与提交后热更新。", Tools: []string{"beacon.metrics.health-weights.update"}, Keys: []string{
		"PUT /admin/v2/settings/health-weights",
	}},
	{Status: "covered", Domain: "观测", Reason: "读取当前健康权重并分页返回历史版本。", Tools: []string{"beacon.metrics.health-weights.get"}, Keys: []string{
		"GET /admin/v2/settings/health-weights",
	}},
	{Status: "covered", Domain: "调度", Reason: "创建旧版解除排空审批，透传调用者和幂等键，复核冻结标记和服务器后由执行器撤销。", Tools: []string{"beacon.scheduling.drains.remove"}, Keys: []string{
		"DELETE /admin/v1/scheduling/drains",
	}},
	{Status: "covered", Domain: "调度", Reason: "在保留期内按追踪号跨日直查并核对范围，返回候选排除原因分页。", Tools: []string{"beacon.history.scheduling-decisions.get"}, Keys: []string{
		"GET /admin/v2/sched-decisions/{traceId}",
	}},
	{Status: "covered", Domain: "调度", Reason: "复合目标核验后写入旧版排空标记与强审计，不冒充新版排空状态。", Tools: []string{"beacon.scheduling.drains.set"}, Keys: []string{
		"PUT /admin/v1/scheduling/drains",
	}},
	{Status: "covered", Domain: "调度", Reason: "复用旧版调度排序与排空剔除规则，按推荐顺序分页且不返回地址。", Tools: []string{"beacon.scheduling.placement.get"}, Keys: []string{
		"GET /admin/v1/scheduling/placement",
	}},
	{Status: "covered", Domain: "调度", Reason: "按冻结空间集合筛选旧版排空标记，按编码与服务器名稳定分页，不返回原因正文。", Tools: []string{"beacon.scheduling.drains.list"}, Keys: []string{
		"GET /admin/v1/scheduling/drains",
	}},
	{Status: "covered", Domain: "调度", Reason: "按范围和时间窗聚合成功率、失败原因与降级补报占比。", Tools: []string{"beacon.history.scheduling-decisions.summary"}, Keys: []string{
		"GET /admin/v2/sched-decisions/summary",
	}},
	{Status: "covered", Domain: "身份", Reason: "在观测范围内按状态和关键词分页列身份，隐藏凭据、绑定指纹和地址。", Tools: []string{"beacon.identity.agent.list"}, Keys: []string{
		"GET /admin/v2/agent-identities",
	}},
	{Status: "covered", Domain: "身份", Reason: "将身份内端点主键解析为受管键，显式设置或清除覆盖，复用原校验与事务审计；不回显地址。", Tools: []string{"beacon.identity.agent.set-endpoint"}, Keys: []string{
		"PUT /admin/v2/agent-identities/{identityId}/endpoints/{endpointKey}",
	}},
	{Status: "covered", Domain: "身份", Reason: "拒绝待确认身份，校验状态与原因并在领域事务内审计，不属于审批决定。", Tools: []string{"beacon.identity.agent.reject"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/reject",
	}},
	{Status: "covered", Domain: "身份", Reason: "按命名空间和身份 UUID 定位绑定状态、冲突候选及端点；端点以稳定主键标识，避免原键带出监听地址。", Tools: []string{"beacon.identity.agent.get"}, Keys: []string{
		"GET /admin/v2/agent-identities/{identityId}",
	}},
	{Status: "covered", Domain: "身份", Reason: "直接禁用已确认身份，校验作用域、状态和原因并审计。", Tools: []string{"beacon.identity.agent.disable"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/disable",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.identity.agent.allow-reapply"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/allow-reapply",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.identity.agent.approve"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/approve",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.identity.agent.enable"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/enable",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.identity.agent.resolve-conflict"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/resolve-conflict",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.identity.agent.unbind"}, Keys: []string{
		"POST /admin/v2/agent-identities/{identityId}/unbind",
	}},
	{Status: "covered", Domain: "身份与信任", Reason: "身份或单向信任审批申请与 MCP 工具对应。", Tools: []string{"beacon.trust.namespace.grant"}, Keys: []string{
		"POST /admin/v2/namespace-trusts",
	}},
	{Status: "covered", Domain: "配置", Reason: "按空间、操作类型和状态精确分页列出可逆账目，不暴露反向快照。", Tools: []string{"beacon.config.reversible.list"}, Keys: []string{
		"GET /admin/v1/reversible-operations",
	}},
	{Status: "covered", Domain: "配置", Reason: "核验账目归属，复用既有可逆事务、幂等闸与撤回审计。", Tools: []string{"beacon.config.reversible.undo"}, Keys: []string{
		"POST /admin/v1/reversible-operations/{id}/undo",
	}},
	{Status: "covered", Domain: "配置", Reason: "逐一复核删除、禁用、启用三个实际分支，复用既有独立审批申请和执行器。", Tools: []string{"beacon.config.batch.delete", "beacon.config.batch.disable", "beacon.config.batch.enable"}, Keys: []string{
		"POST /admin/v1/configs/batch",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.config.delete"}, Keys: []string{
		"DELETE /admin/v1/configs/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.config.gray.promote"}, Keys: []string{
		"POST /admin/v1/configs/{id}/gray/promote",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.config.gray.publish"}, Keys: []string{
		"POST /admin/v1/configs/{id}/gray",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.config.publish"}, Keys: []string{
		"PUT /admin/v1/configs/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.config.rollback"}, Keys: []string{
		"POST /admin/v1/configs/{id}/rollback",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.credentials.api-key.create"}, Keys: []string{
		"POST /admin/v1/api-keys",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.credentials.api-key.rotate"}, Keys: []string{
		"POST /admin/v1/api-keys/{id}/reset",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.files.delete"}, Keys: []string{
		"DELETE /admin/v1/files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.files.import"}, Keys: []string{
		"POST /admin/v1/files/import",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.files.publish"}, Keys: []string{
		"PUT /admin/v1/files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.files.rollback"}, Keys: []string{
		"POST /admin/v1/files/{id}/rollback",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.messages.payload.consume"}, Keys: []string{
		"POST /admin/v2/sensitive-access-grants/{grantId}/consume",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.messages.payload.request"}, Keys: []string{
		"POST /admin/v2/messages/{messageId}/payload/approval-requests",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.override-sets.delete"}, Keys: []string{
		"DELETE /admin/v1/override-sets/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.override-sets.publish"}, Keys: []string{
		"PUT /admin/v1/override-sets/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/覆盖集", Reason: "管理审批入口与 MCP 显式工具对应。", Tools: []string{"beacon.override-sets.rollback"}, Keys: []string{
		"POST /admin/v1/override-sets/{id}/rollback",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "MCP 通过 assets.rescan 审批冻结明确的空间和实例主键，执行时重验生命周期和映射，逐服下发、审计与回执同事务；本人查派发命令和离线标记。", Tools: []string{"beacon.assets.index.rescan", "beacon.assets.rescan.get"}, Keys: []string{
		"POST /admin/v2/assets/rescan",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "MCP 通过 critical 的 assets.sensitive-rules.update 审批冻结整份规则、确认串与版本；执行前核对版本并条件更新，专项审计和执行回执同事务。", Tools: []string{"beacon.assets.sensitive-rules.update"}, Keys: []string{
		"PUT /admin/v2/assets/sensitive-rules",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "与保存共用语法和模式引擎，不落业务库、不写领域审计；观察者可用，只回合法性与错误数。", Tools: []string{"beacon.config.files.validate"}, Keys: []string{
		"POST /admin/v2/config-files/{id}/validate",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "仅比较同一非敏感配置的两个修订，返回版本是否变化，不回显内容。", Tools: []string{"beacon.config.diff"}, Keys: []string{
		"GET /admin/v1/configs/{id}/diff",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "从同一设置快照读取全局敏感路径规则、版本和替换确认串。", Tools: []string{"beacon.assets.sensitive-rules.get"}, Keys: []string{
		"GET /admin/v2/assets/sensitive-rules",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "修改配置说明、模式与敏感路径；变更敏感路径必须给出原因，由原服务事务审计。", Tools: []string{"beacon.config.files.update"}, Keys: []string{
		"PATCH /admin/v2/config-files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "先在受限插件相对根建立无命令覆盖集并审计；重载配置必须复用已有受限发布审批，不提供任意命令入口。", Tools: []string{"beacon.override-sets.create", "beacon.override-sets.publish"}, Keys: []string{
		"POST /admin/v1/override-sets",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "冻结文件、作用域和回退源，审批后复核定稿链并追加新版本，回执定位新版本。", Tools: []string{"beacon.config.versions.rollback"}, Keys: []string{
		"POST /admin/v2/config-versions/{versionId}/rollback",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "冻结文件及定稿链，经独立审批适配器移入回收站，事务审计并写回执。", Tools: []string{"beacon.config.files.trash"}, Keys: []string{
		"DELETE /admin/v2/config-files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "分页查询覆盖集版本和回滚来源，不返回命令、备注或原始成员清单。", Tools: []string{"beacon.override-sets.revisions.list"}, Keys: []string{
		"GET /admin/v1/override-sets/{id}/revisions",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "单空间分页列出第二版配置元数据，支持关键字和目标服务器过滤。", Tools: []string{"beacon.config.files.list"}, Keys: []string{
		"GET /admin/v2/config-files",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "同一命名空间内按小区或明确实例集合比对受管路径，按内容摘要分组并分页返回成员和缺失服。", Tools: []string{"beacon.assets.index.compare"}, Keys: []string{
		"GET /admin/v2/assets/compare",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "在指定活跃空间创建旧版配置并首次发布，走原格式校验、加密与事务审计。", Tools: []string{"beacon.config.create"}, Keys: []string{
		"POST /admin/v1/configs",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "在活跃空间创建第二版受控逻辑文件，走原校验及事务审计，不直接发布。", Tools: []string{"beacon.config.files.create"}, Keys: []string{
		"POST /admin/v2/config-files",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "在目标空间内按不可变版本主键查所属文件与来源链，查询不加载正文。", Tools: []string{"beacon.config.versions.get"}, Keys: []string{
		"GET /admin/v2/config-versions/{versionId}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "在空间内按配置主键查看当前修订、范围、启用与敏感标志，不开放原文。", Tools: []string{"beacon.config.get"}, Keys: []string{
		"GET /admin/v1/configs/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "实际处理器调用文件创建审批申请，复用现有工具及冻结执行链，不重复注册。", Tools: []string{"beacon.files.create"}, Keys: []string{
		"POST /admin/v1/files",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "审批后复核回收状态和名称占用，再按原事务服务恢复文件。", Tools: []string{"beacon.config.files.restore"}, Keys: []string{
		"POST /admin/v2/config-files/{id}/restore",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按主键和指定版本号查询托管文件历史元数据，不读取快照正文。", Tools: []string{"beacon.files.revisions.get"}, Keys: []string{
		"GET /admin/v1/files/{id}/revisions/{version}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按托管文件主键投影当前版本和作用域，不开放任意文件读取。", Tools: []string{"beacon.files.get"}, Keys: []string{
		"GET /admin/v1/files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按文件与作用域实体归属校验，分页查询定稿历史和基线版本主键。", Tools: []string{"beacon.config.versions.list"}, Keys: []string{
		"GET /admin/v2/config-files/{id}/versions",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按文件主键校验空间后返回元数据与作用域数，不回显说明、模式文本或敏感键路径。", Tools: []string{"beacon.config.files.get"}, Keys: []string{
		"GET /admin/v2/config-files/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按旧版分组、配置名、作用域查询分页元数据，不加载敏感正文。", Tools: []string{"beacon.config.list"}, Keys: []string{
		"GET /admin/v1/configs",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按明确文件与作用域追加撤销版本，必填原因，不删除历史。", Tools: []string{"beacon.config.scopes.remove"}, Keys: []string{
		"DELETE /admin/v2/config-files/{id}/scopes/{scopeLevel}/{scopeRefId}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间、分组与覆盖层筛选，分页返回覆盖集元数据，不回显重载命令。", Tools: []string{"beacon.override-sets.list"}, Keys: []string{
		"GET /admin/v1/override-sets",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间、分组和受管相对路径筛选旧版托管文件，不访问磁盘或加载正文。", Tools: []string{"beacon.files.list"}, Keys: []string{
		"GET /admin/v1/files",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间与主键查看覆盖集版本、受控根和是否配置重载。", Tools: []string{"beacon.override-sets.get"}, Keys: []string{
		"GET /admin/v1/override-sets/{id}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间内托管文件主键分页查询修订历史与回滚来源。", Tools: []string{"beacon.files.revisions.list"}, Keys: []string{
		"GET /admin/v1/files/{id}/revisions",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间及实例、相对路径前缀、文件名、扩展名和摘要查询并分页，非受管路径仅标记受限。", Tools: []string{"beacon.assets.index.search"}, Keys: []string{
		"GET /admin/v2/assets",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间及实例分页读取扫描时间、清单摘要、数量、大小、耗时和截断状态。", Tools: []string{"beacon.assets.scan-status.list"}, Keys: []string{
		"GET /admin/v2/assets/scan-status",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间及配置项分页投影修订链版本号与回滚来源，不加载快照正文。", Tools: []string{"beacon.config.revisions.list"}, Keys: []string{
		"GET /admin/v1/configs/{id}/revisions",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间和关键字分页投影回收站文件与删除时间。", Tools: []string{"beacon.config.trash.list"}, Keys: []string{
		"GET /admin/v2/config-files/trash",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按空间和目标解析旧版有效配置，分页返回键来源和删除数；含敏感配置的解析按原规则拒绝。", Tools: []string{"beacon.config.effective"}, Keys: []string{
		"GET /admin/v1/configs/effective",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "按配置项主键核验空间后调用原灰度中止服务，事务审计，不更改稳定指针。", Tools: []string{"beacon.config.gray.abort"}, Keys: []string{
		"DELETE /admin/v1/configs/{id}/gray",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "显式确认文件名和原因，经最高风险审批清除回收站文件及版本，生产模式隐藏。", Tools: []string{"beacon.config.files.purge"}, Keys: []string{
		"POST /admin/v2/config-files/{id}/purge",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "查询单个历史版本的修订主键、来源和时间，不返回配置内容。", Tools: []string{"beacon.config.revisions.get"}, Keys: []string{
		"GET /admin/v1/configs/{id}/revisions/{version}",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "查询活跃灰度和目标数，不返回灰度正文或具体名单。", Tools: []string{"beacon.config.gray.list"}, Keys: []string{
		"GET /admin/v1/configs/gray",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "校验作用域归属和基线版本，原服务追加定稿及专项审计，返回版本主键，不下发。", Tools: []string{"beacon.config.versions.save"}, Keys: []string{
		"POST /admin/v2/config-files/{id}/versions",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "校验定稿、作用域或合并目标两侧归属，返回增加、删除、修改计数，不返回差异原文。", Tools: []string{"beacon.config.files.diff"}, Keys: []string{
		"GET /admin/v2/config-files/{id}/diff",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "根据原服务的成员校验结果分页预览受控相对路径、重载标志，不执行命令。", Tools: []string{"beacon.override-sets.dry-run"}, Keys: []string{
		"GET /admin/v1/override-sets/{id}/dry-run",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "由影响面服务按空间与覆盖层求在线实例交集，受影响服务器分页返回。", Tools: []string{"beacon.config.impact"}, Keys: []string{
		"GET /admin/v1/configs/impact",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "调用第二版五层解析，返回参与层、链头和合并键计数，不返回正文、键路径或指纹。", Tools: []string{"beacon.config.files.effective"}, Keys: []string{
		"GET /admin/v2/config-files/{id}/effective",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "逐页查询第二版作用域链头版本号、撤销状态与更新时间。", Tools: []string{"beacon.config.scopes.list"}, Keys: []string{
		"GET /admin/v2/config-files/{id}/scopes",
	}},
	{Status: "covered", Domain: "配置/文件/资产", Reason: "通过旧版有效文件树服务投影受管路径、覆盖模式和来源计数，不返回文件正文。", Tools: []string{"beacon.files.effective"}, Keys: []string{
		"GET /admin/v1/files/effective",
	}},
	{Status: "historical", Domain: "拓扑", Reason: "V1 兼容/迁移路由保留用于旧客户端指引，MCP 不复制已退役写入或旧表语义。", Tools: nil, Keys: []string{
		"DELETE /admin/v1/zones/assignments",
		"GET /admin/v1/zones",
		"GET /admin/v1/zones/assignments",
		"GET /admin/v1/zones/default-entry",
		"PUT /admin/v1/zones/assignments",
	}},
	{Status: "historical", Domain: "空间与集群", Reason: "V1/V2 旧 namespace 删除端点均返回 410 迁移错误，不能误配为永久删除工具；永久删除走独立审批 operation。", Tools: nil, Keys: []string{
		"DELETE /admin/v1/namespaces/{code}",
		"DELETE /admin/v2/namespaces/{id}",
	}},
	{Status: "internal", Domain: "协议/自观测", Reason: "协议握手、登录或认证属于协议内部动作，不提供领域工具。", Tools: nil, Keys: []string{
		"GET /admin/v2/mcp",
		"POST /admin/v1/auth/login",
		"POST /admin/v1/auth/logout",
		"POST /admin/v2/mcp",
		"POST /admin/v2/oauth/token",
	}},
	{Status: "restricted", Domain: "Agent内容", Reason: "仅一次性消费本客户端受限根目录列表，保留有效期、归属、事务清理和专项审计；只返回计数，任意路径、文件名和文件正文受限。", Tools: []string{"beacon.agent.browse.consume"}, Keys: []string{
		"GET /admin/v1/instances/{serverId}/browse",
	}},
	{Status: "restricted", Domain: "Agent内容", Reason: "只允许对已注册实例的插件根目录发起有界 list 并跟踪命令；自选路径、递归树和单文件读取属于任意文件代理禁区。", Tools: []string{"beacon.agent.browse.request", "beacon.agent.commands.get"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/browse",
	}},
	{Status: "restricted", Domain: "Agent内容", Reason: "旧授权兼容入口按 commandId 与 GET 共用一次性读取；只允许消费本客户端根目录摘要，其他客户端、任意路径和单文件正文受限。", Tools: []string{"beacon.agent.browse.consume"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/browse/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "Agent内容", Reason: "旧授权路由现按 commandId 直接定位，重用同一读取服务和审计；命令归属必须吻合，不签发授权或返回日志行。", Tools: []string{"beacon.agent.logs.get"}, Keys: []string{
		"POST /admin/v1/instances/{serverId}/logs/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "Agent内容", Reason: "沿用最新日志的有效期与读取专项审计，MCP 仅提供命令状态、可读行数和固定级别计数，不暴露日志正文。", Tools: []string{"beacon.agent.logs.get"}, Keys: []string{
		"GET /admin/v1/instances/{serverId}/logs",
	}},
	{Status: "restricted", Domain: "Agent命令", Reason: "按拓印申请编号核实原主体、命令和内容版本，一次性消费差异，只返自审摘要、大小和变化标记，不返明文、来源键或授权。", Tools: []string{"beacon.transfer.imprint.consume"}, Keys: []string{
		"POST /admin/v1/imprints/{commandId}/diff/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "Agent命令", Reason: "按本客户端原提交申请编号查有效授权，复核命令与内容版本后一次消费全部冲突；仅返回路径、大小、目标版本和逐项自审摘要，禁止正文与授权外泄。", Tools: []string{"beacon.transfer.reverse-fetch.consume"}, Keys: []string{
		"POST /admin/v1/reverse-fetch/tasks/{id}/conflicts/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "Agent命令", Reason: "旧冲突差异直读处理器固定拒绝，不能按路径绕过原提交申请的一次性授权，受控摘要单列在消费路由。", Tools: nil, Keys: []string{
		"GET /admin/v1/reverse-fetch/tasks/{id}/conflicts/diff",
	}},
	{Status: "restricted", Domain: "Agent命令", Reason: "旧拓印差异入口固定拒绝直读，不能新开无授权通道；原主体凭有效申请消费摘要。", Tools: nil, Keys: []string{
		"GET /admin/v1/imprints/{commandId}/diff",
	}},
	{Status: "covered", Domain: "MCP自查", Reason: "本人自查或运维排障查看调用详情；查看全局记录需填写理由并写审计，不返回参数正文与来源地址。", Tools: []string{"beacon.invocations.own.get", "beacon.invocations.get"}, Keys: []string{
		"GET /admin/v2/mcp/invocations/{invocationId}",
	}},
	{Status: "restricted", Domain: "MCP自查", Reason: "完整部署详情只对管理面可见，MCP 不提供读取自身部署策略的工具。", Tools: nil, Keys: []string{
		"GET /admin/v2/mcp/config",
	}},
	{Status: "restricted", Domain: "交付", Reason: "仅人工审批：变更单批准决定保留在人类管理面，MCP 不提供替代工具。", Tools: nil, Keys: []string{
		"POST /admin/v2/change-orders/{id}/approve",
	}},
	{Status: "restricted", Domain: "交付", Reason: "仅人工审批：变更单拒绝决定保留在人类管理面，MCP 不提供替代工具。", Tools: nil, Keys: []string{
		"POST /admin/v2/change-orders/{id}/reject",
	}},
	{Status: "restricted", Domain: "交付", Reason: "旧正文处理器固定拒绝。按空间、变更单、文件项和明确目标查询受管文件清单差异；复用目标快照或选择器限制，不下发读取命令、不返回正文。", Tools: []string{"beacon.delivery.file-items.list", "beacon.delivery.file-diff.get"}, Keys: []string{
		"GET /admin/v2/change-orders/{id}/items/{itemId}/file-diff",
	}},
	{Status: "restricted", Domain: "凭据治理", Reason: "human_only_operation：MCP 客户端凭据生命周期由人类管理面审批，MCP 不提供自举或自管理工具。", Tools: nil, Keys: []string{
		"GET /admin/v2/mcp-clients",
		"GET /admin/v2/mcp-clients/{clientId}",
		"POST /admin/v2/mcp-clients",
		"POST /admin/v2/mcp-clients/{clientId}/enable",
		"POST /admin/v2/mcp-clients/{clientId}/revoke",
		"POST /admin/v2/mcp-clients/{clientId}/rotate",
	}},
	{Status: "covered", Domain: "历史", Reason: "受控消息正文查看：MCP 工具要求填写查看理由、按观察范围校验并写专项审计，返回正文、哈希与大小；不再提供无理由直读。", Tools: []string{"beacon.history.messages.get", "beacon.messages.payload.request", "beacon.messages.payload.consume", "beacon.messages.payload.view"}, Keys: []string{
		"POST /admin/v2/messages/{messageId}/payload",
	}},
	{Status: "restricted", Domain: "审批", Reason: "凭据明文边界：一次性 secret 兑换不向 MCP 工具返回明文，仍由人类审批与受控领取流程负责。", Tools: nil, Keys: []string{
		"POST /admin/v2/approval-requests/{requestId}/credential-secret/redeem",
		"POST /admin/v2/approvals/{id}/credential-secret/redeem",
	}},
	{Status: "covered", Domain: "审批", Reason: "MCP 运维排障只读查看全局审批清单，脱敏投影且必须填写查看理由并写审计。", Tools: []string{"beacon.approvals.own.list", "beacon.approvals.list"}, Keys: []string{
		"GET /admin/v2/approvals",
		"GET /admin/v2/approval-requests",
	}},
	{Status: "covered", Domain: "审批", Reason: "MCP 运维排障只读查看全局审批详情，脱敏投影且必须填写查看理由并写审计。", Tools: []string{"beacon.approvals.own.get", "beacon.approvals.get"}, Keys: []string{
		"GET /admin/v2/approvals/{id}",
		"GET /admin/v2/approval-requests/{requestId}",
	}},
	{Status: "restricted", Domain: "审批", Reason: "显式工具边界：通用审批入口不能代替领域工具，MCP 必须冻结领域 schema 后逐项申请。", Tools: nil, Keys: []string{
		"POST /admin/v2/approval-requests",
	}},
	{Status: "restricted", Domain: "审计", Reason: "原始 JSON/CSV 包含审计详情和来源地址，不可透传；可用按条件分页的脱敏摘要及冷热游标分批读取。", Tools: []string{"beacon.audit.events.list"}, Keys: []string{
		"GET /admin/v1/audits/export",
	}},
	{Status: "restricted", Domain: "敏感内容", Reason: "旧配对授权在 REST 仅作定位器，不核验原申请者；MCP 不开放按他人授权反查，只接受明确资产或本人已完成的读取命令定位，再执行同空间受控比较和专项审计。", Tools: []string{"beacon.assets.diff.summary"}, Keys: []string{
		"POST /admin/v2/assets/pair-read/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "敏感内容", Reason: "旧配对申请已是 HTTP 差异直读别名；MCP 仅提供同一空间明确目标的审计差异摘要，不暴露文件内容。", Tools: []string{"beacon.assets.diff.summary"}, Keys: []string{
		"POST /admin/v2/assets/pair-read/approval-requests",
	}},
	{Status: "restricted", Domain: "敏感内容", Reason: "正文边界：敏感配置、配对读取或差异正文不向 MCP 暴露通用正文代理；必须另有受控投影与审计设计。", Tools: nil, Keys: []string{
		"POST /admin/v1/configs/{id}/plaintext/approval-requests",
		"POST /admin/v1/configs/{id}/plaintext/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "敏感内容", Reason: "限同一空间内两条受管清单记录，保留敏感规则、二进制与大小门禁和专项审计，仅投影一致性与字节数，不返回差异正文。", Tools: []string{"beacon.assets.diff.summary"}, Keys: []string{
		"POST /admin/v2/assets/diff",
	}},
	{Status: "restricted", Domain: "空间与集群", Reason: "新版创建与一次性接入令牌签发耦合，MCP 不能领取明文也不得创建后静默丢弃；无令牌建空间另有兼容工具。", Tools: nil, Keys: []string{
		"POST /admin/v2/namespaces",
	}},
	{Status: "restricted", Domain: "空间与集群", Reason: "轮换会作废旧令牌，唯一新明文只能由人工在控制台领取；机器入口不能丢弃明文导致接入中断。", Tools: nil, Keys: []string{
		"POST /admin/v2/namespaces/{id}/token/rotate",
	}},
	{Status: "restricted", Domain: "资产与交付", Reason: "迁移导出边界：配置下发导出会打包敏感原文，当前 MCP 不开放原始迁移包工具；需另行设计脱敏或受控交付边界。", Tools: nil, Keys: []string{
		"POST /admin/v1/export/config-delivery",
	}},
	{Status: "restricted", Domain: "配置/文件/覆盖集", Reason: "HTTP 兼容入口按命令号定位后重新读取；MCP 摘要只接本人已完成命令并复核空间和受管路径；原一次性授权消费保持原契约，不返回正文。", Tools: []string{"beacon.assets.preview.summary", "beacon.assets.preview.consume"}, Keys: []string{
		"POST /admin/v2/assets/preview/grants/{grantId}/consume",
	}},
	{Status: "restricted", Domain: "配置/文件/覆盖集", Reason: "旧 HTTP 申请路由现为直读兼容别名，对应已审计的安全摘要；既有 MCP 申请仍走旧受控审批，不将两种授权语义混同。", Tools: []string{"beacon.assets.preview.summary", "beacon.assets.preview.request"}, Keys: []string{
		"POST /admin/v2/assets/preview/approval-requests",
	}},
	{Status: "restricted", Domain: "配置/文件/资产", Reason: "受管资产先验清单、归属和运行资格，沿用敏感规则、原因、实时读取和专项审计；MCP 只投影大小、类型和截断标记，不暴露正文。", Tools: []string{"beacon.assets.preview.summary"}, Keys: []string{
		"POST /admin/v2/assets/preview",
	}},
	{Status: "covered", Domain: "通知", Reason: "MCP 只读查看范围化、脱敏的通知摘要与未读数，需填写查看理由并写审计；不提供已读状态写入。", Tools: []string{"beacon.notifications.list", "beacon.notifications.unread-count"}, Keys: []string{
		"GET /admin/v2/notifications",
		"GET /admin/v2/notifications/unread-count",
	}},
	{Status: "restricted", Domain: "通知", Reason: "实时事件订阅需长连接推送，不映射为请求型 MCP 工具；MCP 使用只读列表或未读数轮询。", Keys: []string{
		"GET /admin/v2/notifications/events",
	}},
	{Status: "restricted", Domain: "通知", Reason: "已读状态属于操作员，机器调用不能替操作员清除提醒。", Keys: []string{
		"POST /admin/v2/notifications/{id}/read",
		"POST /admin/v2/notifications/read-all",
	}},
	{Status: "restricted", Domain: "审批", Reason: "批量拒绝是管理台逐条拒绝的编排，机器端仅在独立审批决定开关及能力允许时逐条调用。", Tools: []string{"beacon.approvals.reject"}, Keys: []string{
		"POST /admin/v2/approval-requests/batch-reject",
	}},
}

var mcpCoverageToolGroups = []mcpCoverageToolGroup{
	{Domain: "Agent", Mode: "写", Names: []string{
		"beacon.agent.instances.offline",
		"beacon.agent.instances.online",
		"beacon.transfer.imprint.request",
		"beacon.transfer.reverse-fetch.scan",
	}},
	{Domain: "Agent", Mode: "读", Names: []string{
		"beacon.agent.instances.config-timeline",
		"beacon.agent.instances.get",
		"beacon.agent.instances.list",
		"beacon.agent.offline.list",
	}},
	{Domain: "Agent内容", Mode: "写", Names: []string{
		"beacon.agent.browse.consume",
		"beacon.agent.browse.request",
		"beacon.agent.logs.request",
	}},
	{Domain: "Agent内容", Mode: "读", Names: []string{
		"beacon.agent.commands.get",
		"beacon.agent.logs.get",
	}},
	{Domain: "Agent命令", Mode: "写", Names: []string{
		"beacon.agent.server.resync",
		"beacon.transfer.ignore-rules.create",
		"beacon.transfer.ignore-rules.delete",
		"beacon.transfer.imprint.confirm",
		"beacon.transfer.imprint.consume",
		"beacon.transfer.reverse-fetch.cancel",
		"beacon.transfer.reverse-fetch.consume",
		"beacon.transfer.reverse-fetch.resolve",
		"beacon.transfer.reverse-fetch.submit",
	}},
	{Domain: "Agent命令", Mode: "读", Names: []string{
		"beacon.transfer.ignore-rules.list",
		"beacon.transfer.imprint.get",
		"beacon.transfer.reverse-fetch.conflicts",
		"beacon.transfer.reverse-fetch.get",
		"beacon.transfer.reverse-fetch.list",
	}},
	{Domain: "Agent设置", Mode: "写", Names: []string{
		"beacon.agent.settings.update",
		"beacon.agent.settings.update-dangerous",
	}},
	{Domain: "Agent设置", Mode: "读", Names: []string{
		"beacon.agent.settings.get",
	}},
	{Domain: "MCP自查", Mode: "读", Names: []string{
		"beacon.invocations.get",
		"beacon.invocations.list",
		"beacon.invocations.own.get",
		"beacon.invocations.own.list",
	}},
	{Domain: "交付", Mode: "写", Names: []string{
		"beacon.delivery.batch.confirm",
		"beacon.delivery.order.cancel",
		"beacon.delivery.order.create",
		"beacon.delivery.order.delete",
		"beacon.delivery.order.diff-scan",
		"beacon.delivery.order.pause",
		"beacon.delivery.order.resume",
		"beacon.delivery.order.rollback",
		"beacon.delivery.order.submit",
		"beacon.delivery.order.update",
		"beacon.delivery.order.withdraw",
		"beacon.delivery.rollback.finish",
		"beacon.transfer.file-sync.create",
		"beacon.transfer.file-sync.pause",
		"beacon.transfer.file-sync.plan",
		"beacon.transfer.file-sync.resume",
		"beacon.transfer.file-sync.start",
		"beacon.transfer.file-sync.terminate",
	}},
	{Domain: "交付", Mode: "读", Names: []string{
		"beacon.delivery.events.list",
		"beacon.delivery.file-diff.get",
		"beacon.delivery.file-items.list",
		"beacon.delivery.impact.get",
		"beacon.delivery.observe.get",
		"beacon.delivery.order.get",
		"beacon.delivery.order.list",
		"beacon.delivery.rollback.records",
		"beacon.delivery.targets.list",
		"beacon.delivery.versions.list",
		"beacon.transfer.file-sync.events",
		"beacon.transfer.file-sync.get",
		"beacon.transfer.file-sync.list",
	}},
	{Domain: "元数据", Mode: "读", Names: []string{
		"beacon.metadata.namespaces.list",
	}},
	{Domain: "凭据治理", Mode: "写", Names: []string{
		"beacon.credentials.api-key.create",
		"beacon.credentials.api-key.revoke",
		"beacon.credentials.api-key.rotate",
	}},
	{Domain: "凭据治理", Mode: "读", Names: []string{
		"beacon.credentials.api-key.list",
	}},
	{Domain: "历史", Mode: "读", Names: []string{
		"beacon.history.commands.analytics",
		"beacon.history.commands.list",
		"beacon.history.connections.get",
		"beacon.history.connections.list",
		"beacon.history.connections.stats",
		"beacon.history.messages.get",
		"beacon.history.messages.list",
		"beacon.history.messages.stats",
		"beacon.history.scheduling-decisions.list",
	}},
	{Domain: "告警", Mode: "写", Names: []string{
		"beacon.alerts.events.batch-handle",
		"beacon.alerts.events.handle",
		"beacon.alerts.events.set-level",
	}},
	{Domain: "告警", Mode: "读", Names: []string{
		"beacon.alerts.events.context",
		"beacon.alerts.events.list",
		"beacon.alerts.inbox.list",
	}},
	{Domain: "审批", Mode: "写", Names: []string{
		"beacon.approvals.approve",
		"beacon.approvals.own.withdraw",
		"beacon.approvals.reject",
	}},
	{Domain: "审批", Mode: "读", Names: []string{
		"beacon.approvals.get",
		"beacon.approvals.list",
		"beacon.approvals.own.get",
		"beacon.approvals.own.list",
	}},
	{Domain: "审计", Mode: "读", Names: []string{
		"beacon.audit.events.analytics",
		"beacon.audit.events.list",
	}},
	{Domain: "归档", Mode: "写", Names: []string{
		"beacon.archive.jobs.cancel",
		"beacon.archive.jobs.create",
		"beacon.archive.jobs.retry",
	}},
	{Domain: "归档", Mode: "读", Names: []string{
		"beacon.archive.jobs.get",
		"beacon.archive.jobs.list",
		"beacon.archive.overview.get",
	}},
	{Domain: "拓扑", Mode: "写", Names: []string{
		"beacon.topology.bc-clusters.create",
		"beacon.topology.bc-clusters.delete",
		"beacon.topology.bc-clusters.update",
		"beacon.topology.regions.create",
		"beacon.topology.regions.delete",
		"beacon.topology.regions.update",
		"beacon.topology.server.disable-draining",
		"beacon.topology.server.enable-draining",
		"beacon.topology.server.resync-directory",
		"beacon.topology.server.set-default-entry",
		"beacon.topology.server.tags.delete",
		"beacon.topology.server.tags.set",
		"beacon.topology.server.transfer-placement",
		"beacon.topology.server.update",
		"beacon.topology.servers.assign",
		"beacon.topology.servers.rezone",
		"beacon.topology.zones.create",
		"beacon.topology.zones.delete",
		"beacon.topology.zones.update",
	}},
	{Domain: "拓扑", Mode: "读", Names: []string{
		"beacon.lifecycle.server.impact",
		"beacon.topology.lobby-clusters.get",
		"beacon.topology.lobby-clusters.list",
		"beacon.topology.servers.list",
		"beacon.topology.shared-pools.get",
		"beacon.topology.shared-pools.list",
		"beacon.topology.snapshot.get",
		"beacon.topology.zone-tree.get",
	}},
	{Domain: "敏感内容", Mode: "写", Names: []string{
		"beacon.assets.preview.consume",
		"beacon.assets.preview.request",
		"beacon.messages.payload.consume",
		"beacon.messages.payload.request",
	}},
	{Domain: "敏感内容", Mode: "读", Names: []string{
		"beacon.assets.diff.summary",
		"beacon.messages.payload.view",
	}},
	{Domain: "文件", Mode: "写", Names: []string{
		"beacon.files.batch.delete",
		"beacon.files.batch.disable",
		"beacon.files.batch.enable",
		"beacon.files.create",
		"beacon.files.delete",
		"beacon.files.import",
		"beacon.files.publish",
		"beacon.files.rollback",
	}},
	{Domain: "生命周期", Mode: "写", Names: []string{
		"beacon.lifecycle.namespace.archive",
		"beacon.lifecycle.namespace.permanent-delete",
		"beacon.lifecycle.namespace.restore",
		"beacon.lifecycle.server.archive",
		"beacon.lifecycle.server.permanent-delete",
		"beacon.lifecycle.server.restore",
	}},
	{Domain: "空间与集群", Mode: "写", Names: []string{
		"beacon.metadata.envs.create",
		"beacon.metadata.envs.delete",
		"beacon.metadata.envs.set-namespaces",
		"beacon.metadata.envs.update",
		"beacon.metadata.namespaces.create",
		"beacon.metadata.namespaces.update",
		"beacon.topology.namespace.resync-directory",
		"beacon.trust.namespace.grant",
		"beacon.trust.namespace.revoke",
	}},
	{Domain: "空间与集群", Mode: "读", Names: []string{
		"beacon.lifecycle.namespace.impact",
		"beacon.metadata.envs.list",
		"beacon.trust.namespace.list",
	}},
	{Domain: "系统", Mode: "写", Names: []string{
		"beacon.system.settings.update",
		"beacon.system.settings.update-dangerous",
		"beacon.system.update.apply",
		"beacon.system.update.cancel",
		"beacon.system.update.rollback",
	}},
	{Domain: "系统", Mode: "读", Names: []string{
		"beacon.system.errors.recent",
		"beacon.system.logs.recent",
		"beacon.system.observability.get",
		"beacon.system.runtime.diagnostic",
		"beacon.system.settings.list",
		"beacon.system.status.get",
		"beacon.system.tasks.failures",
		"beacon.system.update.check",
		"beacon.system.update.proxy-test",
		"beacon.system.update.status",
	}},
	{Domain: "通知", Mode: "读", Names: []string{
		"beacon.notifications.list",
		"beacon.notifications.unread-count",
	}},
	{Domain: "覆盖集", Mode: "写", Names: []string{
		"beacon.override-sets.delete",
		"beacon.override-sets.publish",
		"beacon.override-sets.rollback",
	}},
	{Domain: "观测", Mode: "写", Names: []string{
		"beacon.metrics.health-weights.update",
	}},
	{Domain: "观测", Mode: "读", Names: []string{
		"beacon.metrics.health-weights.get",
		"beacon.metrics.health.get",
		"beacon.metrics.health.list",
		"beacon.metrics.health.snapshots",
		"beacon.metrics.legacy.summary",
		"beacon.metrics.legacy.trend",
		"beacon.metrics.series.query",
		"beacon.metrics.summary.get",
	}},
	{Domain: "调度", Mode: "写", Names: []string{
		"beacon.scheduling.drains.remove",
		"beacon.scheduling.drains.set",
	}},
	{Domain: "调度", Mode: "读", Names: []string{
		"beacon.history.scheduling-decisions.get",
		"beacon.history.scheduling-decisions.summary",
		"beacon.scheduling.drains.list",
		"beacon.scheduling.placement.get",
	}},
	{Domain: "身份", Mode: "写", Names: []string{
		"beacon.identity.agent.allow-reapply",
		"beacon.identity.agent.approve",
		"beacon.identity.agent.disable",
		"beacon.identity.agent.enable",
		"beacon.identity.agent.reject",
		"beacon.identity.agent.resolve-conflict",
		"beacon.identity.agent.set-endpoint",
		"beacon.identity.agent.unbind",
	}},
	{Domain: "身份", Mode: "读", Names: []string{
		"beacon.identity.agent.get",
		"beacon.identity.agent.list",
	}},
	{Domain: "配置", Mode: "写", Names: []string{
		"beacon.config.batch.delete",
		"beacon.config.batch.disable",
		"beacon.config.batch.enable",
		"beacon.config.delete",
		"beacon.config.gray.promote",
		"beacon.config.gray.publish",
		"beacon.config.publish",
		"beacon.config.reversible.undo",
		"beacon.config.rollback",
	}},
	{Domain: "配置", Mode: "读", Names: []string{
		"beacon.config.reversible.list",
	}},
	{Domain: "配置/文件/资产", Mode: "写", Names: []string{
		"beacon.assets.index.rescan",
		"beacon.assets.sensitive-rules.update",
		"beacon.config.create",
		"beacon.config.files.create",
		"beacon.config.files.purge",
		"beacon.config.files.restore",
		"beacon.config.files.trash",
		"beacon.config.files.update",
		"beacon.config.gray.abort",
		"beacon.config.scopes.remove",
		"beacon.config.versions.rollback",
		"beacon.config.versions.save",
		"beacon.override-sets.create",
	}},
	{Domain: "配置/文件/资产", Mode: "读", Names: []string{
		"beacon.assets.index.compare",
		"beacon.assets.index.search",
		"beacon.assets.preview.summary",
		"beacon.assets.rescan.get",
		"beacon.assets.scan-status.list",
		"beacon.assets.sensitive-rules.get",
		"beacon.config.diff",
		"beacon.config.effective",
		"beacon.config.files.diff",
		"beacon.config.files.effective",
		"beacon.config.files.get",
		"beacon.config.files.list",
		"beacon.config.files.validate",
		"beacon.config.get",
		"beacon.config.gray.list",
		"beacon.config.impact",
		"beacon.config.list",
		"beacon.config.revisions.get",
		"beacon.config.revisions.list",
		"beacon.config.scopes.list",
		"beacon.config.trash.list",
		"beacon.config.versions.get",
		"beacon.config.versions.list",
		"beacon.files.effective",
		"beacon.files.get",
		"beacon.files.list",
		"beacon.files.revisions.get",
		"beacon.files.revisions.list",
		"beacon.override-sets.dry-run",
		"beacon.override-sets.get",
		"beacon.override-sets.list",
		"beacon.override-sets.revisions.list",
	}},
}
