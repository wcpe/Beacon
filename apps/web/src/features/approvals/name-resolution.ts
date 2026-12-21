// 审批显示名解析层（客户端富化，零后端改动）：
// 审批证据链只带机器标识（`命名空间=3`、`服务 26=game-1`、`targetId=1`），
// 而 namespaces / zone-tree / lobby-clusters / servers 这些读接口本来就有 displayName。
// 这里把 id 映射成可读名；任何一路拉取失败都只让对应映射为空并回落原值——
// 富化是增强，不是硬依赖，绝不能让详情渲染不出来。
import { useMemo } from 'react'
import { skipToken, useQuery } from '@tanstack/react-query'

import type { ApprovalRequest } from '@beacon/contracts'

import { fetchLobbyClusters, fetchNamespaces, fetchServers, fetchZoneTree } from '../../api/cluster'
import { positiveId } from './reference-model'

/** 只保留速查需要的身份与摘要，不把整份快照传给浮层。 */
export interface ApprovalServerRef {
  namespaceId: number
  serverId: string
  rowId?: number
  displayName?: string
  kind?: string
  zoneName?: string
  regionName?: string
  bcClusterName?: string
  online?: boolean
  draining?: boolean
  lifecycle?: string
  source: 'snapshot' | 'asset' | 'request'
}

/** 显示名解析器：所有方法都可安全调用，解析不到时原样回落。 */
export interface ApprovalNameResolver {
  namespaceId: number | null
  /** 没有范围可能是全局申请，也可能是相互矛盾的范围；后者不得按全局查询。 */
  namespaceConflict?: true
  serverRef: (id: number | string) => ApprovalServerRef | null
  targetPath: (kind: string, id: number) => string | null
  zoneRegionId: (zoneId: number) => number | null
  /** namespace 数字主键 → 显示名；未知返回 null（调用点自行决定回落形态） */
  namespaceName: (id: number | null | undefined) => string | null
  /** 拓扑目标（zone / region / bc_cluster / lobby_cluster）→ 显示名；未知返回 null */
  targetName: (kind: string | null | undefined, id: number | null | undefined) => string | null
  /** 服务器（行主键或业务 serverId 均可）→ `显示名 (serverId)`；未知返回原值 */
  serverName: (id: number | string | null | undefined) => string | null
  /** 证据行 label 里的 `服务 {rowId}` 提主键用 */
  serverRowIdFromLabel: (label: string) => number | null
  /**
   * 判断一个裸 token（无 `server_id=` 前缀）是否是已知服务器业务 id。
   * 自由文本（时间线 note / 理由）里常直接写 `lobby-1` 这类业务 id；
   * 是已知服务器时返回规范化 serverId 供站内引用，未知返回 null。
   */
  bareServerRef: (token: string) => string | null
}

/** 证据标签必须符合服务端约定；批次、资源版本等数字不是服务器行号。 */
export function serverRowIdFromLabel(label: string): number | null {
  return positiveId(/^服务 (\d+)(?: 当前生命周期)?$/.exec(label)?.[1])
}

// 仅接受能作为单个查询标识的值。未知格式保留原文，不拼成查询参数。
function businessId(value: unknown): string | null {
  return typeof value === 'string' && /^[\p{L}\p{N}_-][\p{L}\p{N}_.-]{0,127}$/u.test(value) ? value : null
}

/** 服务器资源的纯数字列表是行号；其他值只可能是单一业务编号。 */
export function serverResourceIds(resourceId: string): (string | number)[] {
  if (/^\d+(?:,\d+)*$/.test(resourceId)) {
    const ids = resourceId.split(',').map(positiveId)
    return ids.every((id): id is number => id !== null) ? ids : []
  }
  return businessId(resourceId) === null ? [] : [resourceId]
}

export interface EmbeddedServerEntry {
  rowId: number | null
  namespaceId: number | null
  serverId: string | null
  displayName: string | null
  zoneId: number | null
  bcClusterId: number | null
  kind?: string
  online?: boolean
  draining?: boolean
  lifecycle?: string
}

function readSnapshot(value: unknown): EmbeddedServerEntry | null {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
  const shape = value as Record<string, unknown>
  const rowId = positiveId(shape.id)
  const serverId = businessId(shape.serverId)
  if (rowId === null && serverId === null) return null
  return {
    rowId, serverId,
    namespaceId: positiveId(shape.namespaceId),
    displayName: typeof shape.displayName === 'string' && shape.displayName !== '' ? shape.displayName : null,
    zoneId: positiveId(shape.zoneId),
    bcClusterId: positiveId(shape.bcClusterId),
    ...(typeof shape.kind === 'string' && { kind: shape.kind }),
    ...(typeof shape.online === 'boolean' && { online: shape.online }),
    ...(typeof shape.draining === 'boolean' && { draining: shape.draining }),
    ...(typeof shape.lifecycle === 'string' && { lifecycle: shape.lifecycle }),
  }
}

