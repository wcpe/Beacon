// 审批中心（/approvals）：汇总所有范围待审批申请的全局收件箱与详情主从视图。
// 本页是唯一审批入口，不继承页眉环境 / 命名空间筛选；保留申请自身的命名空间信息供辨识。
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { AlertTriangle, ChevronDown, ChevronRight, ClipboardCheck, Clock3, ShieldAlert, SlidersHorizontal } from 'lucide-react'
import {
  Badge,
  Button,
  Combobox,
  Input,
  PageHeader,
} from '@beacon/ui'

import type { ApprovalRequest, ApprovalStatus } from '@beacon/contracts'

import {
  approveApproval,
  fetchApprovalDetail,
  fetchApprovals,
  rejectApproval,
  withdrawApproval,
  type ApprovalListQuery,
} from '../api/approvals'
import ConfirmDialog from './changes/confirm-dialog'
import DocHelp from '../features/delivery/doc-help'
import MasterDetail from '../features/shared/master-detail'
import ListCard from '../features/shared/list-card'
import Pager from '../features/observability/pager'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { delivery as zhDelivery } from '../i18n/delivery'
import { delivery as enDelivery } from '../i18n/en/delivery'

const PAGE_SIZE = 20
const statuses: (ApprovalStatus | 'all')[] = [
  'all',
  'pending',
  'executing',
  'succeeded',
  'failed',
  'rejected',
  'withdrawn',
  'expired',
]

// 风险级别 / 申请主体的「不筛选」在筛选状态里存空串，控件边界用 'all' 哨兵显示「全部」并映射回空串。
const SELECT_ALL = 'all'
const riskLevels: ApprovalRequest['riskLevel'][] = ['low', 'medium', 'high', 'critical']
const requesterTypes: ApprovalRequest['requesterType'][] = ['human', 'api_key', 'mcp', 'system']

type ApprovalAction = 'approve' | 'reject' | 'withdraw'

// 状态 / 风险 / 主体一律「值 → i18n key」翻译；未知值回退原串，避免把 key 渲进界面。
function statusLabel(t: TFunction, status: ApprovalStatus): string {
  return t(`delivery.approvals.status.${status}`, { defaultValue: status })
}

// 时间线条目类型：requested / approved 有专属文案，其余条目类型本身就是申请状态。
function timelineTypeLabel(t: TFunction, type: string): string {
  if (type === 'requested' || type === 'approved') {
    return t(`delivery.approvals.timeline.${type}`, { defaultValue: type })
  }
  return statusLabel(t, type as ApprovalStatus)
}

function riskLabel(t: TFunction, risk: ApprovalRequest['riskLevel']): string {
  return t(`delivery.approvals.risk.${risk}`, { defaultValue: risk })
}

// 风险徽标：语序由两侧译文决定（中文「高风险」/ 英文「High risk」）
function riskBadgeLabel(t: TFunction, risk: ApprovalRequest['riskLevel']): string {
  return t('delivery.approvals.riskBadge', { risk: riskLabel(t, risk) })
}

function principalLabel(t: TFunction, type: ApprovalRequest['requesterType']): string {
  return t(`delivery.approvals.principal.${type}`, { defaultValue: type })
}

/**
 * 操作名：把服务端 authz `Operation.Kind` 翻成人类可读文案。
 *
 * ## 为什么不能直接显示 safeSummary
 *
 * `safe_summary` / `impact_summary` 是**提审时刻写库的纯文本**，服务端只做
 * `kind + " " + resource + "/" + resourceId` 拼接（见 approval_service.go 的
 * safeSummary），不含任何文案。历史申请已经落库、改不回去，所以未翻译时
 * 界面上就会出现 `identity.allow_reapply agent-identity/7d16b419-...`。
 *
 * ## 为什么按 operationKind 而不是 safeSummary 前缀匹配
 *
 * 后端同时投影了 `operationKind` / `resourceType` / `resourceId` 三个结构化字段，
 * 直接按键查表即可；拿文本前缀去猜会在资源名含空格时误判。
 * 键未收录时回落到服务端原文（而不是报错），保证新操作上线后界面不空白。
 */
function operationLabel(t: TFunction, operationKind: string): string | null {
  if (!operationKind) return null
  const key = `delivery.approvals.operations.${operationKind}`
  const label = t(key, { defaultValue: '' })
  return label === '' ? null : label
}

/**
 * 摘要展示：只在服务端走「回落」时替换成翻译文案，其余情况原样展示。
 *
 * ## 为什么不能无条件替换
 *
 * `safe_summary` 有两种来源：业务侧写入的人类可读摘要（如「提审变更单 #5002：
 * 经济系统配置调优」），以及后端在没给摘要时的回落 —— `kind + " " + resource/id`
 * （approval_service.go 的 safeSummary）。前者信息量更大，绝不能丢；后者才是
 * 该翻译成人类语言的原始 key。
 *
 * ## 回落的识别口径
 *
 * 按后端同一规则重建回落串再比对：`<kind> <resourceType>/<resourceId>`，
 * 资源为空时只有 `<kind>`。相等即说明服务端当年就是拼出来的，不是人写的。
 * 不用「是否包含 kind」判断：人类摘要完全可能合法地提到 `identity.allow_reapply`。
 */
