// 审批中心的「表格」视图（与主从工作台并列的第二形态）。
//
// 为什么需要它：工作台是为「逐条细看」设计的（每次只展开一条），但当待办积压到几十条时，
// 审批人想做的是「横着比一遍再决定先处理谁」——看谁风险高、谁快过期、谁和我无关。
// 卡片流做不到横向对齐，表格可以。
//
// 职责边界：本组件只负责呈现与行级交互，**不**持有任何数据 / 选择 / 详情状态——
// 队列数据、勾选集、当前选中、动作确认全部由页面（pages/approvals.tsx）持有，
// 否则两种视图会各自维护一份状态，切换视图时勾选与选中就对不上。
import { useTranslation } from 'react-i18next'
import { ShieldAlert } from 'lucide-react'

import type { ApprovalRequest } from '@beacon/contracts'

import { Badge, Button, Checkbox, type DataTableColumn } from '@beacon/ui'

import PageDataTable from '../shared/page-data-table'
import { useListNameResolver } from './name-resolution'
import { aggregatedDriftCount } from './evidence'
import type { ApprovalAction } from './detail-panel'
import {
  compactId,
  formatExpiryCountdown,
  formatRelativeTime,
  isApprovalExpired,
  principalLabel,
  riskBadgeLabel,
  riskBadgeVariant,
  statusLabel,
  summaryLabel,
} from './labels'

export interface ApprovalTableViewProps {
  /** 表格行（顺序由页面决定：可审批行在前、已过期 pending 行排在末尾） */
  rows: ApprovalRequest[]
  /** 当前选中的申请编号（详情抽屉里看的那条） */
  selectedId: string | undefined
  /** 勾选集（批量拒绝用） */
  checkedIds: ReadonlySet<string>
  onToggleChecked: (id: string) => void
  /** 点行：选中并打开详情抽屉 */
  onOpen: (id: string) => void
  /** 行内动作入口（拒绝）；真正的执行仍由页面走确认弹窗 */
  onAction: (id: string, action: ApprovalAction) => void
  /** 有动作或批量动作在途时禁止重复点击 */
  actionPending: boolean
  /** 数据加载中：交给 DataTable 只替换数据区，表头与列宽不动 */
  loading: boolean
  /** 空态文案（由页面按当前筛选是「全局无待办」还是「筛选无结果」传入） */
  emptyText: string
}

/**
 * 行样式：选中态优先（「抽屉里看的就是这条」），未选中时让风险语义占位。
 * 与工作台卡片行同一口径，避免两种视图对同一行的强调程度不同。
 *
 * 底色与竖条都作用在首个单元格上：表格行本身没有边框，
 * 竖条只有落在 td 上才贴着行首，而不是浮在表格外框之外。
 */
function rowClassNameOf(row: ApprovalRequest, selectedId: string | undefined): string {
  const selected = row.requestId === selectedId
  const expired = row.status === 'pending' && isApprovalExpired(row)
  // 类名必须写全字面量：Tailwind 只认源码里出现过的完整类名，
  // 用模板拼 `[&>td:first-child]:${x}` 会让 CSS 根本不生成
  const edge = selected
    ? '[&>td:first-child]:border-l-[3px] [&>td:first-child]:border-l-brand'
    : row.riskLevel === 'critical'
      ? '[&>td:first-child]:border-l-2 [&>td:first-child]:border-l-crit'
      : row.riskLevel === 'high'
        ? '[&>td:first-child]:border-l-2 [&>td:first-child]:border-l-warn'
        : '[&>td:first-child]:border-l-2 [&>td:first-child]:border-l-transparent'
  return [
    edge,
    selected ? 'bg-brand-50 hover:bg-brand-50' : '',
    // 过期行整体降透明度：「这条已经不该处理了」先于内容被感知
    expired ? 'opacity-60' : '',
  ]
    .filter((part) => part !== '')
    .join(' ')
}