/** 同时兼容服务器单对象和批量快照；保留缺失、非法字段的区别，供作用域和归属分别判断。 */
export function serverSnapshotCandidates(payload: Record<string, unknown> | undefined): unknown[] {
  if (!payload) return []
  const values: unknown[] = []
  for (const value of [payload.server, payload.serverSnapshot]) {
    if (Array.isArray(value)) {
      for (const item of value) values.push(item)
    } else if (value !== undefined) {
      values.push(value)
    }
  }
  return values
}

export function embeddedServerEntries(payload: Record<string, unknown> | undefined): EmbeddedServerEntry[] {
  return serverSnapshotCandidates(payload).map(readSnapshot).filter((entry) => entry !== null)
}

interface ServerRefs {
  rowIds: number[]
  serverIds: string[]
  snapshots: EmbeddedServerEntry[]
}

/** 兼容只有差异行的历史申请。两侧都要核对，避免同一行号的不同业务编号被覆盖。 */
function evidenceLines(row: ApprovalRequest) {
  const lines = [...(row.frozenPayloadSummary ?? []), ...(row.currentFactsSummary ?? [])]
  for (const { label, snapshot, current } of row.currentDiff ?? []) {
    lines.push({ label, value: snapshot })
    if (current !== snapshot) lines.push({ label, value: current })
  }
  return lines
}

/** 不继承页眉。历史记录缺范围时，只采信同一份申请中明确且一致的范围线索。 */
function approvalNamespaceId(row: ApprovalRequest | undefined): number | null | 'conflict' {
  if (!row) return null
  const sources = [row.namespaceId, row.frozenPayload?.namespaceId]
  for (const entry of serverSnapshotCandidates(row.frozenPayload)) {
    if (typeof entry === 'object' && entry !== null && 'namespaceId' in entry) sources.push(entry.namespaceId)
  }
  for (const line of evidenceLines(row)) {
    if (line.label === '命名空间' && /^\d+$/.test(line.value)) sources.push(line.value)
  }
  let scope: number | null = null
  for (const source of sources) {
    if (source === null || source === undefined) continue
    const id = positiveId(source)
    if (id === null || (scope !== null && scope !== id)) return 'conflict'
    scope = id
  }
  return scope
}

/** 只从结构化申请参数和服务器证据取候选，绝不把自由文本直接发给资产接口。 */
function collectServerRefs(row: ApprovalRequest): ServerRefs {
  const rowIds = new Set<number>()
  const serverIds = new Set<string>()
  const add = (value: unknown) => {
    if (typeof value === 'number') {
      if (positiveId(value) !== null) rowIds.add(value)
    } else {
      const id = businessId(value)
      if (id !== null) serverIds.add(id)
    }
  }
  const payload = row.frozenPayload
  if (row.resourceType === 'server') serverResourceIds(row.resourceId).forEach(add)
  if ((payload?.targetKind ?? payload?.targetType) === 'server') {
    if (typeof payload?.targetId === 'string') serverResourceIds(payload.targetId).forEach(add)
    else add(payload?.targetId)
  }
  add(payload?.serverId)
  add(positiveId(payload?.serverRowId))
  if (Array.isArray(payload?.serverIds)) payload.serverIds.forEach(add)
  if (Array.isArray(payload?.serverRowIds)) payload.serverRowIds.forEach((id: unknown) => { add(positiveId(id)) })
  const snapshots = embeddedServerEntries(payload)
  for (const line of evidenceLines(row)) {
    const rowId = serverRowIdFromLabel(line.label)
    if (rowId !== null) rowIds.add(rowId)
    if (line.label === '服务' || line.label === '服务器' || (rowId !== null && line.label === `服务 ${String(rowId)}`)) {
      const entry = readSnapshot({ id: rowId, serverId: line.value })
      if (entry?.serverId) snapshots.push(entry)
    }
  }
  for (const entry of snapshots) {
    add(entry.rowId)
    add(entry.serverId)
  }
  return { rowIds: [...rowIds], serverIds: [...serverIds], snapshots }
}

/** 拼 `显示名 (serverId)`；两者都缺则 null。 */
export function composeServerLabel(displayName: string | null, serverId: string | null): string | null {
  if (displayName !== null && serverId !== null && displayName !== serverId) {
    return `${displayName} (${serverId})`
  }
  return displayName ?? serverId
}

