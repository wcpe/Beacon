import { useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@beacon/ui'

import { ApiClientError, fetchLobbyClusters, fetchNamespaces, fetchZoneTree } from '../../api/cluster'
import { CONTROL_PLANE_RESOURCES_QUERY_KEY } from '../../shell/use-control-plane-resources'
import { useFeatureGates } from '../../shell/use-feature-gates'
import { APPROVAL_LABEL_GRID } from './layout'
import { approvalTarget, positiveId, type ApprovalReferenceTarget } from './reference-model'
import {
  readApproval, readAsset, readHealth, readOrder, ReferenceMismatch, topologyInfo, unique, type TopologyTarget,
} from './reference-query-data'

const REF = 'delivery.approvals.reference'
// 短期复用同一目标的结果；窗口切回时不代替用户主动刷新。
const LOOKUP = { staleTime: 30_000, retry: false, refetchOnWindowFocus: false, placeholderData: undefined }

type Field = [label: string, value: ReactNode]
interface Section {
  label: string
  query: Pick<UseQueryResult, 'isFetching' | 'isError' | 'error' | 'data' | 'refetch'>
  fields: Field[]
}

function section<T>(label: string, query: UseQueryResult<T | null>, fields: (value: T) => Field[]): Section {
  // 刷新失败时查询缓存仍有上一次成功的数据，不能把它当作本次的当前信息。
  return { label, query, fields: query.isSuccess && query.data !== null ? fields(query.data) : [] }
}

function issue(error: unknown): string {
  if (error === null) return 'missing'
  if (error instanceof ReferenceMismatch) return 'mismatch'
  if (error instanceof ApiClientError) {
    if (error.status === 401 || error.status === 403) return 'forbidden'
    if (error.status === 404) return 'missing'
    if (error.status === 409) return 'mismatch'
  }
  return 'unavailable'
}

function time(locale: string, value?: string | number | null): string | null {
  if (!value) return null
  const date = new Date(value)
  return Number.isFinite(date.getTime())
    ? new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'medium' }).format(date)
    : null
}