function isKindFallback(row: ApprovalRequest): boolean {
  if (!row.operationKind) return false
  const resource =
    row.resourceType === '' && row.resourceId === ''
      ? ''
      : `${row.resourceType}/${row.resourceId}`
  const fallback = resource === '' ? row.operationKind : `${row.operationKind} ${resource}`
  return row.safeSummary === fallback
}

function summaryLabel(t: TFunction, row: ApprovalRequest): string {
  if (!isKindFallback(row)) return row.safeSummary
  const label = operationLabel(t, row.operationKind)
  // 字典没收录（新操作上线）时保持原样，而不是把界面变成空白
  if (label === null) return row.safeSummary
  const resource =
    row.resourceType === '' && row.resourceId === ''
      ? ''
      : `${row.resourceType}/${row.resourceId}`
  return resource === '' ? label : `${label} ${resource}`
}

/**
 * 影响摘要：后端 `approvalImpactSummary` 在申请方没写影响说明时**直接回落成
 * safeSummary**（同样含原始 operation kind 串）。两个字段相等即说明走了回落，
 * 此时改用翻译后的摘要；否则保留申请人写的影响说明原文。
 *
 * 用「相等」而不是「是否含 kind」判断：影响说明是自由文本，可能合法地提到
 * `identity.allow_reapply` 这类字样，按内容猜会误改用户原话。
 */
function impactLabel(t: TFunction, row: ApprovalRequest): string | undefined {
  if (row.impactSummary === undefined) return undefined
  // 仅当服务端把影响摘要回落成同一条原始 key 串时才改写；申请人写的影响说明原样保留
  if (row.impactSummary === row.safeSummary && isKindFallback(row)) return summaryLabel(t, row)
  return row.impactSummary
}

function formatTime(value?: string | null): string {
  if (!value) return '—'
  return new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' }).format(new Date(value))
}

/**
 * 相对时间（列表扫读用；绝对时间放 title 悬浮查看）。
 * 手写分档而不用 Intl.RelativeTimeFormat：输出要跟随 i18n 字典语言而不是浏览器语言。
 */
function formatRelativeTime(t: TFunction, value?: string | null): string {
  if (!value) return '—'
  const ms = Date.parse(value)
  if (Number.isNaN(ms)) return '—'
  const diffMin = Math.round((Date.now() - ms) / 60000)
  if (diffMin < 1) return t('delivery.approvals.timeAgo.justNow')
  if (diffMin < 60) return t('delivery.approvals.timeAgo.minutes', { count: diffMin })
  const diffHour = Math.round(diffMin / 60)
  if (diffHour < 24) return t('delivery.approvals.timeAgo.hours', { count: diffHour })
  return t('delivery.approvals.timeAgo.days', { count: Math.round(diffHour / 24) })
}

/** 距过期的倒计时文案；已过期返回 null（由「已过期」徽标表达，不再重复倒计时） */
function formatExpiryCountdown(t: TFunction, expiresAt: string | null): string | null {
  if (expiresAt === null) return null
  const ms = Date.parse(expiresAt)
  if (Number.isNaN(ms)) return null
  const diffMs = ms - Date.now()
  if (diffMs <= 0) return null
  const diffMin = Math.round(diffMs / 60000)
  if (diffMin < 60) return t('delivery.approvals.timeUntil.minutes', { count: Math.max(1, diffMin) })
  const diffHour = Math.round(diffMin / 60)
  if (diffHour < 24) return t('delivery.approvals.timeUntil.hours', { count: diffHour })
  return t('delivery.approvals.timeUntil.days', { count: Math.round(diffHour / 24) })
}

/**
 * 申请是否已过期：服务端把 pending 迁移为 expired 是异步动作，
 * 在迁移完成前列表若只看 status 会把失效申请当成可审批项——以本地时钟即时判定为准。
 */
function isApprovalExpired(row: ApprovalRequest): boolean {
  return row.expiresAt !== null && Date.parse(row.expiresAt) <= Date.now()
}

/**
 * 风险徽标的语义色变体：critical/high 用实心语义色成为扫读锚点，
 * medium/low 回落描边——清一色灰徽章等于没有风险信息。
 */
function riskBadgeVariant(risk: ApprovalRequest['riskLevel']): 'crit' | 'warn' | 'outline' {
  if (risk === 'critical') return 'crit'
  if (risk === 'high') return 'warn'
  return 'outline'
}

/** MCP / API 密钥主体 id 是长随机串，截断展示，完整值放 title */
function compactId(id: string): string {
  return id.length > 12 ? `${id.slice(0, 8)}…` : id
}

function toIso(value: string): string | undefined {
  return value === '' ? undefined : new Date(value).toISOString()
}

interface Filters {
  status: ApprovalStatus | 'all'
  operationKey: string
  riskLevel: string
  requesterType: string
  requesterId: string
  keyword: string
  createdFrom: string
  createdTo: string
  expiresFrom: string
  expiresTo: string
}