/** 服务器行号与业务编号的双索引；值为 null 表示身份冲突。 */
type ServerIndex = Map<number | string, ApprovalServerRef | null>

/** 数字和字符串分别索引；同一来源中不唯一的映射不能被后续条目覆盖。 */
function indexServer(index: ServerIndex, ref: ApprovalServerRef) {
  const previous = index.get(ref.serverId)
  const rowId = ref.rowId ?? previous?.rowId
  const row = rowId === undefined ? undefined : index.get(rowId)
  if (previous === null || row === null || (row && row.serverId !== ref.serverId) ||
      (previous?.rowId !== undefined && previous.rowId !== rowId)) {
    index.set(ref.serverId, null)
    if (rowId !== undefined) index.set(rowId, null)
    if (previous?.rowId !== undefined) index.set(previous.rowId, null)
    if (row) index.set(row.serverId, null)
    return
  }
  const entry = previous ? { ...previous, rowId, displayName: previous.displayName ?? ref.displayName } : ref
  index.set(ref.serverId, entry)
  if (rowId !== undefined) index.set(rowId, entry)
}

function buildNameMaps(
  namespaceId: number,
  refs: ServerRefs,
  tree: Awaited<ReturnType<typeof fetchZoneTree>> | undefined,
  lobbies: Awaited<ReturnType<typeof fetchLobbyClusters>> | undefined,
  servers: Awaited<ReturnType<typeof fetchServers>> | undefined,
) {
  const targets = new Map<string, { name: string; path: string }>()
  const regions = new Map<number, number>()
  for (const cluster of tree?.namespaceId === namespaceId ? tree.clusters : []) {
    const bc = cluster.displayName ?? cluster.name
    targets.set(`bc_cluster#${String(cluster.id)}`, { name: bc, path: bc })
    for (const region of cluster.regions) {
      const name = region.displayName ?? region.name
      const path = `${bc} / ${name}`
      targets.set(`region#${String(region.id)}`, { name, path })
      for (const zone of region.zones) {
        const label = zone.displayName ?? zone.name
        targets.set(`zone#${String(zone.id)}`, { name: label, path: `${path} / ${label}` })
        regions.set(zone.id, region.id)
      }
    }
  }
  for (const lobby of lobbies?.items ?? []) {
    if (lobby.namespaceId !== namespaceId) continue
    targets.set(`lobby_cluster#${String(lobby.id)}`, { name: lobby.namespaceName, path: lobby.namespaceName })
  }
  const snapshots: ServerIndex = new Map()
  const assets: ServerIndex = new Map()
  for (const item of refs.snapshots) {
    if (!item.serverId || (item.namespaceId !== null && item.namespaceId !== namespaceId)) continue
    indexServer(snapshots, {
      namespaceId, source: 'snapshot', serverId: item.serverId, rowId: item.rowId ?? undefined,
      displayName: item.displayName ?? undefined, kind: item.kind, online: item.online,
      draining: item.draining, lifecycle: item.lifecycle,
      zoneName: targets.get(`zone#${String(item.zoneId)}`)?.name,
      regionName: item.zoneId === null ? undefined : targets.get(`region#${String(regions.get(item.zoneId))}`)?.name,
      bcClusterName: targets.get(`bc_cluster#${String(item.bcClusterId)}`)?.name,
    })
  }
  for (const item of servers?.items ?? []) {
    if (item.namespaceId !== namespaceId || !item.serverId) continue
    indexServer(assets, {
      namespaceId, source: 'asset', serverId: item.serverId, rowId: item.id,
      displayName: item.displayName, kind: item.kind, online: item.online,
      draining: item.draining, lifecycle: item.lifecycle, zoneName: item.zoneName ?? undefined,
      regionName: item.regionName ?? undefined, bcClusterName: item.bcClusterName ?? undefined,
    })
  }
  const requested = new Set(refs.serverIds)
  const serverRef = (id: number | string): ApprovalServerRef | null => {
    const snapshot = snapshots.get(id)
    if (snapshot !== undefined) {
      if (!snapshot || snapshot.displayName) return snapshot
      const asset = assets.get(snapshot.serverId)
      // 证据只冻结编号时，可借同一资产的展示名，但不混入当前状态。
      return asset?.displayName && (snapshot.rowId === undefined || snapshot.rowId === asset.rowId)
        ? { ...snapshot, displayName: asset.displayName }
        : snapshot
    }
    const asset = assets.get(id)
    if (asset !== undefined) {
      if (!asset) return null
      const other = typeof id === 'number' ? asset.serverId : asset.rowId
      if (other !== undefined && snapshots.has(other)) {
        const frozen = snapshots.get(other)
        if (frozen?.serverId !== asset.serverId || (frozen.rowId !== undefined && frozen.rowId !== asset.rowId)) return null
      }
      return asset
    }
    return typeof id === 'string' && requested.has(id) ? { namespaceId, serverId: id, source: 'request' } : null
  }
  return { targets, regions, serverRef }
}