function Results({ sections }: { sections: Section[] }) {
  const { t } = useTranslation()
  const busy = sections.some(({ query }) => query.isFetching)
  const failed = sections.some(({ query }) => query.isError || query.data === null)
  const rows = sections.flatMap(({ label, query, fields }): Field[] => {
    if (!query.isError && query.data !== null) return fields
    return [[label, <span role="alert" className="text-ink-2">{t(`${REF}.${issue(query.error)}`)}</span>]]
  })
  return (
    <div className="grid min-w-0 gap-2 text-xs">
      <div className="flex items-center justify-between gap-2">
        <span role="status" className="font-medium text-ink-2">{t(`${REF}.${busy ? 'loading' : 'current'}`)}</span>
        <Button
          type="button" variant="ghost" size="xs" disabled={busy}
          onClick={() => { for (const { query } of sections) void query.refetch() }}
        >
          <RefreshCw aria-hidden className={busy ? 'size-3 motion-safe:animate-spin' : 'size-3'} />
          {t(failed ? 'delivery.approvals.list.retry' : 'common.refresh')}
        </Button>
      </div>
      <dl className="grid min-w-0 gap-1.5" aria-busy={busy}>
        {rows.map(([label, value]) => value == null || value === '' ? null : (
          <div key={label} className={APPROVAL_LABEL_GRID}>
            <dt className="text-ink-3">{label}</dt>
            <dd className="min-w-0 text-ink-1 tabular-nums [overflow-wrap:anywhere]">{value}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

function ServerQuery({ server, namespaceName }: Extract<ApprovalReferenceTarget, { kind: 'server' }>) {
  const { t, i18n } = useTranslation()
  const { namespaceId, serverId, rowId } = server
  const asset = useQuery({
    ...LOOKUP, queryKey: ['approval-reference', 'asset', namespaceId, serverId, rowId],
    queryFn: () => readAsset(namespaceId, serverId, rowId),
  })
  const health = useQuery({
    ...LOOKUP, queryKey: ['approval-reference', 'health', namespaceId, serverId, rowId],
    queryFn: () => readHealth(namespaceId, serverId),
  })
  const info = section(t(`${REF}.asset`), asset, (item) => {
    const path = [item.bcClusterName, item.regionName, item.zoneName].filter(Boolean).join(' / ')
    const lobby = item.lobbyClusterId ? `${t(`${REF}.kind.lobby_cluster`)} #${String(item.lobbyClusterId)}` : ''
    return [
      [t(`${REF}.name`), item.displayName === (server.displayName ?? serverId) ? null : item.displayName],
      [t(`${REF}.assetId`), <span className="font-mono">#{item.id}</span>],
      [t(`${REF}.kind.namespace`), `${namespaceName ?? ''} #${String(namespaceId)}`.trim()],
      [t('cluster.servers.columns.kind'), t(`cluster.servers.kind.${item.kind}`, { defaultValue: '—' })],
      [t(`${REF}.placement`), lobby || path || (item.assigned ? '—' : t('delivery.approvals.intent.targetUnassigned'))],
      [t(`${REF}.lifecycle`), item.lifecycle && t(`delivery.approvals.enums.lifecycle.${item.lifecycle}`, { defaultValue: '—' })],
      [t(`${REF}.connection`), t(`${REF}.${item.online ? 'online' : 'offline'}`)],
      [t('delivery.approvals.intent.params.draining'), t(`${REF}.${item.draining ? 'draining' : 'notDraining'}`)],
    ]
  })
  const sample = section(t('cluster.servers.columns.health'), health, (item) => {
    if (asset.isFetching || asset.isPending || issue(asset.error) === 'mismatch') return []
    // 健康端点不带行号。引用指定行号时，刷新失败后保留的旧资产也不能作为本次核对依据。
    if (rowId !== undefined && (!asset.isSuccess || asset.data?.id !== rowId)) return []
    const level = t(`cluster.servers.health.level_${item.level}`, { defaultValue: '—' })
    return [
      [t('cluster.servers.columns.health'), Number.isFinite(item.score) ? `${level} · ${String(item.score)}` : level],
      [t(`${REF}.sampledAt`), time(i18n.language, item.sampledAtMs)],
    ]
  })
  return <Results sections={[info, sample]} />
}

function ApprovalQuery({ requestId }: { requestId: string }) {
  const { t, i18n } = useTranslation()
  const query = useQuery({
    ...LOOKUP, queryKey: ['approval-reference', 'approval', requestId], queryFn: () => readApproval(requestId),
  })
  return <Results sections={[section(t(`${REF}.kind.approval`), query, (row) => [
    [t('delivery.approvals.columns.summary'), row.safeSummary],
    [t('delivery.approvals.columns.status'), t(`delivery.approvals.status.${row.status}`, { defaultValue: '—' })],
    [t('delivery.approvals.filters.risk'), t('delivery.approvals.riskBadge', {
      risk: t(`delivery.approvals.risk.${row.riskLevel}`, { defaultValue: '—' }),
    })],
    [t('delivery.approvals.columns.createdAt'), time(i18n.language, row.createdAt)],
    [t(`${REF}.updatedAt`), time(i18n.language, row.updatedAt)],
    [t('delivery.approvals.columns.expiresAt'), time(i18n.language, row.expiresAt)],
  ])]} />
}

function OrderQuery({ id, namespaceId }: Extract<ApprovalReferenceTarget, { kind: 'change-order' }>) {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const gates = useFeatureGates()
  const allowed = !gates.isLoading && (gates.configDelivery || gates.configDeliveryReadOnly)
  const query = useQuery({
    ...LOOKUP, queryKey: ['approval-reference', 'change-order', id, namespaceId],
    enabled: allowed, queryFn: () => readOrder(id, namespaceId),
  })
  if (!allowed) {
    if (gates.isLoading) return <p role="status" className="text-xs text-ink-3">{t(`${REF}.loading`)}</p>
    const gate = client.getQueryState(CONTROL_PLANE_RESOURCES_QUERY_KEY)
    if (gate?.status === 'error') {
      return (
        <div className="flex items-center justify-between gap-2 text-xs text-ink-2">
          <span role="alert">{t(`${REF}.gate`)} · {t(`${REF}.${issue(gate.error)}`)}</span>
          <Button type="button" variant="ghost" size="xs" onClick={() => {
            void client.refetchQueries({ queryKey: CONTROL_PLANE_RESOURCES_QUERY_KEY, exact: true })
          }}>{t('delivery.approvals.list.retry')}</Button>
        </div>
      )
    }
    return <p role="status" className="text-xs text-ink-3">{t(`${REF}.disabled`)}</p>
  }
  return <Results sections={[section(t(`${REF}.kind.change-order`), query, (order) => [
    [t(`${REF}.name`), order.title],
    [t(`${REF}.kind.namespace`), `#${String(order.namespaceId)}`],
    [t('delivery.approvals.columns.status'), t(`delivery.changes.status.${order.status}`, { defaultValue: '—' })],
    [t(`${REF}.batches`), order.batches],
    [t(`${REF}.items`), order.items],
    [t(`${REF}.targets`), order.targets],
    [t(`${REF}.updatedAt`), time(i18n.language, order.updatedAt)],
  ])]} />
}

// 复用名称解析器的原始查询键，只在当前观察者中选出目标节点，刷新不会改写审批证据。
function NamespaceQuery({ id }: { id: number }) {
  const { t } = useTranslation()
  const query = useQuery({
    ...LOOKUP, queryKey: ['approvals', 'names', 'namespaces'], queryFn: fetchNamespaces,
    select: ({ items }) => unique(items, (item) => item.id === id),
  })
  return <Results sections={[section(t(`${REF}.kind.namespace`), query, (item) => [
    [t(`${REF}.kind.namespace`), `#${String(id)}`],
    [t(`${REF}.name`), item.displayName],
    [t('delivery.approvals.intent.params.namespaceCode'), item.code ?? item.name],
    [t(`${REF}.lifecycle`), item.lifecycle && t(`delivery.approvals.enums.lifecycle.${item.lifecycle}`, { defaultValue: '—' })],
    [t(`${REF}.serverCount`), item.serverCount],
    [t(`${REF}.clusterCount`), item.bcClusterCount],
  ])]} />
}

function LobbyQuery({ id, namespaceId }: TopologyTarget) {
  const { t } = useTranslation()
  const query = useQuery({
    ...LOOKUP, queryKey: ['approvals', 'names', 'lobby-clusters', namespaceId], queryFn: () => fetchLobbyClusters(namespaceId),
    select: ({ items }) => unique(items, (item) => item.namespaceId === namespaceId && item.id === id),
  })
  return <Results sections={[section(t(`${REF}.kind.lobby_cluster`), query, (item) => [
    [t(`${REF}.kind.namespace`), `${item.namespaceName} #${String(namespaceId)}`],
    [t('delivery.approvals.columns.status'), t(`${REF}.${item.ready ? 'ready' : 'notReady'}`)],
    [t(`${REF}.memberCount`), item.memberCount],
    [t(`${REF}.schedulableCount`), item.schedulableCount],
  ])]} />
}

function TreeQuery(target: TopologyTarget) {
  const { t } = useTranslation()
  const query = useQuery({
    ...LOOKUP, queryKey: ['approvals', 'names', 'zone-tree', target.namespaceId],
    queryFn: () => fetchZoneTree(target.namespaceId), select: (tree) => topologyInfo(tree, target),
  })
  return <Results sections={[section(t(`${REF}.kind.${target.kind}`), query, (item) => [
    [t(`${REF}.kind.namespace`), `#${String(target.namespaceId)}`],
    [t(`${REF}.placement`), item.path],
    [t(`${REF}.proxyCount`), item.proxyCount],
    [t(`${REF}.regionCount`), item.regionCount],
    [t(`${REF}.zoneCount`), item.zoneCount],
    [t(`${REF}.serverCount`), item.serverCount],
    [t(`${REF}.defaultEntryCount`), item.defaultEntryCount],
  ])]} />
}

/** 触发器只在小窗开启后挂载此组件。范围不可靠时不发请求，尤其不能回落到页眉范围。 */
export function ReferenceQuery({ target }: { target: ApprovalReferenceTarget }) {
  const { t } = useTranslation()
  const invalid = <p role="alert" className="text-xs text-ink-2">{t(`${REF}.mismatch`)}</p>
  if (target.kind === 'server') {
    const { namespaceId, serverId, rowId } = target.server
    if (!positiveId(namespaceId) || (rowId !== undefined && !positiveId(rowId))) return invalid
    if (serverId === '' || serverId.trim() !== serverId || /[,/]|^\.{1,2}$/.test(serverId)) return invalid
    return <ServerQuery {...target} />
  }
  if (target.kind === 'approval') return approvalTarget(target.requestId) ? <ApprovalQuery {...target} /> : invalid
  if (!positiveId(target.id)) return invalid
  if (target.kind === 'namespace') return <NamespaceQuery {...target} />
  if (target.kind === 'change-order') {
    if (target.namespaceId !== null && !positiveId(target.namespaceId)) return invalid
    return <OrderQuery {...target} />
  }
  if (!positiveId(target.namespaceId)) return invalid
  return target.kind === 'lobby_cluster' ? <LobbyQuery {...target} /> : <TreeQuery {...target} />
}