const initialFilters: Filters = {
  status: 'pending',
  operationKey: '',
  riskLevel: '',
  requesterType: '',
  requesterId: '',
  keyword: '',
  createdFrom: '',
  createdTo: '',
  expiresFrom: '',
  expiresTo: '',
}

function isDefaultPendingFilter(filters: Filters): boolean {
  return (
    filters.status === 'pending' &&
    filters.operationKey === '' &&
    filters.riskLevel === '' &&
    filters.requesterType === '' &&
    filters.requesterId === '' &&
    filters.keyword === '' &&
    filters.createdFrom === '' &&
    filters.createdTo === '' &&
    filters.expiresFrom === '' &&
    filters.expiresTo === ''
  )
}


// 搜索别名：列表把后端回落摘要翻成中文/英文，数据库里却仍是 kind 原文。
// 用户复制可见译名搜索时，这里把“译名”或“译名 + 资源”前缀换回 kind，
// 其余自由文本保持原样；不做服务端翻译表反查，避免后端耦合前端语言。
const operationSearchAliases = Object.entries({
  ...zhDelivery.approvals.operations,
  ...enDelivery.approvals.operations,
}).flatMap(([kind]) => {
  const labels = new Set<string>([
    zhDelivery.approvals.operations[kind as keyof typeof zhDelivery.approvals.operations],
    enDelivery.approvals.operations[kind as keyof typeof enDelivery.approvals.operations],
  ])
  return [...labels].filter(Boolean).map((label) => ({ kind, label }))
}).sort((left, right) => right.label.length - left.label.length)

function approvalSearchFromKeyword(keyword: string): { keyword?: string; operationKey?: string } {
  const trimmed = keyword.trim()
  if (trimmed === '') return { keyword }
  for (const alias of operationSearchAliases) {
    if (trimmed === alias.label) return { operationKey: alias.kind }
    if (trimmed.startsWith(`${alias.label} `)) {
      return { operationKey: alias.kind, keyword: trimmed.slice(alias.label.length).trim() || undefined }
    }
  }
  return { keyword }
}

// 审批列表始终跨命名空间查询；这里只保留审批中心自己的筛选和分页参数。
function queryFromFilters(filters: Filters, page: number): ApprovalListQuery {
  const search = filters.keyword ? approvalSearchFromKeyword(filters.keyword) : {}
  // 高级领域与搜索词解析出的领域冲突时，不能把搜索词静默丢掉：
  // 保留原词做关键字过滤，两个条件按交集收敛（通常会为空），而不是返回无关审批。
  const keyword =
    filters.operationKey !== '' && search.operationKey !== undefined && search.operationKey !== filters.operationKey
      ? filters.keyword
      : search.keyword
  return {
    status: filters.status,
    operationKey: filters.operationKey || search.operationKey,
    riskLevel: filters.riskLevel || undefined,
    requesterType: filters.requesterType || undefined,
    requesterId: filters.requesterId || undefined,
    keyword,
    createdFrom: toIso(filters.createdFrom),
    createdTo: toIso(filters.createdTo),
    expiresFrom: toIso(filters.expiresFrom),
    expiresTo: toIso(filters.expiresTo),
    page,
    pageSize: PAGE_SIZE,
  }
}

interface ApprovalFiltersProps {
  filters: Filters
  onChange: (next: Partial<Filters>) => void
  onReset: () => void
  countLabel: string
}

