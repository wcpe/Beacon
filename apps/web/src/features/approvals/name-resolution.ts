// 审批显示名解析层（客户端富化，零后端改动）：
// 审批证据链只带机器标识（`命名空间=3`、`服务 26=game-1`、`targetId=1`），
// 而 namespaces / zone-tree / lobby-clusters / servers 这些读接口本来就有 displayName。
// 这里把 id 映射成可读名；任何一路拉取失败都只让对应映射为空并回落原值——
// 富化是增强，不是硬依赖，绝不能让详情渲染不出来。
import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'

import type { ApprovalRequest } from '@beacon/contracts'

import { fetchLobbyClusters, fetchNamespaces, fetchServers, fetchZoneTree } from '../../api/cluster'

/** 显示名解析器：所有方法都可安全调用，解析不到时原样回落。 */
export interface ApprovalNameResolver {
  /** namespace 数字主键 → 显示名；未知返回 null（调用点自行决定回落形态） */
  namespaceName: (id: number | null | undefined) => string | null
  /** 拓扑目标（zone / region / bc_cluster / lobby_cluster）→ 显示名；未知返回 null */
  targetName: (kind: string | null | undefined, id: number | null | undefined) => string | null
  /** 服务器（行主键或业务 serverId 均可）→ `显示名 (serverId)`；未知返回原值 */
  serverName: (id: number | string | null | undefined) => string | null
  /** 证据行 label 里的 `服务 {rowId}` 提主键用 */
  serverRowIdFromLabel: (label: string) => number | null
  /**
   * 小区 → 所属大区显示名（拓扑「换区到某大区」的对照需要它）：
   * 服务器快照只带 zoneId，要跟「审批后的大区」对齐比较，就得反查大区名。
   * 未知返回 null（调用点自行回落小区名）。
   */
  zoneRegionName: (zoneId: number | null | undefined) => string | null
  /**
   * 判断一个裸 token（无 `server_id=` 前缀）是否是已知服务器业务 id。
   * 自由文本（时间线 note / 理由）里常直接写 `lobby-1` 这类业务 id；
   * 是已知服务器时返回规范化 serverId 供站内引用，未知返回 null。
   */
  bareServerRef: (token: string) => string | null
}

/** 从 `服务 26` / `服务 26 当前生命周期` 这类证据行 label 里取出服务器行主键。 */
export function serverRowIdFromLabel(label: string): number | null {
  const matched = /(\d+)/.exec(label)
  if (matched === null) return null
  const id = Number.parseInt(matched[1], 10)
  return Number.isInteger(id) && id > 0 ? id : null
}

/** payload 内嵌服务器快照的形状（`server` 单对象 / `serverSnapshot` 单对象或数组）。 */
interface EmbeddedServerSnapshot {
  id?: unknown
  serverId?: unknown
  displayName?: unknown
}

/** 内嵌快照里允许用于展示的字段集合。 */
export interface EmbeddedServerEntry {
  rowId: number | null
  serverId: string | null
  displayName: string | null
}

function readSnapshot(value: unknown): EmbeddedServerEntry | null {
  if (typeof value !== 'object' || value === null) return null
  const shape = value as EmbeddedServerSnapshot
  const rowId = typeof shape.id === 'number' ? shape.id : null
  const serverId = typeof shape.serverId === 'string' && shape.serverId !== '' ? shape.serverId : null
  const displayName = typeof shape.displayName === 'string' && shape.displayName !== '' ? shape.displayName : null
  if (rowId === null && serverId === null) return null
  return { rowId, serverId, displayName }
}

/**
 * 收集 payload 内嵌的服务器快照。
 *
 * 高频操作（topology.lobby_member.move / server_assign / server.archive）都把目标服务器的
 * 完整行快照塞在 payload 里且自带 displayName——用它优先，省掉一次额外请求。
 */
export function embeddedServerEntries(payload: Record<string, unknown> | undefined): EmbeddedServerEntry[] {
  if (payload === undefined) return []
  const entries: EmbeddedServerEntry[] = []
  for (const key of ['server', 'serverSnapshot']) {
    const raw = payload[key]
    if (Array.isArray(raw)) {
      for (const item of raw) {
        const entry = readSnapshot(item)
        if (entry !== null) entries.push(entry)
      }
      continue
    }
    const entry = readSnapshot(raw)
    if (entry !== null) entries.push(entry)
  }
  return entries
}

interface ServerRefs {
  rowIds: number[]
  serverIds: string[]
}

