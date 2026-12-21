import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ArrowRight, Handshake } from 'lucide-react'
import { Badge, Button, Input, TableSkeleton } from '@beacon/ui'
import type { NamespaceItem, NamespaceTrustItem } from '@beacon/contracts'

import { fetchServers } from '../../api/cluster'
import { fetchTrusts } from '../../api/system'
import { isActiveNamespace, Retry } from '../../features/env/resource-directory'
import LifecycleApprovalControl from '../../features/lifecycle/approval-control'
import Pager from '../../features/observability/pager'
import { formatIso } from '../../features/system/format'

interface NamespaceDetailPanelProps {
  item: NamespaceItem
  onGrant: () => void
  onRevoke: (trust: NamespaceTrustItem) => void
  onRotate: () => void
  onEdit: () => void
}

export const capabilityLabels = {
  schedule: 'system.namespaces.trusts.capabilitySchedule',
  message: 'system.namespaces.trusts.capabilityMessage',
  agent_ops: 'system.namespaces.trusts.capabilityAgentOps',
}
const PER_PAGE = 6

export function LifecycleBadge({ item }: { item: NamespaceItem }) {
  const { t } = useTranslation()
  const lifecycle = item.lifecycle ?? 'active'
  return <Badge variant={lifecycle === 'tombstoned' ? 'off' : isActiveNamespace(item) ? 'ok' : 'warn'}>{t(`system.resources.statuses.${lifecycle}`)}</Badge>
}

function Members({ namespaceId }: { namespaceId: number }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const params = { namespaceId, keyword: keyword.trim(), page, pageSize: PER_PAGE, lifecycleStatus: 'all' as const }
  const query = useQuery({ queryKey: ['namespaces', 'members', params], queryFn: () => fetchServers(params) })
  const total = query.data?.total ?? 0
  return (
    <div className="grid gap-2 border-t border-border pt-3">
      <h3 className="text-[13px] font-semibold text-ink-1">{t('system.resources.members')}</h3>
      <Input aria-label={t('system.resources.searchMembers')} placeholder={t('system.resources.searchMembers')} value={keyword}
        onChange={(event) => { setKeyword(event.target.value); setPage(1) }} />
      {query.isLoading ? <TableSkeleton columns={2} rows={2} /> : query.isError ? <Retry error={query.error} retry={() => { void query.refetch() }} /> : (
        <div className="flex flex-wrap gap-1.5">
          {!total && <p className="text-xs text-ink-3">{t(keyword.trim() ? 'system.resources.noMatches' : 'system.resources.emptyMembers')}</p>}
          {query.data?.items.filter((server) => server.namespaceId === namespaceId).map((server) => (
            <span key={server.id} className="min-w-0 break-all rounded-md bg-surface-2 px-2 py-1 text-xs text-ink-2">
              {server.displayName && server.displayName !== server.serverId && `${server.displayName} · `}<code>{server.serverId}</code>
            </span>
          ))}
        </div>
      )}
      {total > PER_PAGE && <Pager page={page} total={total} pageCount={Math.ceil(total / PER_PAGE)} onPageChange={setPage} />}
    </div>
  )
}

function Relations({ item, onGrant, onRevoke }: Pick<NamespaceDetailPanelProps, 'item' | 'onGrant' | 'onRevoke'>) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [direction, setDirection] = useState('both')
  const [capability, setCapability] = useState('')
  const [status, setStatus] = useState('')
  const params = {
    namespaceId: direction === 'both' ? item.id : undefined,
    fromNamespaceId: direction === 'outgoing' ? item.id : undefined,
    toNamespaceId: direction === 'incoming' ? item.id : undefined,
    status, capability, page, pageSize: PER_PAGE,
  }
  const query = useQuery({ queryKey: ['namespace-trusts', params], queryFn: () => fetchTrusts(params) })
  const total = query.data?.total ?? 0
  const filterClass = 'min-w-0 rounded-lg border border-input bg-card px-2 py-1.5 text-xs text-ink-2 focus-visible:ring-2 focus-visible:ring-ring'
  return (
    <div className="grid gap-2 border-t border-border pt-3">
      <div className="flex flex-wrap items-center gap-2">
        <Handshake className="size-4 text-ink-4" aria-hidden />
        <h3 className="text-[13px] font-semibold text-ink-1">{t('system.namespaces.relationsTitle')}</h3>
        {isActiveNamespace(item) && <Button size="sm" variant="outline" className="ml-auto h-7" onClick={onGrant}>{t('system.namespaces.trusts.grant')}</Button>}
      </div>
      <div className="flex flex-wrap gap-2">
        <select className={filterClass} aria-label={t('system.resources.trustDirection')} value={direction} onChange={(event) => { setPage(1); setDirection(event.target.value) }}>
          <option value="both">{t('system.resources.both')}</option>
          <option value="outgoing">{t('system.resources.outbound')}</option>
          <option value="incoming">{t('system.resources.inbound')}</option>
        </select>
        <select className={filterClass} aria-label={t('system.namespaces.trusts.capability')} value={capability} onChange={(event) => { setPage(1); setCapability(event.target.value) }}>
          <option value="">{t('system.namespaces.trusts.filterCapability')}</option>
          {Object.entries(capabilityLabels).map(([key, label]) => <option key={key} value={key}>{t(label)}</option>)}
        </select>
        <select className={filterClass} aria-label={t('system.namespaces.trusts.status')} value={status} onChange={(event) => { setPage(1); setStatus(event.target.value) }}>
          <option value="">{t('system.namespaces.trusts.filterStatus')}</option>
          <option value="active">{t('system.namespaces.trusts.statusActive')}</option>
          <option value="revoked">{t('system.namespaces.trusts.statusRevoked')}</option>
        </select>
      </div>
      {query.isLoading ? <TableSkeleton columns={2} rows={2} /> : query.isError ? <Retry error={query.error} retry={() => { void query.refetch() }} /> : !total ? (
        <p className="rounded-lg bg-surface-2 px-3 py-2.5 text-xs text-ink-3">{t(status || capability || direction !== 'both' ? 'system.resources.noMatches' : 'system.namespaces.noRelations')}</p>
      ) : query.data?.items.map((tr) => {
        const outbound = tr.fromNamespaceId === item.id
        if (!outbound && tr.toNamespaceId !== item.id) return null
        return (
          <div key={tr.id} className="grid gap-1.5 break-all rounded-lg bg-surface-2 px-3 py-2.5">
            <div className="flex flex-wrap items-center gap-1.5 text-sm font-medium text-ink-1">
              <Badge variant="outline">{t(outbound ? 'system.resources.outbound' : 'system.resources.inbound')}</Badge>
              <span>{tr.fromNamespaceName}</span><ArrowRight className="size-3.5 text-ink-4" aria-hidden /><span>{tr.toNamespaceName}</span>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="text-ink-3">{t(capabilityLabels[tr.capability])}</span>
              <Badge variant={tr.status === 'active' ? 'ok' : 'off'}>{t(tr.status === 'active' ? 'system.namespaces.trusts.statusActive' : 'system.namespaces.trusts.statusRevoked')}</Badge>
              {tr.status === 'active' && item.lifecycle !== 'tombstoned' && <Button size="sm" variant="ghost" className="ml-auto h-7" onClick={() => { onRevoke(tr) }}>{t('system.namespaces.trusts.revoke')}</Button>}
            </div>
            <p className="text-xs text-ink-3">{tr.status === 'active' ? tr.note : tr.revokeReason}</p>
          </div>
        )
      })}
      {total > PER_PAGE && <Pager page={page} total={total} pageCount={Math.ceil(total / PER_PAGE)} onPageChange={setPage} />}
    </div>
  )
}

