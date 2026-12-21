// 审批中心（/approvals）：汇总所有范围待审批申请的全局收件箱，邮件式主从工作台。
// 本页是唯一审批入口，不继承页眉环境 / 命名空间筛选；保留申请自身的命名空间信息供辨识。
//
// 布局：PageHeader + 一张 fill 列表卡；卡内左右双栏——左栏是队列（独立滚动、可选、可批量），
// 右栏是常驻详情面板（不再是模态弹窗）。深链 /approvals/:requestId 继续驱动右栏选中态。
//
// 两种视图（工具栏可切换，偏好持久化在 localStorage）：
//   workbench：上述主从双栏，详情常驻右栏 —— 适合逐条细看；
//   table：整屏表格 + 详情抽屉 —— 适合待办积压时横着比。
// 两者共用同一份队列数据、勾选集、选中项（requestId）与确认弹窗，只有呈现方式不同。
import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate, useParams } from 'react-router-dom'
import {
  AlertTriangle,
  ChevronDown,
  ClipboardCheck,
  Columns2,
  SlidersHorizontal,
  Table2,
} from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import {
  Badge,
  Button,
  Checkbox,
  Combobox,
  Input,
  PageHeader,
  Sheet,
  SheetContent,
  SheetTitle,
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
import ApprovalDetail, {
  ApprovalDetailPlaceholder,
  ApprovalDetailSkeleton,
  type ApprovalAction,
} from '../features/approvals/detail-panel'
import { useListNameResolver, type ApprovalNameResolver } from '../features/approvals/name-resolution'
import { aggregatedDriftCount } from '../features/approvals/evidence'
import ApprovalTableView from '../features/approvals/table-view'
import { useApprovalViewMode, type ApprovalViewMode } from '../state/approvals-view'
import {
  approveEligible,
  compactId,
  formatExpiryCountdown,
  formatRelativeTime,
  isApprovalExpired,
  operationLabel,
  principalLabel,
  riskBadgeLabel,
  riskBadgeVariant,
  riskLabel,
  statusLabel,
  summaryLabel,
} from '../features/approvals/labels'
import { notifyError, notifySuccess } from '../lib/notify'
import { batchBarVariants, batchBarVariantsReduced, reducedFade, rowExitVariants, rowExitVariantsReduced, springGentle } from '../features/shared/motion-presets'
import { useTranslation } from 'react-i18next'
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
  status: 'all',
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

function isDefaultAllFilter(filters: Filters): boolean {
  return (
    filters.status === 'all' &&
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
  viewMode: ApprovalViewMode
  onViewModeChange: (mode: ApprovalViewMode) => void
}

/** 视图切换的按钮描述：外观一致，只有图标与文案不同。 */
const VIEW_OPTIONS: { mode: ApprovalViewMode; icon: typeof Columns2; labelKey: string }[] = [
  { mode: 'workbench', icon: Columns2, labelKey: 'delivery.approvals.view.workbench' },
  { mode: 'table', icon: Table2, labelKey: 'delivery.approvals.view.table' },
]

/**
 * 视图切换（工具栏内的一对小按钮，不是 Radix Tabs）。
 *
 * 为什么不直接用 `Tabs` + `TabsTrigger`：Radix 的 Tabs 语义是「同一容器内切换面板」
 * （Trigger 带 role="tab"、需要 aria-controls 指向一个 TabsContent）。本页的两个视图
 * 是**整块内容替换**，面板容器在页面别处，硬接成受控 Tabs 会造出指向不存在面板的
 * aria 引用，读屏与测试都别扭。因此用两个 Button 配 `aria-pressed`：
 * 「按下 / 未按下」正是切换按钮的标准语义，且键盘、焦点与视觉态全部沿用组件库样式。
 */
function ApprovalViewSwitch({ mode, onChange }: { mode: ApprovalViewMode; onChange: (mode: ApprovalViewMode) => void }) {
  const { t } = useTranslation()
  return (
    <div
      data-slot="approval-view-switch"
      data-mode={mode}
      role="group"
      aria-label={t('delivery.approvals.view.switchLabel')}
      className="inline-flex h-9 items-center gap-1 rounded-xl bg-muted/50 p-1 ring-1 ring-border/50"
    >
      {VIEW_OPTIONS.map((option) => {
        const Icon = option.icon
        const active = option.mode === mode
        return (
          <Button
            key={option.mode}
            type="button"
            size="sm"
            variant="ghost"
            aria-pressed={active}
            aria-label={t(option.labelKey)}
            data-mode={option.mode}
            className={[
              'h-7 gap-1 rounded-lg px-2',
              active ? 'bg-card text-brand-600 shadow-card hover:bg-card' : 'text-ink-3',
            ].join(' ')}
            onClick={() => {
              onChange(option.mode)
            }}
          >
            <Icon className="size-3.5" aria-hidden />
            {/* 文案在窄屏收起，只留图标（开关仍在工具栏一行内不换行） */}
            <span className="hidden sm:inline">{t(option.labelKey)}</span>
          </Button>
        )
      })}
    </div>
  )
}

function ApprovalFilters({ filters, onChange, onReset, viewMode, onViewModeChange }: ApprovalFiltersProps) {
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
          className="min-w-0 flex-1 basis-32 sm:max-w-56"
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
        {/* 切换视图只改变呈现方式，与筛选控件放在一起。 */}
        <ApprovalViewSwitch mode={viewMode} onChange={onViewModeChange} />
        <Button type="button" variant="ghost" size="sm" className="ml-auto h-9" onClick={onReset}>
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

/**
 * 行的左侧边条：选中态优先给 3px 品牌色（「当前看的就是这条」），
 * 未选中时回到风险语义色（critical / high 给 2px 扫读锚点，低风险不占视觉）。
 * 两个信息不能同时用一个位置表达，故选中的语义压过风险的语义。
 */
function rowEdgeClass(risk: ApprovalRequest['riskLevel'], selected: boolean): string {
  if (selected) return 'border-l-[3px] border-l-brand'
  if (risk === 'critical') return 'border-l-2 border-l-crit'
  if (risk === 'high') return 'border-l-2 border-l-warn'
  return 'border-l-2 border-l-transparent'
}

/**
 * 审批卡片行（队列快速分流用）：
 * 第一行决策区：勾选 + 风险边条/徽标 + 摘要大字 + 状态徽标 + 行内拒绝；
 * 第二行：失败原因（failed）红色小字，扫列表即可见；
 * 第三行：申请理由独立两行（决策第一依据）；
 * 第四行：meta 压缩一行小字（操作 · 申请人 · 相对时间 · 过期倒计时 · 命名空间名）。
 *
 * 整行就是一个选中控件（主从布局里不再有「详情箭头」）：与 zone-tree TreeRow 同一模式，
 * 卡片本体可点（鼠标与键盘），行内嵌套按钮（拒绝/勾选）stopPropagation 后独立生效。
 */
function ApprovalCard({ row, resolver, selected, checked, onToggleChecked, onOpen, onAction, actionPending }: ApprovalCardProps) {
  const { t } = useTranslation()
  const expired = isApprovalExpired(row)
  const isPending = row.status === 'pending'
  const expiryText = formatExpiryCountdown(t, row.expiresAt)
  // 全量视图也要明确展示每条申请的状态；本地判定过期的 pending 以已过期徽标优先。
  const displayStatus: ApprovalStatus = expired && isPending ? 'expired' : row.status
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
  // 过期倒计时只在 24 小时内保留：平常它是 meta 噪音，临期才是需要行动的信号。
  // 临期时用它替换「相对时间」一段（信息量更大），完整时间与命名空间仍留在悬浮标题里。
  const expiresInMs = row.expiresAt === null ? null : Date.parse(row.expiresAt) - Date.now()
  // 临期倒计时文案：24 小时内才有值（顺带收窄 null，meta 里直接用）
  const urgentExpiryText =
    expiryText !== null && expiresInMs !== null && expiresInMs > 0 && expiresInMs <= 24 * 60 * 60 * 1000 ? expiryText : null
  // meta 最多三段：领域 · 主体 · 时间（临期换成过期倒计时）。
  // 320px 时代塞五段的结果是「又吵又看不全」；被收起的上下文进 title，信息不丢。
  const metaParts = [
    operationLabel(t, row.operationKind) ?? row.operationKey,
    `${principalLabel(t, row.requesterType)} · ${compactId(row.requesterId)}`,
    urgentExpiryText !== null ? t('delivery.approvals.list.expiryMeta', { time: urgentExpiryText }) : formatRelativeTime(t, row.createdAt),
  ].filter((part) => part !== '')
  const metaTitle = [
    namespace,
    expiryText !== null ? t('delivery.approvals.list.expiryMeta', { time: expiryText }) : null,
    row.requesterId,
  ]
    .filter((part): part is string => part !== null && part !== '')
    .join(' · ')
  const drifted = aggregatedDriftCount(row.currentDiff ?? []) > 0
  return (
    <div
      role="button"
      tabIndex={0}
      data-slot="approval-card"
      data-risk={row.riskLevel}
      data-request-id={row.requestId}
      data-selected={selected ? 'true' : undefined}
      className={[
        'group w-full cursor-pointer border-b border-border px-2.5 py-2.5 outline-none transition-colors',
        // 按压即时反馈（§1）：行级元素不用 scale（文本会抖动），按下时背景加深一档
        'hover:bg-surface-2 active:bg-surface-3 focus-visible:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring/30 focus-visible:ring-inset',
        rowEdgeClass(row.riskLevel, selected),
        // 过期行整体降透明度：「这条已经不该处理了」先于内容被感知
        expired && isPending ? 'opacity-60' : '',
        selected ? 'bg-brand-50 hover:bg-brand-50 active:bg-brand-100' : '',
      ].join(' ')}
      onClick={onOpen}
      onKeyDown={(event) => {
        // 嵌套按钮 / 勾选框的 Enter / Space 事件会冒泡到卡片本体，
        // 只有焦点真的落在卡片本体上时才把按键当作「选中该行」
        if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
          event.preventDefault()
          onOpen()
        }
      }}
      aria-current={selected ? 'true' : undefined}
    >
      {/* 第一行：勾选 + 风险锚点 + 摘要大字 + 状态徽标 + 行内快操作 */}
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
        <Badge
          variant={displayStatus === 'expired' ? 'crit' : 'outline'}
          className="shrink-0 text-[10px]"
        >
          {statusLabel(t, displayStatus)}
        </Badge>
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
            variant="ghost"
            disabled={actionPending}
            onClick={(event) => {
              event.stopPropagation()
              onAction('reject')
            }}
          >
            {t('delivery.approvals.actions.reject')}
          </Button>
        ) : null}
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
          'mt-1.5 line-clamp-2 pl-6 text-sm leading-5',
          row.requestReason ? 'text-ink-2' : 'text-ink-4 italic',
        ].join(' ')}
        title={row.requestReason || undefined}
      >
        {row.requestReason || t('delivery.approvals.list.reasonEmpty')}
      </p>
      {/* meta 压缩一行小字：操作 · 申请人 · 时间（临期替换为过期倒计时）；不含 requestId 与命名空间（在 title 里） */}
      <div
        data-slot="approval-card-meta"
        className="mt-1 flex min-w-0 items-baseline gap-x-1.5 overflow-hidden whitespace-nowrap pl-6 text-[11px] leading-4 text-ink-4"
        title={metaTitle}
      >
        {metaParts.map((part, index) => (
          <span
            key={`${part}-${String(index)}`}
            className={index === metaParts.length - 1 && urgentExpiryText !== null ? 'shrink-0 font-medium text-warn' : 'shrink-0'}
          >
            {index > 0 ? <span aria-hidden>· </span> : null}
            {part}
          </span>
        ))}
      </div>
    </div>
  )
}

