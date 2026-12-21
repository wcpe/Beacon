import { useTranslation } from 'react-i18next'
import { TableSkeleton, type DataTableColumn } from '@beacon/ui'
import type { MCPInvocationItem } from '@beacon/contracts'
import CursorPager from '../../features/observability/cursor-pager'
import ListCard from '../../features/shared/list-card'
import PageDataTable from '../../features/shared/page-data-table'
import { formatIso } from '../../features/system/format'
import { McpQuery } from '../mcp-shared/presentation'
import InvocationFilters from './invocation-filters'
import { DANGER_ROW_CLASS, ExecutionPolicy, isDangerous, ResultBadge, RiskBadge } from './invocation-visuals'
import type { useInvocations } from './use-invocations'

export default function InvocationList({ query, filters, update, pager, selectedId, select }: ReturnType<typeof useInvocations>) {
  const { t } = useTranslation()
  const columns: DataTableColumn<MCPInvocationItem>[] = [
    {
      header: t('system.mcpInvocations.columns.createdAt'),
      cell: (row) => <time className="text-xs whitespace-nowrap text-ink-3 tabular-nums" dateTime={row.createdAt}>{formatIso(row.createdAt)}</time>,
    },
    {
      header: t('system.mcpInvocations.columns.clientTool'),
      cell: (row) => <div className="grid min-w-40 max-w-56 gap-0.5">
        <code className="truncate font-medium text-ink-1" title={row.clientId}>{row.clientId}</code>
        <code className="truncate text-[11px] text-ink-3" title={row.toolName}>{row.toolName}</code>
      </div>,
    },
    {
      header: t('system.mcpInvocations.columns.result'),
      cell: (row) => <span title={row.reason ? t(`system.mcpInvocations.reason.${row.reason}`) : undefined}><ResultBadge result={row.result} /></span>,
    },
    { header: t('system.mcpInvocations.columns.riskLevel'), cell: (row) => <RiskBadge level={row.riskLevel} /> },
    { header: t('system.mcpInvocations.policy'), cell: (row) => <ExecutionPolicy policy={row.executionPolicy} /> },
    {
      header: t('system.mcpInvocations.columns.duration'),
      cell: (row) => <span className="whitespace-nowrap text-ink-3 tabular-nums">{t('system.mcpInvocations.durationMs', { count: row.durationMs })}</span>,
    },
  ]
  return (
    <ListCard
      toolbar={<InvocationFilters filters={filters} update={update} />}
      footer={!query.isPending && (pager.canPrev || query.data?.nextCursor)
        ? <CursorPager {...pager} cold={false} /> : undefined}
    >
      <McpQuery query={query} skeleton={<TableSkeleton columns={columns.length} rows={8} />}>
        {({ items }) => items.length === 0 ? (
          <div className="grid gap-2 py-8 text-center text-sm text-ink-3">
            <p>{filters.dangerOnly ? t('system.mcpInvocations.danger.empty') : t('system.mcpInvocations.empty')}</p>
            <p className="text-xs">{t('system.mcpInvocations.emptyHint')}</p>
          </div>
        ) : (
          <PageDataTable
            density="compact" stickyHeader rows={items} columns={columns}
            rowKey={(row) => row.invocationId} onRowClick={(row) => { select(row.invocationId) }}
            rowClassName={(row) => {
              if (row.invocationId === selectedId) return 'bg-brand-50/60'
              return isDangerous(row) ? DANGER_ROW_CLASS : undefined
            }}
          />
        )}
      </McpQuery>
    </ListCard>
  )
}
