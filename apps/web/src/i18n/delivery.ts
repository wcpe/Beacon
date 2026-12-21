// 交付域文案（/assets /configs /changes /changes/history，FR-170）：由交付域页面 agent 维护，其他域勿改
export const delivery = {
  // 交付域作用域：统一由页眉段 2 的观测范围选择器提供，交付域各页不再有页面级命名空间选择器
  scope: {
    // 未选具体命名空间时的交付页引导
    requiredTitle: '请先在页眉左侧选择命名空间',
    // 说明交付操作需要明确的命名空间目标
    required:
      '读取与写入都按命名空间生效。本页含创建 / 变更 / 回滚等写操作，不会对「全部命名空间」执行；在页眉选定具体命名空间后，列表与操作即可用。',
    loadError: '环境与命名空间加载失败：{{message}}',
    retry: '重试加载',
  },
  // 通用分页
  pager: {
    summary: '第 {{page}} / {{pageCount}} 页 · 共 {{total}} 条',
    prev: '上一页',
    next: '下一页',
  },
  assets: {
    title: '文件资产',
    // 页面级说明：页头大标题下的一行小字，交代本页做什么与「只读」边界
    pageDesc: '展示各子服的文件清单、扫描摘要与跨服差异，供核对与审计；文件变更须经变更单流程下发。',
    // 未选命名空间时的引导（命名空间范围由页眉观测选择器统一提供）
    scopeRequired: '请先在页眉左侧选择命名空间：文件清单、扫描概要、跨服比对与两侧差异都按命名空间取数。',
    goChanges: '前往变更单',
    // 扫描概要
    scan: {
      title: '扫描概要',
      empty: '当前 命名空间 下暂无扫描记录，接入 agent 并完成首次清单上报后出现在此',
      // 本页合计概要小卡
      summary: {
        servers: '本页子服',
        files: '文件数合计',
        size: '总大小合计',
      },
      columns: {
        serverId: '子服',
        fileCount: '文件数',
        totalSize: '总大小',
        digest: '清单摘要',
        scannedAt: '扫描时间',
        duration: '耗时',
      },
      truncated: '已截断',
      tableTitle: '子服扫描列表',
      tableCount: '共 {{total}} 台',
      loadFailed: '扫描概要加载失败，请检查连接后重试。',
      retry: '重试加载',
      emptyTitle: '当前页暂无扫描记录',
      emptyDescription: '暂时没有可展示的子服扫描概要，请刷新后重试。',
      refresh: '刷新扫描概要',
    },
    // 清单列表
    list: {
      title: '文件清单',
      empty: '当前筛选条件下无文件；请调整服务器 / 路径前缀 / 扩展名后重试',
      needIndex: '按文件名搜索需同时指定服务器 / 路径前缀 / 扩展名 / 哈希之一',
      loadFailed: '文件清单加载失败，请检查连接后重试。',
      retry: '重试加载',
      columns: {
        serverId: '子服',
        path: '路径',
        ext: '扩展名',
        size: '大小',
        sha256: '哈希',
        mtime: '修改时间',
        type: '类型',
        actions: '操作',
      },
      filters: {
        serverId: '按子服过滤',
        pathPrefix: '路径前缀',
        name: '文件名包含',
        ext: '扩展名',
        sha256: '哈希',
      },
      preview: '预览',
      binary: '二进制',
      text: '文本',
    },
    // 详情面板（右侧非模态）
    detail: {
      metaTitle: '元数据',
      previewTitle: '内容预览',
      previewLoading: '正在读取正文…',
      requestPreview: '查看文件内容',
      fields: {
        serverId: '子服',
        path: '路径',
        size: '大小',
        type: '类型',
        sha256: '哈希',
        mtime: '修改时间',
      },
    },
    // 内容预览
    preview: {
      title: '内容预览',
      sensitiveTitle: '敏感文件预览',
      retry: '重试读取',
      binaryOnly: '二进制文件，仅展示元数据',
      truncated: '内容过大，仅展示前段',
      meta: '大小 {{size}} · 哈希 {{sha256}}',
      sensitiveBadge: '敏感',
      close: '关闭',
    },
    // 跨服比对
    compare: {
      title: '跨服比对',
      hint: '输入路径，查看该路径在各子服的哈希分组与缺失服',
      pathLabel: '文件路径',
      pathPlaceholder: '例如：plugins/Essentials/config.yml',
      run: '比对',
      groupTitle: '哈希分组',
      groupServers: '{{count}} 台一致',
      missingTitle: '缺失该文件的子服',
      noMissing: '所有子服均存在该文件',
      empty: '暂无比对结果，输入路径后点「比对」',
      formTitle: '选择文件路径',
      loading: '正在比对…',
      needPath: '请先选择或输入文件路径，比对按钮才可用',
      loadFailedTitle: '比对未完成',
      retry: '重试比对',
      emptyTitle: '开始一次跨服比对',
      emptyDescription: '选择或输入文件路径后，查看各子服的哈希分组与缺失情况。',
      emptyAction: '选择文件路径',
      groupCount: '{{count}} 个哈希分组',
      resultPath: '比对路径：{{path}}',
      noGroupsTitle: '没有可比对的文件',
      noGroupsDescription: '当前路径尚无可用清单记录；可检查路径，或等待子服上报清单后重试。',
      missingCount: '{{count}} 台缺失',
      columns: {
        digest: '哈希摘要',
        size: '文件大小',
        servers: '相同内容的子服',
      },
    },
    // 两侧 diff
    diff: {
      title: '两侧差异',
      hint: '选择两台子服的同名文件，直接查看文本差异；读取行为会记入审计。',
      leftServer: '左侧子服',
      rightServer: '右侧子服',
      pathLabel: '文件路径',
      run: '查看差异',
      loading: '正在读取差异…',
      identical: '两侧内容一致（哈希相同）',
      identicalHint: '两侧文件内容一致，无需展示正文。',
      changed: '两侧文件存在差异',
      leftHeading: '左侧',
      rightHeading: '右侧',
      empty: '暂无差异结果',
      needBothSides: '请先选定左右两侧子服与文件路径，查看按钮才可用',
      summaryTitle: '差异结果',
      summaryHint: '文件正文仅随本次直读响应展示；审计只记录目标与元数据。',
      sideHash: '哈希 {{sha256}}',
      contentUnavailable: '差异正文暂不可用，请重试读取。',
      formTitle: '选择两侧文件进行差异比较',
      errorTitle: '读取未完成',
      retry: '重试读取',
      emptyTitle: '尚未查看差异',
      emptyDescription: '选择左右两侧子服与共同文件路径，然后直接读取比较结果。',
    },
    // 敏感路径规则编辑（FR-164）：命中 glob 的文件预览 / diff 需原因，整体替换语义
    sensitiveRules: {
      manage: '敏感路径规则',
      title: '敏感路径规则',
      hint: '命中以下 glob 的文件属于敏感内容；读取需通过权限校验并记录审计，审计中不保存正文。每行一个 glob，保存即整体替换。',
      label: '规则清单（每行一个 glob，如 **/*.pem、plugins/Beacon/**）',
      placeholder: '**/*secret*',
      save: '保存规则',
      cancel: '取消',
      saved: '已保存敏感路径规则',
      empty: '（空清单 = 关闭敏感保护，所有文件可直接查看）',
      loadError: '加载敏感规则失败',
    },
    // 触发重扫
    rescan: {
      action: '触发重扫',
      title: '批量触发重扫',
      desc: '将向选中子服下发重扫命令，离线服本批跳过',
      confirm: '确认下发',
      selected: '已选 {{count}} 台',
      pickHint: '在清单中勾选子服后触发重扫',
      resultTitle: '下发结果',
      offline: '离线（本批跳过）',
      dispatched: '已下发',
    },
  },
  configs: {
    title: '配置中心',
    // 页面级说明：页头大标题下的一行小字，交代「改动存这里、上线要走变更单」
    pageDesc: '按作用域管理配置文件版本与覆盖关系；修改保存为新版本，实际下发须经变更单流程执行。',
    goChanges: '前往变更单',
    // 列表
    list: {
      title: '配置文件',
      empty: '当前 命名空间 下暂无配置文件，点「新建配置文件」创建第一个',
      keyword: '搜索文件名',
      create: '新建配置文件',
      trash: '回收站',
      // 列表工具条右侧的条数（标题已上移到页头，这里只留计数）
      total: '共 {{total}} 个文件',
      // 概要条指标
      summary: {
        files: '配置文件',
        layers: '贡献层合计',
      },
      columns: {
        name: '文件名',
        format: '格式',
        layers: '贡献层数',
        hash: '有效哈希',
        updatedAt: '更新时间',
      },
    },
    // 新建
    create: {
      title: '新建配置文件',
      nameLabel: '文件名',
      namePlaceholder: '例如：plugins/Essentials/config.yml',
      formatLabel: '格式',
      descLabel: '描述',
      confirm: '创建',
      cancel: '取消',
    },
    // 详情
    detail: {
      backToList: '返回列表',
      tabs: {
        scopes: '作用域概览',
        effective: '有效配置',
        versions: '版本链',
        diff: '差异对比',
      },
      // 元数据编辑（PATCH：描述 / schema / 敏感路径）
      metadata: {
        edit: '编辑元数据',
        title: '编辑元数据',
        descLabel: '描述',
        schemaLabel: 'JSON Schema（留空 = 不做 schema 校验）',
        sensitiveLabel: '敏感键路径（每行一个，精确路径，如 database.password）',
        sensitiveChangedHint: '敏感路径有变更：保存时需二次确认并填写原因',
        sensitiveConfirmTitle: '确认修改敏感键路径',
        sensitiveConfirmDesc: '高风险操作：变更将改变脱敏范围，新标记的敏感值保存后不可再查看明文',
        sensitiveConfirm: '确认修改',
        sensitiveBefore: '修改前',
        sensitiveAfter: '修改后',
        sensitiveCount: '敏感键 {{count}}',
        save: '保存',
        cancel: '取消',
      },
      // 作用域概览
      scopes: {
        title: '各层贡献',
        empty: '暂无任何层贡献',
        columns: {
          scope: '作用域',
          version: '头版本',
          hash: '哈希',
          updatedBy: '更新人',
          updatedAt: '更新时间',
        },
        // 五层层级中文名（覆盖链低 → 高）
        levels: {
          namespace: '命名空间',
          bc_cluster: 'BC 集群',
          region: '大区',
          zone: '小区',
          server: '服务器',
        },
        noContribution: '本层无贡献',
        addContribution: '添加本层配置',
        currentNamespace: '当前命名空间',
        removal: '已撤销贡献',
        revoke: '撤销本层贡献',
        edit: '编辑本层',
      },
      // 有效配置
      effective: {
        title: '有效配置预览',
        targetTypeLabel: '目标类型',
        // 五选一目标：namespace 基线 / 三级假想目标 / server 真目标
        targetTypes: {
          namespace: '仅命名空间基线',
          bc_cluster: '按 BC 集群（假想）',
          region: '按大区（假想）',
          zone: '按小区（假想）',
          server: '按服务器',
        },
        run: '查询',
        current: '当前目标：{{label}}',
        content: '合并内容',
        provenance: '逐键来源',
        legend: '来源图例',
        deletedKeys: '被删除的键',
        noDeleted: '无被删除的键',
        deletedAt: '删除于',
        hash: '有效哈希：{{hash}}',
      },
      // 版本链
      versions: {
        title: '版本链',
        pickScope: '选择作用域',
        empty: '该层暂无版本',
        columns: {
          version: '版本',
          hash: '哈希',
          remark: '备注',
          createdBy: '创建人',
          createdAt: '创建时间',
        },
        rollback: '回退到此版本',
        removal: '撤销贡献',
        view: '查看内容',
      },
      // 编辑保存
      edit: {
        title: '编辑配置层',
        scopeLabel: '作用域层',
        contentLabel: '内容',
        remarkLabel: '备注',
        validate: '立即校验',
        save: '保存新版本',
        cancel: '取消',
        validating: '校验中…',
        validateOk: '校验通过',
        validateFail: '校验不通过',
        conflict: '基线已过期，请返回重新加载后再保存',
        // 敏感占位符说明（§4.7 write-only 体验）
        sensitiveHint:
          '敏感键（{{paths}}）当前以占位符 {{placeholder}} 显示：保持占位符不变即沿用旧值；替换为新值后，保存即生效且不可再查看明文',
      },
      // 差异
      diff: {
        title: '差异对比',
        leftLabel: '左侧',
        rightLabel: '右侧',
        // 三种侧描述（规格 §4.5）：层 head / 历史版本 / 有效结果
        sideType: '描述类型',
        sideTypes: {
          scope: '层 head',
          version: '历史版本',
          effective: '有效结果',
        },
        pickScope: '选择层',
        pickVersion: '选择版本',
        run: '对比',
        added: '新增',
        removed: '删除',
        changed: '变更',
        identical: '两侧无差异',
        pickHint: '选择左右两侧后点「对比」',
      },
    },
    // 作用域实体选择器（首层贡献 / 预览目标 / diff 目标共用）
    scopePicker: {
      pickLabel: '选择作用域实体',
      searchServer: '搜索服务器 ID',
      empty: '无可选实体',
      serverEmpty: '无匹配服务器',
    },
    // 空层首次贡献
    addScope: {
      title: '添加本层配置：{{level}}',
      confirm: '开始编辑',
      cancel: '取消',
    },
    // 回收站
    trash: {
      title: '回收站',
      empty: '回收站为空',
      // 回收站行状态药丸文案
      deleted: '已删除',
      columns: {
        name: '文件名',
        status: '状态',
        deletedBy: '删除人',
        deletedAt: '删除时间',
      },
      restore: '恢复',
      purge: '彻底删除',
      purgeTitle: '彻底删除配置文件',
      purgeDesc: '将连同全部版本链物理删除，不可恢复',
      purgeConfirm: '确认彻底删除',
      back: '返回列表',
    },
    // 删除入回收站
    remove: {
      action: '删除',
      title: '移入回收站',
      desc: '文件将移入回收站，版本链保留，可恢复',
      confirm: '确认删除',
    },
    // 撤销层贡献
    revoke: {
      title: '撤销本层贡献',
      desc: '将生成一条撤销版本，该层不再参与合并',
      confirm: '确认撤销',
    },
    // 回退
    rollback: {
      title: '回退版本',
      desc: '将基于该历史版本生成一条新版本',
      confirm: '确认回退',
    },
    // 回退 / 撤销确认框固定提示（规格 §4.6：只改定稿态）
    noLiveEffect: '此操作不影响线上，生效需走变更单',
    masked: '（敏感，已脱敏）',
  },
  changes: {
    title: '变更单',
    // 页面级说明：页头大标题下的一行小字，交代「一单到底」的交付语义
    pageDesc: '变更单为交付执行单元，涵盖提交审批、分批灰度、生效观察与回滚，全过程留痕可追溯。',
    // ?order= 深链（历史页「在变更单中打开」）加载失败提示
    deepLinkError: '打开变更单 #{{id}} 失败：{{message}}',
    // 列表
    list: {
      title: '变更单列表',
      empty: '当前筛选条件下无匹配变更单',
      // 列表工具条右侧的条数（标题已上移到页头，这里只留计数）
      total: '共 {{total}} 单',
      createGuided: '引导创建',
      createAdvanced: '高级创建',
      keyword: '搜索标题',
      filterStatus: '按状态过滤',
      allStatus: '全部状态',
      columns: {
        id: '单号',
        title: '标题',
        status: '状态',
        batch: '批次策略',
        createdBy: '创建人',
        updatedAt: '更新时间',
      },
      view: '详情',
      // 空态引导：无变更单时以任务说明卡代替空表格
      emptyGuide: {
        title: '还没有变更单',
        desc: '交付 = 把插件 / 文件或配置按批次发到线上服务器。选一个任务类型，向导会一步步带你完成。',
        cta: '引导创建',
      },
    },
    // 页头「交付流程」帮助卡：五步生命周期一句话说明
    flow: {
      open: '交付流程',
      title: '一次交付是怎么走完的',
      subtitle: '五步生命周期：从创建到完成或回滚',
      close: '收起',
      steps: {
        create: { name: '创建', desc: '选好交付内容、范围与批次，提交审批' },
        approve: { name: '审批', desc: '管理员核对影响面，通过后才能启动' },
        batch: { name: '灰度批次', desc: '启动后按批推送并生效，先小批后大批' },
        observe: { name: '观察', desc: '每批生效后看健康数据，确认正常再放行下一批' },
        finish: { name: '完成 / 回滚', desc: '末批确认即完成；发现问题可整单回滚' },
      },
    },
    // 引导创建五步向导
    wizard: {
      title: '引导创建变更单',
      // 步骤条
      steps: {
        content: '选交付内容',
        source: '选模板源',
        config: '选配置变更',
        scope: '范围与批次',
        review: '预览与提交',
      },
      stepSkipped: '本次不涉及',
      prev: '上一步',
      next: '下一步',
      cancel: '取消',
      submit: '提交审批',
      preparing: '正在保存草稿并计算影响面…',
      // 放弃已建草稿时写入 delete 接口的原因（审计用，可 i18n）
      discardDraftReason: '向导放弃草稿',
      // 第 1 步：选交付内容
      content: {
        lead: '第一步，告诉系统这次要交付什么。选好类型后，向导只保留需要的步骤。',
        files: {
          title: '更新插件 / 服务端文件',
          desc: '适合升级插件 jar、更换服务端文件。',
          hint: '前提：先在一台「黄金模板源」服务器上手动装好新版本并验证通过。',
        },
        configs: {
          title: '更新配置文件',
          desc: '适合只改配置不动文件，从配置中心选择要下发的配置版本。',
          hint: '前提：改好的配置已在「配置中心」保存为新版本。',
        },
        both: {
          title: '混合交付（两者都要）',
          desc: '文件和配置绑成一单：一起审批、一起灰度、出问题一起回滚。',
          hint: '适合「换新版 jar + 配套新配置」的完整升级。',
        },
      },
      // 第 2 步：选模板源并扫描差异
      source: {
        lead: '黄金模板源 = 已装好新版本并经人工验证的样板服务器。系统将扫描它与线上标准的文件差异，作为本单的交付载荷。',
        pickLabel: '模板源服务器',
        filter: '搜索模板源',
        filterPlaceholder: '输入服务器 ID 或大区 / 小区名过滤',
        noMatch: '没有匹配的子服，换个关键字试试',
        picked: '已选：{{serverId}}',
        noServer: '当前命名空间下没有运行中的子服',
        scan: '扫描差异',
        rescan: '重新扫描',
        scanning: '扫描中…',
        scanDirLabel: '扫描目录范围',
        snapshotAt: '差异快照：{{at}}',
        empty: '选好模板源后点「扫描差异」，差异清单会显示在这里',
        addCount: '新增 {{count}}',
        updateCount: '修改 {{count}}',
        deleteCount: '删除 {{count}}',
        actionAdd: '新增',
        actionUpdate: '修改',
        actionDelete: '删除',
        // 候选口径与差异语义说明
        candidateHint: '只列出在线、且已分配归属的后端服——系统要读取它的实际文件来算差异；提交时还会复核它仍在线且身份已绑定。',
        diffIndicative: '此处的差异是参照「全量」范围算出的指示性结果；定好交付范围后，真正的影响面以第 5 步提交前的影响预览为准。',
      },
      // 第 3 步：选配置变更
      config: {
        lead: '从配置中心选择要下发的配置文件，可多选。配置不会立刻生效——它将随本单在生效阶段一并下发到目标服。',
        columns: {
          name: '文件名',
          format: '格式',
          version: '目标版本',
          preview: '预览',
        },
        selectAll: '全选',
        clear: '清空',
        shiftHint: '按住 Shift 点击可连选一段',
        preview: '预览',
        previewClose: '收起',
        previewNew: '首次下发：目标版本 v{{no}}（{{scope}}），此前无版本',
        previewRange: '将从 v{{from}} 更新到 v{{to}}（{{scope}}），差异如下',
        resolving: '正在读取最新版本…',
        versionText: 'v{{no}}（{{scope}}）',
        unpickedVersion: '勾选后自动取该文件的最新版本',
        pickedCount: '已选 {{count}} 个配置文件',
        empty: '当前命名空间下还没有配置文件，请先到「配置中心」创建并保存版本',
        noVersion: '该文件还没有任何已保存版本，请先到「配置中心」编辑保存',
      },
      // 第 4 步：交付范围与批次
      scope: {
        lead: '选择这次交付要覆盖的服务器范围，以及按什么节奏推进。范围越小、批次越小，出问题的波及面就越小。',
        modeLabel: '交付范围',
        modes: {
          all: '全量',
          regions: '按大区',
          zones: '按小区',
          servers: '单服',
        },
        modeHints: {
          all: '命名空间内全部已分配的子服',
          regions: '覆盖选中大区下的所有子服',
          zones: '只覆盖选中的小区',
          servers: '手工指定具体某几台',
        },
        pickRegions: '选择大区',
        pickZones: '选择小区',
        pickServers: '选择子服',
        pickFilter: '搜索候选',
        pickFilterPlaceholder: '输入名称过滤',
        selectAll: '全选',
        invert: '反选',
        clear: '清空',
        selectedCount: '已选 {{count}} 个',
        regionZones: '{{count}} 个小区',
        pickEmpty: '暂无可选项',
        // 目标资格与在线口径说明
        targetEligibility: '只会下发到「已分配小区 + 身份已绑定」的后端服：未分配小区的裸服不会出现在候选里，模板源本身即使被勾选也不会作为目标下发。',
        targetOfflineHint: '目标不要求在线——当前离线的子服也能被选中；但推送需目标 agent 在线回执，整个超时窗口内一直离线会记为推送失败。',
        // 单服候选总量与截断（pageSize 之外的服只能靠搜索命中，必须明示）
        serverCount: '共 {{total}} 台候选，已显示 {{shown}} 台',
        serverTruncated: '列表一次最多显示 {{limit}} 台，还有 {{hidden}} 台未列出——请在上方搜索框输入服务器 ID 或小区名缩小范围后再勾选。',
        batchLabel: '批次编排',
        batchSingle: '一次性全量',
        batchSingleHint: '全部目标一批生效，适合影响面小或已充分验证的变更',
        batchStaged: '分批推进',
        batchStagedHint: '先小批验证、再逐批放量，推荐默认使用',
        // 批次编排窗口
        unitLabel: '批次单位',
        units: {
          count: '按台数',
          percent: '按百分比',
        },
        unitServers: '台',
        applyRecommended: '应用推荐批次',
        estimateTotal: '预计目标 {{count}} 台（按当前范围估算）',
        estimateUnknown: '目标台数计算中…',
        batchRowLabel: '第 {{no}} 批',
        batchRowInput: '第 {{no}} 批数量',
        batchRowPlan: '实际 {{count}} 台 · 累计 {{cumulative}} 台',
        batchRowUnknown: '实际台数待定',
        removeBatch: '删除第 {{no}} 批',
        addBatch: '增加批次',
        issue: {
          invalidRow: '每批数值必须是不小于 1 的整数',
          percentSum: '百分比合计 {{sum}}%，须等于 100%',
          countShort: '台数合计 {{sum}} 台，比目标少 {{diff}} 台',
          countOver: '台数合计 {{sum}} 台，比目标多 {{diff}} 台',
        },
        batchNote: '分批推进时，每批生效并确认后才放行下一批；失败率超阈值会自动暂停整单。',
        activationLabel: '生效方式',
        activationPushOnly: '仅推送',
        activationPushOnlyHint: '文件推送到位、随子服下次自然重启生效；最保守，不打断在线玩家。',
        activationHotReload: '配置热重载',
        activationHotReloadHint: '仅 config_artifact 触发生效回调；JAR 与普通文件只落盘。',
        activationRestart: '推送后重启',
        activationRestartHint: '推送后优雅关服、靠宿主自启拉起立即生效；含 JAR 变更推荐，需宿主已配进程自启。',
        activationJarWarning: '已扫描到 .jar 文件：热重载仅对 config_artifact 触发回调，JAR 与普通文件只会落盘，不会执行热重载。',
      },
      // 第 5 步：预览与提交（简单 / 详细两种概要模式）
      review: {
        lead: '最后确认一遍交付内容与影响面。提交后进入待审批，审批通过并启动后按批推进。',
        titleLabel: '变更单标题',
        titlePlaceholder: '给这次交付起个一眼能懂的名字',
        reasonLabel: '提审原因',
        reasonPlaceholder: '填写本次提审原因（必填，将记入审批申请与审计）',
        defaultTitle: {
          files: '文件更新（模板源 {{source}}）',
          configs: '配置更新（{{count}} 个文件）',
          both: '文件与配置更新（模板源 {{source}}）',
        },
        modeLabel: '概要模式',
        mode: {
          simple: '简单',
          detailed: '详细',
        },
        // 简单模式：人话概要句 + 关键数字 KPI
        simple: {
          sentenceStaged: '将向{{scope}}共 {{total}} 台服务器分 {{batches}} 批推送 {{payload}}，生效方式：{{activation}}。',
          sentenceSingle: '将向{{scope}}共 {{total}} 台服务器一次性推送 {{payload}}，生效方式：{{activation}}。',
          scopeAll: '全命名空间',
          scopeNamed: '{{kind}}「{{names}}」',
          scopeNamedMore: '{{kind}}「{{names}}」等 {{count}} 个',
          kind: {
            regions: '大区',
            zones: '小区',
            servers: '服务器',
          },
          payloadFiles: '{{count}} 个文件变更',
          payloadConfigs: '{{count}} 项配置变更',
          payloadBoth: '{{files}} 个文件变更与 {{configs}} 项配置变更',
          activation: {
            restart: '重启',
            hot_reload: '热重载',
            push_only: '仅推送',
          },
          kpiTargets: '目标总数',
          kpiBatches: '批次数',
          kpiFiles: '文件变更',
          kpiConfigs: '配置变更',
          kpiTransfer: '预计传输',
        },
        impactEmpty: '按当前范围没有解析出任何目标服，请返回上一步调整范围',
        notReady: '草稿尚未创建，请返回上一步重试',
        submitNote: '点「提交审批」后：变更单进入待审批 → 审批通过 → 手动启动 → 按批推送生效，每批需人工确认，全程可暂停、可整单回滚。',
      },
    },
    // 状态文案
    status: {
      draft: '草稿',
      pending_approval: '待审批',
      approved: '已批准',
      rolling: '灰度中',
      paused: '已暂停',
      completed: '已完成',
      cancelled: '已终止',
      rolling_back: '回滚中',
      rolled_back: '已回滚',
    },
    batchStatus: {
      pending: '待执行',
      running: '执行中',
      observing: '观察中',
      awaiting_confirm: '待确认推进',
      completed: '已完成',
      failed: '已熔断',
      skipped: '已跳过',
    },
    targetStatus: {
      pending: '待推送',
      pushing: '推送中',
      pushed: '已推送',
      activating: '生效中',
      activated: '已生效',
      failed: '失败',
      skipped: '已跳过',
    },
    // 新建
    create: {
      title: '新建变更单',
      titleLabel: '标题',
      titlePlaceholder: '例如：大厅插件升级 v2.4',
      descLabel: '描述',
      sourceLabel: '模板源子服（可选）',
      sourcePlaceholder: '选一台作为黄金模板源',
      none: '不指定',
      confirm: '创建草稿',
      cancel: '取消',
    },
    // 详情
    detail: {
      backToList: '返回列表',
      tabs: {
        items: '变更项',
        impact: '影响预览',
        batches: '灰度批次',
        observe: '观察窗',
        events: '进度时间线',
      },
      // 变更项
      items: {
        title: '变更项',
        empty: '暂无变更项',
        diffScan: '重扫差异',
        snapshotAt: '差异快照：{{at}}',
        noSnapshot: '尚未计算差异',
        columns: {
          kind: '类型',
          path: '路径 / 作用域',
          action: '操作',
          size: '大小',
        },
        fileDiff: '文件差异',
        configChange: '配置变更',
      },
      // 影响预览
      impact: {
        title: '影响预览',
        targetTotal: '目标总数',
        fileTotal: '文件数',
        totalBytes: '总字节',
        transferBytes: '预计传输',
        configScope: '配置作用域',
        batchesTitle: '批次划分',
        batchLine: '第 {{no}} 批 · {{count}} 台',
        targetsTitle: '逐目标',
        columns: {
          serverId: '子服',
          online: '在线',
          level: '健康',
          add: '新增',
          update: '更新',
          delete: '删除',
          skip: '跳过',
          configScopes: '配置命中',
        },
        online: '在线',
        offline: '离线',
      },
      // 灰度批次
      batches: {
        title: '灰度批次',
        empty: '尚未启动，批次将在启动后生成',
        confirm: '确认推进',
        columns: {
          batch: '批次',
          status: '状态',
          planned: '计划',
          success: '成功',
          failed: '失败',
          skipped: '跳过',
          gate: '推进确认',
        },
        breakReason: '熔断原因：{{reason}}',
        gateBy: '{{who}} 于 {{at}}',
        targetsTitle: '本批目标',
      },
      // 单服级状态墙（FR-254）：逐台正推 / 回滚状态、失败原因与备份标记
      targets: {
        title: '单服状态',
        summary: '共 {{total}} 台目标',
        failedCount: '本页 {{count}} 台失败',
        rollbackFailedCount: '本页 {{count}} 台回滚失败',
        rollbackNone: '未回滚',
        noFailure: '—',
        backupPresent: '已备份',
        backupMissing: '无备份',
        // 勾选与目标级回滚（FR-270）
        selected: '已选 {{count}} 台',
        selectAll: '全选本页',
        clearSelection: '清空勾选',
        rollbackSelected: '回滚选中目标',
        rollbackSelectedAll: '整单回滚（已全选）',
        selectHint: '勾选目标后可只回滚这几台的文件（配置版本不回退）',
        noRollbackTarget: '本单无可回滚目标（目标从未推送文件）',
        // 当前交付版本（FR-271）
        deliveredVersion: '当前交付版本',
        deliveredVersionNone: '无交付记录',
        deliveredVersionUnknown: '—',
        deliveredVersionHint: '单 #{{orderId}} · {{title}} · {{at}}',
        columns: {
          select: '选择',
          serverId: '子服',
          batch: '批次',
          status: '正推状态',
          rollback: '回滚状态',
          delivered: '当前交付版本',
          error: '失败原因',
          rollbackError: '回滚失败原因',
          reload: '插件重载',
          backup: '备份',
        },
        rollbackStatus: {
          pending: '待回滚',
          running: '回滚中',
          rolled_back: '已回滚',
          failed: '回滚失败',
        },
        // 逐插件重载结果（FR-272）
        reload: {
          title: '插件重载',
          summary: '{{ok}}/{{total}} 成功，{{failed}} 失败',
          summaryAllOk: '{{total}} 个插件全部重载成功',
          noReload: '无重载信息',
          noReloadHint: '本次回执未携带插件重载结果（agent 版本较旧）',
          expand: '查看明细',
          collapse: '收起',
          pluginOk: '成功',
          pluginFailed: '失败',
          pluginTimeout: '超时',
          timeoutHint: '单插件重载超过 {{ms}}ms 未返回',
          reason: '失败原因：{{reason}}',
          appliedVersion: '加载版本',
          appliedMd5: '内容 md5',
          appliedCount: '加载条目',
          appliedCountUnknown: '未自报',
        },
      },
      // 回滚动作记录（FR-270 / FR-271）：谁 / 何时 / 为何 / 台数 / 是否回退配置 / 逐台结果
      rollbackRecords: {
        title: '回滚记录',
        empty: '本单暂无回滚动作',
        kind: {
          order: '整单回滚',
          targets: '目标级回滚',
        },
        meta: '{{who}} · {{at}} · 涉及 {{count}} 台',
        configRolledBack: '配置版本已回退',
        configNotRolledBack: '配置未回退',
        targetLine: '{{serverId}}：{{result}}',
        errorLine: '失败原因：{{error}}',
        partialPrecheck: '共 {{total}} 台，预检仅覆盖前 {{checked}} 台',
      },
      // 观察窗
      observe: {
        title: '生效观察',
        empty: '当前无观察中的批次',
        batchNo: '观察批次：第 {{no}} 批',
        lead: '确认放行下一批前，先观察本批目标的健康分 / TPS / 告警是否回归正常；有异常先暂停排查，不要带病放量。',
        refresh: '刷新',
        summary: {
          avgScore: '均值健康分',
          worstScore: '最差健康分',
          avgTps: '均值 TPS',
          minTps: '最低 TPS',
          alertTotal: '告警总数',
        },
        columns: {
          serverId: '子服',
          score: '健康分',
          tps: 'TPS',
          alerts: '告警',
        },
      },
      // 进度时间线
      events: {
        title: '进度时间线',
        empty: '暂无进度事件',
        order: '变更单',
        batch: '批次',
        target: '目标',
        // SSE 实时推送 / 断线回退轮询的可见状态
        live: '实时推送中',
        polling: '轮询刷新中（5 秒）',
      },
    },
    // 审批进度（FR-255）：本单关联的统一审批申请
    approval: {
      title: '审批进度',
      openCenter: '去审批中心',
      open: '查看申请',
      approver: '审批人',
      approverPending: '待处理',
      updatedAt: '更新时间',
      reason: '申请原因',
      rejectReason: '驳回理由',
      // 本单超出展示上限（本地精确过滤后的条数，准确）
      truncatedOrder: '本单共 {{total}} 条申请，仅显示最近 {{shown}} 条',
      // 服务端分页截断：keyword 命中含无关行，故只报审批中心命中数，不冒充本单条数
      truncatedServer: '审批中心按该单号命中 {{count}} 条记录，可能还有未展示的申请',
      // 本页无本单申请但服务端还有下一页：不静默，给出去审批中心的引导
      unmatched: '本页未见本单的申请（可能分页在后），去审批中心查看完整列表',
      operation: {
        submit: '提交审批',
        draftDelete: '删除草稿',
        resume: '继续灰度',
        confirmBatch: '批次推进放行',
        rollback: '整单回滚',
        rollbackFinish: '结束回滚',
      },
      status: {
        pending: '待审批',
        executing: '执行中',
        succeeded: '已通过',
        failed: '执行失败',
        rejected: '已驳回',
        withdrawn: '已撤回',
        expired: '已过期',
      },
    },
    // 申请票据反馈（六类申请动作的 202 回执）
    ticket: {
      submitted: '已提交审批（申请号 {{id}}）',
      open: '去审批中心',
    },
    // 生命周期操作
    actions: {
      submit: '提交审批',
      withdraw: '撤回',
      pause: '暂停',
      resume: '继续',
      cancel: '终止',
      delete: '删除草稿',
    },
    confirm: {
      submitTitle: '提交审批',
      submitDesc: '提交后进入待审批，审批通过即自动启动灰度，需填写原因',
      pauseTitle: '暂停灰度',
      pauseDesc: '暂停后当前批停止推进，可稍后继续',
      resumeTitle: '继续灰度',
      resumeDesc: '熔断 / 准备失败恢复需选择重试或跳过并填原因',
      cancelTitle: '终止变更单',
      cancelDesc: '终止后未执行目标跳过，需填写原因',
      confirmBatchTitle: '确认推进',
      confirmBatchDesc: '提交后进入待审批，批准后放行下一批；末批确认即整单完成',
      deleteTitle: '删除草稿',
      deleteDesc: '仅草稿可申请删除，批准后不可恢复',
      resumeMode: '恢复方式',
      retryFailed: '重试失败目标',
      skipFailed: '跳过失败目标',
    },
    pauseKind: {
      manual: '人工暂停',
      circuit_break: '熔断暂停',
      prepare_failed: '准备失败',
    },
  },
  // 交付共享预览控件（features/delivery：变更内容预览 / 编排预览 / 版本 diff）
  preview: {
    versionDiff: {
      loading: '正在加载版本内容…',
      fromEmpty: '（无历史版本）',
      fromLabel: '当前版本 v{{no}}',
      toLabel: '目标版本 v{{no}}',
    },
    // 变更内容预览（change-preview）
    change: {
      empty: '暂无变更内容',
      filesTitle: '文件差异清单（{{count}} 项）',
      configsTitle: '配置变更清单（{{count}} 项）',
      group: {
        add: '新增 {{count}} 项',
        update: '修改 {{count}} 项',
        delete: '删除 {{count}} 项',
      },
      groupSize: '共 {{size}}',
      configFallback: '{{kind}} #{{id}}',
      versionNew: '首次下发 → v{{to}}',
      versionRange: 'v{{from}} → v{{to}}',
      versionIdNew: '首次下发 → 版本 #{{to}}',
      versionIdRange: '版本 #{{from}} → #{{to}}',
      expandDiff: '展开差异',
      collapseDiff: '收起差异',
      previewFile: '预览',
      collapseFile: '收起',
    },
    // 文件内容预览（file-diff-preview，懒加载）
    fileDiff: {
      loading: '正在加载文件内容…',
      beforeLabel: '变更前',
      afterLabel: '变更后',
      addedLabel: '新增文件内容',
      removedLabel: '删除前内容',
      truncated: '文件较大，仅预览前若干行',
      // before 侧实际对比目标标签
      target: '对比目标：{{serverId}}',
      // 二进制形态：仅元数据
      binaryOnly: '二进制文件不支持内容对比，仅展示元数据',
      binaryMeta: '大小 {{size}} · 哈希 {{hash}}',
      // 需审批（真机恒 409 operation_requires_approval）：内容读取必须先走统一审批
      needsApproval: '该文件内容需审批后查看',
      needsApprovalHint: '读取源服文件内容属于敏感操作：先在审批中心提交内容读取申请，批准后即可查看差异。',
      needsApprovalAction: '去审批中心',
    },
    // 批次状态机可视化（batch-flow）
    batchFlow: {
      batchTitle: '第 {{no}} 批',
      current: '当前批',
      planned: '目标 {{count}} 台',
      success: '成功 {{count}}',
      failed: '失败 {{count}}',
      skipped: '跳过 {{count}}',
      gateBy: '已放行：{{who}} 于 {{at}}',
      confirmNext: '确认放行下一批',
      confirmLast: '确认完成整单',
    },
    // 进度时间线（events-timeline，双模式）
    timeline: {
      modeLabel: '时间线模式',
      mode: {
        visual: '可视化',
        table: '详细',
      },
      columns: {
        seq: '序号',
        at: '时间',
        kind: '类型',
        batch: '批次',
        target: '目标',
        status: '状态',
      },
      rel: {
        justNow: '刚刚',
        minutes: '{{count}} 分钟前',
        hours: '{{count}} 小时前',
        days: '{{count}} 天前',
      },
    },
    // 完整编排预览（orchestration-preview）
    orchestration: {
      scopeTitle: '目标范围',
      scopeMode: {
        all: '全量',
        regions: '按大区',
        zones: '按小区',
        servers: '单服',
      },
      scopeTotal: '目标 {{count}} 台',
      batchesTitle: '批次规划',
      batchesEmpty: '暂无批次规划',
      batchRow: '第 {{no}} 批',
      batchCount: '{{count}} 台',
      batchPercent: '占 {{percent}}%',
      batchCumulative: '累计 {{cumulative}} 台',
      activationTitle: '生效方式',
      activation: {
        restart: '重启生效（文件替换需重启才可靠）',
        hot_reload: '热更生效（仅配置，无需重启）',
        push_only: '仅推送（下发后不触发生效动作）',
      },
      impactTitle: '影响面汇总',
      impact: {
        targetTotal: '目标台数',
        fileTotal: '文件变更',
        configScopeCount: '配置变更',
        transferBytes: '预计传输',
      },
    },
  },
  // 整单回滚（features/delivery/order-rollback + rollback-dialog，/changes 与历史页共用）
  rollback: {
    action: '整单回滚',
    title: '整单回滚',
    desc: '将对所有已推送 / 已生效目标执行回滚，高风险操作',
    phrase: '回滚',
    phraseLabel: '请输入「{{phrase}}」以确认',
    reasonLabel: '回滚原因',
    reasonPlaceholder: '例如：新版本导致刷怪异常',
    confirm: '确认回滚',
    finish: '人工结束回滚',
    finishTitle: '结束回滚',
    finishDesc: '仍有残留失败目标，确认人工结束整单回滚',
    finishConfirm: '确认结束',
    info: '回滚：{{who}} 于 {{at}} · {{reason}}',
    progress: '回滚进度：已回滚 {{done}} · 回滚失败 {{failed}} · 未回滚 {{pending}}',
    progressNote: '残留失败目标处理完后，可「人工结束回滚」收单。',
    // 回滚预检（FR-255r）：动手前先说明哪些台根本回不了
    precheck: {
      title: '回滚预检',
      allRollbackable: '全部目标均可文件回滚。',
      blocked: '{{count}} 台因备份缺失不可文件回滚，将在回滚中直接判失败：',
      blockedList: '{{serverIds}}',
      unavailable: '预检不可用（未能读到目标备份状态），请先到单服状态墙确认备份标记。',
      refreshing: '预检读取中…',
    },
    // 目标级（子集）回滚（FR-270）
    targets: {
      action: '回滚选中目标',
      title: '回滚选中目标',
      desc: '只回滚选中目标的**文件**；**配置版本不会回退**，单主状态也不变。',
      confirm: '确认回滚选中目标',
      selectedCount: '已选 {{count}} 台',
      configNotice: '本次不回退配置版本——若故障根因在配置，请改用整单回滚。',
      allSelectedNotice: '已全选全部可回滚目标，提交后将按整单回滚执行（含配置版本回退）。',
      reasonLabel: '回滚原因',
      reasonPlaceholder: '例如：该小区版本启动异常',
      phraseLabel: '请输入「{{phrase}}」以确认',
      phrase: '回滚',
    },
    // 重试（FR-262r）：回滚失败目标可重试
    retry: {
      action: '重试失败目标',
      title: '重试回滚失败目标',
      desc: '只重推回滚失败的目标；已成功目标与配置版本都不动。',
      confirm: '确认重试',
      phrase: '重试',
      phraseLabel: '请输入「{{phrase}}」以确认',
      reasonLabel: '重试原因',
      reasonPlaceholder: '例如：已补做本地备份，重试还原',
    },
  },
  // 共用选择器（服务器 ID / 文件路径 / 扩展名）：把原先手填的输入框换成可搜索下拉
  pickers: {
    server: {
      search: '搜索服务器 ID / 小区',
      // 候选显示文本以 serverId 为主，大区 / 小区作为辅助信息
      optionLabel: '{{serverId}}（{{scope}}）',
      empty: '无匹配服务器',
      loading: '正在加载服务器候选…',
      emptyError: '服务器候选加载失败，无法确认匹配结果',
      loadError: '服务器候选加载失败：{{message}}',
      retry: '重试',
      clear: '清空服务器',
    },
    path: {
      placeholder: '选择或输入路径',
      empty: '清单里没有匹配路径，可直接输入',
      clear: '清空路径',
    },
    ext: {
      empty: '无匹配扩展名',
      clear: '清空扩展名',
    },
  },
  changesHistory: {
    title: '交付历史',
    // 页面级说明：页头大标题下的一行小字，交代本页是「交付台账」
    pageDesc: '归档已结束的变更单，支持按任务、批次与目标级查询执行结果及回滚记录。',
    // 列表
    list: {
      title: '历史变更单',
      empty: '暂无历史变更单',
      keyword: '搜索标题',
      filterStatus: '按状态过滤',
      allStatus: '全部状态',
      // 列表工具条右侧的条数（标题已上移到页头，这里只留计数）
      total: '共 {{total}} 单',
      columns: {
        id: '单号',
        title: '标题',
        status: '状态',
        finishedAt: '结束时间',
        createdBy: '创建人',
      },
      view: '查看',
      openInChanges: '在变更单中打开',
    },
    // 详情
    detail: {
      backToList: '返回历史',
      tabs: {
        replay: '执行回放',
        content: '变更内容',
        orchestration: '交付编排',
        timeline: '进度时间线',
      },
      batchesTitle: '批次状态',
      targetsTitle: '单服状态',
      columns: {
        serverId: '子服',
        batch: '批次',
        status: '状态',
        rollback: '回滚状态',
      },
      rollbackStatus: {
        pending: '待回滚',
        running: '回滚中',
        rolled_back: '已回滚',
        failed: '回滚失败',
        none: '-',
      },
    },
  },
  // 交付域各页页头右侧的「文档」入口按钮文案
  // 文档地址集中在 features/delivery/doc-help.tsx 维护，锚点对应文档标题上的显式英文 id
  help: {
    docButton: '文档',
  },
  // 关闭态只读配置历史（FR-285，spec §9.3）：配置下发能力关闭后仅剩的「查看」入口
  configHistory: {
    // 页头一行说明：交代「只能看、不能改」以及为什么还能看到
    pageDesc: '配置下发能力已关闭，此处仅保留历史查看：可查配置文件、版本链与每条版本的修改人 / 时间，不能新建、发布或回滚。',
    needNamespace: '请先在页眉选择一个命名空间，再查看该命名空间下的配置历史。',
    empty: '这个命名空间下没有保留的配置历史。',
    pickFile: '从左侧选择一个配置文件，查看它的作用域层与版本链。',
  },
  // 三页空态引导（/assets /configs /changes/history）：无数据时给出明确下一步动作
  // 集中在本区块新增，避免与各页原有文案区块交叉改动
  guides: {
    // /assets 文件资产：该命名空间还没有任何 agent 清单上报
    assets: {
      title: '这个命名空间还没有文件清单',
      desc: '清单由各子服上的 Beacon agent 扫描上报，接入后自动出现在这里。想直接发文件，去变更单发起一次文件交付即可。',
      cta: '去变更单',
      refresh: '刷新',
    },
    // /configs 配置中心：没有任何配置文件
    configs: {
      title: '还没有配置文件',
      desc: '配置文件在这里存版本、按作用域层层叠加。改完不会自己上线，要生效得走变更单下发。',
      cta: '新建第一个配置文件',
    },
    // /changes/history 交付历史：还没有归档记录
    history: {
      title: '还没有历史记录',
      desc: '变更单走完、整单回滚或被取消后会归档到这里，能查到谁在什么时候改了什么。先去发起第一单吧。',
      cta: '去变更单',
    },
  },
  // 页面内关键功能区的一句白话提示（每句只解释一个最容易卡住的口径）
  tips: {
    assetsListSource: '清单来自 agent 上次上报，不是实时结果；对不上就勾选子服触发重扫',
    assetsScanHint: '一台子服一行；标「已截断」表示文件太多，只上报了一部分',
    configsListLayers: '一行一个文件；多个作用域叠加后，才得到最终的「有效配置」',
    configsVersionsEffect: '回退只存成新版本，不会立刻改线上；真要下发请走变更单',
    historyStatusScope: '「已完成」= 全部批次都生效；「已回滚」= 整单退回原版本',
  },
  // /approvals 是汇总全部待审批申请的唯一入口，不继承页眉观测筛选。
  approvals: {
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
      disabled: '当前未开放变更单查询',
      gate: '功能开关',
      name: '名称',
      lifecycle: '生命周期',
      placement: '当前归属',
      connection: '连接状态',
      draining: '排空中',
      notDraining: '未排空',
      sampledAt: '采样时间',
      updatedAt: '更新时间',
      batches: '批次数',
      items: '变更项数',
      targets: '目标总数',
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
      // 交付变更单深链（pending_approval 下证据事实为空，这是唯一能看到变更内容的通道）
      openChangeOrder: '查看变更单 {{order}}',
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
