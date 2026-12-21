import type { ApprovalNameResolver, ApprovalServerRef } from './name-resolution'

/** 预览和点击查询共用同一份定位信息，不从展示名反推资源。 */
export type ApprovalReferenceTarget =
  | { kind: 'server'; server: ApprovalServerRef; namespaceName?: string }
  | { kind: 'approval'; requestId: string }
  | { kind: 'change-order'; id: number; namespaceId: number | null }
  | { kind: 'namespace'; id: number; name: string }
  | { kind: 'zone' | 'region' | 'bc_cluster' | 'lobby_cluster'; id: number; namespaceId: number; name: string; path?: string }

/** 只接受完整的十进制主键，不截取版本号、批次或带后缀的标识。 */
export function positiveId(value: unknown): number | null {
  const id = typeof value === 'string' && /^\d+$/.test(value) ? Number(value) : value
  return typeof id === 'number' && Number.isSafeInteger(id) && id > 0 ? id : null
}

export function approvalTarget(requestId: string, currentRequestId?: string): ApprovalReferenceTarget | null {
  if (requestId === currentRequestId || !/^apr_[a-zA-Z0-9_]+$/.test(requestId)) return null
  return { kind: 'approval', requestId }
}

export function serverTarget(resolver: ApprovalNameResolver, id: number | string): ApprovalReferenceTarget | null {
  const server = resolver.serverRef(id)
  if (server === null || positiveId(server.namespaceId) === null) return null
  const namespaceName = resolver.namespaceName(server.namespaceId)
  return { kind: 'server', server, ...(namespaceName ? { namespaceName } : {}) }
}

export function orderTarget(resolver: ApprovalNameResolver, id: number): ApprovalReferenceTarget | null {
  if (resolver.namespaceConflict || positiveId(id) === null) return null
  return { kind: 'change-order', id, namespaceId: resolver.namespaceId }
}

export function locationTarget(resolver: ApprovalNameResolver, kind: string, id: number): ApprovalReferenceTarget | null {
  if (positiveId(id) === null) return null
  if (kind === 'namespace') {
    const name = resolver.namespaceName(id)
    return name ? { kind, id, name } : null
  }
  const namespaceId = positiveId(resolver.namespaceId)
  if (namespaceId === null) return null
  if (kind !== 'zone' && kind !== 'region' && kind !== 'bc_cluster' && kind !== 'lobby_cluster') return null
  const name = resolver.targetName(kind, id)
  if (!name) return null
  const path = resolver.targetPath(kind, id)
  return { kind, id, namespaceId, name, ...(path ? { path } : {}) }
}