const EMPTY_RESOLVER: ApprovalNameResolver = {
  namespaceId: null,
  serverRef: () => null,
  targetPath: () => null,
  zoneRegionId: () => null,
  namespaceName: () => null,
  targetName: () => null,
  serverName: (id) => (id === null || id === undefined ? null : String(id)),
  serverRowIdFromLabel,
  bareServerRef: () => null,
}

/** 详情只按申请的唯一范围查询；缺省、矛盾时连旧的全局缓存也不使用。 */
export function useApprovalNames(row: ApprovalRequest | undefined): ApprovalNameResolver {
  const base = useListNameResolver()
  const scope = useMemo(() => approvalNamespaceId(row), [row])
  const namespaceId = typeof scope === 'number' ? scope : null
  const refs = useMemo<ServerRefs>(
    () => row ? collectServerRefs(row) : { rowIds: [], serverIds: [], snapshots: [] },
    [row],
  )
  const options = { staleTime: 5 * 60_000, retry: false, enabled: namespaceId !== null }
  const { data: tree } = useQuery({
    ...options,
    queryKey: ['approvals', 'names', 'zone-tree', namespaceId ?? 'all'],
    queryFn: namespaceId === null ? skipToken : () => fetchZoneTree(namespaceId),
  })
  const { data: lobbies } = useQuery({
    ...options,
    queryKey: ['approvals', 'names', 'lobby-clusters', namespaceId ?? 'all'],
    queryFn: namespaceId === null ? skipToken : () => fetchLobbyClusters(namespaceId),
  })
  // 行号不能当业务编号传给接口；只有行号时最多读取本命名空间的一页。
  const rowKey = [...refs.rowIds].sort((a, b) => a - b).join(',')
  const serverIds = [...refs.serverIds].sort((a, b) => a.localeCompare(b)).slice(0, 200).join(',')
  const { data: servers } = useQuery({
    ...options,
    queryKey: ['approvals', 'names', 'servers', namespaceId ?? 'all', `${rowKey}|${serverIds}`],
    queryFn: namespaceId === null ? skipToken : () => fetchServers({ namespaceId, pageSize: 200, ...(serverIds && { serverIds }) }),
    enabled: namespaceId !== null && (rowKey !== '' || serverIds !== ''),
  })
  return useMemo<ApprovalNameResolver>(() => {
    if (scope === 'conflict') return { ...base, namespaceConflict: true }
    if (namespaceId === null) return base
    const { targets, regions, serverRef } = buildNameMaps(namespaceId, refs, tree, lobbies, servers)
    return {
      ...base, namespaceId, serverRef,
      targetName: (kind, id) => targets.get(`${String(kind)}#${String(id)}`)?.name ?? null,
      targetPath: (kind, id) => targets.get(`${kind}#${String(id)}`)?.path ?? null,
      zoneRegionId: (id) => regions.get(id) ?? null,
      serverName: (id) => {
        if (id == null || id === '') return null
        const ref = serverRef(id)
        return ref ? composeServerLabel(ref.displayName ?? null, ref.serverId) : String(id)
      },
      bareServerRef: (token) => {
        const ref = serverRef(token)
        return ref && ref.source !== 'request' ? ref.serverId : null
      },
    }
  }, [base, scope, namespaceId, refs, tree, lobbies, servers])
}

/**
 * 列表行的轻量解析器：列表投影不带 frozenPayload，也不需要逐行精确取服务器，
 * 因此只拉一次全量 namespaces（量小、被 react-query 按 key 去重共用），
 * 用于把 meta 里的 `namespace 3` 换成可读名。逐行发 scoped 请求会让 20 行翻页变成 20 次请求。
 */
export function useListNameResolver(): ApprovalNameResolver {
  const namespacesQuery = useQuery({
    queryKey: ['approvals', 'names', 'namespaces'],
    queryFn: () => fetchNamespaces(),
    staleTime: 5 * 60_000,
    retry: false,
  })
  return useMemo(() => {
    const map = new Map<number, string>()
    for (const item of namespacesQuery.data?.items ?? []) {
      const label = item.displayName ?? item.code ?? item.name
      if (label !== '') map.set(item.id, label)
    }
    return {
      ...EMPTY_RESOLVER,
      namespaceName: (id) => (id === null || id === undefined ? null : (map.get(id) ?? null)),
    }
  }, [namespacesQuery.data])
}