/** 键盘焦点的落点排除：在这些元素里打字不能被当成「切换队列选中」。 */
function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false
  const tag = target.tagName.toLowerCase()
  if (tag === 'input' || tag === 'textarea' || tag === 'select') return true
  return target.closest('[contenteditable="true"]') !== null
}

// 引用小窗通过门户挂在抽屉之外；即便焦点暂时离开小窗，也要让它优先处理按键和外部点击。
function referencePanelOpen(): boolean {
  return document.querySelector('[data-slot="approval-reference-panel"]:not([data-state="closed"])') !== null
}

function isReferenceTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false
  return target.closest('[data-reference-kind], [data-slot="approval-reference"], [data-slot="approval-reference-panel"]') !== null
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
  const [filters, setFilters] = useState<Filters>(initialFilters)
  const [page, setPage] = useState(1)
  // 行内快操作与详情面板共用同一套确认流：动作必须携带目标申请编号——
  // 行内按钮的申请不一定是右栏展开的那一条，不能只按路由 requestId 执行。
  const [action, setAction] = useState<{ type: ApprovalAction; targetId: string } | null>(null)
  // 批量勾选（requestId 集合）：仅 pending 且 canReject 的行可勾选
  const [checkedIds, setCheckedIds] = useState<Set<string>>(new Set())
  const [batchDialogOpen, setBatchDialogOpen] = useState(false)
  // 视图模式（工作台 / 表格）：跨会话记住，默认工作台
  const [viewMode, setViewMode] = useApprovalViewMode()
  // 只在离开工作台的这次导航中暂停自动选中，不能抑制后续通知发来的同一申请深链。
  const { key: locationKey } = useLocation()
  const [tableSwitchFrom, setTableSwitchFrom] = useState<string | null>(null)
  const drawerOpen = viewMode === 'table' && tableSwitchFrom === null && requestId !== undefined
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
  // 速查摘要与主详情分开缓存；行内决策的目标可能不是当前路由中的申请。
  const invalidateApprovalReference = async (targetId: string) => {
    const reference = { queryKey: ['approval-reference', 'approval', targetId], exact: true }
    // 先取消已关闭小窗的在途查询，避免决策前的旧回包把失效缓存重新标为新鲜。
    await queryClient.cancelQueries(reference)
    await queryClient.invalidateQueries(reference)
  }
  const mutation = useMutation({
    mutationFn: async ({ type, targetId, reason }: { type: ApprovalAction; targetId: string; reason: string }) => {
      if (type === 'approve') return approveApproval(targetId)
      if (type === 'reject') return rejectApproval(targetId, reason)
      return withdrawApproval(targetId)
    },
    onSuccess: async (_data, variables) => {
      setAction(null)
      // 审批动作完成后清空选中（仅当动作对象正是右栏展开的申请）：批准 → 进入执行态由徽标呈现；
      // 拒绝 / 撤回 → 终态无需继续停留。失败（含 409 冲突）不走这里，面板保持以便查看刷新后的状态。
      // targetId 类型为 string，与 requestId 相等即隐含 requestId 非空（深链选中中）
      if (variables.targetId === requestId) {
        void navigate('/approvals')
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
        // 详情缓存必须失效：动作已改变服务端状态（pending → executing/rejected/withdrawn），
        // 不失效则重新选中该申请会看到陈旧快照。用 invalidate 而非 refetch——
        // 面板可能刚切走，禁用态查询 invalidate 只会标记过期、不发请求。
        queryClient.invalidateQueries({ queryKey: ['approvals', 'detail', variables.targetId] }),
        invalidateApprovalReference(variables.targetId),
      ])
    },
    onError: async (error: unknown, variables) => {
      if (isConflictError(error)) {
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['approvals', 'list'] }),
          invalidateApprovalReference(variables.targetId),
        ])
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
        ...okIds.map(invalidateApprovalReference),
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

  // 服务端已经按创建时间返回当前页，前端只负责展示，不把过期申请拆分到列表末尾。
  // 这样全量视图能保留后端顺序；可执行操作仍严格限定在 pending 且服务端允许的申请上。
  const activeRows = list
  const visibleSelectableIds = useMemo(
    () => activeRows.filter((row) => row.status === 'pending' && row.canReject === true).map((row) => row.requestId),
    [activeRows],
  )
  const allVisibleChecked = visibleSelectableIds.length > 0 && visibleSelectableIds.every((id) => checkedIds.has(id))
  const someVisibleChecked = visibleSelectableIds.some((id) => checkedIds.has(id))

  // 键盘上下移动的队列顺序直接复用服务端返回顺序。
  const navigableRows = activeRows
  // 深链即使不在当前队列里也可展示详情；此处只判断是否需要提示、能否定位到行。
  const requestInQueue = useMemo(
    () => requestId !== undefined && navigableRows.some((row) => row.requestId === requestId),
    [navigableRows, requestId],
  )

  // 只有工作台常驻右栏需要默认选中。切表格清理路由期间不能重新选中首行。
  useEffect(() => {
    if (requestId !== undefined || tableSwitchFrom !== null || viewMode === 'table') return
    if (listQuery.isLoading || listQuery.isError) return
    if (activeRows.length === 0) return
    const first = activeRows[0]
    void navigate(`/approvals/${encodeURIComponent(first.requestId)}`, { replace: true })
  }, [
    requestId,
    tableSwitchFrom,
    viewMode,
    listQuery.isLoading,
    listQuery.isError,
    activeRows,
    navigate,
  ])

  const selectRow = (id: string) => {
    void navigate(`/approvals/${encodeURIComponent(id)}`, { replace: true })
  }

  const closeDetail = () => {
    void navigate('/approvals', { replace: true })
  }

  // 偏好写入会同步刷新视图，等替换路由落地后再写，避免旧选中闪出抽屉。
  // 用导航键而非申请编号判断：若同页深链抢先到达，应直接打开它而不是一直等空路径。
  useEffect(() => {
    if (tableSwitchFrom === null || tableSwitchFrom === locationKey) return
    setTableSwitchFrom(null)
    setViewMode('table')
  }, [tableSwitchFrom, locationKey, setViewMode])

  const handleViewModeChange = (mode: ApprovalViewMode) => {
    if (mode === viewMode) return
    if (mode === 'table') {
      setTableSwitchFrom(locationKey)
      // 即使首行自动选中还未落地，也用这次替换覆盖它。
      closeDetail()
      return
    }
    setViewMode(mode)
  }

  // 键盘换行或深链对应的行异步到达时，只滚动所在列表，保留整页与宽表横向位置。
  useEffect(() => {
    if (!requestInQueue || requestId === undefined) return
    const scope = viewMode === 'table' ? 'approval-table' : 'approval-queue'
    const scroller = document.querySelector<HTMLElement>(`[data-slot="${scope}"]`)
    const target = scroller?.querySelector(`[data-request-id="${CSS.escape(requestId)}"]`)
    if (!scroller || !target) return
    const header = scroller.querySelector('[data-slot="approval-batch-bar"], thead')
    const top = scroller.getBoundingClientRect().top
    const visibleTop = top + (header?.getBoundingClientRect().height ?? 0)
    const visibleBottom = top + scroller.clientHeight
    const row = target.getBoundingClientRect()
    if (row.top < visibleTop) scroller.scrollTop += row.top - visibleTop
    else if (row.bottom > visibleBottom) scroller.scrollTop += row.bottom - visibleBottom
  }, [requestId, requestInQueue, viewMode])

  // 键盘导航：↑↓ / j k 在队列内切换选中，⌘/Ctrl+Enter 对当前申请发起批准确认。
  // 文本输入控件内与确认弹窗打开时一律不接管按键（否则会抢走用户正在做的事）。
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || isTypingTarget(event.target)) return
      // 表格未展开详情时允许用户用方向键滚表，不让快捷键操作隐藏的申请。
      if (tableSwitchFrom !== null || (viewMode === 'table' && !drawerOpen)) return
      if (isReferenceTarget(event.target) || isReferenceTarget(document.activeElement) || referencePanelOpen()) return
      if (document.querySelector('[role="alertdialog"], [data-slot="dialog-content"]') !== null) return
      const key = event.key
      if (key === 'Enter' && (event.metaKey || event.ctrlKey)) {
        // 详情加载失败时可能仍有旧缓存，只允许对实际展示的申请发起确认。
        if (detailQuery.isError || selected === undefined || selected.requestId !== requestId) return
        if (selected.status !== 'pending' || selected.canApprove !== true || !approveEligible(selected)) return
        event.preventDefault()
        mutation.reset()
        setAction({ type: 'approve', targetId: selected.requestId })
        return
      }
      if (navigableRows.length === 0) return
      const currentIndex = navigableRows.findIndex((row) => row.requestId === requestId)
      if (key === 'ArrowDown' || key === 'j' || key === 'J') {
        const nextIndex = currentIndex < 0 ? 0 : Math.min(currentIndex + 1, navigableRows.length - 1)
        const target = navigableRows[nextIndex]
        if (target.requestId !== requestId) {
          event.preventDefault()
          selectRow(target.requestId)
        }
        return
      }
      if (key === 'ArrowUp' || key === 'k' || key === 'K') {
        const nextIndex = currentIndex <= 0 ? 0 : currentIndex - 1
        const target = navigableRows[nextIndex]
        if (target.requestId !== requestId) {
          event.preventDefault()
          selectRow(target.requestId)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [navigableRows, requestId, selected, detailQuery.isError, mutation, viewMode, drawerOpen, tableSwitchFrom])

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
          selectRow(row.requestId)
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

  // 右栏内容：面板容器始终在（选中即存在），加载 → 骨架；深链被当前筛选排除时保留详情并给出提示；
  // 详情失败 → 内联重试；否则详情本体。容器常驻可避免切换申请时右栏整体闪烁重挂。
  const renderDetailBody = () => {
    if (requestId === undefined) return <ApprovalDetailPlaceholder kind="none" />
    if (detailQuery.isLoading) return <ApprovalDetailSkeleton />
    if (detailQuery.isError) {
      return (
        <div className="grid gap-2 px-4 py-6 text-sm">
          <p className="text-destructive">{t('delivery.approvals.panel.loadFailed')}</p>
          <Button
            type="button"
            variant="outline"
            className="w-fit"
            onClick={() => {
              void detailQuery.refetch()
            }}
          >
            {t('delivery.approvals.panel.retry')}
          </Button>
        </div>
      )
    }
    if (selected === undefined) return <ApprovalDetailPlaceholder kind="none" />
    const outOfQueue = listQuery.isSuccess && !requestInQueue
    return (
      <>
        {outOfQueue ? (
          <p
            data-slot="approval-detail-filtered-hint"
            className="shrink-0 border-b border-border/60 bg-surface-2 px-4 py-2 text-xs text-ink-3"
          >
            {t('delivery.approvals.panel.filteredOut')}
          </p>
        ) : null}
        <ApprovalDetail
          key={selected.requestId}
          detail={selected}
          queue={list}
          canApprove={selected.canApprove === true && approveEligible(selected)}
          onAction={(next) => {
            mutation.reset()
            // 深链详情即使不在当前筛选队列中也可操作，目标始终是当前展示的申请。
            setAction({ type: next, targetId: selected.requestId })
          }}
          actionPending={mutation.isPending}
        />
      </>
    )
  }

  // 批量选择条：两种视图共用（表格模式放在表格上方，工作台模式吸顶在左栏）。
  // 有选择时同条浮出批量操作区。stickiness 由外壳决定——只有工作台的滚动容器里吸顶才有意义。
  const renderBatchBar = (sticky: boolean) => (
    <AnimatePresence initial={false}>
      {visibleSelectableIds.length > 0 ? (
        <motion.div
          data-slot="approval-batch-bar"
          className={[
            'flex h-9 shrink-0 items-center gap-2 border-b border-border bg-surface-2 px-2.5 text-xs text-ink-3',
            sticky ? 'sticky top-0 z-10' : '',
          ].join(' ')}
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
  )

  return (
    <section className="grid min-w-0 grid-cols-1 gap-4 lg:flex lg:h-full lg:min-h-0 lg:flex-col">
      {/* 页面身份标识：标题与说明统一由 PageHeader 承担，文档入口挂在右侧操作区。 */}
      <PageHeader
        icon={<ClipboardCheck />}
        title={t('nav.approvals')}
        description={t('delivery.approvals.pageDesc')}
        actions={<DocHelp topic="approvals" />}
      />
      {/* 桌面以工具条、最小正文和分页计算整卡下限；隔离正文的固有尺寸，
          长单只在栏内滚动。可用空间不足时由主区滚动整卡，窄屏恢复自然高度。 */}
      <ListCard
        fill
        className="min-w-0 grid-cols-1 lg:min-h-min lg:grid-rows-[auto_minmax(clamp(18rem,55dvh,24rem),1fr)_auto]"
        contentClassName={`min-w-0 md:overflow-y-visible lg:[contain:size] ${viewMode === 'workbench' ? 'p-0' : ''}`}
        toolbar={
          <ApprovalFilters
            filters={filters}
            onChange={(next) => {
              setFilters((current) => ({ ...current, ...next }))
            }}
            onReset={() => {
              setFilters(initialFilters)
            }}
            viewMode={viewMode}
            onViewModeChange={handleViewModeChange}
          />
        }
        footer={
          listQuery.data && total > 0 ? (
            <Pager page={page} pageCount={pageCount} total={total} onPageChange={setPage} />
          ) : undefined
        }
      >
        {viewMode === 'table' ? (
          // 表格视图：整屏表格（可审批行在前、过期行平铺在末尾），详情走右侧抽屉。
          // 加载 / 错误 / 空态复用同一套文案与重试入口，两种视图的失败表现才一致。
          <div data-slot="approval-table-view" className="flex min-w-0 flex-col lg:h-full lg:min-h-0">
            {listQuery.isError ? (
              <div className="grid gap-2 py-6 text-sm">
                <p className="text-destructive">{t('delivery.approvals.list.loadFailed')}</p>
                <Button
                  type="button"
                  variant="outline"
                  className="w-fit"
                  onClick={() => {
                    void listQuery.refetch()
                  }}
                >
                  {t('delivery.approvals.list.retry')}
                </Button>
              </div>
            ) : (
              <>
                {/* 批量条不进 DataTable：它是表格之上的独立工具条，与工作台同一份开关 */}
                {renderBatchBar(false)}
                <ApprovalTableView
                  rows={navigableRows}
                  selectedId={requestId}
                  checkedIds={checkedIds}
                  onToggleChecked={toggleRowChecked}
                  onOpen={selectRow}
                  onAction={(id, type) => {
                    mutation.reset()
                    setAction({ type, targetId: id })
                  }}
                  actionPending={mutation.isPending || batchMutation.isPending}
                  loading={listQuery.isLoading}
                  emptyText={
                    isDefaultAllFilter(filters)
                      ? t('delivery.approvals.list.emptyAll')
                      : t('delivery.approvals.list.emptyFiltered')
                  }
                />
              </>
            )}
          </div>
        ) : (
          /* 双栏容器：桌面端左右并排各自滚动，窄屏上下堆叠（队列限高，详情仍在同屏可达）。
             整个工作台常驻挂载——右栏的面板 / 空态与左栏的加载、错误、空态是两条独立的状态线，
             不能让「列表还没回来」把右栏一起摘掉（否则选中态永远等到列表就绪才有处可显）。 */
          <div data-slot="approval-workbench" className="flex min-w-0 flex-col lg:h-full lg:min-h-0 lg:flex-row">
          {/* 左栏队列 */}
          <div
            data-slot="approval-queue"
            className="min-w-0 max-h-[45dvh] overflow-y-auto border-b border-border lg:h-full lg:max-h-none lg:min-h-0 lg:w-[360px] lg:shrink-0 lg:border-b-0 lg:border-r"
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
                  className="w-fit"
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
                  {isDefaultAllFilter(filters)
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
              {/* 批量选择条：吸顶常驻——全选/清除选择控制固定在此；有选择时同条浮出操作区。
                  出现/消失走弹簧滑入滑出（§1 状态突变需连续反馈），reduced-motion 纯淡入。 */}
              {renderBatchBar(true)}
              {/* 行列表挂 AnimatePresence：审批动作成功后行从 pending 视图移除时
                  播 opacity+高度收缩退场（§16 completion 反馈——「已处理掉」的因果链可见）。
                  key 按查询参数重置：翻页/换筛选导致整列替换时不播退场（那是导航不是处理），
                  整树重挂 initial=false 也不播入场；只有同参数视图内的单行增删才播动画。 */}
              <AnimatePresence initial={false} key={JSON.stringify(listParams)}>
                {activeRows.map((row) => renderCard(row))}
              </AnimatePresence>
              </>
            )}
          </div>
          {/* 窄屏不限定详情高度，操作条跟在正文之后自然滚动；桌面只由正文承担滚动。 */}
          <div data-slot="approval-detail-slot" className="min-w-0 lg:min-h-0 lg:flex-1">
            <div
              data-slot="approval-detail-panel"
              className="wrap-anywhere max-lg:[&>[data-slot=approval-detail-scroll]]:overflow-visible lg:flex lg:h-full lg:min-h-0 lg:flex-col"
            >
              {renderDetailBody()}
            </div>
          </div>
        </div>
        )}
      </ListCard>
      {/* 表格模式的详情抽屉：两模式渲染同一个 ApprovalDetail（不复制详情逻辑），
          差别只在「壳」——工作台是常驻右栏，表格是按需滑出的抽屉。
          宽度覆盖掉默认的 sm:max-w-sm(384px)：审批详情里有参数表、证据对照与时间线，
          384px 下三列对照表会被压成竖排。 */}
      <Sheet
        open={drawerOpen}
        onOpenChange={(open) => {
          if (!open) closeDetail()
        }}
        // 非模态：抽屉开着时仍能直接点下一条换详情（审批人是连着的动作，不是一次性表单）
        modal={false}
      >
        <SheetContent
          side="right"
          showOverlay={false}
          onOpenAutoFocus={(event) => {
            // 缓存命中时首个可聚焦元素可能是引用。聚焦抽屉本身，避免自动弹出预览并吃掉第一次 Esc。
            if (event.target instanceof HTMLElement) {
              event.preventDefault()
              event.target.focus({ preventScroll: true })
            }
          }}
          onInteractOutside={(event) => {
            if (referencePanelOpen() || isReferenceTarget(event.target)) event.preventDefault()
          }}
          onEscapeKeyDown={(event) => {
            if (referencePanelOpen()) event.preventDefault()
          }}
          className="gap-0 p-0 [&_[data-slot=approval-detail-headline]]:pr-10 data-[side=right]:w-full data-[side=right]:sm:max-w-[560px]"
          aria-describedby={undefined}
        >
          <SheetTitle className="sr-only">{t('delivery.approvals.detail.title')}</SheetTitle>
          {/* 与工作台右栏共享同一锚点：测试与读屏按锚点找详情，换视图不该换语义 */}
          <div data-slot="approval-detail-panel" className="flex h-full min-h-0 flex-col">
            {renderDetailBody()}
          </div>
        </SheetContent>
      </Sheet>
      {/* 单条审批确认（批准 / 拒绝 / 撤回）：行内快操作、详情面板与快捷键共用同一弹窗，
          目标随动作携带。这是真正的二次确认，继续用模态。 */}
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