function ApprovalFilters({ filters, onChange, onReset, countLabel }: ApprovalFiltersProps) {
  const { t } = useTranslation()
  // 高级筛选默认收起：审批日常只需「状态 + 关键字」，其余字段（领域/风险/主体/时间窗）
  // 属于排查场景。收起后筛选区从约 380px 压到 56px，把纵向空间还给列表。
  const [advancedOpen, setAdvancedOpen] = useState(false)
  // 高级区里是否有已生效的条件：有则即使收起也要给出可视提示，避免"隐藏着却仍在过滤"
  const advancedActive =
    filters.operationKey !== '' ||
    filters.riskLevel !== '' ||
    filters.requesterType !== '' ||
    filters.requesterId !== '' ||
    filters.createdFrom !== '' ||
    filters.createdTo !== '' ||
    filters.expiresFrom !== '' ||
    filters.expiresTo !== ''

  // 命名空间信息只用于申请上下文辨识，不参与本页筛选。
  return (
    // 筛选表单作为列表卡的工具栏，与其他交付列表共享卡面、滚动区与分页布局。
    <div className="grid gap-2.5">
      {/* 常显行：状态 / 关键字 / 高级开关 / 重置，所有控件单行横排 */}
      <div className="flex flex-wrap items-center gap-2">
        <Combobox
          id="approval-status"
          className="w-36"
          aria-label={t('delivery.approvals.filters.status')}
          value={filters.status}
          onChange={(value) => {
            onChange({ status: value as Filters['status'] })
          }}
          options={statuses.map((status) => ({
            value: status,
            label:
              status === 'all'
                ? t('delivery.approvals.filters.statusAll')
                : statusLabel(t, status),
          }))}
          allowCustom={false}
          emptyText={t('common.combobox.noMatch')}
        />
        <Input
          id="approval-keyword"
          aria-label={t('delivery.approvals.filters.keyword')}
          placeholder={t('delivery.approvals.filters.keywordPlaceholder')}
          value={filters.keyword}
          onChange={(event) => {
            onChange({ keyword: event.target.value })
          }}
          className="w-56"
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-9"
          aria-expanded={advancedOpen}
          onClick={() => {
            setAdvancedOpen((prev) => !prev)
          }}
        >
          <SlidersHorizontal className="size-3.5" aria-hidden />
          {t('delivery.approvals.filters.advanced')}
          {advancedActive && !advancedOpen ? (
            <span className="size-1.5 rounded-full bg-brand" aria-hidden />
          ) : null}
          <ChevronDown
            className={[
              'size-3.5 transition-transform duration-200',
              advancedOpen ? 'rotate-180' : 'rotate-0',
            ].join(' ')}
            aria-hidden
          />
        </Button>
        <span className="tnum ml-auto text-xs text-ink-3">{countLabel}</span>
        <Button type="button" variant="ghost" size="sm" className="h-9" onClick={onReset}>
          {t('observability.common.filterReset')}
        </Button>
      </div>

      {/* 高级筛选：字段用占位符代替竖排 Label，网格自适应 */}
      {advancedOpen && (
        <div className="grid gap-2 border-t border-border pt-3 sm:grid-cols-2 xl:grid-cols-4">
          <Input
            id="approval-operation"
            aria-label={t('delivery.approvals.filters.operation')}
            placeholder={t('delivery.approvals.filters.operationPlaceholder')}
            value={filters.operationKey}
            onChange={(event) => {
              onChange({ operationKey: event.target.value })
            }}
            className="h-9"
          />
          <Combobox
            id="approval-risk"
            className="w-full"
            aria-label={t('delivery.approvals.filters.risk')}
            value={filters.riskLevel === '' ? SELECT_ALL : filters.riskLevel}
            onChange={(value) => {
              onChange({ riskLevel: value === SELECT_ALL ? '' : value })
            }}
            options={[
              { value: SELECT_ALL, label: t('delivery.approvals.filters.riskAll') },
              ...riskLevels.map((risk) => ({ value: risk, label: riskLabel(t, risk) })),
            ]}
            allowCustom={false}
            emptyText={t('common.combobox.noMatch')}
          />
          <Combobox
            id="approval-requester-type"
            className="w-full"
            aria-label={t('delivery.approvals.filters.requesterType')}
            value={filters.requesterType === '' ? SELECT_ALL : filters.requesterType}
            onChange={(value) => {
              onChange({ requesterType: value === SELECT_ALL ? '' : value })
            }}
            options={[
              { value: SELECT_ALL, label: t('delivery.approvals.filters.requesterTypeAll') },
              ...requesterTypes.map((type) => ({ value: type, label: principalLabel(t, type) })),
            ]}
            allowCustom={false}
            emptyText={t('common.combobox.noMatch')}
          />
          <Input
            id="approval-requester"
            aria-label={t('delivery.approvals.filters.requester')}
            placeholder={t('delivery.approvals.filters.requesterPlaceholder')}
            value={filters.requesterId}
            onChange={(event) => {
              onChange({ requesterId: event.target.value })
            }}
            className="h-9"
          />
          <Input
            id="approval-created-from"
            aria-label={t('delivery.approvals.filters.createdFrom')}
            type="datetime-local"
            value={filters.createdFrom}
            onChange={(event) => {
              onChange({ createdFrom: event.target.value })
            }}
            className="h-9"
          />
          <Input
            id="approval-created-to"
            aria-label={t('delivery.approvals.filters.createdTo')}
            type="datetime-local"
            value={filters.createdTo}
            onChange={(event) => {
              onChange({ createdTo: event.target.value })
            }}
            className="h-9"
          />
          <Input
            id="approval-expires-from"
            aria-label={t('delivery.approvals.filters.expiresFrom')}
            type="datetime-local"
            value={filters.expiresFrom}
            onChange={(event) => {
              onChange({ expiresFrom: event.target.value })
            }}
            className="h-9"
          />
          <Input
            id="approval-expires-to"
            aria-label={t('delivery.approvals.filters.expiresTo')}
            type="datetime-local"
            value={filters.expiresTo}
            onChange={(event) => {
              onChange({ expiresTo: event.target.value })
            }}
            className="h-9"
          />
        </div>
      )}
    </div>
  )
}

interface ApprovalRowProps {
  row: ApprovalRequest
  selected: boolean
  onOpen: () => void
}

/** 审批列表列宽（表头与行共用，保证列对齐）：
 *  编号 / 摘要 / 领域 / 申请主体 / 状态 / 创建时间 / 行尾箭头 */
/** 审批列表列宽（表头与行共用，保证列对齐）：
 *  摘要(含编号) / 领域 / 申请主体 / 状态 / 过期 / 创建 / 行尾箭头。
 *  申请编号并入摘要列：编号本身无决策价值，独占一列只会稀释注意力。 */
const APPROVAL_GRID = 'md:grid-cols-[minmax(0,1.9fr)_minmax(0,0.9fr)_7.5rem_4.5rem_5rem_5rem_1.25rem]'