/** 收集详情里出现过的服务器标识（行主键与业务 serverId 分开），用于精确批量查询。 */
function collectServerRefs(row: ApprovalRequest): ServerRefs {
  const rowIds = new Set<number>()
  const serverIds = new Set<string>()
  // resourceType=server 时 resourceId 就是业务 serverId（如 game-1），本身已可读但仍要参与映射
  if (row.resourceType === 'server' && row.resourceId !== '') {
    serverIds.add(row.resourceId)
  }
  for (const line of [...(row.frozenPayloadSummary ?? []), ...(row.currentFactsSummary ?? [])]) {
    const rowId = serverRowIdFromLabel(line.label)
    if (rowId !== null) rowIds.add(rowId)
  }
  const payload = row.frozenPayload
  if (payload !== undefined) {
    const rawIds = payload.serverIds
    if (Array.isArray(rawIds)) {
      for (const id of rawIds) {
        if (typeof id === 'number') rowIds.add(id)
      }
    }
    const rawId = payload.serverId
    if (typeof rawId === 'string' && rawId !== '') serverIds.add(rawId)
    if (typeof rawId === 'number') rowIds.add(rawId)
    for (const entry of embeddedServerEntries(payload)) {
      if (entry.rowId !== null) rowIds.add(entry.rowId)
      if (entry.serverId !== null) serverIds.add(entry.serverId)
    }
  }
  return { rowIds: [...rowIds], serverIds: [...serverIds] }
}

/** 拼 `显示名 (serverId)`；两者都缺则 null。 */
export function composeServerLabel(displayName: string | null, serverId: string | null): string | null {
  if (displayName !== null && serverId !== null && displayName !== serverId) {
    return `${displayName} (${serverId})`
  }
  return displayName ?? serverId
}

/** 服务器展示信息的查询结果缓存（同一 serverId 多次出 lens 时复用）。 */
interface ServerLabelEntry {
  displayName: string | null
  serverId: string | null
}

interface NameMaps {
  namespaces: Map<number, string>
  targets: Map<string, string>
  servers: Map<string, ServerLabelEntry>
  /** 小区 id → 所属大区显示名（拓扑对照的「当前大区」由此反查） */
  zoneRegions: Map<number, string>
}

function targetKey(kind: string, id: number): string {
  return `${kind}#${String(id)}`
}

function buildNameMaps(
  namespaces: { id: number; displayName?: string; code?: string; name: string }[] | undefined,
  zoneTree:
    | {
        clusters: {
          id: number
          displayName?: string
          name: string
          regions: {
            id: number
            displayName?: string
            name: string
            zones: { id: number; displayName?: string; name: string }[]
          }[]
        }[]
      }
    | undefined,
  lobbyClusters: { id: number; namespaceName: string }[] | undefined,
  servers: { id: number; serverId: string; displayName?: string }[] | undefined,
): NameMaps {
  const namespaceMap = new Map<number, string>()
  for (const item of namespaces ?? []) {
    const label = item.displayName ?? item.code ?? item.name
    if (label !== '') namespaceMap.set(item.id, label)
  }
  const targetMap = new Map<string, string>()
  const zoneRegionMap = new Map<number, string>()
  for (const cluster of zoneTree?.clusters ?? []) {
    targetMap.set(targetKey('bc_cluster', cluster.id), cluster.displayName ?? cluster.name)
    for (const region of cluster.regions) {
      const regionLabel = region.displayName ?? region.name
      targetMap.set(targetKey('region', region.id), regionLabel)
      for (const zone of region.zones) {
        targetMap.set(targetKey('zone', zone.id), zone.displayName ?? zone.name)
        zoneRegionMap.set(zone.id, regionLabel)
      }
    }
  }
  for (const lobby of lobbyClusters ?? []) {
    // 大厅集群契约不带 displayName：一个命名空间只有一间大厅，故用命名空间名兜底可读性
    targetMap.set(targetKey('lobby_cluster', lobby.id), lobby.namespaceName)
  }
  const serverMap = new Map<string, ServerLabelEntry>()
  for (const server of servers ?? []) {
    const entry: ServerLabelEntry = { displayName: server.displayName ?? null, serverId: server.serverId }
    // 行主键与业务 serverId 双索引：证据行只给 rowId，payload 里多是 serverId
    serverMap.set(`row#${String(server.id)}`, entry)
    serverMap.set(`sid#${server.serverId}`, entry)
  }
  return { namespaces: namespaceMap, targets: targetMap, servers: serverMap, zoneRegions: zoneRegionMap }
}

const EMPTY_RESOLVER: ApprovalNameResolver = {
  namespaceName: () => null,
  targetName: () => null,
  serverName: (id) => (id === null || id === undefined ? null : String(id)),
  serverRowIdFromLabel,
  zoneRegionName: () => null,
  bareServerRef: () => null,
}

/**
 * 审批详情/列表用的名称解析器。
 *
 * 拉取策略（都是新增读请求，缓存 5 分钟，不阻塞首屏——加载期间先渲染原值）：
 * - namespaces 全量（量小，一次足够）；
 * - zone-tree 按申请所属命名空间（全局操作 namespaceId 缺失，取全部）；
 * - lobby-clusters 同上，覆盖 targetKind=lobby_cluster（payload 实测值）；
 * - servers 仅在详情里真的出现服务器标识时按需查询。
 */
