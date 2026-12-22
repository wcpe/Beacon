// English approvals-domain copy (/approvals), mirroring the Simplified Chinese source.
// Config-delivery pages have been removed; only approval copy remains.
export const delivery = {
  approvals: {
    // 页头「文档」按钮文案
    docButton: 'Docs',
    reference: {
      kind: {
        server: 'Server', approval: 'Related approval', 'change-order': 'Change order', namespace: 'Namespace',
        zone: 'Zone', region: 'Region', bc_cluster: 'BC cluster', lobby_cluster: 'Lobby cluster',
      },
      hint: 'Click to view details',
      openPage: 'Open full page',
      close: 'Close lookup',
      snapshot: 'Request snapshot',
      asset: 'Asset details',
      assetId: 'Asset ID',
      request: 'Request target',
      online: 'Online',
      offline: 'Offline',
      readOnly: 'Read-only lookup',
      showServers: 'Show server list',
      external: 'External link. Check the destination before opening.',
      current: 'Current details',
      loading: 'Looking up…',
      unavailable: 'Lookup failed. Try again later.',
      forbidden: 'You do not have access to this information.',
      missing: 'Record not found in this scope.',
      mismatch: 'The ID or scope does not match a unique record.',
      name: 'Name',
      lifecycle: 'Lifecycle',
      placement: 'Placement',
      connection: 'Connection',
      draining: 'Draining',
      notDraining: 'Not draining',
      sampledAt: 'Sampled at',
      updatedAt: 'Updated at',
      serverCount: 'Servers',
      clusterCount: 'BC clusters',
      proxyCount: 'Proxies',
      regionCount: 'Regions',
      zoneCount: 'Zones',
      defaultEntryCount: 'Default entries',
      memberCount: 'Members',
      schedulableCount: 'Schedulable',
      ready: 'Ready',
      notReady: 'Not ready',
    },
    pageDesc:
      'All approvals, independent of header filters. Hover to preview a reference or click to inspect it here.',
    columns: {
      requestId: 'Request ID',
      summary: 'Summary',
      domain: 'Domain',
      requester: 'Requester',
      status: 'Status',
      createdAt: 'Created at',
      expiresAt: 'Expires',
    },
    // 视图切换：同一份队列的两种呈现（工作台逐条细看 / 表格横着比）
    view: {
      switchLabel: 'View mode',
      workbench: 'Workbench',
      table: 'Table',
    },
    // 表格视图列头（与上方 columns 段无关：那一段是旧列表页遗留，已无引用）
    table: {
      col: {
        select: 'Select',
        summary: 'Summary',
        status: 'Status',
        risk: 'Risk',
        reason: 'Reason',
        principal: 'Requester',
        createdAt: 'Created at',
        actions: 'Actions',
      },
      // 过期行不折叠地排在末尾，操作列用一句话代替按钮
      expiredHint: 'Expired',
    },
    // 筛选区：key 为字段名（同时用作 aria-label），Placeholder 后缀为占位符，All 后缀为「不限」哨兵选项
    filters: {
      advanced: 'Advanced filters',
      status: 'Approval status',
      statusAll: 'All statuses',
      keyword: 'Approval keyword',
      keywordPlaceholder: 'Search request ID / summary',
      operation: 'Operation / domain',
      operationPlaceholder: 'Domain, e.g. config.publish',
      risk: 'Risk level',
      riskAll: 'All risk levels',
      requesterType: 'Requester type',
      requesterTypeAll: 'All requesters',
      requester: 'Requester',
      requesterPlaceholder: 'Requester',
      createdFrom: 'Created from',
      createdTo: 'Created before',
      expiresFrom: 'Expires from',
      expiresTo: 'Expires before',
      groups: {
      },
    },
    // 列表区：加载 / 错误态、空态与命名空间提示（总数只由分页条 observability.common.pageInfo 展示）
    list: {
      loadFailed: 'Failed to load the approval list',
      retry: 'Retry',
      emptyAll: 'No approval records',
      emptyFiltered: 'No results for the current filters',
      clearFilters: 'Clear filters',
      namespaceGlobal: 'Global',
      namespaceRef: 'namespace {{id}}',
      // 卡片 meta 行：{{time}} 为 timeUntil 倒计时；已过期行由「已过期」徽标表达，不再重复倒计时
      expiryMeta: 'expires {{time}}',
      reasonEmpty: 'No reason given',
      // 列表行漂移徽标（前端从 currentDiff 聚合）
      driftBadge: 'Drifted',
      // 行内不渲染批准时的语义说明：高风险必须进详情看证据
      approveRequiresDetail: 'Review the evidence in detail before approving',
    },
    // 批量选择 / 批量拒绝（仅 pending 且可拒绝的行可勾选）
    batch: {
      selectAll: 'Select all rejectable requests',
      selectRow: 'Select request {{id}}',
      selectedCount: '{{count}} selected',
      rejectSelected: 'Reject selected',
      clearSelection: 'Clear selection',
    },
    // 「时间已过期但仍 pending」的兜底分区：sweeper 上线后理论上不该有，防御性分组折叠展示
    expiredSection: {
      title: 'Expired',
      hint: 'can be cleaned up by batch rejection',
    },
    // 申请状态（筛选选项、状态徽标与时间线兜底共用）
    status: {
      pending: 'Pending',
      executing: 'Running',
      succeeded: 'Completed',
      failed: 'Failed',
      rejected: 'Rejected',
      withdrawn: 'Withdrawn',
      expired: 'Expired',
    },
    // 时间线条目类型：下面两项不是申请状态，需要各自独立的文案
    timeline: {
      requested: 'Submitted',
      approved: 'Approved',
    },
    risk: {
      low: 'Low',
      medium: 'Medium',
      high: 'High',
      critical: 'Critical',
    },
    // 相对时间（列表扫读用；绝对时间悬浮查看）
    timeAgo: {
      justNow: 'just now',
      minutes: '{{count}}m ago',
      hours: '{{count}}h ago',
      days: '{{count}}d ago',
    },
    // 过期倒计时（未到期时用；已过期由状态徽标表达）
    timeUntil: {
      minutes: 'in {{count}}m',
      hours: 'in {{count}}h',
      days: 'in {{count}}d',
    },
    // 风险徽标：{{risk}} 由 risk.* 提供
    riskBadge: '{{risk}} risk',
    principal: {
      human: 'Human',
      api_key: 'API key',
      mcp: 'MCP',
      system: 'System',
    },
    // 主从视图（列表 + 详情）
    detail: {
      // Redacted placeholder when the result reference is treated as sensitive
      masked: '(sensitive, redacted)',
      title: 'Approval detail',
      close: 'Close detail',
      loadFailed: 'Failed to load the approval detail',
      retry: 'Retry',
      sections: {
        riskImpact: 'Risk and impact',
        snapshot: 'Request snapshot',
        currentFacts: 'Current facts',
        diff: 'Snapshot vs current',
        timeline: 'Timeline',
        // 快照 / 事实 / 差异三区块合并后的单一分区标题
        targetState: 'Target state',
        // 申请理由独立成卡的分区标题
        reason: 'Request reason',
      },
      // 申请理由卡的申请人一行
      requestedBy: '{{principal}} · {{name}}',
      resultLink: 'View domain result and audit trail',
      // resultRef 不是网址时的标签与复制动作
      resultRef: 'Result reference',
      copy: 'Copy',
      copied: 'Copied',
      // 底部机器元信息一行
      payloadHash: 'payload {{hash}}',
      version: 'v{{version}}',
      // 机器元信息折叠触发器
      machineInfo: 'Machine info',
      // 失败申请顶部的失败摘要与尝试次数
      failedNoReason: 'Execution failed (no failure summary provided)',
      attemptCount: 'attempt {{count}}',
      noActions: 'Your principal cannot act on this request.',
      // 列表 / 详情共用的过期与相对时间表达
      expiresAt: 'expires {{time}}',
      expiredBanner: 'This request has expired and can no longer be approved; file a new request if the operation is still needed.',
      evidenceUnavailable: 'Real-time fact comparison is not available for this operation type; review the frozen snapshot and the requester’s reason above.',
      // 审批被阻断的原因（与禁用按钮同源）
      blocked: {
        drift: 'The underlying facts have drifted; file a new request based on the current facts',
        evidence: 'The snapshot or current evidence is unavailable or expired',
        expired: 'This request has expired',
      },
      // Attribution compare block (topology operations): current on the left, after approval on the right
      compare: {
        title: 'Attribution change',
        current: 'Current',
        after: 'After approval',
        unassigned: 'Unassigned',
        note: 'The right-hand side is the requested intent; execution verifies against the actual target state',
      },
    },
    // Empty states and shortcut hints of the master-detail workbench panel
    panel: {
      noSelection: 'Select a request on the left',
      filteredOut: 'This request is not in the current filter results',
      loading: 'Loading approval detail…',
      loadFailed: 'Failed to load the approval detail',
      retry: 'Retry',
    },
    shortcuts: {
      navigate: '↑↓ to switch',
      approve: '⌘/Ctrl+Enter to approve and run',
      hint: '↑↓ switch · ⌘/Ctrl+Enter approve and run',
    },
    // 目标状态证据区
    evidence: {
      columns: {
        item: 'Item',
        atRequest: 'At request',
        now: 'Now',
      },
      driftBadge: '{{count}} drifted',
      // 后端只报 driftStatus=detected 但没有逐行明细时的兜底徽标
      driftBadgeGeneric: 'Drifted',
      unchangedCollapsed: 'Target state matches the request · {{count}} items',
      consistent: 'Target state · {{count}} items match',
      noFacts: 'Target state: this operation provides no snapshot or live facts',
      snapshotOnly: 'Request-time snapshot only ({{count}})',
      namespaceValue: '{{name}} (namespace {{id}})',
      serverValue: '{{name}} ({{id}})',
    },
    // 证据行里出现的枚举值
    enums: {
      lifecycle: {
        active: 'Active',
        archived: 'Archived',
        tombstoned: 'Tombstoned',
      },
      orderStatus: {
        pending_approval: 'Pending approval',
        approved: 'Approved',
        rolling: 'Rolling out',
        paused: 'Paused',
        succeeded: 'Completed',
        failed: 'Failed',
        cancelled: 'Cancelled',
        rolled_back: 'Rolled back',
      },
    },
    // 操作意图卡
    intent: {
      title: 'Operation intent',
      moreParams: 'More parameters ({{count}})',
      precondition: 'Pre-execution check: {{text}}',
      booleanYes: 'yes',
      booleanNo: 'no',
      listSeparator: ', ',
      serverCount: '{{count}} servers',
      targetUnassigned: 'unassigned',
      targetKinds: {
        zone: 'zone',
        region: 'region',
        bc_cluster: 'BC cluster',
        lobby_cluster: 'lobby cluster',
        server: 'server',
        namespace: 'namespace',
        change_order: 'change order',
      },
      params: {
        target: 'Target',
        targetKind: 'Target type',
        targetType: 'Target type',
        server: 'Server',
        servers: 'Servers',
        isDefaultEntry: 'Set as default entry',
        archiveReason: 'Archive reason',
        reason: 'Reason',
        order: 'Change order',
        batch: 'Batch',
        expectedStatus: 'Expected status',
        expectedVersion: 'Expected version',
        expectedLifecycle: 'Expected lifecycle',
        forceUnbindOccupier: 'Force unbind occupant',
        identity: 'Identity',
        namespace: 'Namespace',
        namespaceCode: 'Namespace code',
        change: 'Change',
        draining: 'Draining',
        mode: 'Mode',
      },
      templates: {
        deliveryApprove: 'Approve delivery change order {{order}}',
        deliveryResume: 'Resume delivery change order {{order}}',
        deliveryConfirmBatch: 'Confirm batch {{batch}} of change order {{order}}',
        deliveryConfirmBatchNoBatch: 'Confirm the next batch of change order {{order}}',
        deliveryRollback: 'Roll back change order {{order}}',
        deliveryRollbackFinish: 'Finish the rollback of change order {{order}}',
        deliveryDraftDelete: 'Delete the draft of change order {{order}}',
        identityApprove: 'Confirm agent identity {{identity}}',
        identityUnbind: 'Unbind identity {{identity}}',
        identityEnable: 'Enable identity {{identity}}',
        identityResolveConflict: 'Resolve identity conflict {{identity}}',
        identityAllowReapply: 'Allow identity {{identity}} to reapply',
        topologyServerAssign: 'Assign {{servers}} to {{target}}',
        topologyLobbyMemberMove: 'Move server {{server}} into {{target}}',
        topologyServerRezone: 'Move {{servers}} to {{target}}',
        topologyDefaultEntrySet: 'Set server {{server}} as the default entry',
        topologyDefaultEntryUnset: 'Clear the default entry of server {{server}}',
        topologyDrainingDisable: 'Cancel draining of server {{server}}',
        fileImport: 'Import file {{target}}',
        serverArchive: 'Archive server {{server}}',
        serverRestore: 'Restore server {{server}}',
        serverPermanentDelete: 'Permanently delete server {{server}}',
        namespaceArchive: 'Archive namespace {{namespace}}',
        namespaceRestore: 'Restore namespace {{namespace}}',
        namespacePermanentDelete: 'Permanently delete namespace {{namespace}}',
        mcpClientCreate: 'Create MCP client {{client}}',
        mcpClientRotate: 'Rotate the secret of MCP client {{client}}',
        credentialCreate: 'Create API key {{name}}',
        credentialRotate: 'Rotate API key {{name}}',
      },
      // 列表行的简短形态：只有动作 + 资源（目标部分列表省略，详情看）
      listTemplates: {
        deliveryApprove: 'Approve change order #{{resource}}',
        deliveryResume: 'Resume change order #{{resource}}',
        deliveryConfirmBatch: 'Confirm a batch of change order #{{resource}}',
        deliveryRollback: 'Roll back change order #{{resource}}',
        deliveryRollbackFinish: 'Finish the rollback of change order #{{resource}}',
        deliveryDraftDelete: 'Delete the draft of change order #{{resource}}',
        lobbyMemberMove: 'Move {{resource}} into the lobby',
        serverArchive: 'Archive {{resource}}',
        serverRestore: 'Restore {{resource}}',
        serverPermanentDelete: 'Permanently delete {{resource}}',
        drainingDisable: 'Cancel draining of {{resource}}',
      },
    },
    // 审批动作（按钮与确认对话框共用）
    actions: {
      approve: 'Approve and run',
      reject: 'Reject',
      withdraw: 'Withdraw',
    },
    confirm: {
      approveTitle: 'Confirm approve and run',
      rejectTitle: 'Confirm rejection',
      withdrawTitle: 'Confirm withdrawal',
      approveDesc:
        'Approving only calls the unified approval API; the server creates the execution task for you.',
      rejectDesc: 'Rejecting ends this request, and a reason is required.',
      withdrawDesc: 'Withdrawing ends this request; a reason is optional.',
      batchRejectTitle: 'Reject {{count}} requests',
      batchRejectDesc: 'All selected requests will be finalized; a shared rejection reason is required.',
    },
    // 批量拒绝结果反馈（toast）：逐条继续式执行，失败行逐条回报不静默
    batchResult: {
      allOk: 'Rejected {{count}} requests',
      partialFail: 'Rejected {{ok}}, failed {{fail}}: {{error}}',
    },
    // 前端错误（缺少申请 ID）在确认对话框内就地展示
    errors: {
      missingRequestId: 'Missing approval request ID',
    },
    // 审批操作名：键 = 服务端 authz.Operation 的 Kind。
    //
    // safe_summary / impact_summary 是提审时刻写库的纯文本（服务端只拼
    // `kind + " " + resource/id`），历史申请无法回改，因此文案必须在展示层
    // 按 operationKind 翻译；缺翻译才回落服务端原文。
    operations: {
      // ---- Agent commands and runtime settings ----
      'agent.command.fs_browse': 'Browse instance files',
      'agent.command.imprint': 'Retrieve file from instance',
      'agent.command.imprint.confirm': 'Confirm config write-back',
      'agent.command.resync': 'Resync instance',
      'agent.command.reverse_resolve': 'Resolve file ownership',
      'agent.command.reverse_scan': 'Scan file ownership',
      'agent.command.reverse_submit': 'Submit ownership results',
      'agent.command.tail_logs': 'Read instance logs',
      'agent-settings.update.dangerous': 'Push high-risk runtime settings',
      // ---- Config center ----
      'config.publish': 'Publish config',
      'config.rollback': 'Roll back config',
      'config.delete': 'Delete config',
      'config.gray_publish': 'Gray publish config',
      'config.gray_promote': 'Promote gray config',
      'config.batch_enable': 'Batch enable configs',
      'config.batch_disable': 'Batch disable configs',
      'config.batch_delete': 'Batch delete configs',
      'config.sensitive_plaintext_read': 'View sensitive config plaintext',
      // ---- Credentials ----
      'credential.create': 'Create API key',
      'credential.rotate': 'Rotate API key',
      // ---- Delivery ----
      'delivery.approve': 'Approve delivery change order',
      'delivery.confirm_batch': 'Confirm delivery batch',
      'delivery.resume': 'Resume delivery',
      'delivery.rollback': 'Roll back delivery',
      'delivery.rollback_finish': 'Finish delivery rollback',
      'delivery.draft_delete': 'Delete delivery draft',
      // ---- File assets ----
      'file.create': 'Create file',
      'file.publish': 'Publish file',
      'file.rollback': 'Roll back file',
      'file.delete': 'Delete file',
      'file.import': 'Import files',
      'file.batch_enable': 'Batch enable files',
      'file.batch_disable': 'Batch disable files',
      'file.batch_delete': 'Batch delete files',
      'file.sensitive_content_read': 'View sensitive file content',
      // ---- Identity ----
      'identity.approve': 'Confirm agent identity',
      'identity.unbind': 'Unbind identity',
      'identity.enable': 'Enable identity',
      'identity.resolve_conflict': 'Resolve identity conflict',
      'identity.allow_reapply': 'Allow identity to reapply',
      // ---- MCP clients ----
      'mcp.client.create': 'Create MCP client',
      'mcp.client.rotate': 'Rotate MCP client secret',
      'mcp.client.enable': 'Enable MCP client',
      // ---- Messages ----
      'message.payload.read': 'View message payload',
      // ---- Lifecycle ----
      'namespace.archive': 'Archive namespace',
      'namespace.restore': 'Restore namespace',
      'namespace.permanent_delete': 'Permanently delete namespace',
      'server.archive': 'Archive server',
      'server.restore': 'Restore server',
      'server.permanent_delete': 'Permanently delete server',
      'namespace_trust.grant': 'Grant namespace trust',
      // ---- Override sets ----
      'override_set.publish': 'Publish override set',
      'override_set.rollback': 'Roll back override set',
      'override_set.delete': 'Delete override set',
      // ---- Topology ----
      'topology.server_assign': 'Assign servers',
      'topology.server_rezone': 'Move server to another topology target',
      'topology.default_entry.change': 'Change default entry',
      'topology.lobby_member.move': 'Move lobby member',
      'topology.draining.disable': 'Cancel server draining',
      // ---- System ----
      'settings.update.dangerous': 'Change high-risk settings',
      'system.update.apply': 'Apply control-plane update',
      'system.update.rollback': 'Roll back control-plane version',
    },
    unknownOperation: 'Unknown operation ({{kind}})',
  },
} as const
