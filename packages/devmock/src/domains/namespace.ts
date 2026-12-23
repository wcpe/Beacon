// namespace 隔离域 mock（/admin/v2/namespaces、/admin/v2/namespace-trusts*）。
// 契约真源：docs/specs/v2-namespace-isolation.md §5（namespace 增查、信任增查/收回）。

import { HttpResponse, type HttpHandler } from 'msw'
import type {
  NamespaceCreated,
  NamespaceItem,
  NamespaceListResponse,
  NamespaceTrustItem,
  NamespaceTrustListResponse,
  TrustCapability,
} from '@beacon/contracts'
import { jsonError, mockGet, mockPatch, mockPost, paginate, pathParam, queryStr, readBody } from '../http'
import { getClusterState, isAssigned, type TrustRow } from '../data/cluster'
import { isoOffset, pseudoSha256 } from '../support'
import { createResourceApproval } from './approval'

const TRUST_CAPABILITIES: readonly TrustCapability[] = ['schedule', 'message', 'agent_ops']

// 各 namespace 的轮换次数（FR-238）：仅用于派生互不相同的一次性明文，与真实哈希无关。
const tokenRotationSeq = new Map<number, number>()

function namespaceName(id: number): string {
  return getClusterState().namespaces.find((ns) => ns.id === id)?.name ?? `ns-${String(id)}`
}

function toTrustItem(row: TrustRow): NamespaceTrustItem {
  return {
    id: row.id,
    fromNamespaceId: row.fromNamespaceId,
    toNamespaceId: row.toNamespaceId,
    fromNamespaceName: namespaceName(row.fromNamespaceId),
    toNamespaceName: namespaceName(row.toNamespaceId),
    capability: row.capability,
    status: row.status,
    note: row.note,
    grantedBy: row.grantedBy,
    grantedAt: row.grantedAt,
    revokedBy: row.revokedBy,
    revokedAt: row.revokedAt,
    revokeReason: row.revokeReason,
  }
}

interface CreateNamespaceBody {
  name?: string
  code?: string
  displayName?: string
  description?: string
}

interface CreateTrustBody {
  fromNamespaceId?: number
  toNamespaceId?: number
  capability?: TrustCapability
  note?: string
}

interface UpdateNamespaceBody {
  name?: string
  code?: string
  displayName?: string
  description?: string
}

interface RevokeBody {
  reason?: string
}

function lifecycleImpact(id: number, action: string | null) {
  const state = getClusterState()
  const item = state.namespaces.find((ns) => ns.id === id)
  if (!item) return jsonError(404, 'namespace_not_found', '命名空间不存在')
  if (action !== 'archive' && action !== 'restore' && action !== 'permanent-delete') return jsonError(400, 'invalid_param', '无效操作')
  const currentLifecycle = item.lifecycle ?? 'active'
  if (currentLifecycle !== (action === 'archive' ? 'active' : 'archived')) return jsonError(409, 'illegal_state', '当前状态不支持该操作')
  const serverCount = state.servers.filter((row) => row.namespaceId === id).length
  const identityCount = state.identities.filter((row) => row.namespaceId === id).length
  return HttpResponse.json({
    namespaceId: id, code: item.code ?? item.name, action: action === 'permanent-delete' ? 'namespace.permanent_delete' : action, currentLifecycle,
    targetLifecycle: action === 'archive' ? 'archived' : action === 'restore' ? 'active' : 'tombstoned',
    serverCount, identityCount, activeServerCount: currentLifecycle === 'active' ? serverCount : 0,
    impactHash: pseudoSha256(`${String(id)}:${action}:${String(serverCount)}:${String(identityCount)}`), summary: [],
  })
}