function ApprovalTableHead() {
  const { t } = useTranslation()
  return (
    <div
      // 与 @beacon/ui 的 TableHead 保持同一套视觉参数：底色 surface-2/70、行高 h-9、
      // 水平内边距 px-2.5、字号 11px + semibold + 字距。此前这里是 bg-surface-2（不透明）
      // 加 px-3/py-2/font-medium，所以和其余页面的 DataTable 表头一眼就能看出不同。
      className={[
        'sticky top-0 z-10 hidden h-9 items-center gap-3 border-b border-border bg-surface-2/70 px-2.5 text-[11px] font-semibold tracking-[0.02em] whitespace-nowrap text-ink-4 md:grid',
        APPROVAL_GRID,
      ].join(' ')}
    >
      <span>{t('delivery.approvals.columns.summary')}</span>
      <span>{t('delivery.approvals.columns.domain')}</span>
      <span>{t('delivery.approvals.columns.requester')}</span>
      <span>{t('delivery.approvals.columns.status')}</span>
      <span>{t('delivery.approvals.columns.expiresAt')}</span>
      <span>{t('delivery.approvals.columns.createdAt')}</span>
      <span aria-hidden />
    </div>
  )
}

function ApprovalRow({ row, selected, onOpen }: ApprovalRowProps) {
  const { t } = useTranslation()
  const expired = isApprovalExpired(row)
  const expiryText = formatExpiryCountdown(t, row.expiresAt)
  const namespace =
    row.namespaceId === null || row.namespaceId === undefined
      ? t('delivery.approvals.list.namespaceGlobal')
      : t('delivery.approvals.list.namespaceRef', { id: String(row.namespaceId) })
  return (
    <Button
      type="button"
      variant="ghost"
      className={[
        // 单行等高表格行：列对齐、点击区整行。过期行整行降透明度，
        // 扫读时直接跳过——失效申请不是待办。
        'grid h-auto w-full justify-start gap-1 whitespace-normal rounded-none border-b border-border px-2.5 py-2 text-left font-normal hover:bg-surface-2',
        'md:items-center md:gap-3',
        APPROVAL_GRID,
        selected ? 'bg-brand-50 hover:bg-brand-50' : '',
        expired && row.status === 'pending' ? 'opacity-55' : '',
      ].join(' ')}
      onClick={onOpen}
      aria-current={selected ? 'true' : undefined}
    >
      {/* 摘要列（双行）：第一行是人类摘要 + 风险锚点徽章；第二行是机器编号，
          小字降灰——它只是审计关联键，不是扫读焦点。 */}
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-sm font-medium text-ink-1" title={summaryLabel(t, row)}>
            {summaryLabel(t, row)}
          </span>
          <Badge variant={riskBadgeVariant(row.riskLevel)} className="shrink-0 text-[10px]">
            {riskBadgeLabel(t, row.riskLevel)}
          </Badge>
        </span>
        <span className="truncate font-mono text-[10px] text-ink-4" title={`${row.requestId} · ${namespace}`}>
          {row.requestId} · {namespace}
        </span>
      </span>
      <span className="flex min-w-0 items-center">
        {/* 领域列显示操作名而非 operationKey：后者是内部标识（identity.allow_reapply），
            直接呈现等于把 i18n key 露给用户；未收录时回落 key 保证可辨识。 */}
        <span className="truncate text-xs text-ink-2" title={row.operationKey}>
          {operationLabel(t, row.operationKind) ?? row.operationKey}
        </span>
      </span>
      {/* 申请主体：类型短标签 + 截断 id；长随机 id 完整值放 title，不占扫读宽度 */}
      <span className="flex min-w-0 items-baseline gap-1 text-xs text-ink-2">
        <span className="shrink-0">{principalLabel(t, row.requesterType)} ·</span>
        <span className="truncate font-mono text-[11px] text-ink-3" title={row.requesterId}>
          {compactId(row.requesterId)}
        </span>
      </span>
      {/* 状态列：已过期的 pending 是最需要视觉区分的——它根本不是待办，
          用 crit 徽章顶替 pending 描边徽章，避免审批人在失效申请上浪费时间 */}
      <span>
        {expired && row.status === 'pending' ? (
          <Badge variant="crit" className="text-[10px]">
            {statusLabel(t, 'expired')}
          </Badge>
        ) : (
          <Badge variant="outline" className="text-[10px]">
            {statusLabel(t, row.status)}
          </Badge>
        )}
      </span>
      {/* 过期列：倒计时文案（绝对时间放 title）；已过期的行这里留空——状态列已表达 */}
      <span className="text-[11px] text-ink-4" title={row.expiresAt === null ? undefined : formatTime(row.expiresAt)}>
        {expiryText ?? '—'}
      </span>
      <span className="text-[11px] text-ink-4" title={formatTime(row.createdAt)}>
        {formatRelativeTime(t, row.createdAt)}
      </span>
      <span className="hidden items-center justify-end text-ink-4 md:flex" aria-hidden>
        <ChevronRight className="size-3.5" />
      </span>
      {/* 申请理由：第二行整行次要说明，两行截断——单行 truncate 会把理由后半截掉，
          而理由恰恰是「为什么要批」的决策依据 */}
      {row.requestReason ? (
        <span className="col-span-full line-clamp-2 text-xs leading-5 text-ink-3" title={row.requestReason}>
          {row.requestReason}
        </span>
      ) : null}
    </Button>
  )
}

function DetailSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-2 border-b border-border pb-3">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-ink-3">{title}</h3>
      {children}
    </section>
  )
}

interface ApprovalDetailProps {
  detail: ApprovalRequest
  onAction: (action: ApprovalAction) => void
  actionPending: boolean
}

function ApprovalDetail({ detail, onAction, actionPending }: ApprovalDetailProps) {
  const { t } = useTranslation()
  const evidenceStatus = detail.evidenceStatus ?? 'available'
  const driftStatus = detail.driftStatus ?? 'none'
  const isPending = detail.status === 'pending'
  const expired = isApprovalExpired(detail)
  const canApprove =
    detail.canApprove === true &&
    driftStatus === 'none' &&
    evidenceStatus === 'available' &&
    !expired
  const blockedReason =
    driftStatus === 'detected'
      ? t('delivery.approvals.detail.blocked.drift')
      : evidenceStatus !== 'available'
        ? t('delivery.approvals.detail.blocked.evidence')
        : expired
          ? t('delivery.approvals.detail.blocked.expired')
          : null

  // 风险与影响三段文案：过滤空串、去重、剔除与头部摘要同文的行——
  // 服务端快照回落（kind + 资源路径）与摘要逐字相同，重复铺三遍等于没有信息。
  const summary = summaryLabel(t, detail)
  const riskLines = [detail.riskSummary, impactLabel(t, detail), detail.securitySummary]
    .filter((line): line is string => typeof line === 'string' && line !== '')
    .filter((line, index, all) => line !== summary && all.indexOf(line) === index)

  const snapshotLines = detail.frozenPayloadSummary ?? []
  const factLines = detail.currentFactsSummary ?? []
  const diffLines = detail.currentDiff ?? []
  const evidenceUnavailable = evidenceStatus !== 'available'

  return (
    <div className="flex min-h-full flex-col gap-4">
      {/* 头部三行分三层：摘要是唯一大标题（抽屉标题只放操作名，不再重复全文）；
          徽章行承载状态与风险锚点；编号/哈希/过期时间合并为一行机器元信息。 */}
      <div className="grid gap-1.5">
        <div className="text-sm font-semibold leading-5 text-ink-1">{summary}</div>
        <div className="flex flex-wrap gap-2">
          <Badge variant={riskBadgeVariant(detail.riskLevel)}>{riskBadgeLabel(t, detail.riskLevel)}</Badge>
          {expired && isPending ? (
            <Badge variant="crit">{statusLabel(t, 'expired')}</Badge>
          ) : (
            <Badge variant="outline">{statusLabel(t, detail.status)}</Badge>
          )}
        </div>
        <div className="truncate font-mono text-[10px] text-ink-4" title={`${detail.requestId} · ${detail.frozenPayloadSha256}`}>
          {detail.requestId}
          {detail.expiresAt !== null ? ` · ${t('delivery.approvals.detail.expiresAt', { time: formatTime(detail.expiresAt) })}` : ''}
        </div>
      </div>
      {/* 过期横幅：失效申请的「已过期」是比快照内容更重要的第一信息，
          放最顶部而不是埋在按钮上方的一行小字里 */}
      {expired && isPending ? (
        <p className="flex items-start gap-2 rounded-md border border-crit-bd bg-crit-bg px-2.5 py-2 text-sm text-crit">
          <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {t('delivery.approvals.detail.expiredBanner')}
        </p>
      ) : null}
      {riskLines.length > 0 ? (
        <DetailSection title={t('delivery.approvals.detail.sections.riskImpact')}>
          {riskLines.map((line) => (
            <p className="text-sm text-ink-2" key={line}>{line}</p>
          ))}
        </DetailSection>
      ) : null}
      {snapshotLines.length > 0 ? (
        <DetailSection title={t('delivery.approvals.detail.sections.snapshot')}>
          <dl className="grid gap-1 text-sm">
            {snapshotLines.map((line) => (
              <div className="grid grid-cols-[7rem_1fr] gap-2" key={line.label}>
                <dt className="text-ink-3">{line.label}</dt>
                <dd className="break-all text-ink-1">{line.value}</dd>
              </div>
            ))}
          </dl>
        </DetailSection>
      ) : null}
      {/* 实时证据不可用时合并为一个说明性空态：空标题区块比「暂无数据」更误导，
          审批人会以为是数据丢了而不是该操作类型不提供实时事实 */}
      {evidenceUnavailable ? (
        <DetailSection title={t('delivery.approvals.detail.sections.currentFacts')}>
          <p className="rounded-md bg-muted px-2.5 py-2 text-xs leading-5 text-ink-3">
            {t('delivery.approvals.detail.evidenceUnavailable')}
          </p>
        </DetailSection>
      ) : (
        <>
          {factLines.length > 0 ? (
            <DetailSection title={t('delivery.approvals.detail.sections.currentFacts')}>
              <dl className="grid gap-1 text-sm">
                {factLines.map((line) => (
                  <div className="grid grid-cols-[7rem_1fr] gap-2" key={line.label}>
                    <dt className="text-ink-3">{line.label}</dt>
                    <dd className="break-all text-ink-1">{line.value}</dd>
                  </div>
                ))}
              </dl>
            </DetailSection>
          ) : null}
          {diffLines.length > 0 ? (
            <DetailSection title={t('delivery.approvals.detail.sections.diff')}>
              <div className="grid gap-2 text-sm">
                {diffLines.map((line) => (
                  <div
                    className={[
                      'grid grid-cols-[7rem_1fr_1fr] gap-2 rounded-md px-2 py-1',
                      line.changed ? 'bg-destructive/10 text-destructive' : 'bg-muted/50',
                    ].join(' ')}
                    key={line.label}
                  >
                    <span>{line.label}</span>
                    <span className="break-all">{line.snapshot}</span>
                    <span className="break-all">{line.current}</span>
                  </div>
                ))}
              </div>
            </DetailSection>
          ) : null}
        </>
      )}
      <DetailSection title={t('delivery.approvals.detail.sections.timeline')}>
        <ol className="grid gap-2 text-sm">
          {(detail.timeline ?? []).map((item, index) => (
            <li className="grid grid-cols-[auto_1fr] gap-2" key={`${item.at}-${String(index)}`}>
              <Clock3 className="mt-0.5 size-4 text-ink-4" aria-hidden />
              <span>
                <strong>{timelineTypeLabel(t, item.type)}</strong> · {formatTime(item.at)}
                {item.note ? ` · ${item.note}` : ''}
              </span>
            </li>
          ))}
        </ol>
      </DetailSection>
      {detail.resultRef ? (
        <a className="text-sm text-brand underline-offset-2 hover:underline" href={detail.resultRef}>
          {t('delivery.approvals.detail.resultLink')}
        </a>
      ) : null}
      {blockedReason && !(expired && isPending) ? (
        <p className="flex items-start gap-2 rounded-md bg-muted px-2.5 py-2 text-sm text-ink-2">
          <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {blockedReason}
        </p>
      ) : null}
      {isPending && !detail.canApprove && !detail.canReject && !detail.canWithdraw ? (
        <p className="text-sm text-ink-3">{t('delivery.approvals.detail.noActions')}</p>
      ) : null}
      {isPending ? (
        <div data-slot="detail-actions-footer" className="sticky bottom-0 z-10 mt-auto -mx-4 flex flex-wrap gap-2 border-t border-border bg-card/95 px-4 py-3 backdrop-blur">
          {detail.canApprove ? (
            <Button
              type="button"
              disabled={!canApprove || actionPending}
              onClick={() => {
                onAction('approve')
              }}
            >
              {t('delivery.approvals.actions.approve')}
            </Button>
          ) : null}
          {detail.canReject ? (
            <Button
              type="button"
              variant="outline"
              disabled={actionPending}
              onClick={() => {
                onAction('reject')
              }}
            >
              {t('delivery.approvals.actions.reject')}
            </Button>
          ) : null}
          {detail.canWithdraw ? (
            <Button
              type="button"
              variant="ghost"
              disabled={actionPending}
              onClick={() => {
                onAction('withdraw')
              }}
            >
              {t('delivery.approvals.actions.withdraw')}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

function isConflictError(error: unknown): boolean {
  return error instanceof Error && 'status' in error && (error as { status?: number }).status === 409
}

export default function ApprovalsPage() {
  const { t } = useTranslation()
  const { requestId } = useParams<{ requestId: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [filters, setFilters] = useState<Filters>(initialFilters)
  const [page, setPage] = useState(1)
  const [action, setAction] = useState<ApprovalAction | null>(null)
  const listParams = useMemo(
    () => queryFromFilters(filters, page),
    [filters, page],
  )
  const listQuery = useQuery({
    queryKey: ['approvals', 'list', listParams],
    queryFn: () => fetchApprovals(listParams),
  })
  const detailQuery = useQuery({
    queryKey: ['approvals', 'detail', requestId],
    queryFn: () => fetchApprovalDetail(requestId ?? ''),
    enabled: requestId !== undefined,
    refetchInterval: (query) => (query.state.data?.status === 'executing' ? 1000 : false),
  })
  const mutation = useMutation({
    mutationFn: async ({ type, reason }: { type: ApprovalAction; reason: string }) => {
      if (requestId === undefined) {
        throw new Error(t('delivery.approvals.errors.missingRequestId'))
      }
      if (type === 'approve') return approveApproval(requestId)
      if (type === 'reject') return rejectApproval(requestId, reason)
      return withdrawApproval(requestId)
    },
    onSuccess: async () => {
      setAction(null)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
        detailQuery.refetch(),
      ])
    },
    onError: async (error: unknown) => {
      if (isConflictError(error)) {
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
          detailQuery.refetch(),
        ])
      }
    },
  })

  useEffect(() => {
    // 页内筛选变化时回到第 1 页，避免停在已越界的高页码上。
    setPage(1)
  }, [filters])

  const selected = detailQuery.data
  const list = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const actionTitle =
    action === 'approve'
      ? t('delivery.approvals.confirm.approveTitle')
      : action === 'reject'
        ? t('delivery.approvals.confirm.rejectTitle')
        : t('delivery.approvals.confirm.withdrawTitle')
  const actionDescription =
    action === 'approve'
      ? t('delivery.approvals.confirm.approveDesc')
      : action === 'reject'
        ? t('delivery.approvals.confirm.rejectDesc')
        : t('delivery.approvals.confirm.withdrawDesc')

  return (
    <section className="grid gap-4 md:flex md:h-full md:min-h-0 md:flex-col">
      {/* 页面身份标识：标题与说明统一由 PageHeader 承担，文档入口挂在右侧操作区。 */}
      <PageHeader
        icon={<ClipboardCheck />}
        title={t('nav.approvals')}
        description={t('delivery.approvals.pageDesc')}
        actions={<DocHelp topic="approvals" />}
      />
      <MasterDetail
        fill
        master={
          <ListCard
            fill
            toolbar={
              <ApprovalFilters
                filters={filters}
                onChange={(next) => {
                  setFilters((current) => ({ ...current, ...next }))
                }}
                onReset={() => {
                  setFilters(initialFilters)
                }}
                countLabel={
                  listQuery.data
                    ? t('delivery.approvals.list.total', { count: total })
                    : t('delivery.approvals.list.loading')
                }
              />
            }
            footer={
              listQuery.data && total > 0 ? (
                <Pager page={page} pageCount={pageCount} total={total} onPageChange={setPage} />
              ) : undefined
            }
          >
            {listQuery.isLoading ? (
              <div className="grid gap-2 p-4">
                <div className="h-12 animate-pulse rounded bg-muted" />
                <div className="h-12 animate-pulse rounded bg-muted" />
                <div className="h-12 animate-pulse rounded bg-muted" />
              </div>
            ) : listQuery.isError ? (
              <div className="grid gap-2 p-6 text-sm">
                <p className="text-destructive">{t('delivery.approvals.list.loadFailed')}</p>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    void listQuery.refetch()
                  }}
                >
                  {t('delivery.approvals.list.retry')}
                </Button>
              </div>
            ) : list.length === 0 ? (
              <div className="grid justify-items-center gap-4 px-4 py-10 text-center text-sm text-ink-3">
                <AlertTriangle className="mx-auto size-6" aria-hidden />
                <p>
                  {/* 默认 pending 筛选下的全局空态；本页不继承页眉命名空间范围。 */}
                  {isDefaultPendingFilter(filters)
                    ? t('delivery.approvals.list.emptyAll')
                    : t('delivery.approvals.list.emptyFiltered')}
                </p>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setFilters(initialFilters)
                  }}
                >
                  {t('delivery.approvals.list.clearFilters')}
                </Button>
              </div>
            ) : (
              <>
                <ApprovalTableHead />
                {list.map((row) => (
                  <ApprovalRow
                    key={row.requestId}
                    row={row}
                    selected={row.requestId === requestId}
                    onOpen={() => {
                      void navigate(`/approvals/${encodeURIComponent(row.requestId)}`)
                    }}
                  />
                ))}
              </>
            )}
          </ListCard>
        }
        detail={
          requestId === undefined ? null : detailQuery.isLoading ? (
            <div className="grid gap-3">
              <div className="h-5 animate-pulse rounded bg-muted" />
              <div className="h-32 animate-pulse rounded bg-muted" />
            </div>
          ) : detailQuery.isError ? (
            <div className="grid gap-2 text-sm">
              <p className="text-destructive">{t('delivery.approvals.detail.loadFailed')}</p>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  void detailQuery.refetch()
                }}
              >
                {t('delivery.approvals.detail.retry')}
              </Button>
            </div>
          ) : selected ? (
            <ApprovalDetail
              detail={selected}
              onAction={(next) => {
                mutation.reset()
                setAction(next)
              }}
              actionPending={mutation.isPending}
            />
          ) : null
        }
        // 抽屉标题只放操作名：完整摘要在详情头部作为唯一大标题，
        // 两处重复同一段长文本（含资源路径/UUID）会互相稀释。
        detailTitle={
          selected
            ? (operationLabel(t, selected.operationKind) ?? t('delivery.approvals.detail.title'))
            : t('delivery.approvals.detail.title')
        }
        onClose={() => {
          void navigate('/approvals')
        }}
        closeLabel={t('delivery.approvals.detail.close')}
      />
      <ConfirmDialog
        open={action !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) {
            setAction(null)
            mutation.reset()
          }
        }}
        title={actionTitle}
        description={actionDescription}
        confirmLabel={
          action === 'approve'
            ? t('delivery.approvals.actions.approve')
            : action === 'reject'
              ? t('delivery.approvals.actions.reject')
              : t('delivery.approvals.actions.withdraw')
        }
        confirmVariant={action === 'reject' || action === 'withdraw' ? 'destructive' : 'default'}
        requireReason={action === 'reject'}
        pending={mutation.isPending}
        errorText={mutation.isError && mutation.error instanceof Error ? mutation.error.message : null}
        onConfirm={({ reason }) => {
          if (action !== null) {
            mutation.mutate({ type: action, reason })
          }
        }}
      />
    </section>
  )
}