export default function ApprovalTableView({
  rows,
  selectedId,
  checkedIds,
  onToggleChecked,
  onOpen,
  onAction,
  actionPending,
  loading,
  emptyText,
}: ApprovalTableViewProps) {
  const { t } = useTranslation()
  // 摘要里可能带命名空间 / 服务器显示名：与工作台共用同一解析器，两视图文案才不会打架
  const resolver = useListNameResolver()

  const columns: DataTableColumn<ApprovalRequest>[] = [
    {
      // 勾选列：仅 pending 且可拒绝的行有勾选框（批量拒绝通道），其余行留空占位保持对齐
      header: <span className="sr-only">{t('delivery.approvals.table.col.select')}</span>,
      headClassName: 'w-8',
      className: 'w-8',
      cell: (row) => {
        const selectable = row.status === 'pending' && row.canReject === true
        return (
          <span className="flex size-4 items-center justify-center">
            {selectable ? (
              <Checkbox
                checked={checkedIds.has(row.requestId)}
                onCheckedChange={() => {
                  onToggleChecked(row.requestId)
                }}
                onClick={(event) => {
                  event.stopPropagation()
                }}
                aria-label={t('delivery.approvals.batch.selectRow', { id: row.requestId })}
              />
            ) : null}
          </span>
        )
      },
    },
    {
      header: t('delivery.approvals.table.col.summary'),
      // 摘要是扫读焦点：给足宽度并且字重高一级，其余列一律小字
      headClassName: 'min-w-[16rem]',
      className: 'max-w-[22rem] overflow-hidden',
      cell: (row) => {
        const summary = summaryLabel(t, row, resolver)
        const drifted = aggregatedDriftCount(row.currentDiff ?? []) > 0
        return (
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="min-w-0 truncate font-medium text-ink-1" title={summary}>
              {summary}
            </span>
            {drifted ? (
              <Badge variant="destructive" className="shrink-0 text-[10px]">
                {t('delivery.approvals.list.driftBadge')}
              </Badge>
            ) : null}
            {/* 失败原因比同行的其它信息都关键，紧跟摘要给出，不让它只活在详情里 */}
            {row.status === 'failed' && row.failureSummary !== undefined && row.failureSummary !== null ? (
              <span className="shrink-0 truncate text-[11px] text-crit" title={row.failureSummary}>
                {row.failureSummary}
              </span>
            ) : null}
          </span>
        )
      },
    },
    {
      header: t('delivery.approvals.table.col.status'),
      cell: (row) => {
        const expired = row.status === 'pending' && isApprovalExpired(row)
        return expired ? (
          <Badge variant="crit">{statusLabel(t, 'expired')}</Badge>
        ) : (
          <Badge variant="outline">{statusLabel(t, row.status)}</Badge>
        )
      },
    },
    {
      header: t('delivery.approvals.table.col.risk'),
      cell: (row) => <Badge variant={riskBadgeVariant(row.riskLevel)}>{riskBadgeLabel(t, row.riskLevel)}</Badge>,
    },
    {
      header: t('delivery.approvals.table.col.reason'),
      // 理由只占一行：完整正文在详情抽屉里，表格给出「值不值得点开」的判断依据即可
      headClassName: 'min-w-[12rem]',
      className: 'max-w-[20rem] overflow-hidden',
      cell: (row) =>
        row.requestReason === '' ? (
          <span className="text-ink-4">—</span>
        ) : (
          <span className="block truncate text-ink-3" title={row.requestReason}>
            {row.requestReason}
          </span>
        ),
    },
    {
      header: t('delivery.approvals.table.col.principal'),
      cell: (row) => (
        <span className="text-ink-3" title={row.requesterId}>
          {principalLabel(t, row.requesterType)} · {compactId(row.requesterId)}
        </span>
      ),
    },
    {
      header: t('delivery.approvals.table.col.createdAt'),
      cell: (row) => {
        // 相对时间扫读、绝对时间与过期倒计时放悬浮：表格里排的是「谁等得最久」
        const expiryText = formatExpiryCountdown(t, row.expiresAt)
        return (
          <span
            className="text-ink-3"
            title={expiryText !== null ? t('delivery.approvals.list.expiryMeta', { time: expiryText }) : undefined}
          >
            {formatRelativeTime(t, row.createdAt)}
          </span>
        )
      },
    },
    {
      header: t('delivery.approvals.table.col.actions'),
      headClassName: 'w-[6.5rem]',
      className: 'w-[6.5rem]',
      cell: (row) => {
        const pending = row.status === 'pending'
        // 过期行的「不能处理了」比「能点什么」更该说清：整行已弱化，这里再补一句小字
        if (pending && isApprovalExpired(row)) {
          return <span className="text-[11px] text-crit">{t('delivery.approvals.table.expiredHint')}</span>
        }
        // 行内**不提供**批准：列表投影不含实时证据，就在列表上批准等于让人闭眼签字。
        // 该约束与工作台卡片同源（pages/approvals.tsx 的 inlineApproveAllowed），
        // 批准的唯一入口是详情抽屉——整行可点，一步就能到。
        if (!pending || row.canReject !== true) {
          return <span className="text-[11px] text-ink-4">—</span>
        }
        return (
          <Button
            type="button"
            size="xs"
            variant="outline"
            disabled={actionPending}
            onClick={(event) => {
              event.stopPropagation()
              onAction(row.requestId, 'reject')
            }}
          >
            {t('delivery.approvals.actions.reject')}
          </Button>
        )
      },
    },
  ]

  return (
    <div
      data-slot="approval-table"
      role="region"
      aria-label={t('delivery.approvals.view.table')}
      tabIndex={0}
      className="min-w-0 overflow-x-auto focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring lg:min-h-0 lg:flex-1 lg:overflow-y-auto"
      onKeyDownCapture={(event) => {
        // 行默认把所有回车当作打开详情；批准组合键不能误开抽屉或触发行内按钮。
        if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
          event.preventDefault()
          event.stopPropagation()
        }
      }}
    >
      {/* 过期分区在表格里**不折叠**：表格本就为「一次看全」而存在，
          折叠反而要求使用者先猜有没有被藏起来的行。过期行排在末尾并由行内小字标注。 */}
      <PageDataTable
        columns={columns}
        rows={rows}
        rowKey={(row) => row.requestId}
        rowClassName={(row) => rowClassNameOf(row, selectedId)}
        rowAttributes={(row) => ({
          // 选中态由属性表达而不是只靠底色：测试与读屏都依赖「哪一行是当前详情」
          ...(row.requestId === selectedId ? { 'data-selected': 'true', 'aria-current': 'true' } : {}),
          'data-request-id': row.requestId,
        })}
        onRowClick={(row) => {
          onOpen(row.requestId)
        }}
        density="compact"
        stickyHeader
        loading={loading}
        emptyText={
          <span className="flex flex-col items-center gap-2 py-6">
            <ShieldAlert className="size-5 text-ink-4" aria-hidden />
            {emptyText}
          </span>
        }
      />
    </div>
  )
}
