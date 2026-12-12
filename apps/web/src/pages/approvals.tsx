// 审批中心（/approvals）：汇总所有范围待审批申请的全局收件箱与详情主从视图。
// 本页是唯一审批入口，不继承页眉环境 / 命名空间筛选；保留申请自身的命名空间信息供辨识。
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { AlertTriangle, ChevronDown, ChevronRight, ClipboardCheck, Clock3, ShieldAlert, SlidersHorizontal, X } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { Dialog as DialogPrimitive } from 'radix-ui'
import {
  Badge,
  Button,
  Checkbox,
  Combobox,
  Input,
  PageHeader,
} from '@beacon/ui'

import type { ApprovalRequest, ApprovalStatus } from '@beacon/contracts'

import {
  approveApproval,
  batchRejectApprovals,
  fetchApprovalDetail,
  fetchApprovals,
  rejectApproval,
  withdrawApproval,
  type ApprovalListQuery,
} from '../api/approvals'
import ConfirmDialog from './changes/confirm-dialog'
import DocHelp from '../features/delivery/doc-help'
import ListCard from '../features/shared/list-card'
import Pager from '../features/observability/pager'
import IntentCard, { buildListSummary } from '../features/approvals/intent-card'
import EvidencePanel from '../features/approvals/evidence-panel'
import { useApprovalNames, useListNameResolver, type ApprovalNameResolver } from '../features/approvals/name-resolution'
import { aggregatedDriftCount } from '../features/approvals/evidence'
import { notifyError, notifySuccess } from '../lib/notify'
import { batchBarVariants, batchBarVariantsReduced, heightExpandVariants, heightExpandVariantsReduced, reducedFade, rowExitVariants, rowExitVariantsReduced, scrimVariants, sheetVariants, sheetVariantsReduced, springGentle, springSheet, springSnappy } from '../features/shared/motion-presets'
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