export default function NamespaceDetailPanel({ item, onGrant, onRevoke, onRotate, onEdit }: NamespaceDetailPanelProps) {
  const { t } = useTranslation()
  const active = isActiveNamespace(item)
  return (
    <div className="grid min-w-0 gap-3 text-sm">
      <div className="grid gap-1">
        <div className="flex flex-wrap items-start gap-2">
          <div className="grid min-w-0 flex-1 gap-0.5 break-all">
            <div className="text-[15px] font-semibold text-ink-1">{item.displayName ?? item.name}</div>
            <code className="text-xs text-ink-4">{item.code ?? item.name}</code>
          </div>
          <LifecycleBadge item={item} />
          {active && <Button size="sm" variant="outline" className="h-7" onClick={onEdit}>{t('system.namespaces.edit')}</Button>}
        </div>
        <span className="text-[11px] text-ink-4">{t('system.namespaces.codeImmutableHint')}</span>
        {item.description && <p className="break-words text-ink-2">{item.description}</p>}
        <div className="flex flex-wrap gap-2 text-xs text-ink-3">
          <span>{t('system.resources.env')}</span>
          {item.envId ? <Link className="break-all text-brand hover:underline" to={`/envs?envId=${String(item.envId)}`}>{item.envName ?? `#${String(item.envId)}`}</Link> : <span>{t('system.resources.unassigned')}</span>}
          <span className="ml-auto">{t('system.namespaces.columns.createdAt')} · {formatIso(item.createdAt)}</span>
        </div>
      </div>
      <div className="grid grid-cols-3 gap-2">
        {([['serverCount', item.serverCount], ['bcClusterCount', item.bcClusterCount], ['trustCount', item.activeTrustCount]] as const).map(([name, value]) => (
          <div key={name} className="grid gap-1 rounded-lg bg-surface-2 px-3 py-2">
            <span className="text-xs text-ink-4">{t(`system.namespaces.columns.${name}`)}</span>
            <span className="text-base font-semibold text-ink-1 tnum">{value}</span>
          </div>
        ))}
      </div>
      <Members namespaceId={item.id} />
      <Relations item={item} onGrant={onGrant} onRevoke={onRevoke} />
      <div className="grid gap-2 rounded-lg border border-border bg-surface-1 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-[13px] font-semibold text-ink-1">{t('system.resources.lifecycle')}</span>
          {item.lifecycle !== 'tombstoned' && <LifecycleApprovalControl key={item.lifecycle} subject="namespace" id={item.id} stableID={item.code ?? item.name} lifecycle={item.lifecycle} />}
        </div>
        <span className="text-xs text-ink-3">{t(item.lifecycle === 'tombstoned' ? 'system.resources.tombstone' : !active ? 'system.resources.inactive' : 'system.resources.approvalRequired')}</span>
        {item.tombstone?.tombstoneReason && <p className="break-words text-xs text-ink-2">{item.tombstone.tombstoneReason}</p>}
      </div>
      {active && <div className="grid gap-2 rounded-lg border border-border bg-surface-1 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-[13px] font-semibold text-ink-1">{t('system.namespaces.token.title')}</span>
          <Button size="sm" variant="outline" className="h-7" onClick={onRotate}>{t('system.namespaces.token.rotate')}</Button>
        </div>
        <span className="text-xs text-ink-3">{t('system.namespaces.token.rotateHint')}</span>
      </div>}
    </div>
  )
}