export const namespaceHandlers: HttpHandler[] = [
  mockGet('/admin/v2/namespaces/:id/lifecycle-impact', (info) => lifecycleImpact(Number(pathParam(info, 'id')), queryStr(new URL(info.request.url), 'action'))),
  mockGet('/admin/v2/namespaces/:id/permanent-deletion-impact', (info) => lifecycleImpact(Number(pathParam(info, 'id')), 'permanent-delete')),
  // namespace 列表（keyword 搜索 + 分页 + 统计摘要）
  mockGet('/admin/v2/namespaces', ({ request }) => {
    const url = new URL(request.url)
    const keyword = queryStr(url, 'keyword')?.toLowerCase() ?? null
    const state = getClusterState()
    const id = queryStr(url, 'id')
    const lifecycle = queryStr(url, 'lifecycleStatus')
    const envId = queryStr(url, 'envId')
    const other = queryStr(url, 'occupiedByOtherThan')
    const unassigned = queryStr(url, 'unassigned') === 'true'
    if ([envId, other, unassigned].filter(Boolean).length > 1) return jsonError(400, 'INVALID_PARAM', '环境筛选参数互斥')
    const owners = new Map(state.envs.flatMap((env) => env.namespaceIds.map((nsId) => [nsId, env] as const)))
    const rows: NamespaceItem[] = state.namespaces
      .filter((ns) => {
        if (id !== null && ns.id !== Number(id)) return false
        const status = ns.lifecycle ?? 'active'
        if (lifecycle === null ? status === 'tombstoned' : lifecycle !== 'all' && lifecycle !== status) return false
        const owner = owners.get(ns.id)
        if (envId !== null && owner?.id !== Number(envId)) return false
        if (unassigned && owner) return false
        if (other !== null && (!owner || owner.id === Number(other))) return false
        return keyword === null || (ns.code ?? ns.name).toLowerCase().includes(keyword) || (ns.displayName ?? ns.name).toLowerCase().includes(keyword)
      })
      .map((ns) => ({
        lifecycle: ns.lifecycle ?? 'active',
        effectiveActive: (ns.lifecycle ?? 'active') === 'active',
        envId: owners.get(ns.id)?.id ?? null,
        envName: owners.get(ns.id)?.displayName ?? owners.get(ns.id)?.name,
        incomingTrustCount: state.trusts.filter((tr) => tr.status === 'active' && tr.toNamespaceId === ns.id).length,
        outgoingTrustCount: state.trusts.filter((tr) => tr.status === 'active' && tr.fromNamespaceId === ns.id).length,
        id: ns.id,
        name: ns.name,
        code: ns.code ?? ns.name,
        displayName: ns.displayName ?? ns.name,
        description: ns.description,
        serverCount: state.servers.filter((s) => s.namespaceId === ns.id && isAssigned(s)).length,
        bcClusterCount: state.bcClusters.filter((c) => c.namespaceId === ns.id).length,
        activeTrustCount: state.trusts.filter(
          (t) => t.status === 'active' && (t.fromNamespaceId === ns.id || t.toNamespaceId === ns.id),
        ).length,
        createdAt: ns.createdAt,
      }))
    const { items, total } = url.search === '' ? { items: rows, total: rows.length } : paginate(rows, url)
    return HttpResponse.json({ items, total } satisfies NamespaceListResponse)
  }),

  // 创建 namespace：name 全局唯一，返回一次性明文 token
  mockPost('/admin/v2/namespaces', async ({ request }) => {
    const body = await readBody<CreateNamespaceBody>(request)
    const code = body.code?.trim() ?? body.name?.trim()
    if (!code || (body.name !== undefined && body.code !== undefined && body.name.trim() !== code)) {
      return jsonError(400, 'invalid_param', 'code 必填且 name 不得与 code 不一致')
    }
    const rawDisplayName = body.displayName?.trim()
    const displayName = rawDisplayName === '' ? code : rawDisplayName ?? code
    const state = getClusterState()
    if (state.namespaces.some((ns) => (ns.code ?? ns.name) === code)) {
      return jsonError(409, 'namespace_duplicate', `namespace ${code} 已存在`)
    }
    const id = state.namespaces.reduce((max, ns) => Math.max(max, ns.id), 0) + 1
    const row = {
      id,
      name: code,
      code,
      displayName,
      description: body.description ?? '',
      createdAt: isoOffset(0),
    }
    state.namespaces.push(row)
    const created: NamespaceCreated = {
      ...row,
      code,
      displayName,
      serverCount: 0,
      bcClusterCount: 0,
      activeTrustCount: 0,
      accessToken: `nstk_${pseudoSha256(`token:${code}`).slice(0, 40)}`,
    }
    return HttpResponse.json(created, { status: 201 })
  }),

  mockPatch('/admin/v2/namespaces/:id', async (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const row = getClusterState().namespaces.find((item) => item.id === id)
    if (!row) return jsonError(404, 'namespace_not_found', 'namespace 不存在')
    const body = await readBody<UpdateNamespaceBody>(info.request)
    const code = row.code ?? row.name
    if ((body.code !== undefined && body.code.trim() !== code) || (body.name !== undefined && body.name.trim() !== code)) {
      return jsonError(400, 'IMMUTABLE_IDENTIFIER', '稳定业务标识不允许修改')
    }
    if (body.displayName !== undefined) {
      const displayName = body.displayName.trim()
      if (!displayName) return jsonError(400, 'invalid_param', 'displayName 不能为空')
      row.displayName = displayName
    }
    if (body.description !== undefined) row.description = body.description
    return HttpResponse.json({ id: row.id, name: code, code, displayName: row.displayName ?? code, description: row.description, serverCount: 0, bcClusterCount: 0, activeTrustCount: 0, createdAt: row.createdAt })
  }),

  // 轮换接入 token（FR-238）：新明文仅本次响应返回一次；mock 按轮换序号派生，保证连续轮换得到不同 token。
  mockPost('/admin/v2/namespaces/:id/token/rotate', (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const row = getClusterState().namespaces.find((item) => item.id === id)
    if (!row) return jsonError(404, 'namespace_not_found', 'namespace 不存在')
    const code = row.code ?? row.name
    const seq = (tokenRotationSeq.get(id) ?? 0) + 1
    tokenRotationSeq.set(id, seq)
    const rotated: NamespaceCreated = {
      id: row.id,
      name: code,
      code,
      displayName: row.displayName ?? code,
      description: row.description,
      serverCount: 0,
      bcClusterCount: 0,
      activeTrustCount: 0,
      createdAt: row.createdAt,
      accessToken: `nstk_${pseudoSha256(`token:${code}:${String(seq)}`).slice(0, 40)}`,
    }
    return HttpResponse.json(rotated)
  }),

  // 信任行列表（方向 / capability / status 过滤）
  mockGet('/admin/v2/namespace-trusts', ({ request }) => {
    const url = new URL(request.url)
    const related = queryStr(url, 'namespaceId')
    const fromNs = queryStr(url, 'fromNamespaceId')
    const toNs = queryStr(url, 'toNamespaceId')
    const capability = queryStr(url, 'capability')
    const status = queryStr(url, 'status')
    const rows = getClusterState()
      .trusts.filter((t) => {
        if (related !== null && String(t.fromNamespaceId) !== related && String(t.toNamespaceId) !== related) return false
        if (fromNs !== null && String(t.fromNamespaceId) !== fromNs) {
          return false
        }
        if (toNs !== null && String(t.toNamespaceId) !== toNs) {
          return false
        }
        if (capability !== null && t.capability !== capability) {
          return false
        }
        if (status !== null && t.status !== status) {
          return false
        }
        return true
      })
      .map(toTrustItem)
    const { items, total } = url.search === '' ? { items: rows, total: rows.length } : paginate(rows, url)
    return HttpResponse.json({ items, total } satisfies NamespaceTrustListResponse)
  }),

  // 授予单向信任（原因必填；同三元组已 active → 409；revoked 行复活）
  mockPost('/admin/v2/namespace-trusts', async ({ request }) => {
    const body = await readBody<CreateTrustBody>(request)
    if (
      typeof body.fromNamespaceId !== 'number' ||
      typeof body.toNamespaceId !== 'number' ||
      body.capability === undefined ||
      !TRUST_CAPABILITIES.includes(body.capability)
    ) {
      return jsonError(400, 'invalid_param', 'fromNamespaceId / toNamespaceId / capability 非法')
    }
    if (!body.note) {
      return jsonError(400, 'missing_reason', '建立原因（note）必填')
    }
    if (body.fromNamespaceId === body.toNamespaceId) {
      return jsonError(400, 'invalid_param', '不允许对自身建立信任')
    }
    const state = getClusterState()
    const nsExists = (id: number) => state.namespaces.some((ns) => ns.id === id)
    if (!nsExists(body.fromNamespaceId) || !nsExists(body.toNamespaceId)) {
      return jsonError(404, 'namespace_not_found', '指定 namespace 不存在')
    }
    const existing = state.trusts.find(
      (t) =>
        t.fromNamespaceId === body.fromNamespaceId &&
        t.toNamespaceId === body.toNamespaceId &&
        t.capability === body.capability,
    )
    if (existing?.status === 'active') {
      return jsonError(409, 'trust_duplicate', '同一三元组已存在生效信任')
    }
    const { fromNamespaceId, toNamespaceId, capability, note } = body
    if (state.namespaces.some((ns) => [fromNamespaceId, toNamespaceId].includes(ns.id) && (ns.lifecycle ?? 'active') !== 'active')) {
      return jsonError(409, 'illegal_state', '只能为活动命名空间授予信任')
    }
    return createResourceApproval('namespace_trust.grant', fromNamespaceId, note, `${namespaceName(fromNamespaceId)} → ${namespaceName(toNamespaceId)} · ${capability}`, () => {
      const row: TrustRow = {
        id: existing?.id ?? state.trusts.reduce((max, t) => Math.max(max, t.id), 0) + 1,
        fromNamespaceId, toNamespaceId, capability, status: 'active', note, grantedBy: 'admin', grantedAt: isoOffset(0),
        revokedBy: null, revokedAt: null, revokeReason: null, createdAt: existing?.createdAt ?? isoOffset(0),
      }
      if (existing) Object.assign(existing, row)
      else state.trusts.push(row)
    })
  }),

  // 收回信任（原因必填，即时生效）
  mockPost('/admin/v2/namespace-trusts/:id/revoke', async (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const row = getClusterState().trusts.find((t) => t.id === id)
    if (!row) {
      return jsonError(404, 'trust_not_found', '信任行不存在')
    }
    if (row.status !== 'active') {
      return jsonError(409, 'illegal_state', '该信任行已收回')
    }
    const body = await readBody<RevokeBody>(info.request)
    if (!body.reason) {
      return jsonError(400, 'missing_reason', '收回原因必填')
    }
    row.status = 'revoked'
    row.revokedBy = 'admin'
    row.revokedAt = isoOffset(0)
    row.revokeReason = body.reason
    return HttpResponse.json(toTrustItem(row))
  }),
]
