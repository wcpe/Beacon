// devmock 统一观测范围解析（envId/namespaceId）：与后端 ObservationScopeResolver 的
// fail-closed 口径对齐，避免各域复制出细微不同的范围语义。

import { getClusterState } from '../data/cluster'
import { queryStr } from '../http'

/** 解析观测范围 query 为 namespace id 集合；null 表示全量，空集表示无效或空映射。 */
export function scopedNamespaceIds(url: URL): Set<number> | null {
  const state = getClusterState()
  const rawNamespaceId = queryStr(url, 'namespaceId')
  const rawEnvId = queryStr(url, 'envId')
  if ((rawNamespaceId === null || rawNamespaceId === '0') && rawEnvId === null) {
    return null
  }
  let ids: Set<number> | null = null
  if (rawEnvId !== null) {
    const envId = Number(rawEnvId)
    ids = new Set(state.envs.find((env) => env.id === envId)?.namespaceIds ?? [])
  }
  if (rawNamespaceId !== null && rawNamespaceId !== '0') {
    const namespaceId = Number(rawNamespaceId)
    if (!Number.isFinite(namespaceId) || namespaceId <= 0) {
      return new Set()
    }
    if (ids === null) {
      ids = new Set([namespaceId])
    } else {
      ids = ids.has(namespaceId) ? new Set([namespaceId]) : new Set()
    }
  }
  return ids ?? new Set()
}

/** 解析观测范围 query 为 namespace code/name 集合；告警等 v1 域仍按 code 落库。 */
export function scopedNamespaceCodes(url: URL): Set<string> | null {
  const ids = scopedNamespaceIds(url)
  if (ids === null) {
    return null
  }
  const state = getClusterState()
  const codes = new Set<string>()
  for (const id of ids) {
    const namespace = state.namespaces.find((item) => item.id === id)
    if (namespace !== undefined) {
      codes.add(namespace.code ?? namespace.name)
    }
  }
  return codes
}
