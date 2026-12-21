import type { ZoneTreeResponse } from '@beacon/contracts'

import { fetchApprovalDetail } from '../../api/approvals'
import { fetchServers } from '../../api/cluster'
import { fetchChangeOrder } from '../../api/delivery-changes'
import { fetchHealthDetail } from '../../api/metrics'
import { positiveId, type ApprovalReferenceTarget } from './reference-model'

/** 不把不同范围、已换行的同名资产或歧义结果当成当前引用。 */
export class ReferenceMismatch extends Error {}

export function unique<T>(items: T[], matches: (item: T) => boolean): T | null {
  const hits = items.filter(matches)
  if (hits.length > 1) throw new ReferenceMismatch()
  return hits[0] ?? null
}

// 在查询函数内摘出白名单字段，避免把其他审批的载荷、授权引用或操作权限放进速查缓存。
export async function readApproval(requestId: string) {
  const row = await fetchApprovalDetail(requestId)
  if (row.requestId !== requestId) throw new ReferenceMismatch()
  const { safeSummary, status, riskLevel, createdAt, updatedAt, expiresAt } = row
  return { safeSummary, status, riskLevel, createdAt, updatedAt, expiresAt }
}

export async function readOrder(id: number, namespaceId: number | null) {
  const order = await fetchChangeOrder(id)
  if (order.id !== id || positiveId(order.namespaceId) === null || (namespaceId !== null && order.namespaceId !== namespaceId)) {
    throw new ReferenceMismatch()
  }
  return {
    title: order.title, status: order.status, namespaceId: order.namespaceId, updatedAt: order.updatedAt,
    batches: order.batches.length, items: order.items.length,
    targets: Object.values(order.targetCounts).reduce((sum, count) => sum + count, 0),
  }
}

export async function readAsset(namespaceId: number, serverId: string, rowId?: number) {
  // 精确集合只发一个业务编号，第二行用于识别歧义，绝不降级成关键字检索。
  const { items, total } = await fetchServers({ namespaceId, serverIds: serverId, lifecycleStatus: 'all', pageSize: 2 })
  const asset = unique(items, (item) => item.namespaceId === namespaceId && item.serverId === serverId)
  if (total > items.length || (asset === null && items.length > 0)) throw new ReferenceMismatch()
  if (!asset) return null
  if (rowId !== undefined && rowId !== asset.id) throw new ReferenceMismatch()
  const { id, displayName, kind, lifecycle, bcClusterName, regionName, zoneName, lobbyClusterId, assigned, online, draining } = asset
  return { id, displayName, kind, lifecycle, bcClusterName, regionName, zoneName, lobbyClusterId, assigned, online, draining }
}

export async function readHealth(namespaceId: number, serverId: string) {
  const health = await fetchHealthDetail(serverId, { namespaceId })
  if (health.namespaceId !== namespaceId || health.serverId !== serverId) throw new ReferenceMismatch()
  const { score, level, sampledAtMs } = health
  return { score, level, sampledAtMs }
}

export type TopologyTarget = Extract<ApprovalReferenceTarget, { namespaceId: number }>

interface TopologyInfo {
  path: string
  proxyCount?: number
  regionCount?: number
  zoneCount?: number
  serverCount?: number
  defaultEntryCount?: number
}

function name(node: { name: string; displayName?: string }): string {
  return node.displayName ?? node.name
}

/** 不同层级可能恰好同号，只在目标层级按主键匹配，沿当前树还原完整路径。 */
export function topologyInfo(tree: ZoneTreeResponse, target: TopologyTarget): TopologyInfo | null {
  if (tree.namespaceId !== target.namespaceId) throw new ReferenceMismatch()
  const hits: TopologyInfo[] = []
  for (const cluster of tree.clusters) {
    if (target.kind === 'bc_cluster') {
      if (cluster.id === target.id) hits.push({ path: name(cluster), proxyCount: cluster.proxyCount, regionCount: cluster.regions.length })
      continue
    }
    for (const region of cluster.regions) {
      const path = `${name(cluster)} / ${name(region)}`
      if (target.kind === 'region') {
        if (region.id === target.id) hits.push({ path, zoneCount: region.zones.length })
        continue
      }
      for (const zone of region.zones) {
        if (zone.id === target.id) {
          hits.push({ path: `${path} / ${name(zone)}`, serverCount: zone.serverCount, defaultEntryCount: zone.defaultEntryCount })
        }
      }
    }
  }
  if (hits.length > 1) throw new ReferenceMismatch()
  return hits[0] ?? null
}