function summaryLabel(t: TFunction, row: ApprovalRequest, resolver?: ApprovalNameResolver): string {
  if (!isKindFallback(row)) return row.safeSummary
  const label = operationLabel(t, row.operationKind)
  // 字典没收录（新操作上线）时保持原样，而不是把界面变成空白
  if (label === null) return row.safeSummary
  // 有名称解析器时走语义化短模板：把 `server/game-1` 这类机器尾巴换成人话；
  // 没有解析器（详情已用意图卡）时保持「操作名 + 资源路径」的旧形态
  if (resolver !== undefined) return buildListSummary(t, resolver, row, label)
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

/**
 * 批准资格（详情口径）：canApprove + 未漂移 + 证据可用 + 未过期。
 * 漂移按前端聚合判定（后端 driftStatus 生产恒 none，只信它等于没拦）。
 */
function approveEligible(row: ApprovalRequest): boolean {
  const drifted = aggregatedDriftCount(row.currentDiff ?? []) > 0 || (row.driftStatus ?? 'none') === 'detected'
  return (
    row.canApprove === true &&
    !drifted &&
    (row.evidenceStatus ?? 'available') === 'available' &&
    !isApprovalExpired(row)
  )
}

/**
 * 列表行内快批的语义边界。
 *
 * 列表投影的 `evidenceStatus` 恒 `unavailable`（列表不带实时证据读取），
 * 于是「行内批准」在过去恒禁用——一块永远点不动的死 UI。现在明确成：
 * 行内**不提供**批准，只保留拒绝（批量清理通道），高风险必须进详情看证据后再批。
 * 该常量保留一处判定，防以后有人把批准按钮加回来却忘记证据前提。
 */
function inlineApproveAllowed(): boolean {
  return false
}

interface ApprovalCardProps {
  row: ApprovalRequest
  resolver: ApprovalNameResolver
  selected: boolean
  checked: boolean
  onToggleChecked: () => void
  onOpen: () => void
  onAction: (action: ApprovalAction) => void
  actionPending: boolean
}

/** 高风险行给左侧 2px 语义色边条；风险徽标之外再给一个扫读锚点（低风险不占视觉）。 */
function riskEdgeClass(risk: ApprovalRequest['riskLevel']): string {
  if (risk === 'critical') return 'border-l-2 border-l-crit'
  if (risk === 'high') return 'border-l-2 border-l-warn'
  return 'border-l-2 border-l-transparent'
}

/**
 * 审批卡片行（列表快速分流用）：
 * 第一行决策区：勾选 + 风险边条/徽标 + 摘要大字 + 状态徽标 + 行内拒绝 + 详情箭头；
 * 第二行：风险原因（高风险）/ 失败原因（failed）红色小字，扫列表即可见；
 * 第三行：申请理由独立两行（决策第一依据）；
 * 第四行：meta 压缩一行小字（操作 · 申请人 · 相对时间 · 过期倒计时 · 命名空间名）——
 * requestId 移出列表（详情底部有），列表行审计价值低于空间成本。
 *
 * 整卡 role="button"：与 zone-tree TreeRow 同一模式——卡片本体可点（鼠标与键盘），
 * 行内嵌套按钮（拒绝/勾选）stopPropagation 后独立生效。
 */
function ApprovalCard({ row, resolver, selected, checked, onToggleChecked, onOpen, onAction, actionPending }: ApprovalCardProps) {
  const { t } = useTranslation()
  const expired = isApprovalExpired(row)
  const isPending = row.status === 'pending'
  const expiryText = formatExpiryCountdown(t, row.expiresAt)
  const namespace =
    row.namespaceId === null || row.namespaceId === undefined
      ? t('delivery.approvals.list.namespaceGlobal')
      : (resolver.namespaceName(row.namespaceId) ??
        t('delivery.approvals.list.namespaceRef', { id: String(row.namespaceId) }))
  // 仅 pending 且服务端判定可拒绝的行允许勾选（批量拒绝通道）；其余行不渲染勾选框，
  // 用占位保持首行缩进对齐，避免勾选框时有时无导致摘要在行间跳动。
  const selectable = isPending && row.canReject === true
  const summary = summaryLabel(t, row, resolver)
  // 行内批准只在高风险需要「进详情看证据」的语义下不放行；低风险也走详情（列表无证据）
  const showInlineApprove = isPending && row.canApprove === true && inlineApproveAllowed()
  const failureSummary = row.status === 'failed' ? (row.failureSummary ?? null) : null
  const metaParts = [
    operationLabel(t, row.operationKind) ?? row.operationKey,
    `${principalLabel(t, row.requesterType)} · ${compactId(row.requesterId)}`,
    formatRelativeTime(t, row.createdAt),
    expiryText !== null ? t('delivery.approvals.list.expiryMeta', { time: expiryText }) : null,
    namespace,
  ].filter((part): part is string => part !== null && part !== '')
  const drifted = aggregatedDriftCount(row.currentDiff ?? []) > 0
  return (
    <div
      role="button"
      tabIndex={0}
      data-slot="approval-card"
      data-risk={row.riskLevel}
      className={[
        'group w-full cursor-pointer border-b border-border px-2.5 py-2 outline-none transition-colors',
        // 按压即时反馈（§1）：行级元素不用 scale（文本会抖动），按下时背景加深一档
        'hover:bg-surface-2 active:bg-surface-3 focus-visible:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring/30 focus-visible:ring-inset',
        riskEdgeClass(row.riskLevel),
        // 过期行整体降透明度：「这条已经不该处理了」先于内容被感知
        expired && isPending ? 'opacity-60' : '',
        selected ? 'bg-brand-50 hover:bg-brand-50 active:bg-brand-100' : '',
      ].join(' ')}
      onClick={onOpen}
      onKeyDown={(event) => {
        // 嵌套按钮 / 勾选框的 Enter / Space 事件会冒泡到卡片本体，
        // 只有焦点真的落在卡片本体上时才把按键当作「打开详情」
        if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
          event.preventDefault()
          onOpen()
        }
      }}
      aria-current={selected ? 'true' : undefined}
    >
      {/* 第一行：勾选 + 风险锚点 + 摘要大字 + 状态徽标 + 行内快操作 + 详情箭头 */}
      <div className="flex items-center gap-2">
        <span className="flex size-4 shrink-0 items-center justify-center">
          {selectable ? (
            <Checkbox
              checked={checked}
              onCheckedChange={() => {
                onToggleChecked()
              }}
              onClick={(event) => {
                event.stopPropagation()
              }}
              aria-label={t('delivery.approvals.batch.selectRow', { id: row.requestId })}
            />
          ) : null}
        </span>
        <Badge variant={riskBadgeVariant(row.riskLevel)} className="shrink-0 text-[10px]">
          {riskBadgeLabel(t, row.riskLevel)}
        </Badge>
        {/* 摘要是唯一视觉焦点：字号 font-medium 级别加粗，其余信息一律小字降灰 */}
        <span className="min-w-0 flex-1 truncate text-sm font-medium text-ink-1" title={summary}>
          {summary}
        </span>
        {drifted ? (
          <Badge variant="destructive" className="shrink-0 text-[10px]">
            {t('delivery.approvals.list.driftBadge')}
          </Badge>
        ) : null}
        {expired && isPending ? (
          <Badge variant="crit" className="shrink-0 text-[10px]">
            {statusLabel(t, 'expired')}
          </Badge>
        ) : (
          <Badge variant="outline" className="shrink-0 text-[10px]">
            {statusLabel(t, row.status)}
          </Badge>
        )}
        {showInlineApprove ? (
          <Button
            type="button"
            size="xs"
            disabled={!approveEligible(row) || actionPending}
            title={t('delivery.approvals.list.approveRequiresDetail')}
            onClick={(event) => {
              event.stopPropagation()
              onAction('approve')
            }}
          >
            {t('delivery.approvals.actions.approve')}
          </Button>
        ) : null}
        {isPending && row.canReject === true ? (
          <Button
            type="button"
            size="xs"
            variant="outline"
            disabled={actionPending}
            onClick={(event) => {
              event.stopPropagation()
              onAction('reject')
            }}
          >
            {t('delivery.approvals.actions.reject')}
          </Button>
        ) : null}
        <ChevronRight className="size-3.5 shrink-0 text-ink-4" aria-hidden />
      </div>
      {/* 失败原因红色小字：失败申请的最关键信息不该只存在于详情时间线里 */}
      {failureSummary !== null ? (
        <p data-slot="approval-card-failure" className="mt-1 line-clamp-1 pl-6 text-[11px] leading-4 text-crit">
          {failureSummary}
        </p>
      ) : null}
      {/* 申请理由独立两行：它是审批人决定批/拒的第一依据，正文色 + sm 字号，
          未填写理由时显空态占位保持行高一致 */}
      <p
        data-slot="approval-card-reason"
        className={[
          'mt-1 line-clamp-2 pl-6 text-sm leading-5',
          row.requestReason ? 'text-ink-2' : 'text-ink-4 italic',
        ].join(' ')}
        title={row.requestReason || undefined}
      >
        {row.requestReason || t('delivery.approvals.list.reasonEmpty')}
      </p>
      {/* meta 压缩一行小字：操作 · 申请人 · 相对时间 · 过期倒计时 · 命名空间；不含 requestId */}
      <div
        data-slot="approval-card-meta"
        className="mt-0.5 flex min-w-0 items-baseline gap-x-1.5 overflow-hidden whitespace-nowrap pl-6 text-[11px] leading-4 text-ink-4"
        title={row.requesterId}
      >
        {metaParts.map((part, index) => (
          <span key={`${part}-${String(index)}`} className="shrink-0">
            {index > 0 ? <span aria-hidden>· </span> : null}
            {part}
          </span>
        ))}
      </div>
    </div>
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
  const resolver = useApprovalNames(detail)
  const evidenceStatus = detail.evidenceStatus ?? 'available'
  const isPending = detail.status === 'pending'
  const expired = isApprovalExpired(detail)
  // 漂移由前端从 currentDiff 聚合：后端 driftStatus 在生产恒 none（死字段），
  // 只信它会让「事实已经变了」的申请照样能批。取或保留对老后端的兼容。
  const driftCount = aggregatedDriftCount(detail.currentDiff ?? [])
  const drifted = driftCount > 0 || (detail.driftStatus ?? 'none') === 'detected'
  const canApprove = detail.canApprove === true && !drifted && evidenceStatus === 'available' && !expired
  const blockedReason = drifted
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

  const timeline = detail.timeline ?? []
  // 时间线默认折叠（下面给出的「最后一条结果」例外）：审批人是来看「现在要批什么」，
  // 流转记录是补充追溯。失败申请的 failureSummary 则在顶部醒目展示，不靠用户展开时间线去找。
  const [timelineOpen, setTimelineOpen] = useState(false)
  const lastTimelineItem = timeline.length > 0 ? timeline[timeline.length - 1] : undefined
  const failed = detail.status === 'failed'
  const failureSummary = detail.failureSummary ?? null

  return (
    <div className="flex min-h-full flex-col gap-4">
      {/* 头部：摘要 + 徽章行。机器元信息（编号/哈希/版本）不再抢占首屏，
          统一挪到详情底部一行等宽小字（见下方的 approval-machine-meta）。 */}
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
      </div>
      {/* 过期横幅：失效申请的「已过期」是比快照内容更重要的第一信息，
          放最顶部而不是埋在按钮上方的一行小字里 */}
      {expired && isPending ? (
        <p className="flex items-start gap-2 rounded-md border border-crit-bd bg-crit-bg px-2.5 py-2 text-sm text-crit">
          <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {t('delivery.approvals.detail.expiredBanner')}
        </p>
      ) : null}
      {/* 执行失败摘要置顶：失败原因埋在时间线的 note 里等于没人看 */}
      {failed && (failureSummary !== null || detail.attempt !== undefined) ? (
        <div
          data-slot="approval-failure-summary"
          className="flex items-start gap-2 rounded-md border border-crit-bd bg-crit-bg px-2.5 py-2 text-sm text-crit"
        >
          <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>
            {failureSummary ?? t('delivery.approvals.detail.failedNoReason')}
            {detail.attempt !== undefined ? (
              <span className="ml-1 text-xs">
                {t('delivery.approvals.detail.attemptCount', { count: detail.attempt })}
              </span>
            ) : null}
          </span>
        </div>
      ) : null}
      {/* 操作意图：一句话 + 参数表（要做什么），与下方证据区（目标现在怎么样）分离但同屏 */}
      <IntentCard row={detail} resolver={resolver} fallbackSentence={summary} />
      {/* 申请理由独立成卡：它是最长最有信息量的自由文本，不截断、不与机器元信息抢位置 */}
      <section data-slot="approval-reason-card" className="grid gap-1 border-b border-border pb-3">
        <div className="flex flex-wrap items-baseline gap-2">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-ink-3">
            {t('delivery.approvals.detail.sections.reason')}
          </h3>
          <span className="text-[11px] text-ink-4">
            {t('delivery.approvals.detail.requestedBy', {
              principal: principalLabel(t, detail.requesterType),
              name: compactId(detail.requesterId),
            })}
            {detail.createdAt !== undefined ? ` · ${formatTime(detail.createdAt)}` : ''}
          </span>
        </div>
        <p
          className={[
            'whitespace-pre-wrap text-sm leading-5',
            detail.requestReason ? 'text-ink-1' : 'text-ink-4 italic',
          ].join(' ')}
        >
          {detail.requestReason || t('delivery.approvals.list.reasonEmpty')}
        </p>
      </section>
      {riskLines.length > 0 ? (
        <DetailSection title={t('delivery.approvals.detail.sections.riskImpact')}>
          {riskLines.map((line) => (
            <p className="text-sm text-ink-2" key={line}>{line}</p>
          ))}
        </DetailSection>
      ) : null}
      {/* 目标状态：快照 / 事实 / 对照合并为单一分区（内部按有无变化分两种形态） */}
      <EvidencePanel detail={detail} resolver={resolver} driftCount={driftCount} drifted={drifted} />
      {/* 流转记录：默认折叠。终态申请折叠时仍露最后一条结果（那一条就是结局），
          pending 申请折叠时只留标题——审批人是来看「现在要批什么」，流转是补充追溯。
          失败申请已在顶部展示 failureSummary，折叠不会丢关键信息。 */}
      {timeline.length > 0 ? (
        <section className="grid gap-2 border-b border-border pb-3">
          <button
            type="button"
            className="flex w-fit cursor-pointer items-center gap-1"
            aria-expanded={timelineOpen}
            aria-label={t('delivery.approvals.detail.sections.timeline')}
            onClick={() => {
              setTimelineOpen((prev) => !prev)
            }}
          >
            <ChevronDown
              className={['size-3.5 text-ink-4 transition-transform duration-200', timelineOpen ? 'rotate-0' : '-rotate-90'].join(' ')}
              aria-hidden
            />
            <h3 className="text-xs font-semibold uppercase tracking-wide text-ink-3">
              {t('delivery.approvals.detail.sections.timeline')}
            </h3>
            <span className="text-[11px] text-ink-4">({timeline.length})</span>
          </button>
          {timelineOpen ? (
            <ol data-slot="approval-timeline" className="grid gap-2 text-sm">
              {timeline.map((item, index) => (
                <li className="grid grid-cols-[auto_1fr] gap-2" key={`${item.at}-${String(index)}`}>
                  <Clock3 className="mt-0.5 size-4 text-ink-4" aria-hidden />
                  <span>
                    <strong>{timelineTypeLabel(t, item.type)}</strong> · {formatTime(item.at)}
                    {item.note ? ` · ${item.note}` : ''}
                  </span>
                </li>
              ))}
            </ol>
          ) : !isPending && lastTimelineItem !== undefined ? (
            // 终态申请折叠态只露最后一条：结局本身就是信息，不必让用户先点一下
            <ol data-slot="approval-timeline" className="grid gap-2 text-sm">
              <li className="grid grid-cols-[auto_1fr] gap-2">
                <Clock3 className="mt-0.5 size-4 text-ink-4" aria-hidden />
                <span>
                  <strong>{timelineTypeLabel(t, lastTimelineItem.type)}</strong> · {formatTime(lastTimelineItem.at)}
                  {lastTimelineItem.note ? ` · ${lastTimelineItem.note}` : ''}
                </span>
              </li>
            </ol>
          ) : null}
        </section>
      ) : null}
      {/* resultRef 不是 URL（形如 `apr-result-<id>` 的不透明引用），当 <a href> 渲染必 404；
          http(s) 才给链接，其余渲染成等宽小字 + 一键复制。 */}
      {detail.resultRef ? <ResultRefBlock resultRef={detail.resultRef} /> : null}
      {blockedReason && !(expired && isPending) ? (
        <p className="flex items-start gap-2 rounded-md bg-muted px-2.5 py-2 text-sm text-ink-2">
          <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {blockedReason}
        </p>
      ) : null}
      {isPending && !detail.canApprove && !detail.canReject && !detail.canWithdraw ? (
        <p className="text-sm text-ink-3">{t('delivery.approvals.detail.noActions')}</p>
      ) : null}
      {/* 机器元信息固定详情最底部：编号 / 哈希 / 版本 / 过期时间合并一行等宽小字，可复制 */}
      <MachineMeta detail={detail} />
      {isPending ? (
        // 吸底操作条：模态框正文滚动区内贴底常驻，负外边距对齐模态内边距，底色跟随模态 popover 表面
        <div data-slot="detail-actions-footer" className="sticky bottom-0 z-10 mt-auto -mx-4 flex flex-wrap gap-2 border-t border-border bg-popover/95 px-4 py-3 backdrop-blur">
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

/**
 * resultRef 渲染：只有「能真正打开」的引用才给链接。
 *
 * 真机的 `resultRef` 是形如 `apr-result-<id>` 的不透明引用，当 `<a href>` 渲染必 404。
 * 判定口径：`http(s)://` 外链与以单斜杠开头的站内路由都可点（mock / 部分领域确实回这种
 * 深链），其余一律渲染成等宽小字 + 复制，绝不做「点了必然 404」的假链接。
 */
function ResultRefBlock({ resultRef }: { resultRef: string }) {
  const { t } = useTranslation()
  const isLink = /^https?:\/\//i.test(resultRef) || /^\/[^/]/.test(resultRef)
  if (isLink) {
    return (
      <a className="text-sm text-brand underline-offset-2 hover:underline" href={resultRef}>
        {t('delivery.approvals.detail.resultLink')}
      </a>
    )
  }
  return (
    <div data-slot="approval-result-ref" className="flex flex-wrap items-center gap-2 text-sm">
      <span className="text-ink-3">{t('delivery.approvals.detail.resultRef')}</span>
      <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-ink-2">{resultRef}</code>
      <CopyButton value={resultRef} />
    </div>
  )
}

/** 一键复制：clipboard 在非安全上下文 / 测试环境可能缺失，缺失时静默不报错。 */
function CopyButton({ value }: { value: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  return (
    <Button
      type="button"
      size="xs"
      variant="ghost"
      onClick={() => {
        const clipboard = navigator.clipboard as unknown as Clipboard | undefined
        if (clipboard === undefined) return
        void clipboard.writeText(value).then(
          () => {
            setCopied(true)
          },
          () => {
            // 复制失败不阻断：用户仍可手动选中文本
          },
        )
      }}
    >
      {copied ? t('delivery.approvals.detail.copied') : t('delivery.approvals.detail.copy')}
    </Button>
  )
}

/** 机器元信息：编号 / 载荷哈希 / 版本 / 过期时间，一行等宽小字，可整行复制。 */
function MachineMeta({ detail }: { detail: ApprovalRequest }) {
  const { t } = useTranslation()
  const parts = [
    detail.requestId,
    t('delivery.approvals.detail.payloadHash', { hash: compactId(detail.frozenPayloadSha256) }),
    t('delivery.approvals.detail.version', { version: String(detail.version) }),
    detail.expiresAt !== null ? t('delivery.approvals.detail.expiresAt', { time: formatTime(detail.expiresAt) }) : null,
  ].filter((part): part is string => part !== null && part !== '')
  const joined = parts.join(' · ')
  return (
    <div data-slot="approval-machine-meta" className="flex flex-wrap items-center gap-2 text-[10px] text-ink-4">
      <span className="break-all font-mono">{joined}</span>
      <CopyButton value={joined} />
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
  const reduceMotion = useReducedMotion()
  // 深链直开（书签 / 刷新 / 通知跳转）时跳过 sheet 入场动画：
  // 页面加载时模态已在路由里，从底部「飞进来」反而违和——already-open 语义直接呈现。
  // 模态一旦关闭过即复位：同会话内再点卡片打开时正常播弹簧。
  const skipEntryAnimRef = useRef(requestId !== undefined)
  useEffect(() => {
    if (requestId === undefined) {
      skipEntryAnimRef.current = false
    }
  }, [requestId])
  const [filters, setFilters] = useState<Filters>(initialFilters)
  const [page, setPage] = useState(1)
  // 行内快操作与详情模态框共用同一套确认流：动作必须携带目标申请编号——
  // 行内按钮的申请不一定是模态框里展开的那一条，不能只按路由 requestId 执行。
  const [action, setAction] = useState<{ type: ApprovalAction; targetId: string } | null>(null)
  // 批量勾选（requestId 集合）：仅 pending 且 canReject 的行可勾选
  const [checkedIds, setCheckedIds] = useState<Set<string>>(new Set())
  const [batchDialogOpen, setBatchDialogOpen] = useState(false)
  // 「时间已过期但仍 pending」兜底分区：默认收起——失效申请不是待办，不该与可审批行混排
  const [expiredOpen, setExpiredOpen] = useState(false)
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
    mutationFn: async ({ type, targetId, reason }: { type: ApprovalAction; targetId: string; reason: string }) => {
      if (type === 'approve') return approveApproval(targetId)
      if (type === 'reject') return rejectApproval(targetId, reason)
      return withdrawApproval(targetId)
    },
    onSuccess: async (_data, variables) => {
      setAction(null)
      // 审批动作完成后关闭详情模态框（仅当动作对象正是模态框展开的申请）：
      // 批准 → 进入执行态由列表徽标呈现；拒绝 / 撤回 → 终态无需继续展示。
      // 失败（含 409 冲突）不走这里，模态框保持打开以便查看刷新后的状态。
      // targetId 类型为 string，与 requestId 相等即隐含 requestId 非空（路由深链打开中）
      if (variables.targetId === requestId) {
        void navigate('/approvals')
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
        // 详情缓存必须失效：动作已改变服务端状态（pending → executing/rejected/withdrawn），
        // 不失效则重新打开该申请会看到陈旧快照。用 invalidate 而非 refetch——
        // 模态框可能刚关闭，禁用态查询 invalidate 只会标记过期、不发请求。
        queryClient.invalidateQueries({ queryKey: ['approvals', 'detail', variables.targetId] }),
      ])
    },
    onError: async (error: unknown) => {
      if (isConflictError(error)) {
        await queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] })
        if (requestId !== undefined) {
          await detailQuery.refetch()
        }
      }
    },
  })
  // 批量拒绝：整批共用一条原因，服务端逐条继续式执行并回传结果矩阵；
  // 成功行移出选择集，失败行保留勾选便于修正后重试，绝不静默吞掉。
  const batchMutation = useMutation({
    mutationFn: ({ requestIds, reason }: { requestIds: string[]; reason: string }) =>
      batchRejectApprovals(requestIds, reason),
    onSuccess: async (data) => {
      setBatchDialogOpen(false)
      const okIds = data.results.filter((item) => item.ok).map((item) => item.requestId)
      const failed = data.results.filter((item) => !item.ok)
      setCheckedIds((prev) => {
        const next = new Set(prev)
        for (const id of okIds) {
          next.delete(id)
        }
        return next
      })
      if (failed.length === 0) {
        notifySuccess(t('delivery.approvals.batchResult.allOk', { count: okIds.length }))
      } else {
        notifyError(
          t('delivery.approvals.batchResult.partialFail', {
            ok: okIds.length,
            fail: failed.length,
            error: failed[0]?.error ?? '',
          }),
        )
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
        requestId !== undefined && okIds.includes(requestId) ? detailQuery.refetch() : Promise.resolve(),
      ])
    },
  })

  useEffect(() => {
    // 页内筛选变化时回到第 1 页，避免停在已越界的高页码上。
    setPage(1)
  }, [filters])

  useEffect(() => {
    // 翻页 / 换筛选后勾选集清空：跨页勾选对操作者是隐蔽状态，误伤面太大（与 alert-events 同口径）。
    setCheckedIds(new Set())
  }, [filters, page])

  const selected = detailQuery.data
  const list = listQuery.data?.items ?? []
  // 列表行的名称解析器：只拉一次全量 namespaces（按 queryKey 与详情共用缓存），
  // 逐行发 scoped 请求会让 20 行翻页变成 20 次额外请求
  const listResolver = useListNameResolver()
  const total = listQuery.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  // 防御性分组：sweeper 上线后 pending 视图本不该有时间过期行，
  // 但 sweeper 是异步动作，在迁移完成前仍以本地时钟即时判定为准——
  // 时间已过期的 pending 行一律归入底部「已过期」折叠区，不与可审批行混排。
  const expiredPendingRows = useMemo(
    () => list.filter((row) => row.status === 'pending' && isApprovalExpired(row)),
    [list],
  )
  const activeRows = useMemo(
    () => list.filter((row) => !(row.status === 'pending' && isApprovalExpired(row))),
    [list],
  )
  // 全选范围 = 当前可见的可选行：主列表全部可选行 + 过期分区展开时的可选行
  const visibleSelectableIds = useMemo(() => {
    const rows = expiredOpen ? [...activeRows, ...expiredPendingRows] : activeRows
    return rows.filter((row) => row.status === 'pending' && row.canReject === true).map((row) => row.requestId)
  }, [activeRows, expiredPendingRows, expiredOpen])
  const allVisibleChecked = visibleSelectableIds.length > 0 && visibleSelectableIds.every((id) => checkedIds.has(id))
  const someVisibleChecked = visibleSelectableIds.some((id) => checkedIds.has(id))

  const toggleRowChecked = (id: string) => {
    setCheckedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  const toggleSelectAll = () => {
    setCheckedIds((prev) => {
      const next = new Set(prev)
      if (visibleSelectableIds.every((id) => next.has(id))) {
        for (const id of visibleSelectableIds) {
          next.delete(id)
        }
      } else {
        for (const id of visibleSelectableIds) {
          next.add(id)
        }
      }
      return next
    })
  }

  const renderCard = (row: ApprovalRequest) => (
    // motion 包装层是行退场动画的载体（卡片本体是普通 div，presence 无法驱动它）：
    // 审批动作成功行从 pending 视图移除时，opacity + 高度收缩退场；
    // initial=false 只影响整树首挂，后续新进单行仍带轻微淡入（新申请到达可感知）。
    <motion.div
      key={row.requestId}
      variants={reduceMotion ? rowExitVariantsReduced : rowExitVariants}
      initial="initial"
      animate="animate"
      exit="exit"
      transition={reduceMotion ? reducedFade : springGentle}
    >
      <ApprovalCard
        row={row}
        resolver={listResolver}
        selected={row.requestId === requestId}
        checked={checkedIds.has(row.requestId)}
        onToggleChecked={() => {
          toggleRowChecked(row.requestId)
        }}
        onOpen={() => {
          void navigate(`/approvals/${encodeURIComponent(row.requestId)}`)
        }}
        onAction={(type) => {
          mutation.reset()
          setAction({ type, targetId: row.requestId })
        }}
        actionPending={mutation.isPending || batchMutation.isPending}
      />
    </motion.div>
  )

  const actionTitle =
    action?.type === 'approve'
      ? t('delivery.approvals.confirm.approveTitle')
      : action?.type === 'reject'
        ? t('delivery.approvals.confirm.rejectTitle')
        : t('delivery.approvals.confirm.withdrawTitle')
  const actionDescription =
    action?.type === 'approve'
      ? t('delivery.approvals.confirm.approveDesc')
      : action?.type === 'reject'
        ? t('delivery.approvals.confirm.rejectDesc')
        : t('delivery.approvals.confirm.withdrawDesc')

  return (
    // 模态打开时列表整体轻微缩小 + 降透明度（iOS 式背景下压 push，§12 材质层级）：
    // Dialog 本体经 portal 挂在 body 下，不受此 transform 影响；页内无 fixed 后代，
    // 弹层（Combobox 等）同为 portal 渲染，缩放不会破坏其定位。
    <section
      className={[
        'grid gap-4 transition-[transform,opacity] duration-300 ease-spring md:flex md:h-full md:min-h-0 md:flex-col',
        requestId !== undefined ? 'scale-[0.98] opacity-95' : '',
      ].join(' ')}
    >
      {/* 页面身份标识：标题与说明统一由 PageHeader 承担，文档入口挂在右侧操作区。 */}
      <PageHeader
        icon={<ClipboardCheck />}
        title={t('nav.approvals')}
        description={t('delivery.approvals.pageDesc')}
        actions={<DocHelp topic="approvals" />}
      />
      {/* 列表本体：详情改为中心模态框后不再参与主从布局，卡片独占主列 */}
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
            {/* 批量选择条：吸顶常驻——全选/清除选择控制固定在此；
                有选择时同条浮出「已选 N 条 + 批量拒绝 + 清除选择」操作区。
                出现/消失走弹簧滑入滑出（§1 状态突变需连续反馈），reduced-motion 纯淡入。 */}
            <AnimatePresence initial={false}>
              {visibleSelectableIds.length > 0 ? (
                <motion.div
                  data-slot="approval-batch-bar"
                  className="sticky top-0 z-10 flex h-9 items-center gap-2 border-b border-border bg-surface-2/70 px-2.5 text-xs text-ink-3"
                  variants={reduceMotion ? batchBarVariantsReduced : batchBarVariants}
                  initial="initial"
                  animate="animate"
                  exit="exit"
                  transition={reduceMotion ? reducedFade : springGentle}
                >
                <Checkbox
                  checked={allVisibleChecked ? true : someVisibleChecked ? 'indeterminate' : false}
                  disabled={batchMutation.isPending}
                  onCheckedChange={() => {
                    toggleSelectAll()
                  }}
                  onClick={(event) => {
                    event.stopPropagation()
                  }}
                  aria-label={t('delivery.approvals.batch.selectAll')}
                />
                {checkedIds.size > 0 ? (
                  <>
                    <span className="tnum font-medium text-ink-2">
                      {t('delivery.approvals.batch.selectedCount', { count: checkedIds.size })}
                    </span>
                    <Button
                      type="button"
                      size="xs"
                      variant="destructive"
                      disabled={batchMutation.isPending}
                      onClick={() => {
                        batchMutation.reset()
                        setBatchDialogOpen(true)
                      }}
                    >
                      {t('delivery.approvals.batch.rejectSelected')}
                    </Button>
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={batchMutation.isPending}
                      onClick={() => {
                        setCheckedIds(new Set())
                      }}
                    >
                      {t('delivery.approvals.batch.clearSelection')}
                    </Button>
                  </>
                ) : null}
                </motion.div>
              ) : null}
            </AnimatePresence>
            {/* 行列表挂 AnimatePresence：审批动作成功后行从 pending 视图移除时
                播 opacity+高度收缩退场（§16 completion 反馈——「已处理掉」的因果链可见）。
                key 按查询参数重置：翻页/换筛选导致整列替换时不播退场（那是导航不是处理），
                整树重挂 initial=false 也不播入场；只有同参数视图内的单行增删才播动画。 */}
            <AnimatePresence initial={false} key={JSON.stringify(listParams)}>
              {activeRows.map((row) => renderCard(row))}
            </AnimatePresence>
            {/* 过期兜底分区：时间已过期但仍 pending 的行不与可审批行混排，
                默认收起；标题带计数与「可批量拒绝清理」提示，展开后可勾选走批量流。 */}
            {expiredPendingRows.length > 0 ? (
              <div className="border-t border-border">
                <button
                  type="button"
                  className="flex w-full cursor-pointer items-center gap-2 px-2.5 py-2 text-left text-xs text-ink-3 hover:bg-surface-2"
                  aria-expanded={expiredOpen}
                  onClick={() => {
                    setExpiredOpen((prev) => !prev)
                  }}
                >
                  <ChevronDown
                    className={[
                      'size-3.5 transition-transform duration-200',
                      expiredOpen ? 'rotate-0' : '-rotate-90',
                    ].join(' ')}
                    aria-hidden
                  />
                  <span className="font-medium text-ink-2">
                    {t('delivery.approvals.expiredSection.title')}
                  </span>
                  <span className="tnum">({expiredPendingRows.length})</span>
                  <span className="text-ink-4">· {t('delivery.approvals.expiredSection.hint')}</span>
                </button>
                <AnimatePresence initial={false}>
                  {expiredOpen ? (
                    // 过期行区弹簧高度展开（§ 父子从属动效）：展开时高度 0→auto + 渐显，
                    // 收起反向；reduced-motion 退化为短淡入无高度动画。
                    // 行级 key 与主列表共用，无法按行挂 presence，故容器级整体高度动画；
                    // initial={false}：首屏已展开状态（如会话内保留）不播入场。
                    <motion.div
                      variants={reduceMotion ? heightExpandVariantsReduced : heightExpandVariants}
                      initial="initial"
                      animate="animate"
                      exit="exit"
                      transition={reduceMotion ? reducedFade : springSnappy}
                    >
                      {expiredPendingRows.map((row) => renderCard(row))}
                    </motion.div>
                  ) : null}
                </AnimatePresence>
              </div>
            ) : null}
          </>
        )}
      </ListCard>
      {/* 详情居中模态框（iOS sheet 式弹簧滑入）：快照 JSON / 事实表 / 配置差异需要宽度，
          sm:max-w-3xl 三栏栅格、max-h-[85vh] 内部滚动；行点击经路由打开（深链直开），
          Esc / 关闭按钮 / 遮罩点击关闭后回到列表；审批动作完成后同语义关闭。
          Radix modal 会锁背景焦点，嵌套 ConfirmDialog（alertdialog）由 Radix 自身
          分层与焦点栈托管，内层先关、外层后关。

          动效（apple-design 规范）：
          - §7 空间一致性：从底部偏下弹簧滑入居中，关闭反向滑回底部——进出同路径；
          - §3 可打断：motion 弹簧从当前值重定向，动画中途 Esc/点击再开关无跳变；
          - §4 临界阻尼：click 驱动无惯性，bounce 0 不超调；
          - 深链直开（刷新/书签）跳过入场动画，already-open 不演一遍飞入；
          - §14 reduced-motion：位移退化为纯淡入淡出。
          实现：Radix forceMount + AnimatePresence 共存模式——presence 期间 Radix 焦点锁
          与 body 滚动锁保持生效直至退场完毕，焦点仍按 Radix 栈正确归还触发卡片。
          不复用 ui 包 DialogContent（其 tw-animate zoom-in 与本规范冲突且影响面全站），
          类名参照原实现抄录并剥除动画工具类。 */}
      <DialogPrimitive.Root
        open={requestId !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            void navigate('/approvals')
          }
        }}
      >
        <AnimatePresence>
          {requestId !== undefined ? (
            <DialogPrimitive.Portal forceMount>
              <DialogPrimitive.Overlay forceMount asChild>
                <motion.div
                  className="fixed inset-0 isolate z-50 bg-foreground/30 supports-backdrop-filter:backdrop-blur-sm"
                  variants={scrimVariants}
                  initial={skipEntryAnimRef.current ? false : 'initial'}
                  animate="animate"
                  exit="exit"
                  transition={reducedFade}
                />
              </DialogPrimitive.Overlay>
              <DialogPrimitive.Content forceMount asChild aria-describedby={undefined}>
                <motion.div
                  data-slot="dialog-content"
                  className="fixed top-1/2 left-1/2 z-50 flex max-h-[85vh] w-full max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 flex-col gap-0 overflow-hidden rounded-2xl border border-border/80 bg-popover p-0 text-sm text-popover-foreground shadow-[var(--sh-pop)] ring-1 ring-foreground/10 outline-none sm:max-w-3xl"
                  variants={reduceMotion ? sheetVariantsReduced : sheetVariants}
                  initial={skipEntryAnimRef.current ? false : 'initial'}
                  animate="animate"
                  exit="exit"
                  transition={reduceMotion ? reducedFade : springSheet}
                >
                  {/* 头部：标题只放操作名（完整摘要在详情头部作为唯一大标题，
                      两处重复同一段长文本含资源路径/UUID 会互相稀释）；
                      关闭按钮带 i18n 无障碍名，不用 ui 默认英文 sr-only 文案 */}
                  <div className="flex shrink-0 items-center justify-between border-b border-border px-4 py-3">
                    <DialogPrimitive.Title className="text-[13px] font-semibold text-ink-1">
                      {selected
                        ? (operationLabel(t, selected.operationKind) ?? t('delivery.approvals.detail.title'))
                        : t('delivery.approvals.detail.title')}
                    </DialogPrimitive.Title>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      className="shrink-0"
                      aria-label={t('delivery.approvals.detail.close')}
                      onClick={() => {
                        void navigate('/approvals')
                      }}
                    >
                      <X className="size-4" />
                    </Button>
                  </div>
                  <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
                    {/* requestId 三元守卫与 Dialog open 同源：TS 借此收窄 targetId 类型，
                        模态框未打开时此分支本就不挂载 */}
                    {detailQuery.isLoading ? (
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
                          // 详情分支只在 requestId 存在时渲染（上方守卫），目标即模态框当前申请
                          setAction({ type: next, targetId: requestId })
                        }}
                        actionPending={mutation.isPending}
                      />
                    ) : null}
                  </div>
                </motion.div>
              </DialogPrimitive.Content>
            </DialogPrimitive.Portal>
          ) : null}
        </AnimatePresence>
      </DialogPrimitive.Root>
      {/* 单条审批确认（批准 / 拒绝 / 撤回）：行内快操作与详情模态框共用同一弹窗，目标随动作携带 */}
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
          action?.type === 'approve'
            ? t('delivery.approvals.actions.approve')
            : action?.type === 'reject'
              ? t('delivery.approvals.actions.reject')
              : t('delivery.approvals.actions.withdraw')
        }
        confirmVariant={action?.type === 'reject' || action?.type === 'withdraw' ? 'destructive' : 'default'}
        requireReason={action?.type === 'reject'}
        pending={mutation.isPending}
        errorText={mutation.isError && mutation.error instanceof Error ? mutation.error.message : null}
        onConfirm={({ reason }) => {
          if (action !== null) {
            mutation.mutate({ type: action.type, targetId: action.targetId, reason })
          }
        }}
      />
      {/* 批量拒绝确认：强制填写共用理由（与单条拒绝同源校验），
          网络级失败留在弹窗内回显；逐条失败在结果矩阵里走 toast 反馈 */}
      <ConfirmDialog
        open={batchDialogOpen}
        onOpenChange={(open) => {
          if (!open && !batchMutation.isPending) {
            setBatchDialogOpen(false)
            batchMutation.reset()
          }
        }}
        title={t('delivery.approvals.confirm.batchRejectTitle', { count: checkedIds.size })}
        description={t('delivery.approvals.confirm.batchRejectDesc')}
        confirmLabel={t('delivery.approvals.batch.rejectSelected')}
        confirmVariant="destructive"
        requireReason
        pending={batchMutation.isPending}
        errorText={batchMutation.isError && batchMutation.error instanceof Error ? batchMutation.error.message : null}
        onConfirm={({ reason }) => {
          batchMutation.mutate({ requestIds: Array.from(checkedIds), reason })
        }}
      />
    </section>
  )
}