export function useApprovalNames(row: ApprovalRequest | undefined): ApprovalNameResolver {
  const namespaceId = typeof row?.namespaceId === 'number' ? row.namespaceId : undefined

  const namespacesQuery = useQuery({
    queryKey: ['approvals', 'names', 'namespaces'],
    queryFn: () => fetchNamespaces(),
    staleTime: 5 * 60_000,
    retry: false,
  })

  const zoneTreeQuery = useQuery({
    queryKey: ['approvals', 'names', 'zone-tree', namespaceId ?? 'all'],
    queryFn: () => fetchZoneTree(namespaceId),
    staleTime: 5 * 60_000,
    retry: false,
  })

  const lobbyQuery = useQuery({
    queryKey: ['approvals', 'names', 'lobby-clusters', namespaceId ?? 'all'],
    queryFn: () => fetchLobbyClusters(namespaceId ?? 0),
    staleTime: 5 * 60_000,
    retry: false,
  })

  const serverRefs = useMemo<ServerRefs>(
    () => (row === undefined ? { rowIds: [], serverIds: [] } : collectServerRefs(row)),
    [row],
  )
  // key 用排序后的稳定串：同一详情重复渲染不会反复发请求
  const serverRefKey = useMemo(() => {
    const rowPart = [...serverRefs.rowIds].sort((a, b) => a - b).join(',')
    const sidPart = [...serverRefs.serverIds].sort((a, b) => a.localeCompare(b)).join(',')
    return `${rowPart}|${sidPart}`
  }, [serverRefs])
  const hasServerRefs = serverRefs.rowIds.length > 0 || serverRefs.serverIds.length > 0
  // 只有 rowId（证据行 `服务 26`）时服务端没有按行主键过滤的参数，
  // 只能按命名空间取一页再本地建索引；ServerQuery.serverIds 只认业务 serverId。
  const onlyRowIds = serverRefs.serverIds.length === 0 && serverRefs.rowIds.length > 0

  const serversQuery = useQuery({
    queryKey: ['approvals', 'names', 'servers', namespaceId ?? 'all', serverRefKey],
    queryFn: () =>
      fetchServers(
        onlyRowIds
          ? { namespaceId, pageSize: 200 }
          : { namespaceId, serverIds: serverRefs.serverIds.join(','), pageSize: 200 },
      ),
    enabled: hasServerRefs,
    staleTime: 5 * 60_000,
    retry: false,
  })

  // 冻结载荷里内嵌的服务器快照自带 displayName：优先于任何请求结果
  const embedded = useMemo(() => {
    const byRow = new Map<number, EmbeddedServerEntry>()
    const byServerId = new Map<string, EmbeddedServerEntry>()
    for (const entry of embeddedServerEntries(row?.frozenPayload)) {
      if (entry.rowId !== null) byRow.set(entry.rowId, entry)
      if (entry.serverId !== null) byServerId.set(entry.serverId, entry)
    }
    return { byRow, byServerId }
  }, [row?.frozenPayload])

  return useMemo(() => {
    if (row === undefined) return EMPTY_RESOLVER
    const maps = buildNameMaps(
      namespacesQuery.data?.items,
      zoneTreeQuery.data,
      lobbyQuery.data?.items,
      serversQuery.data?.items,
    )
    const resolveServer = (id: number | string | null | undefined): string | null => {
      if (id === null || id === undefined || id === '') return null
      const embeddedHit =
        typeof id === 'number' ? embedded.byRow.get(id) : embedded.byServerId.get(id)
      if (embeddedHit !== undefined && embeddedHit.displayName !== null) {
        return composeServerLabel(embeddedHit.displayName, embeddedHit.serverId)
      }
      const key = typeof id === 'number' ? `row#${String(id)}` : `sid#${id}`
      const known = maps.servers.get(key)
      if (known !== undefined) return composeServerLabel(known.displayName, known.serverId)
      // 解析不到就退回原值：绝不因解析失败显示空白
      return String(id)
    }
    return {
      namespaceName: (id) => {
        if (id === null || id === undefined) return null
        return maps.namespaces.get(id) ?? null
      },
      targetName: (kind, id) => {
        if (kind === null || kind === undefined || kind === '' || id === null || id === undefined) return null
        return maps.targets.get(targetKey(kind, id)) ?? null
      },
      serverName: resolveServer,
      serverRowIdFromLabel,
      zoneRegionName: (zoneId) => {
        if (zoneId === null || zoneId === undefined) return null
        return maps.zoneRegions.get(zoneId) ?? null
      },
      bareServerRef: (token) => {
        if (token === '') return null
        // 内嵌快照与按需查询两个来源都算「已知」：任一命中即证明这个串确是一台服务器
        if (embedded.byServerId.has(token)) return token
        return maps.servers.get(`sid#${token}`)?.serverId ?? null
      },
    }
  }, [row, namespacesQuery.data, zoneTreeQuery.data, lobbyQuery.data, serversQuery.data, embedded])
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
      namespaceName: (id) => (id === null || id === undefined ? null : (map.get(id) ?? null)),
      targetName: () => null,
      // 列表行资源 id 本身就是业务 serverId（game-1 / lobby-1），可读，无需再查
      serverName: (id) => (id === null || id === undefined ? null : String(id)),
      serverRowIdFromLabel,
      zoneRegionName: () => null,
      bareServerRef: () => null,
    }
  }, [namespacesQuery.data])
}
