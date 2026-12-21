import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity, Ban, Bot, KeyRound, Search } from 'lucide-react'
import type { MCPClientItem, MCPConfigView } from '@beacon/contracts'
import { Badge, Button, Input, TableSkeleton, type DataTableColumn } from '@beacon/ui'
import { fetchMcpClient, fetchMcpClients, type MCPClientQuery } from '../../api/mcp'
import FilterSelect from '../../features/observability/filter-select'
import Pager from '../../features/observability/pager'
import ListCard from '../../features/shared/list-card'
import PageDataTable from '../../features/shared/page-data-table'
import { formatIso } from '../../features/system/format'
import { McpQuery, Metrics, useMcpParams } from '../mcp-shared/presentation'
import { Workspace } from '../mcp-shared/workspace'
import type { ClientAction } from './client-actions'
import DetailPanel, { toolCount } from './detail-panel'

const PAGE_SIZE = 20
const EMPTY = { keyword: '', profile: 'all', status: 'all' }

interface Props {
  config?: MCPConfigView
  onAction: (action: ClientAction) => void
}

export default function ClientDirectory({ config, onAction }: Props) {
  const { t } = useTranslation()
  const { params, change } = useMcpParams()
  const selected = params.get('client') ?? ''
  const [filters, setFilters] = useState(EMPTY)
  const [page, setPage] = useState(1)
  const { keyword, profile, status } = filters
  const request: MCPClientQuery = {
    page, pageSize: PAGE_SIZE, keyword: keyword.trim(),
    profile: profile === 'observer' || profile === 'automation' ? profile : undefined,
    status: status === 'active' || status === 'revoked' ? status : undefined,
  }
  const filtered = keyword.trim() !== '' || profile !== 'all' || status !== 'all'
  const list = useQuery({ queryKey: ['mcp-clients', 'list', request], queryFn: () => fetchMcpClients(request) })
  const rows = list.isSuccess ? list.data.items : undefined
  const total = list.isSuccess ? list.data.total : undefined
  const onPage = rows?.find((row) => row.clientId === selected)
  // 深链可能指向任意页，不能用「首页找不到」代替单条查询的结果。
  const detail = useQuery({
    queryKey: ['mcp-clients', 'detail', selected], queryFn: () => fetchMcpClient(selected),
    enabled: selected !== '' && !onPage,
  })
  const close = () => { change({ client: undefined }) }
  function update(patch: Partial<typeof EMPTY>) {
    setPage(1)
    setFilters({ ...filters, ...patch })
    close()
  }
  const renderDetail = (item: MCPClientItem) => <DetailPanel item={item} config={config} onAction={onAction} />
  return (
    <>
      <Metrics items={[
        { label: t(`system.mcpClients.summary.${filtered ? 'matches' : 'total'}`), value: total, icon: <Bot /> },
        { label: t('system.mcpClients.summary.active'), value: rows?.filter((row) => row.status === 'active').length, icon: <Activity />, color: 'text-ok' },
        { label: t('system.mcpClients.summary.automation'), value: rows?.filter((row) => row.profile === 'automation').length, icon: <KeyRound />, color: 'text-brand' },
        { label: t('system.mcpClients.summary.revoked'), value: rows?.filter((row) => row.status === 'revoked').length, icon: <Ban />, color: 'text-crit' },
      ]} />
      <Workspace
        icon={<Bot />} title={t('system.mcpClients.detailTitle')} hint={t('system.mcpClients.selectHint')} onClose={close}
        detail={!selected ? null : onPage ? renderDetail(onPage) : <McpQuery query={detail}>{renderDetail}</McpQuery>}
      >
        <ListCard
          toolbar={<div className="grid min-w-0 gap-2.5">
            <div className="flex flex-wrap items-center justify-between gap-1">
              <h2 className="text-sm font-semibold text-ink-1">{t('system.mcpClients.listTitle')}</h2>
              {filtered && <Button variant="ghost" size="sm" onClick={() => { update(EMPTY) }}>{t('observability.common.filterReset')}</Button>}
            </div>
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <label className="relative min-w-0 flex-[1_1_14rem]">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-ink-4" />
                <Input className="pl-8" aria-label={t('system.mcpClients.search')} placeholder={t('system.mcpClients.placeholder')}
                  value={keyword} onChange={(event) => { update({ keyword: event.target.value }) }} />
              </label>
              <FilterSelect value={profile} label={t('system.mcpClients.columns.profile')} onChange={(value) => { update({ profile: value }) }}
                options={['observer', 'automation'].map((value) => ({ value, label: t(`system.mcpClients.profile.${value}`) }))} />
              <FilterSelect value={status} label={t('system.mcpClients.columns.status')} onChange={(value) => { update({ status: value }) }}
                options={['active', 'revoked'].map((value) => ({ value, label: t(`system.mcpClients.status.${value}`) }))} />
            </div>
          </div>}
          footer={total !== undefined && (total > 0 || page > 1) ? (
            <Pager page={page} total={total} pageCount={Math.max(1, Math.ceil(total / PAGE_SIZE))}
              onPageChange={(next) => { close(); setPage(next) }} />
          ) : undefined}
        >
          <McpQuery query={list} skeleton={<TableSkeleton columns={5} rows={6} />}>
            {({ items }) => items.length === 0 ? (
              <p className="py-8 text-center text-sm text-ink-3">{t(`system.mcpClients.${filtered || page > 1 ? 'noMatches' : 'empty'}`)}</p>
            ) : (
              <ClientTable items={items} config={config} selected={selected} onSelect={(row) => { change({ client: row.clientId }) }} />
            )}
          </McpQuery>
        </ListCard>
      </Workspace>
    </>
  )
}

function ClientTable({ items, config, selected, onSelect }: {
  items: MCPClientItem[]; config?: MCPConfigView; selected: string; onSelect: (row: MCPClientItem) => void
}) {
  const { t } = useTranslation()
  const columns: DataTableColumn<MCPClientItem>[] = [
    { header: t('system.mcpClients.columns.displayName'), cell: (row) => (
      <div className="grid max-w-56 gap-0.5">
        <span className="truncate text-sm font-medium text-ink-1" title={row.displayName}>{row.displayName}</span>
        <code className="truncate text-[11px] text-ink-4" title={row.clientId}>{row.clientId}</code>
      </div>
    ) },
    { header: t('system.mcpClients.columns.profile'), cell: (row) => (
      <Badge variant={row.profile === 'automation' ? 'brand' : 'outline'}>{t(`system.mcpClients.profile.${row.profile}`)}</Badge>
    ) },
    { header: t('system.mcpClients.columns.status'), cell: (row) => (
      <Badge variant={row.status === 'active' ? 'ok' : 'crit'}>{t(`system.mcpClients.status.${row.status}`)}</Badge>
    ) },
    { header: t('system.mcpClients.tools'), cell: (row) => <span className="tabular-nums text-ink-2">{toolCount(row, config) ?? '—'}</span> },
    { header: t('system.mcpClients.updatedAt'), cell: (row) => <span className="whitespace-nowrap text-ink-3">{formatIso(row.updatedAt)}</span> },
  ]
  return <PageDataTable density="compact" stickyHeader rows={items} columns={columns} onRowClick={onSelect}
    rowKey={(row) => row.clientId} rowClassName={(row) => row.clientId === selected ? 'bg-brand-50/60' : undefined} />
}
