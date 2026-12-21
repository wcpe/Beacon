// 英文交付域文案，与简体中文文案保持完整镜像。
// 交付域文案由交付域页面代理维护，其他领域修改前需先核对职责边界。
export const delivery = {
  // 交付范围统一由页眉观测选择器提供，页面不再设置独立命名空间选择器。
  scope: {
    // 未选具体命名空间时的交付页引导
    requiredTitle: 'Pick a namespace in the header first',
    // 说明交付操作需要明确的命名空间目标
    required:
      'Reads and writes are both scoped by namespace. This page performs writes such as creating, changing and rolling back, so it never acts on “all namespaces”; pick a specific namespace in the header to enable the list and its actions.',
    loadError: 'Failed to load environments and namespaces: {{message}}',
    retry: 'Retry loading',
  },
  // Common pager
  pager: {
    summary: 'Page {{page}} / {{pageCount}} · {{total}} total',
    prev: 'Previous',
    next: 'Next',
  },
  assets: {
    title: 'File assets',
    // Page-level description: one line under the page title explaining what this page does and its read-only boundary
    pageDesc: 'File inventory, scan summaries and cross-server diffs for verification and audit. File changes must be delivered through a Change order.',
    // Guidance when no namespace is selected (the namespace scope comes from the header observation selector)
    scopeRequired: 'Pick a namespace in the header first — inventory, scan summary, cross-server comparison and diffs are all scoped by namespace.',
    goChanges: 'Go to Change orders',
    // Scan summary
    scan: {
      title: 'Scan summary',
      empty: 'No scan records under the current namespace. They appear here after an agent is connected and reports its first inventory.',
      // Per-page aggregate summary cards
      summary: {
        servers: 'Servers on page',
        files: 'Files total',
        size: 'Size total',
      },
      columns: {
        serverId: 'Server ID',
        fileCount: 'Files',
        totalSize: 'Total size',
        digest: 'Manifest digest',
        scannedAt: 'Scanned at',
        duration: 'Duration',
      },
      truncated: 'Truncated',
      tableTitle: 'Server scan records',
      tableCount: '{{total}} servers',
      loadFailed: 'Failed to load scan summary. Check the connection and try again.',
      retry: 'Retry loading',
      emptyTitle: 'No scan records on this page',
      emptyDescription: 'There are no server scan summaries to show right now. Refresh to try again.',
      refresh: 'Refresh scan summary',
    },
    // File listing
    list: {
      title: 'File listing',
      empty: 'No files under the current filters. Adjust server / path prefix / extension and retry.',
      needIndex: 'Filename search requires at least one of: server / path prefix / extension / hash',
      loadFailed: 'Failed to load the file listing. Check the connection and try again.',
      retry: 'Retry loading',
      columns: {
        serverId: 'Server ID',
        path: 'Path',
        ext: 'Ext',
        size: 'Size',
        sha256: 'Hash',
        mtime: 'Modified at',
        type: 'Type',
        actions: 'Actions',
      },
      filters: {
        serverId: 'Filter by server',
        pathPrefix: 'Path prefix',
        name: 'Filename contains',
        ext: 'Extension',
        sha256: 'Hash',
      },
      preview: 'Preview',
      binary: 'Binary',
      text: 'Text',
    },
    // Detail panel (right side, non-modal)
    detail: {
      metaTitle: 'Metadata',
      previewTitle: 'Content preview',
      previewLoading: 'Reading content…',
      requestPreview: 'View file content',
      fields: {
        serverId: 'Server ID',
        path: 'Path',
        size: 'Size',
        type: 'Type',
        sha256: 'Hash',
        mtime: 'Modified at',
      },
    },
    // Content preview
    preview: {
      title: 'Content preview',
      sensitiveTitle: 'Sensitive file preview',
      retry: 'Retry reading',
      binaryOnly: 'Binary file — only metadata is shown',
      truncated: 'Content is too large; only the beginning is shown',
      meta: 'Size {{size}} · Hash {{sha256}}',
      sensitiveBadge: 'Sensitive',
      close: 'Close',
    },
    // Cross-server compare
    compare: {
      title: 'Cross-server compare',
      hint: 'Enter a path to see hash groups and missing servers for that file across the fleet.',
      pathLabel: 'File path',
      pathPlaceholder: 'e.g. plugins/Essentials/config.yml',
      run: 'Compare',
      groupTitle: 'Hash groups',
      groupServers: '{{count}} match',
      missingTitle: 'Servers missing this file',
      noMissing: 'All servers have this file',
      empty: 'No compare results yet. Enter a path and click "Compare".',
      formTitle: 'Choose a file path',
      loading: 'Comparing…',
      needPath: 'Choose or enter a file path to enable comparison',
      loadFailedTitle: 'Comparison could not be completed',
      retry: 'Retry comparison',
      emptyTitle: 'Start a cross-server comparison',
      emptyDescription: 'Choose or enter a file path to view hash groups and missing files across servers.',
      emptyAction: 'Choose a file path',
      groupCount: '{{count}} hash groups',
      resultPath: 'Compared path: {{path}}',
      noGroupsTitle: 'No comparable files found',
      noGroupsDescription: 'There are no manifest records for this path yet. Check the path or wait for servers to report their manifests, then retry.',
      missingCount: '{{count}} missing',
      columns: {
        digest: 'Hash digest',
        size: 'File size',
        servers: 'Servers with matching content',
      },
    },
    // Two-side diff
    diff: {
      title: 'Two-side diff',
      hint: 'Choose the same file on two servers to view its text diff directly; reads are recorded in the audit log.',
      leftServer: 'Left server',
      rightServer: 'Right server',
      pathLabel: 'File path',
      run: 'View diff',
      loading: 'Reading diff…',
      identical: 'Both sides are identical (same hash)',
      identicalHint: 'The file contents match, so there is no body to display.',
      changed: 'The two files differ',
      leftHeading: 'Left',
      rightHeading: 'Right',
      empty: 'No diff result yet',
      needBothSides: 'Select both servers and a file path to enable viewing',
      summaryTitle: 'Diff result',
      summaryHint: 'File contents are shown only in this direct response; the audit log stores target metadata only.',
      sideHash: 'Hash {{sha256}}',
      contentUnavailable: 'Diff content is unavailable. Retry the read.',
      formTitle: 'Choose files to compare',
      errorTitle: 'The read is not complete',
      retry: 'Retry reading',
      emptyTitle: 'No diff has been viewed',
      emptyDescription: 'Choose both servers and their shared file path, then read the comparison directly.',
    },
    // Sensitive path rules editor (FR-164): files matching a glob require a reason for preview/diff; whole-list replace semantics
    sensitiveRules: {
      manage: 'Sensitive path rules',
      title: 'Sensitive path rules',
      hint: 'Files matching these globs are sensitive; reads still require permission and are audited without storing the file contents. One glob per line; saving replaces the whole list.',
      label: 'Rule list (one glob per line, e.g. **/*.pem, plugins/Beacon/**)',
      placeholder: '**/*secret*',
      save: 'Save rules',
      cancel: 'Cancel',
      saved: 'Sensitive path rules saved',
      empty: '(empty list = sensitive protection disabled, all files can be viewed directly)',
      loadError: 'Failed to load sensitive rules',
    },
    // Trigger rescan
    rescan: {
      action: 'Trigger rescan',
      title: 'Batch-trigger rescan',
      desc: 'A rescan command will be dispatched to the selected servers; offline servers are skipped in this batch.',
      confirm: 'Confirm dispatch',
      selected: '{{count}} selected',
      pickHint: 'Tick servers in the listing to trigger a rescan',
      resultTitle: 'Dispatch result',
      offline: 'Offline (skipped in this batch)',
      dispatched: 'Dispatched',
    },
  },
  configs: {
    title: 'Config center',
    // Page-level description under the H1 on the page header
    pageDesc:
      'Manage config file versions and scope overrides. Edits are saved as new versions; applying them requires a Change order.',
    goChanges: 'Go to Change orders',
    // Listing
    list: {
      title: 'Config files',
      empty: 'No config files under the current namespace. Click "New config file" to create the first one.',
      keyword: 'Search filename',
      create: 'New config file',
      trash: 'Trash',
      // Count on the right of the list toolbar (the heading moved up to the page header)
      total: '{{total}} files',
      // Summary bar metrics
      summary: {
        files: 'Config files',
        layers: 'Layers total',
      },
      columns: {
        name: 'Filename',
        format: 'Format',
        layers: 'Layers',
        hash: 'Effective hash',
        updatedAt: 'Updated at',
      },
    },
    // Create
    create: {
      title: 'New config file',
      nameLabel: 'Filename',
      namePlaceholder: 'e.g. plugins/Essentials/config.yml',
      formatLabel: 'Format',
      descLabel: 'Description',
      confirm: 'Create',
      cancel: 'Cancel',
    },
    // Detail
    detail: {
      backToList: 'Back to list',
      tabs: {
        scopes: 'Scopes',
        effective: 'Effective config',
        versions: 'Versions',
        diff: 'Diff',
      },
      // Metadata editing (PATCH: description / schema / sensitive paths)
      metadata: {
        edit: 'Edit metadata',
        title: 'Edit metadata',
        descLabel: 'Description',
        schemaLabel: 'JSON Schema (empty = no schema validation)',
        sensitiveLabel: 'Sensitive key paths (one per line, exact paths, e.g. database.password)',
        sensitiveChangedHint: 'Sensitive paths changed: saving requires a second confirmation and a reason.',
        sensitiveConfirmTitle: 'Confirm changing sensitive key paths',
        sensitiveConfirmDesc: 'High-risk: changes alter the redaction scope. Newly marked sensitive values cannot be viewed in plaintext after saving.',
        sensitiveConfirm: 'Confirm change',
        sensitiveBefore: 'Before',
        sensitiveAfter: 'After',
        sensitiveCount: '{{count}} sensitive keys',
        save: 'Save',
        cancel: 'Cancel',
      },
      // Scope overview
      scopes: {
        title: 'Layer contributions',
        empty: 'No layer contributions yet',
        columns: {
          scope: 'Scope',
          version: 'Head version',
          hash: 'Hash',
          updatedBy: 'Updated by',
          updatedAt: 'Updated at',
        },
        // Five-layer level names (override chain low -> high)
        levels: {
          namespace: 'Namespace',
          bc_cluster: 'BC cluster',
          region: 'Region',
          zone: 'Zone',
          server: 'Server',
        },
        noContribution: 'No contribution at this layer',
        addContribution: 'Add contribution at this layer',
        currentNamespace: 'Current namespace',
        removal: 'Contribution revoked',
        revoke: 'Revoke this layer',
        edit: 'Edit this layer',
      },
      // Effective config
      effective: {
        title: 'Effective config preview',
        targetTypeLabel: 'Target type',
        // Five target choices: namespace baseline / three hypothetical targets / real server target
        targetTypes: {
          namespace: 'Namespace baseline only',
          bc_cluster: 'By BC cluster (hypothetical)',
          region: 'By region (hypothetical)',
          zone: 'By zone (hypothetical)',
          server: 'By server',
        },
        run: 'Query',
        current: 'Current target: {{label}}',
        content: 'Merged content',
        provenance: 'Per-key provenance',
        legend: 'Source legend',
        deletedKeys: 'Deleted keys',
        noDeleted: 'No deleted keys',
        deletedAt: 'Deleted at',
        hash: 'Effective hash: {{hash}}',
      },
      // Version chain
      versions: {
        title: 'Version chain',
        pickScope: 'Pick scope',
        empty: 'No versions at this layer yet',
        columns: {
          version: 'Version',
          hash: 'Hash',
          remark: 'Remark',
          createdBy: 'Created by',
          createdAt: 'Created at',
        },
        rollback: 'Roll back to this version',
        removal: 'Revoke contribution',
        view: 'View content',
      },
      // Edit & save
      edit: {
        title: 'Edit config layer',
        scopeLabel: 'Scope layer',
        contentLabel: 'Content',
        remarkLabel: 'Remark',
        validate: 'Validate now',
        save: 'Save new version',
        cancel: 'Cancel',
        validating: 'Validating…',
        validateOk: 'Validation passed',
        validateFail: 'Validation failed',
        conflict: 'Baseline is stale; reload before saving',
        // Sensitive placeholder note (§4.7 write-only UX)
        sensitiveHint:
          'Sensitive keys ({{paths}}) are shown as the placeholder {{placeholder}}: keep the placeholder to keep the old value; replace it to set a new value (saved value cannot be viewed in plaintext afterwards).',
      },
      // Diff
      diff: {
        title: 'Diff',
        leftLabel: 'Left',
        rightLabel: 'Right',
        // Three side descriptors (§4.5): layer head / historical version / effective result
        sideType: 'Descriptor type',
        sideTypes: {
          scope: 'Layer head',
          version: 'Historical version',
          effective: 'Effective result',
        },
        pickScope: 'Pick layer',
        pickVersion: 'Pick version',
        run: 'Compare',
        added: 'Added',
        removed: 'Removed',
        changed: 'Changed',
        identical: 'No differences',
        pickHint: 'Pick both sides and click "Compare"',
      },
    },
    // Scope entity picker (first-layer contribution / preview target / diff target share)
    scopePicker: {
      pickLabel: 'Pick scope entity',
      searchServer: 'Search server ID',
      empty: 'No entities available',
      serverEmpty: 'No matching servers',
    },
    // First contribution for an empty layer
    addScope: {
      title: 'Add contribution at layer: {{level}}',
      confirm: 'Start editing',
      cancel: 'Cancel',
    },
    // Trash
    trash: {
      title: 'Trash',
      empty: 'Trash is empty',
      // Trash row status pill copy
      deleted: 'Deleted',
      columns: {
        name: 'Filename',
        status: 'Status',
        deletedBy: 'Deleted by',
        deletedAt: 'Deleted at',
      },
      restore: 'Restore',
      purge: 'Delete permanently',
      purgeTitle: 'Delete config file permanently',
      purgeDesc: 'All versions in the chain will be physically deleted and cannot be recovered.',
      purgeConfirm: 'Confirm permanent delete',
      back: 'Back to list',
    },
    // Move to trash
    remove: {
      action: 'Delete',
      title: 'Move to trash',
      desc: 'The file moves to trash; the version chain is retained and can be restored.',
      confirm: 'Confirm delete',
    },
    // Revoke layer contribution
    revoke: {
      title: 'Revoke layer contribution',
      desc: 'A revocation version will be created; this layer will no longer participate in merging.',
      confirm: 'Confirm revoke',
    },
    // Rollback
    rollback: {
      title: 'Roll back version',
      desc: 'A new version will be generated based on this historical version.',
      confirm: 'Confirm rollback',
    },
    // Rollback / revoke confirm dialog fixed notice (§4.6: only changes finalized state)
    noLiveEffect: 'This action does not affect live systems. Apply via a Change order.',
    masked: '(sensitive, redacted)',
  },
  changes: {
    title: 'Change orders',
    // Page-level description under the H1 on the page header
    pageDesc:
      'A change order is the delivery execution unit, covering approval, staged rollout, observation and rollback with a full audit trail.',
    // ?order= deep link (history page "Open in Change orders") load failure notice
    deepLinkError: 'Failed to open Change order #{{id}}: {{message}}',
    // Listing
    list: {
      title: 'Change orders',
      empty: 'No Change orders match the current filters',
      // Count on the right of the list toolbar (the heading moved up to the page header)
      total: '{{total}} orders',
      createGuided: 'Guided create',
      createAdvanced: 'Advanced create',
      keyword: 'Search title',
      filterStatus: 'Filter by status',
      allStatus: 'All statuses',
      columns: {
        id: 'ID',
        title: 'Title',
        status: 'Status',
        batch: 'Batch strategy',
        createdBy: 'Created by',
        updatedAt: 'Updated at',
      },
      view: 'Detail',
      // Empty-state guide: when no Change orders exist, show a task-description card instead of an empty table
      emptyGuide: {
        title: 'No Change orders yet',
        desc: 'Delivery = pushing plugins / files or configs to live servers in batches. Pick a task type and the wizard will walk you through step by step.',
        cta: 'Guided create',
      },
    },
    // Page header "Delivery flow" help card: one-line description of the five-step lifecycle
    flow: {
      open: 'Delivery flow',
      title: 'How a delivery runs end to end',
      subtitle: 'Five-stage lifecycle: from creation to completion or rollback',
      close: 'Collapse',
      steps: {
        create: { name: 'Create', desc: 'Pick payload, scope and batch strategy; submit for approval' },
        approve: { name: 'Approve', desc: 'Admin reviews the impact surface; rollout requires approval' },
        batch: { name: 'Staged rollout', desc: 'After start, push by batches — small first, then larger' },
        observe: { name: 'Observe', desc: 'After each batch activates, check health metrics before releasing the next' },
        finish: { name: 'Finish / Roll back', desc: 'Confirming the last batch completes the order; roll back the whole order if issues arise' },
      },
    },
    // Guided create five-step wizard
    wizard: {
      title: 'Guided Change order creation',
      // Step bar
      steps: {
        content: 'Pick payload',
        source: 'Pick template source',
        config: 'Pick config changes',
        scope: 'Scope & batches',
        review: 'Review & submit',
      },
      stepSkipped: 'Not applicable here',
      prev: 'Previous',
      next: 'Next',
      cancel: 'Cancel',
      submit: 'Submit for approval',
      preparing: 'Saving draft and computing impact surface…',
      // Reason written on draft delete when abandoning the wizard (for audit)
      discardDraftReason: 'Wizard discarded draft',
      // Step 1: pick payload
      content: {
        lead: 'Step 1: tell the system what this delivery is. Once the type is chosen, the wizard keeps only the steps you need.',
        files: {
          title: 'Update plugin / server files',
          desc: 'Best for upgrading plugin jars or replacing server-side files.',
          hint: 'Prerequisite: install and manually verify the new version on a "golden template source" server first.',
        },
        configs: {
          title: 'Update config files',
          desc: 'Best when only config changes, no file changes — pick the config versions to push from the Config center.',
          hint: 'Prerequisite: the new config version is already saved in the Config center.',
        },
        both: {
          title: 'Mixed delivery (both)',
          desc: 'Files and configs are bundled into one order: approved, rolled out, and rolled back together.',
          hint: 'Best for a full upgrade of "new jar version + matching new config".',
        },
      },
      // Step 2: pick template source and scan diff
      source: {
        lead: 'Golden template source = a sample server with the new version installed and manually verified. The system scans its file diffs against the live baseline; the diff becomes the order payload.',
        pickLabel: 'Template source server',
        filter: 'Search template source',
        filterPlaceholder: 'Enter server ID or region / zone name to filter',
        noMatch: 'No matching servers. Try a different keyword.',
        picked: 'Selected: {{serverId}}',
        noServer: 'No running servers under the current namespace',
        scan: 'Scan diff',
        rescan: 'Re-scan',
        scanning: 'Scanning…',
        scanDirLabel: 'Scan directory scope',
        snapshotAt: 'Diff snapshot: {{at}}',
        empty: 'Pick a template source and click "Scan diff". The diff list appears here.',
        addCount: '{{count}} added',
        updateCount: '{{count}} modified',
        deleteCount: '{{count}} deleted',
        actionAdd: 'Add',
        actionUpdate: 'Modify',
        actionDelete: 'Delete',
        // 候选口径与差异语义说明
        candidateHint: 'Only online backend servers that have a placement are listed — the system reads their actual files to compute the diff; submit also re-checks the server is still online and identity-bound.',
        diffIndicative: 'This diff is an indicative result computed against the "All" scope. Once the delivery scope is set, the real impact is the impact preview shown before submit in step 5.',
      },
      // Step 3: pick config changes
      config: {
        lead: 'Pick config files to push from the Config center — multiple allowed. Configs do not take effect immediately; they will be pushed to the target servers along with this order during the activation phase.',
        columns: {
          name: 'Filename',
          format: 'Format',
          version: 'Target version',
          preview: 'Preview',
        },
        selectAll: 'Select all',
        clear: 'Clear',
        shiftHint: 'Hold Shift and click to range-select',
        preview: 'Preview',
        previewClose: 'Collapse',
        previewNew: 'First push: target version v{{no}} ({{scope}}), no prior version',
        previewRange: 'Update from v{{from}} to v{{to}} ({{scope}}), diff below',
        resolving: 'Fetching the latest version…',
        versionText: 'v{{no}} ({{scope}})',
        unpickedVersion: 'Latest version of the file is auto-picked once selected',
        pickedCount: '{{count}} config files selected',
        empty: 'No config files under the current namespace. Create and save a version in the Config center first.',
        noVersion: 'This file has no saved version yet. Edit and save it in the Config center first.',
      },
      // Step 4: delivery scope & batches
      scope: {
        lead: 'Pick the server scope this delivery covers, and the rollout pacing. The smaller the scope and the smaller the batches, the smaller the blast radius if something goes wrong.',
        modeLabel: 'Delivery scope',
        modes: {
          all: 'All',
          regions: 'By region',
          zones: 'By zone',
          servers: 'Per server',
        },
        modeHints: {
          all: 'All assigned servers in the namespace',
          regions: 'Cover all servers in the selected regions',
          zones: 'Cover only the selected zones',
          servers: 'Manually specify one or more servers',
        },
        pickRegions: 'Pick regions',
        pickZones: 'Pick zones',
        pickServers: 'Pick servers',
        pickFilter: 'Search candidates',
        pickFilterPlaceholder: 'Type to filter by name',
        selectAll: 'Select all',
        invert: 'Invert',
        clear: 'Clear',
        selectedCount: '{{count}} selected',
        regionZones: '{{count}} zones',
        pickEmpty: 'No options available',
        // 目标资格与在线口径说明
        targetEligibility: 'Deliveries only reach backend servers that are assigned to a zone and have a bound identity: servers without a zone never appear here, and the template source itself is never delivered to even if selected.',
        targetOfflineHint: 'Targets do not need to be online — currently offline servers can still be selected; but the push needs the target agent online to acknowledge it, and staying offline for the whole timeout window is recorded as a push failure.',
        // 单服候选总量与截断（pageSize 之外的服只能靠搜索命中，必须明示）
        serverCount: '{{total}} candidates, {{shown}} shown',
        serverTruncated: 'The list shows at most {{limit}} servers at a time, {{hidden}} more are not listed — narrow it down with the search box above (server ID or zone name) before selecting.',
        batchLabel: 'Batch plan',
        batchSingle: 'Single batch',
        batchSingleHint: 'All targets activate in one batch — best for low-impact or well-validated changes',
        batchStaged: 'Staged rollout',
        batchStagedHint: 'Small batch first, then ramp up — recommended default',
        // Batch plan window
        unitLabel: 'Batch unit',
        units: {
          count: 'By count',
          percent: 'By percent',
        },
        unitServers: 'servers',
        applyRecommended: 'Apply recommended batches',
        estimateTotal: 'Estimated targets: {{count}} (based on current scope)',
        estimateUnknown: 'Calculating target count…',
        batchRowLabel: 'Batch {{no}}',
        batchRowInput: 'Batch {{no}} size',
        batchRowPlan: 'Actual {{count}} servers · Cumulative {{cumulative}}',
        batchRowUnknown: 'Actual count TBD',
        removeBatch: 'Remove batch {{no}}',
        addBatch: 'Add batch',
        issue: {
          invalidRow: 'Each batch size must be an integer >= 1',
          percentSum: 'Percent sum {{sum}}%, must equal 100%',
          countShort: 'Count sum {{sum}} servers, {{diff}} short of the target',
          countOver: 'Count sum {{sum}} servers, {{diff}} over the target',
        },
        batchNote: 'With staged rollout, each batch activates and is confirmed before the next is released; if the failure rate exceeds the threshold, the order auto-pauses.',
        activationLabel: 'Activation mode',
        activationPushOnly: 'Push only',
        activationPushOnlyHint: 'Files are pushed and take effect on the server\'s next natural restart; safest, does not interrupt online players.',
        activationHotReload: 'Config hot reload',
        activationHotReloadHint: 'Only config_artifact triggers the activation callback; JARs and ordinary files are only written to disk.',
        activationRestart: 'Restart after push',
        activationRestartHint: 'After push, gracefully shut down and let the host\'s auto-restart bring it back up — recommended when JAR changes are involved; the host must have process auto-restart configured.',
        activationJarWarning: '.jar files detected in the scan: hot reload only triggers callbacks for config_artifact; JARs and ordinary files are only written to disk, hot reload is not executed.',
      },
      // Step 5: review & submit (simple / detailed summary modes)
      review: {
        lead: 'Final check of the delivery content and impact surface. After submission it enters pending approval; once approved and started, rollout proceeds by batches.',
        titleLabel: 'Change order title',
        titlePlaceholder: 'Give this delivery a name you can recognize at a glance',
        reasonLabel: 'Submission reason',
        reasonPlaceholder: 'Enter a reason for this submission (required; recorded in the approval request and audit)',
        defaultTitle: {
          files: 'File update (template source {{source}})',
          configs: 'Config update ({{count}} files)',
          both: 'File and config update (template source {{source}})',
        },
        modeLabel: 'Summary mode',
        mode: {
          simple: 'Simple',
          detailed: 'Detailed',
        },
        // Simple mode: human-readable summary + key KPI numbers
        simple: {
          sentenceStaged: 'Push {{payload}} to {{total}} servers in {{scope}} across {{batches}} batches; activation: {{activation}}.',
          sentenceSingle: 'Push {{payload}} to {{total}} servers in {{scope}} in a single batch; activation: {{activation}}.',
          scopeAll: 'entire namespace',
          scopeNamed: '{{kind}} "{{names}}"',
          scopeNamedMore: '{{kind}} "{{names}}" and {{count}} others',
          kind: {
            regions: 'regions',
            zones: 'zones',
            servers: 'servers',
          },
          payloadFiles: '{{count}} file changes',
          payloadConfigs: '{{count}} config changes',
          payloadBoth: '{{files}} file changes and {{configs}} config changes',
          activation: {
            restart: 'Restart',
            hot_reload: 'Hot reload',
            push_only: 'Push only',
          },
          kpiTargets: 'Total targets',
          kpiBatches: 'Batches',
          kpiFiles: 'File changes',
          kpiConfigs: 'Config changes',
          kpiTransfer: 'Estimated transfer',
        },
        impactEmpty: 'No target servers resolved for the current scope. Go back and adjust the scope.',
        notReady: 'Draft not yet created. Go back and retry.',
        submitNote: 'After clicking "Submit for approval": pending approval -> approved -> manual start -> rollout by batches; each batch requires manual confirmation; can be paused or fully rolled back anytime.',
      },
    },
    // Status copy
    status: {
      draft: 'Draft',
      pending_approval: 'Pending approval',
      approved: 'Approved',
      rolling: 'Rolling out',
      paused: 'Paused',
      completed: 'Completed',
      cancelled: 'Cancelled',
      rolling_back: 'Rolling back',
      rolled_back: 'Rolled back',
    },
    batchStatus: {
      pending: 'Pending',
      running: 'Running',
      observing: 'Observing',
      awaiting_confirm: 'Awaiting confirmation',
      completed: 'Completed',
      failed: 'Circuit-broken',
      skipped: 'Skipped',
    },
    targetStatus: {
      pending: 'Pending push',
      pushing: 'Pushing',
      pushed: 'Pushed',
      activating: 'Activating',
      activated: 'Activated',
      failed: 'Failed',
      skipped: 'Skipped',
    },
    // Create
    create: {
      title: 'New Change order',
      titleLabel: 'Title',
      titlePlaceholder: 'e.g. Lobby plugin upgrade v2.4',
      descLabel: 'Description',
      sourceLabel: 'Template source server (optional)',
      sourcePlaceholder: 'Pick one as the golden template source',
      none: 'Not specified',
      confirm: 'Create draft',
      cancel: 'Cancel',
    },
    // Detail
    detail: {
      backToList: 'Back to list',
      tabs: {
        items: 'Change items',
        impact: 'Impact preview',
        batches: 'Staged rollout',
        observe: 'Observation',
        events: 'Progress timeline',
      },
      // Change items
      items: {
        title: 'Change items',
        empty: 'No change items yet',
        diffScan: 'Re-scan diff',
        snapshotAt: 'Diff snapshot: {{at}}',
        noSnapshot: 'Diff not yet computed',
        columns: {
          kind: 'Type',
          path: 'Path / scope',
          action: 'Action',
          size: 'Size',
        },
        fileDiff: 'File diff',
        configChange: 'Config change',
      },
      // Impact preview
      impact: {
        title: 'Impact preview',
        targetTotal: 'Target total',
        fileTotal: 'Files',
        totalBytes: 'Total bytes',
        transferBytes: 'Estimated transfer',
        configScope: 'Config scope',
        batchesTitle: 'Batch breakdown',
        batchLine: 'Batch {{no}} · {{count}} servers',
        targetsTitle: 'Per target',
        columns: {
          serverId: 'Server ID',
          online: 'Online',
          level: 'Health',
          add: 'Add',
          update: 'Update',
          delete: 'Delete',
          skip: 'Skip',
          configScopes: 'Config hits',
        },
        online: 'Online',
        offline: 'Offline',
      },
      // Staged rollout
      batches: {
        title: 'Staged rollout',
        empty: 'Not started; batches are generated after start',
        confirm: 'Confirm next',
        columns: {
          batch: 'Batch',
          status: 'Status',
          planned: 'Planned',
          success: 'Success',
          failed: 'Failed',
          skipped: 'Skipped',
          gate: 'Gate',
        },
        breakReason: 'Circuit break reason: {{reason}}',
        gateBy: '{{who}} at {{at}}',
        targetsTitle: 'Batch targets',
      },
      // 单服级状态墙（FR-254）：正推 / 回滚状态、失败原因与备份标记
      targets: {
        title: 'Per-server status',
        summary: '{{total}} target servers',
        failedCount: '{{count}} failed on this page',
        rollbackFailedCount: '{{count}} rollback failed on this page',
        rollbackNone: 'Not rolled back',
        noFailure: '—',
        backupPresent: 'Backup present',
        backupMissing: 'No backup',
        // 勾选与目标级回滚（FR-270）
        selected: '{{count}} selected',
        selectAll: 'Select this page',
        clearSelection: 'Clear selection',
        rollbackSelected: 'Roll back selected targets',
        rollbackSelectedAll: 'Full-order rollback (all selected)',
        selectHint: 'Select targets to roll back only their files (config versions are not rolled back)',
        noRollbackTarget: 'No rollback-eligible target in this order (targets never pushed files)',
        // 当前交付版本（FR-271）
        deliveredVersion: 'Current delivered version',
        deliveredVersionNone: 'No delivery record',
        deliveredVersionUnknown: '—',
        deliveredVersionHint: 'Order #{{orderId}} · {{title}} · {{at}}',
        columns: {
          select: 'Select',
          serverId: 'Server ID',
          batch: 'Batch',
          status: 'Rollout status',
          rollback: 'Rollback status',
          delivered: 'Delivered version',
          error: 'Failure reason',
          rollbackError: 'Rollback failure reason',
          reload: 'Plugin reload',
          backup: 'Backup',
        },
        rollbackStatus: {
          pending: 'Pending rollback',
          running: 'Rolling back',
          rolled_back: 'Rolled back',
          failed: 'Rollback failed',
        },
        // Per-plugin reload outcome (FR-272)
        reload: {
          title: 'Plugin reload',
          summary: '{{ok}}/{{total}} succeeded, {{failed}} failed',
          summaryAllOk: 'All {{total}} plugins reloaded successfully',
          noReload: 'No reload info',
          noReloadHint: 'This receipt carried no plugin reload result (older agent version)',
          expand: 'Show details',
          collapse: 'Collapse',
          pluginOk: 'OK',
          pluginFailed: 'Failed',
          pluginTimeout: 'Timed out',
          timeoutHint: 'Plugin reload exceeded {{ms}}ms',
          reason: 'Reason: {{reason}}',
          appliedVersion: 'Loaded version',
          appliedMd5: 'Content md5',
          appliedCount: 'Loaded entries',
          appliedCountUnknown: 'Not reported',
        },
      },
      // 回滚动作记录（FR-270 / FR-271）：谁 / 何时 / 为何 / 台数 / 是否回退配置 / 逐台结果
      rollbackRecords: {
        title: 'Rollback records',
        empty: 'No rollback action on this order yet',
        kind: {
          order: 'Full-order rollback',
          targets: 'Target-level rollback',
        },
        meta: '{{who}} · {{at}} · {{count}} targets',
        configRolledBack: 'Config versions rolled back',
        configNotRolledBack: 'Config not rolled back',
        targetLine: '{{serverId}}: {{result}}',
        errorLine: 'Failure reason: {{error}}',
        partialPrecheck: '{{total}} targets in total; precheck covers the first {{checked}}',
      },
      // Observation
      observe: {
        title: 'Activation observation',
        empty: 'No batches currently under observation',
        batchNo: 'Observing batch: {{no}}',
        lead: 'Before releasing the next batch, check whether the current targets\' health score / TPS / alerts return to normal. Pause and investigate any anomaly — do not ship sick.',
        refresh: 'Refresh',
        summary: {
          avgScore: 'Avg health score',
          worstScore: 'Worst health score',
          avgTps: 'Avg TPS',
          minTps: 'Min TPS',
          alertTotal: 'Alerts total',
        },
        columns: {
          serverId: 'Server ID',
          score: 'Health score',
          tps: 'TPS',
          alerts: 'Alerts',
        },
      },
      // Progress timeline
      events: {
        title: 'Progress timeline',
        empty: 'No progress events yet',
        order: 'Order',
        batch: 'Batch',
        target: 'Target',
        // SSE live push / polling fallback visibility
        live: 'Live push',
        polling: 'Polling every 5s',
      },
    },
    // Approval progress (FR-255): unified approval requests bound to this order
    approval: {
      title: 'Approval progress',
      openCenter: 'Approval center',
      open: 'View request',
      approver: 'Approver',
      approverPending: 'Pending',
      updatedAt: 'Updated',
      reason: 'Request reason',
      rejectReason: 'Rejection reason',
      // Order exceeds the display cap (accurate: locally filtered rows)
      truncatedOrder: '{{total}} requests for this order; showing the latest {{shown}}',
      // Server-side paging truncation: keyword matches may include unrelated rows
      truncatedServer: 'The approval center matched {{count}} records for this order id; more may exist',
      // No matching row on this page while the server has more pages: never silent
      unmatched: 'No request for this order on this page (paging may have more); open the approval center',
      operation: {
        submit: 'Submit for approval',
        draftDelete: 'Delete draft',
        resume: 'Resume rollout',
        confirmBatch: 'Confirm batch',
        rollback: 'Full rollback',
        rollbackFinish: 'Finish rollback',
      },
      status: {
        pending: 'Pending approval',
        executing: 'Executing',
        succeeded: 'Approved',
        failed: 'Execution failed',
        rejected: 'Rejected',
        withdrawn: 'Withdrawn',
        expired: 'Expired',
      },
    },
    // Approval ticket feedback (202 receipt of the six request actions)
    ticket: {
      submitted: 'Approval requested (request {{id}})',
      open: 'Approval center',
    },
    // Lifecycle actions
    actions: {
      submit: 'Submit for approval',
      withdraw: 'Withdraw',
      pause: 'Pause',
      resume: 'Resume',
      cancel: 'Cancel',
      delete: 'Delete draft',
    },
    confirm: {
      submitTitle: 'Submit for approval',
      submitDesc: 'Once submitted the order is pending approval and starts automatically after approval; a reason is required.',
      pauseTitle: 'Pause rollout',
      pauseDesc: 'After pause, the current batch stops advancing and can be resumed later.',
      resumeTitle: 'Resume rollout',
      resumeDesc: 'Recovery from circuit break / prepare failure requires choosing retry or skip and a reason.',
      cancelTitle: 'Cancel Change order',
      cancelDesc: 'Unexecuted targets are skipped after cancel; a reason is required.',
      confirmBatchTitle: 'Confirm next',
      confirmBatchDesc: 'Submitted for approval; once approved the next batch starts. Confirming the last batch completes the order.',
      deleteTitle: 'Delete draft',
      deleteDesc: 'Only drafts can be requested for deletion; not recoverable once approved.',
      resumeMode: 'Resume mode',
      retryFailed: 'Retry failed targets',
      skipFailed: 'Skip failed targets',
    },
    pauseKind: {
      manual: 'Manual pause',
      circuit_break: 'Circuit break',
      prepare_failed: 'Prepare failed',
    },
  },
  // Shared delivery preview widgets (features/delivery: change content preview / orchestration preview / version diff)
  preview: {
    versionDiff: {
      loading: 'Loading version content…',
      fromEmpty: '(no historical version)',
      fromLabel: 'Current version v{{no}}',
      toLabel: 'Target version v{{no}}',
    },
    // Change content preview (change-preview)
    change: {
      empty: 'No change content',
      filesTitle: 'File diff list ({{count}} items)',
      configsTitle: 'Config change list ({{count}} items)',
      group: {
        add: 'Add {{count}}',
        update: 'Modify {{count}}',
        delete: 'Delete {{count}}',
      },
      groupSize: 'Total {{size}}',
      configFallback: '{{kind}} #{{id}}',
      versionNew: 'First push -> v{{to}}',
      versionRange: 'v{{from}} -> v{{to}}',
      versionIdNew: 'First push -> version #{{to}}',
      versionIdRange: 'Version #{{from}} -> #{{to}}',
      expandDiff: 'Expand diff',
      collapseDiff: 'Collapse diff',
      previewFile: 'Preview',
      collapseFile: 'Collapse',
    },
    // File content preview (file-diff-preview, lazy-loaded)
    fileDiff: {
      loading: 'Loading file content…',
      beforeLabel: 'Before change',
      afterLabel: 'After change',
      addedLabel: 'New file content',
      removedLabel: 'Pre-deletion content',
      truncated: 'File is large; only the first lines are previewed',
      // Actual diff target label for the before side
      target: 'Diff target: {{serverId}}',
      // Binary form: only metadata
      binaryOnly: 'Binary files do not support content diff; only metadata is shown',
      binaryMeta: 'Size {{size}} · Hash {{hash}}',
      // Needs approval (the real control plane always returns 409 operation_requires_approval)
      needsApproval: 'This file content requires approval',
      needsApprovalHint: 'Reading file content from a source server is a sensitive operation: request a content read in the approval center, then the diff becomes visible.',
      needsApprovalAction: 'Approval center',
    },
    // Batch state machine visualization (batch-flow)
    batchFlow: {
      batchTitle: 'Batch {{no}}',
      current: 'Current batch',
      planned: 'Targets {{count}}',
      success: 'Success {{count}}',
      failed: 'Failed {{count}}',
      skipped: 'Skipped {{count}}',
      gateBy: 'Released by: {{who}} at {{at}}',
      confirmNext: 'Release next batch',
      confirmLast: 'Complete the order',
    },
    // Progress timeline (events-timeline, dual mode)
    timeline: {
      modeLabel: 'Timeline mode',
      mode: {
        visual: 'Visual',
        table: 'Detailed',
      },
      columns: {
        seq: 'Seq',
        at: 'Time',
        kind: 'Type',
        batch: 'Batch',
        target: 'Target',
        status: 'Status',
      },
      rel: {
        justNow: 'Just now',
        minutes: '{{count}} minutes ago',
        hours: '{{count}} hours ago',
        days: '{{count}} days ago',
      },
    },
    // Full orchestration preview (orchestration-preview)
    orchestration: {
      scopeTitle: 'Target scope',
      scopeMode: {
        all: 'All',
        regions: 'By region',
        zones: 'By zone',
        servers: 'Per server',
      },
      scopeTotal: '{{count}} targets',
      batchesTitle: 'Batch plan',
      batchesEmpty: 'No batch plan yet',
      batchRow: 'Batch {{no}}',
      batchCount: '{{count}} servers',
      batchPercent: '{{percent}}%',
      batchCumulative: 'Cumulative {{cumulative}}',
      activationTitle: 'Activation mode',
      activation: {
        restart: 'Restart activation (reliable when files are replaced)',
        hot_reload: 'Hot reload activation (config only, no restart needed)',
        push_only: 'Push only (no activation action triggered after push)',
      },
      impactTitle: 'Impact summary',
      impact: {
        targetTotal: 'Target servers',
        fileTotal: 'File changes',
        configScopeCount: 'Config changes',
        transferBytes: 'Estimated transfer',
      },
    },
  },
  // 回滚共享控件（features/delivery/order-rollback + rollback-dialog，/changes 与历史页共用）
  rollback: {
    action: 'Roll back order',
    title: 'Roll back order',
    desc: 'Rolls back all pushed / activated targets. High-risk operation.',
    phrase: 'rollback',
    phraseLabel: 'Type "{{phrase}}" to confirm',
    reasonLabel: 'Rollback reason',
    reasonPlaceholder: 'e.g. new version causes mob spawning anomalies',
    confirm: 'Confirm rollback',
    finish: 'Finish rollback manually',
    finishTitle: 'Finish rollback',
    finishDesc: 'There are still residual failed targets. Confirm to manually finish the full-order rollback.',
    finishConfirm: 'Confirm finish',
    info: 'Rollback: {{who}} at {{at}} · {{reason}}',
    progress: 'Rollback progress: rolled back {{done}} · rollback failed {{failed}} · not rolled back {{pending}}',
    progressNote: 'After residual failed targets are handled, "Finish rollback manually" closes the order.',
    // 回滚预检（FR-255r）
    precheck: {
      title: 'Rollback precheck',
      allRollbackable: 'All targets can be rolled back from local backups.',
      blocked: '{{count}} targets cannot be rolled back (backup missing) and will fail immediately:',
      blockedList: '{{serverIds}}',
      unavailable: 'Precheck unavailable (target backup state could not be read). Check the backup markers on the per-server status wall first.',
      refreshing: 'Reading precheck…',
    },
    // 目标级（子集）回滚（FR-270）
    targets: {
      action: 'Roll back selected targets',
      title: 'Roll back selected targets',
      desc: 'Only the **files** of the selected targets are rolled back; **config versions are not rolled back**, and the order status stays unchanged.',
      confirm: 'Confirm rollback of selected targets',
      selectedCount: '{{count}} selected',
      configNotice: 'Config versions are NOT rolled back this time — if the root cause is in config, use the full-order rollback instead.',
      allSelectedNotice: 'All rollback-eligible targets are selected; submitting runs a full-order rollback (including config version rollback).',
      reasonLabel: 'Rollback reason',
      reasonPlaceholder: 'e.g. the version misbehaves in that zone',
      phraseLabel: 'Type "{{phrase}}" to confirm',
      phrase: 'rollback',
    },
    // 回滚重试（FR-262r）
    retry: {
      action: 'Retry failed targets',
      title: 'Retry rollback of failed targets',
      desc: 'Only failed targets are re-dispatched; already-succeeded targets and config versions stay untouched.',
      confirm: 'Confirm retry',
      phrase: 'retry',
      phraseLabel: 'Type "{{phrase}}" to confirm',
      reasonLabel: 'Retry reason',
      reasonPlaceholder: 'e.g. local backups restored, retry the rollback',
    },
  },
  // 共用选择器（服务器 ID / 文件路径 / 扩展名）：把原先手填的输入框换成可搜索下拉
  pickers: {
    server: {
      search: 'Search Server ID / zone',
      // 候选项以 serverId 为主，大区 / 小区作为辅助信息。
      optionLabel: '{{serverId}} ({{scope}})',
      empty: 'No matching servers',
      loading: 'Loading server options…',
      emptyError: 'Server options failed to load; matching results are unavailable',
      loadError: 'Failed to load server options: {{message}}',
      retry: 'Retry',
      clear: 'Clear server',
    },
    path: {
      placeholder: 'Pick or type a path',
      empty: 'No matching path in the manifest — type it directly',
      clear: 'Clear path',
    },
    ext: {
      empty: 'No matching extension',
      clear: 'Clear extension',
    },
  },
  changesHistory: {
    title: 'Delivery history',
    // Page-level description under the H1 on the page header
    pageDesc:
      'Archive of completed change orders, queryable by task, batch and target-level results including rollback records.',
    // Listing
    list: {
      title: 'Historical Change orders',
      empty: 'No historical Change orders',
      keyword: 'Search title',
      filterStatus: 'Filter by status',
      allStatus: 'All statuses',
      // Count on the right of the list toolbar (the heading moved up to the page header)
      total: '{{total}} orders',
      columns: {
        id: 'ID',
        title: 'Title',
        status: 'Status',
        finishedAt: 'Finished at',
        createdBy: 'Created by',
      },
      view: 'View',
      openInChanges: 'Open in Change orders',
    },
    // Detail
    detail: {
      backToList: 'Back to history',
      tabs: {
        replay: 'Execution replay',
        content: 'Change content',
        orchestration: 'Delivery orchestration',
        timeline: 'Progress timeline',
      },
      batchesTitle: 'Batch status',
      targetsTitle: 'Per-server status',
      columns: {
        serverId: 'Server ID',
        batch: 'Batch',
        status: 'Status',
        rollback: 'Rollback',
      },
      rollbackStatus: {
        pending: 'Pending rollback',
        running: 'Rolling back',
        rolled_back: 'Rolled back',
        failed: 'Rollback failed',
        none: '-',
      },
    },
  },
  // "Docs" entry button on every delivery page header
  // Doc URLs live in features/delivery/doc-help.tsx; anchors match the explicit heading ids in the docs
  help: {
    docButton: 'Docs',
  },
  // Read-only config history when config delivery is disabled (FR-285)
  configHistory: {
    pageDesc:
      'Config delivery is disabled. This page keeps history read-only: browse config files, version chains, and who changed what — no create, publish, or rollback.',
    needNamespace: 'Pick a namespace in the header to browse its config history.',
    empty: 'No config history is retained for this namespace.',
    pickFile: 'Pick a config file on the left to see its scope layers and version chain.',
  },
  // Empty-state guides for three pages (/assets /configs /changes/history): always offer a next step
  // Added as one block so it never intersects the per-page sections other agents edit
  guides: {
    // /assets: the namespace has no agent-reported inventory yet
    assets: {
      title: 'No file inventory in this namespace yet',
      desc: 'Inventories are scanned and reported by the Beacon agent on each server, then show up here. To push files right away, start a file delivery in Change orders.',
      cta: 'Go to Change orders',
      refresh: 'Refresh',
    },
    // /configs: no config files at all
    configs: {
      title: 'No config files yet',
      desc: 'Config files keep their versions here and stack scope by scope. Edits do not go live by themselves — publish them through a Change order.',
      cta: 'Create the first config file',
    },
    // /changes/history: nothing archived yet
    history: {
      title: 'No history yet',
      desc: 'Change orders are archived here once they finish, roll back or get cancelled, so you can trace who changed what and when. Start your first one.',
      cta: 'Go to Change orders',
    },
  },
  // One plain-language tip per tricky area (each explains a single easily-misread idea)
  tips: {
    assetsListSource: 'Inventory comes from the last agent report, not live scanning; if it looks stale, select servers and rescan',
    assetsScanHint: 'One row per server; "Truncated" means too many files, so only part was reported',
    configsListLayers: 'One file per row; the effective config is what you get after every scope is merged',
    configsVersionsEffect: 'Rollback only saves a new version — nothing changes online until a Change order publishes it',
    historyStatusScope: 'Completed = every batch went live; Rolled back = the whole order was reverted',
  },
  // /approvals 汇总全部待审批申请，是唯一审批入口，不继承页眉观测筛选。
  approvals: {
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
      disabled: 'Change order lookup is not enabled.',
      gate: 'Feature status',
      name: 'Name',
      lifecycle: 'Lifecycle',
      placement: 'Placement',
      connection: 'Connection',
      draining: 'Draining',
      notDraining: 'Not draining',
      sampledAt: 'Sampled at',
      updatedAt: 'Updated at',
      batches: 'Batches',
      items: 'Change items',
      targets: 'Total targets',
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
      openChangeOrder: 'Open change order {{order}}',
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
