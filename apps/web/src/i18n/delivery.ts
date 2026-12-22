// 审批域文案（/approvals 汇总全部待审批申请的唯一入口，不继承页眉观测筛选）。
// 配置交付（配置中心 / 文件资产 / 变更单）页面已下线，仅保留审批所需文案。
export const delivery = {
  approvals: {
    // 页头「文档」按钮文案
    docButton: '文档',
    reference: {
      kind: {
        server: '服务器', approval: '关联审批', 'change-order': '变更单', namespace: '命名空间',
        zone: '小区', region: '大区', bc_cluster: 'BC 集群', lobby_cluster: '大厅集群',
      },
      hint: '点击查看详情',
      openPage: '打开完整页',
      close: '关闭查询',
      snapshot: '申请时快照',
      asset: '资产信息',
      assetId: '资产编号',
      request: '申请目标',
      online: '在线',
      offline: '离线',
      readOnly: '只读查询',
      showServers: '展开服务器列表',
      external: '外部链接，打开前请核对目标',
      current: '当前信息',
      loading: '查询中…',
      unavailable: '查询失败，请稍后重试',
      forbidden: '无权查看此信息',
      missing: '在指定范围内未找到记录',
      mismatch: '编号或范围无法唯一匹配',
      name: '名称',
      lifecycle: '生命周期',
      placement: '当前归属',
      connection: '连接状态',
      draining: '排空中',
      notDraining: '未排空',
      sampledAt: '采样时间',
      updatedAt: '更新时间',
      serverCount: '服务器数',
      clusterCount: 'BC 集群数',
      proxyCount: '代理数',
      regionCount: '大区数',
      zoneCount: '小区数',
      defaultEntryCount: '默认入口数',
      memberCount: '成员数',
      schedulableCount: '可调度数',
      ready: '已就绪',
      notReady: '未就绪',
    },
    pageDesc:
      '统一审批入口，不继承页眉环境或命名空间筛选。悬停预览关联信息，点击可在当前页查询。',
    columns: {
      requestId: '申请编号',
      summary: '摘要',
      domain: '领域',
      requester: '申请主体',
      status: '状态',
      createdAt: '创建时间',
      expiresAt: '过期',
    },
    // 视图切换：同一份队列的两种呈现（工作台逐条细看 / 表格横着比）
    view: {
      switchLabel: '视图模式',
      workbench: '工作台',
      table: '表格',
    },
    // 表格视图列头（与上方 columns 段无关：那一段是旧列表页遗留，已无引用）
    table: {
      col: {
        select: '勾选',
        summary: '摘要',
        status: '状态',
        risk: '风险',
        reason: '申请理由',
        principal: '主体',
        createdAt: '时间',
        actions: '操作',
      },
      // 过期行不折叠地排在末尾，操作列用一句话代替按钮
      expiredHint: '已过期',
    },
    // 筛选控件：键名 = 字段名（aria-label 用），Placeholder 后缀 = 占位符，All 后缀 = 「不筛选」哨兵选项
    filters: {
      advanced: '高级筛选',
      status: '审批状态',
      statusAll: '全部状态',
      keyword: '审批关键字',
      keywordPlaceholder: '搜索申请编号 / 摘要',
      operation: 'operation / 领域',
      operationPlaceholder: '领域，如 config.publish',
      risk: '风险级别',
      riskAll: '全部风险',
      requesterType: '申请主体类型',
      requesterTypeAll: '全部主体',
      requester: '申请人',
      requesterPlaceholder: '申请人',
      createdFrom: '创建时间起',
      createdTo: '创建时间止',
      expiresFrom: '过期时间起',
      expiresTo: '过期时间止',
      groups: {
      },
    },
    // 列表区：加载 / 错误态、空态与命名空间提示（总数只由分页条 observability.common.pageInfo 展示）
    list: {
      loadFailed: '审批列表加载失败',
      retry: '重试',
      emptyAll: '暂无审批记录',
      emptyFiltered: '当前筛选无结果',
      clearFilters: '清除筛选',
      namespaceGlobal: '全局',
      namespaceRef: 'namespace {{id}}',
      // 卡片 meta 行：{{time}} 为 timeUntil 倒计时；已过期行由「已过期」徽标表达，不再重复倒计时
      expiryMeta: '{{time}}过期',
      reasonEmpty: '未填写申请理由',
      // 列表行漂移徽标（前端从 currentDiff 聚合）
      driftBadge: '已漂移',
      // 行内不渲染批准时的语义说明：高风险必须进详情看证据
      approveRequiresDetail: '需在详情中查看证据后审批',
    },
    // 批量选择 / 批量拒绝（仅 pending 且可拒绝的行可勾选）
    batch: {
      selectAll: '全选可批量操作的申请',
      selectRow: '选择申请 {{id}}',
      selectedCount: '已选 {{count}} 条',
      rejectSelected: '批量拒绝',
      clearSelection: '清除选择',
    },
    // 「时间已过期但仍 pending」的兜底分区：sweeper 上线后理论上不该有，防御性分组折叠展示
    expiredSection: {
      title: '已过期',
      hint: '可批量拒绝清理',
    },
    // 申请状态（筛选选项、状态徽标、时间线条目类型回退共用）
    status: {
      pending: '待审批',
      executing: '执行中',
      succeeded: '已完成',
      failed: '执行失败',
      rejected: '已拒绝',
      withdrawn: '已撤回',
      expired: '已过期',
    },
    // 时间线条目类型：以上两个不是申请状态，需要单独文案
    timeline: {
      requested: '已提交',
      approved: '已批准',
    },
    risk: {
      low: '低',
      medium: '中',
      high: '高',
      critical: '严重',
    },
    // 相对时间（列表扫读用；绝对时间放悬浮提示）
    timeAgo: {
      justNow: '刚刚',
      minutes: '{{count}} 分钟前',
      hours: '{{count}} 小时前',
      days: '{{count}} 天前',
    },
    // 过期倒计时（未到期时用；已过期由状态徽标表达）
    timeUntil: {
      minutes: '{{count}} 分钟后',
      hours: '{{count}} 小时后',
      days: '{{count}} 天后',
    },
    // 风险徽标：{{risk}} 取自 risk.*
    riskBadge: '{{risk}}风险',
    principal: {
      human: '人类',
      api_key: 'API 密钥',
      mcp: 'MCP',
      system: '系统',
    },
    // 详情主从视图
    detail: {
      // 结果引用被判定为敏感内容时的脱敏占位
      masked: '（敏感，已脱敏）',
      title: '审批详情',
      close: '关闭详情',
      loadFailed: '审批详情加载失败',
      retry: '重试',
      sections: {
        riskImpact: '风险与影响',
        snapshot: '申请快照',
        currentFacts: '当前事实',
        diff: '快照 / 当前差异',
        timeline: '时间线',
        // 快照 / 事实 / 差异三区块合并后的单一分区标题（「目标现在怎么样」）
        targetState: '目标状态',
        // 申请理由独立成卡的分区标题
        reason: '申请理由',
      },
      // 申请理由卡的申请人一行：{{principal}} 取 principal.*，{{name}} 为缩短后的主体 id
      requestedBy: '{{principal}} · {{name}}',
      resultLink: '查看领域结果与审计',
      // resultRef 不是网址（形如 apr-result-<id> 的不透明引用）时的标签与复制动作
      resultRef: '结果引用',
      copy: '复制',
      copied: '已复制',
      // 底部机器元信息一行：哈希与版本
      payloadHash: '载荷 {{hash}}',
      version: 'v{{version}}',
      // 机器元信息折叠触发器（载荷哈希 / 版本 / 过期时间等追溯字段默认收起）
      machineInfo: '机器信息',
      // 失败申请顶部的失败摘要与尝试次数
      failedNoReason: '执行失败（未提供失败摘要）',
      attemptCount: '第 {{count}} 次尝试',
      noActions: '当前主体没有可执行的审批操作。',
      // 列表 / 详情共用的过期与相对时间表达
      expiresAt: '过期时间 {{time}}',
      expiredBanner: '申请已过期，无法再批准执行；如仍需该操作请重新提交申请。',
      evidenceUnavailable: '该操作类型暂不提供实时事实对比，请依据上方冻结快照与申请理由审批。',
      // 批准被阻断的原因（与按钮禁用同源判定）
      blocked: {
        drift: '当前事实已漂移，需按当前事实重新申请',
        evidence: '快照或当前证据不可用/已过期',
        expired: '申请已过期',
      },
      // 归属变化对照块（拓扑类操作）：左「当前」→ 右「审批后」
      compare: {
        title: '归属变化',
        current: '当前',
        after: '审批后',
        // 快照里三个归属 id 全为 null：该服务器确实没有归属，不是「取不到」
        unassigned: '未分配',
        note: '右侧为申请意图，实际执行以目标状态校验为准',
      },
    },
    // 主从工作台右栏（常驻详情面板）的空态与快捷键提示
    panel: {
      noSelection: '在左侧选择一条申请',
      filteredOut: '该申请不在当前筛选结果中',
      loading: '加载审批详情…',
      loadFailed: '审批详情加载失败',
      retry: '重试',
    },
    shortcuts: {
      navigate: '↑↓ 切换',
      approve: '⌘/Ctrl+Enter 批准并执行',
      // 操作条右侧一行小字（窄屏隐藏，键盘操作才在桌面端）
      hint: '↑↓ 切换 · ⌘/Ctrl+Enter 批准并执行',
    },
    // 目标状态证据区（快照 / 事实 / 对照合并后的单一分区）
    evidence: {
      // 差异对照表的三列表头
      columns: {
        item: '项目',
        atRequest: '申请时',
        now: '现在',
      },
      // 漂移徽标：前端从 currentDiff 聚合，不依赖后端 driftStatus
      driftBadge: '{{count}} 项漂移',
      // 后端只报 driftStatus=detected 但没有逐行明细时的兜底徽标
      driftBadgeGeneric: '已漂移',
      // 未变化事实默认折叠的一行摘要
      unchangedCollapsed: '目标状态与申请时一致 · {{count}} 项',
      // 无变化时的压缩分区（N 项一致）
      consistent: '目标状态 · {{count}} 项一致',
      noFacts: '目标状态：该操作未提供快照或实时事实',
      // 只有申请时快照才有的行（实时事实无对应行），单独小字列出
      snapshotOnly: '申请时快照（{{count}} 项）',
      // 证据行值的中文化：命名空间数字主键 → 显示名
      namespaceValue: '{{name}} (命名空间 {{id}})',
      // 证据行值的中文化：服务器行值补显示名
      serverValue: '{{name}} ({{id}})',
    },
    // 证据行里出现的枚举值中文化
    enums: {
      // 生命周期：与 system.lifecycle.status 复用同一套中文口径
      lifecycle: {
        active: '有效',
        archived: '已归档',
        tombstoned: '已墓碑',
      },
      // 交付变更单状态（证据行 `当前状态=pending_approval` 等）
      orderStatus: {
        pending_approval: '待审批',
        approved: '已批准',
        rolling: '下发中',
        paused: '已暂停',
        succeeded: '已完成',
        failed: '失败',
        cancelled: '已取消',
        rolled_back: '已回滚',
      },
    },
    // 操作意图卡：一句话意图 + 参数表
    intent: {
      title: '操作意图',
      // 未收录进白名单的参数折叠入口
      moreParams: '更多参数（{{count}} 项）',
      precondition: '执行前校验：{{text}}',
      booleanYes: '是',
      booleanNo: '否',
      listSeparator: '、',
      // 服务器超过 3 台时收敛为计数
      serverCount: '{{count}} 台服务器',
      // 目标解析失败时的兜底展示（迁移到「未分配」也走同一句）
      targetUnassigned: '未分配',
      // 目标类型的机器枚举中文化（targetKind）
      targetKinds: {
        zone: '小区',
        region: '大区',
        bc_cluster: 'BC 集群',
        lobby_cluster: '大厅集群',
        server: '服务器',
        namespace: '命名空间',
        change_order: '变更单',
      },
      // 参数名：键为白名单内的语义键（PARAM_LABELS 的取值）
      params: {
        target: '目标',
        targetKind: '目标类型',
        targetType: '目标类型',
        server: '服务器',
        servers: '服务器',
        isDefaultEntry: '设为默认入口',
        archiveReason: '归档原因',
        reason: '原因',
        order: '变更单',
        batch: '批次',
        expectedStatus: '期望状态',
        expectedVersion: '期望版本',
        expectedLifecycle: '期望生命周期',
        forceUnbindOccupier: '强制解绑占用',
        identity: '身份',
        namespace: '命名空间',
        namespaceCode: '命名空间编码',
        change: '变更',
        draining: '排空状态',
        mode: '模式',
      },
      // 一句话意图模板：键 = operationKind，值带插值
      templates: {
        deliveryApprove: '批准交付变更单 {{order}}',
        deliveryResume: '继续交付变更单 {{order}}',
        deliveryConfirmBatch: '确认变更单 {{order}} 的第 {{batch}} 批',
        deliveryConfirmBatchNoBatch: '确认变更单 {{order}} 的下一批',
        deliveryRollback: '回滚变更单 {{order}}',
        deliveryRollbackFinish: '结束变更单 {{order}} 的回滚',
        deliveryDraftDelete: '删除变更单 {{order}} 的草稿',
        identityApprove: '确认接入身份 {{identity}}',
        identityUnbind: '解绑身份 {{identity}}',
        identityEnable: '启用身份 {{identity}}',
        identityResolveConflict: '处置身份冲突 {{identity}}',
        identityAllowReapply: '允许身份 {{identity}} 重新申请',
        topologyServerAssign: '把 {{servers}} 分配到 {{target}}',
        topologyLobbyMemberMove: '把服务器 {{server}} 迁入 {{target}}',
        topologyServerRezone: '把 {{servers}} 换区到 {{target}}',
        topologyDefaultEntrySet: '把服务器 {{server}} 设为默认入口',
        topologyDefaultEntryUnset: '取消服务器 {{server}} 的默认入口',
        topologyDrainingDisable: '取消服务器 {{server}} 的排空',
        fileImport: '导入文件 {{target}}',
        serverArchive: '归档服务器 {{server}}',
        serverRestore: '恢复服务器 {{server}}',
        serverPermanentDelete: '永久删除服务器 {{server}}',
        namespaceArchive: '归档命名空间 {{namespace}}',
        namespaceRestore: '恢复命名空间 {{namespace}}',
        namespacePermanentDelete: '永久删除命名空间 {{namespace}}',
        mcpClientCreate: '创建 MCP 客户端 {{client}}',
        mcpClientRotate: '轮换 MCP 客户端 {{client}} 的密钥',
        credentialCreate: '创建 API 密钥 {{name}}',
        credentialRotate: '轮换 API 密钥 {{name}}',
      },
      // 列表行的简短形态：只有动作 + 资源（目标部分列表省略，详情看）
      listTemplates: {
        deliveryApprove: '批准变更单 #{{resource}}',
        deliveryResume: '继续变更单 #{{resource}}',
        deliveryConfirmBatch: '确认变更单 #{{resource}} 的批次',
        deliveryRollback: '回滚变更单 #{{resource}}',
        deliveryRollbackFinish: '结束变更单 #{{resource}} 的回滚',
        deliveryDraftDelete: '删除变更单 #{{resource}} 草稿',
        lobbyMemberMove: '迁入 {{resource}}',
        serverArchive: '归档 {{resource}}',
        serverRestore: '恢复 {{resource}}',
        serverPermanentDelete: '永久删除 {{resource}}',
        drainingDisable: '取消 {{resource}} 的排空',
      },
    },
    // 审批动作（按钮与二次确认弹窗共用）
    actions: {
      approve: '批准并执行',
      reject: '拒绝',
      withdraw: '撤回',
    },
    confirm: {
      approveTitle: '确认批准并执行',
      rejectTitle: '确认拒绝审批',
      withdrawTitle: '确认撤回申请',
      approveDesc: '批准只调用统一审批 API，服务端将自动创建执行任务。',
      rejectDesc: '拒绝后申请进入终态，必须填写原因。',
      withdrawDesc: '撤回后申请进入终态，原因可选。',
      batchRejectTitle: '批量拒绝 {{count}} 条申请',
      batchRejectDesc: '所选申请将全部进入终态，必须填写共用拒绝原因。',
    },
    // 批量拒绝结果反馈（toast）：逐条继续式执行，失败行逐条回报不静默
    batchResult: {
      allOk: '已拒绝 {{count}} 条申请',
      partialFail: '已拒绝 {{ok}} 条，失败 {{fail}} 条：{{error}}',
    },
    // 前端内部错误（缺申请编号时会在确认弹窗内回显）
    errors: {
      missingRequestId: '缺少审批申请编号',
    },
    // 审批操作名：键 = 服务端 authz.Operation 的 Kind。
    //
    // 为什么必须在前端翻译：safe_summary / impact_summary 是审批创建时刻写库的
    // 纯文本，服务端只做 `kind + " " + resource/id` 拼接（approval_service.go 的
    // safeSummary），不含文案；历史申请改不了。所以展示层按 operationKind 翻译，
    // 缺翻译时才回落到服务端原文，绝不能把 `identity.allow_reapply` 直接摆给用户。
    //
    // 键名与服务端逐字对应（注意与审计 action 的词汇不同：
    // 审计是 identity.reapply_allowed，审批 kind 是 identity.allow_reapply）。
    operations: {
      // ---- agent 命令与运行参数 ----
      'agent.command.fs_browse': '浏览实例文件',
      'agent.command.imprint': '从实例取回文件',
      'agent.command.imprint.confirm': '确认写回实例配置',
      'agent.command.resync': '重同步实例',
      'agent.command.reverse_resolve': '反向解析文件归属',
      'agent.command.reverse_scan': '反向扫描文件归属',
      'agent.command.reverse_submit': '提交反向归属结果',
      'agent.command.tail_logs': '读取实例日志',
      'agent-settings.update.dangerous': '下发高危运行参数',
      // ---- 配置中心 ----
      'config.publish': '发布配置',
      'config.rollback': '回滚配置',
      'config.delete': '删除配置',
      'config.gray_publish': '灰度发布配置',
      'config.gray_promote': '灰度晋升配置',
      'config.batch_enable': '批量启用配置',
      'config.batch_disable': '批量停用配置',
      'config.batch_delete': '批量删除配置',
      'config.sensitive_plaintext_read': '查看配置敏感明文',
      // ---- 凭据 ----
      'credential.create': '创建 API 密钥',
      'credential.rotate': '轮换 API 密钥',
      // ---- 交付 ----
      'delivery.approve': '批准交付变更单',
      'delivery.confirm_batch': '确认交付批次',
      'delivery.resume': '继续交付',
      'delivery.rollback': '回滚交付',
      'delivery.rollback_finish': '结束交付回滚',
      'delivery.draft_delete': '删除交付草稿',
      // ---- 文件资产 ----
      'file.create': '创建文件',
      'file.publish': '发布文件',
      'file.rollback': '回滚文件',
      'file.delete': '删除文件',
      'file.import': '导入文件',
      'file.batch_enable': '批量启用文件',
      'file.batch_disable': '批量停用文件',
      'file.batch_delete': '批量删除文件',
      'file.sensitive_content_read': '查看文件敏感内容',
      // ---- 身份 ----
      'identity.approve': '确认接入身份',
      'identity.unbind': '解绑身份',
      'identity.enable': '启用身份',
      'identity.resolve_conflict': '处置身份冲突',
      'identity.allow_reapply': '允许身份重新申请',
      // ---- MCP 客户端 ----
      'mcp.client.create': '创建 MCP 客户端',
      'mcp.client.rotate': '轮换 MCP 客户端密钥',
      'mcp.client.enable': '启用 MCP 客户端',
      // ---- 消息 ----
      'message.payload.read': '查看消息正文',
      // ---- 生命周期 ----
      'namespace.archive': '归档命名空间',
      'namespace.restore': '恢复命名空间',
      'namespace.permanent_delete': '永久删除命名空间',
      'server.archive': '归档服务器',
      'server.restore': '恢复服务器',
      'server.permanent_delete': '永久删除服务器',
      'namespace_trust.grant': '授予命名空间信任',
      // ---- 覆盖集 ----
      'override_set.publish': '发布覆盖集',
      'override_set.rollback': '回滚覆盖集',
      'override_set.delete': '删除覆盖集',
      // ---- 拓扑 ----
      'topology.server_assign': '分配服务器',
      'topology.server_rezone': '调整服务器拓扑归属',
      'topology.default_entry.change': '变更默认入口',
      'topology.lobby_member.move': '迁移大厅成员',
      'topology.draining.disable': '取消服务器排空',
      // ---- 系统 ----
      'settings.update.dangerous': '变更高危设置',
      'system.update.apply': '应用控制面更新',
      'system.update.rollback': '回滚控制面版本',
    },
    // 操作名无法匹配时的兜底：只显示资源，不把 kind 原文甩给用户
    unknownOperation: '未知操作（{{kind}}）',
  },
} as const
