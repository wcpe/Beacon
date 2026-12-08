// 集群域数据获取（/servers /zones /topology 共用）：统一走 mock handlers 的 /admin/v2 端点。
// 读取端点用于 useQuery，写端点用于 useMutation；错误按脱敏后的 message 抛出（ADR-0057）。

import type {
  AgentIdentityDetail,
  AgentEndpoint,
  AgentIdentityListResponse,
  LobbyClusterDetail,
  LobbyClusterListResponse,
  ServerPlacementTarget,
  ServerPlacementTransferResponse,
  MessageEdgeStat,
  NamespaceListResponse,
  ServerItem,
  ServerLifecycleImpact,
  ServerListResponse,
  ZoneTreeResponse,
} from '@beacon/contracts'

import { clearAuth, currentToken, notifyUnauthorized } from '../state/auth'

/** 携带后端错误码的 API 错误（message 已脱敏，可直接展示） */
export class ApiClientError extends Error {
  readonly code: string
  readonly status: number

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiClientError'
    this.status = status
    this.code = code
  }
}

interface ErrorBodyShape {
  code?: unknown
  message?: unknown
}

/**
 * 安全解析响应体为 JSON：空体返回 null；若拿到的是 HTML（演示模式下 mock 尚未接管
 * 或端点未实现时请求会 bypass 到 SPA 返回 index.html），抛出清晰的 ApiClientError，
 * 而非让 JSON.parse 抛出难懂的「Unexpected token '<'」。各请求封装统一调用。
 */
export function parseApiJson(text: string, status: number): unknown {
  if (text === '') {
    return null
  }
  const head = text.trimStart().slice(0, 1)
  if (head === '<') {
    throw new ApiClientError(status, 'mock_not_ready', '演示数据未就绪（请刷新页面重试）')
  }
  return JSON.parse(text)
}

/**
 * 全站统一请求封装（FR-179）：注入登录令牌 Authorization + 处理 401 + 非 2xx 抛脱敏 message。
 *
 * 交付 / 可观测 / 系统等域的请求封装均收敛委托到此实现（见 http.ts / request.ts / system.ts），
 * 保证鉴权注入与 401 行为四处一致。有令牌则带 `Authorization: Bearer <令牌>`；
 * 遇 401（令牌缺失 / 失效 / 过期，或登录端点凭据错）先清登录态并触发全局跳登录回调，再抛错供调用方提示。
 */
export interface RequestOptions {
  headers?: Record<string, string>
}

export async function request<T>(method: string, path: string, body?: unknown, options?: RequestOptions): Promise<T> {
  const headers: Record<string, string> = { ...options?.headers }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  const token = currentToken()
  if (token !== '') {
    headers.Authorization = `Bearer ${token}`
  }
  const response = await fetch(path, {
    method,
    headers: Object.keys(headers).length === 0 ? undefined : headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (response.status === 401) {
    // 令牌失效：清登录态并触发全局跳登录（登录端点凭据错也 401，跳登录为幂等，错误仍抛给调用方提示）。
    clearAuth()
    notifyUnauthorized()
  }
  const text = await response.text()
  const parsed: unknown = parseApiJson(text, response.status)
  if (!response.ok) {
    const shape = (parsed ?? {}) as ErrorBodyShape
    const code = typeof shape.code === 'string' ? shape.code : 'unknown'
    const message = typeof shape.message === 'string' ? shape.message : `请求失败（HTTP ${String(response.status)}）`
    throw new ApiClientError(response.status, code, message)
  }
  return parsed as T
}

/**
 * 冷查询归一列表结果（FR-152）：把「热查询 page/pageSize（有 total、无游标）」与
 * 「冷查询 includeArchived keyset（有 nextCursor、无 total）」两种后端分页形状收敛为统一 shape，
 * 使消费页面按 total===null 判定冷模式而无需区分两种响应类型。
 */
export interface ColdListResult<T> {
  items: T[]
  // 热查询总数；冷查询归并去重后不回总数，为 null。
  total: number | null
  // 冷查询下一页 keyset 游标（null 表示无下一页）；热查询恒 null。
  nextCursor: string | null
}

/** 拼装 query 串：跳过 null / undefined / 空串。 */
export function buildQuery(params: Record<string, string | number | boolean | null | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === null || value === undefined || value === '') {
      continue
    }
    search.set(key, String(value))
  }
  const query = search.toString()
  return query === '' ? '' : `?${query}`
}

// ---- namespace（页面顶部作用域选择）----

export function fetchNamespaces(): Promise<NamespaceListResponse> {
  return request('GET', '/admin/v2/namespaces?pageSize=100')
}

// ---- 身份域（注册待确认 / 绑定状态机）----

export interface IdentityQuery {
  status?: string
  namespaceId?: number
  keyword?: string
  page?: number
  pageSize?: number
}

export function fetchIdentities(query: IdentityQuery): Promise<AgentIdentityListResponse> {
  return request('GET', `/admin/v2/agent-identities${buildQuery({ ...query })}`)
}

export function fetchIdentityDetail(identityId: string): Promise<AgentIdentityDetail> {
  return request('GET', `/admin/v2/agent-identities/${identityId}`)
}

export interface ApproveBody {
  /** 审批申请原因；危险身份操作必须填写。 */
  reason: string
  /** 管理端显式分配的 serverId；pending 候选值只能作为输入提示。 */
  serverId: string
  forceUnbindOccupier?: boolean
  target?: { kind: 'zone' | 'bc_cluster'; id: number } | null
}

export interface ApprovalTicket {
  approvalRequestId: string
  status: string
  operationKey: string
}

export function approveIdentity(identityId: string, body: ApproveBody): Promise<ApprovalTicket> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/approve`, body)
}

export function rejectIdentity(identityId: string, reason: string): Promise<AgentIdentityDetail> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/reject`, { reason })
}

export function disableIdentity(identityId: string, reason: string): Promise<AgentIdentityDetail> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/disable`, { reason })
}

export function enableIdentity(identityId: string): Promise<AgentIdentityDetail> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/enable`)
}

export function unbindIdentity(identityId: string, reason: string): Promise<AgentIdentityDetail> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/unbind`, { reason })
}

// 并发身份冲突处置（FR-177）：保留指定实例恢复 active，落败方后续持续 409。
export function resolveConflictIdentity(
  identityId: string,
  keepBootId: string,
  reason: string,
): Promise<AgentIdentityDetail> {
  return request('POST', `/admin/v2/agent-identities/${identityId}/resolve-conflict`, { keepBootId, reason })
}

// ---- 区服权威域（结构树 / server 资产 / 分配 / 换区）----

export interface ServerQuery {
  namespaceId?: number
  kind?: string
  assigned?: boolean
  /** 是否归属小区；交付候选必须用此口径，不能用“任一归属”代替。 */
  zoneAssigned?: boolean
  zoneId?: number
  bcClusterId?: number
  keyword?: string
  /** 业务 serverId 精确集合（逗号分隔下发）；用于小规模精确选择。 */
  serverIds?: string
  /** 健康等级筛选；由服务端在分页前按内存健康视图下推，避免超长 serverIds URL 与跨 namespace 串名。 */
  healthLevel?: 'healthy' | 'degraded' | 'unhealthy'
  lifecycleStatus?: 'active' | 'archived' | 'tombstoned' | 'all'
  /** 键值标签交集筛选（FR-227），如 ['env:beta', 'tier:core']；多 tag 取交集。 */
  tags?: string[]
  page?: number
  pageSize?: number
}

export function fetchServers(query: ServerQuery): Promise<ServerListResponse> {
  const { tags, ...rest } = query
  const base = buildQuery({ ...rest })
  if (tags === undefined || tags.length === 0) {
    return request('GET', `/admin/v2/servers${base}`)
  }
  // buildQuery 单值化会吞掉重复 tag，这里手动追加重复查询参数（与后端 q["tag"] 对齐）。
  const extra = tags.map((tag) => `tag=${encodeURIComponent(tag)}`).join('&')
  const joined = base === '' ? `?${extra}` : `${base}&${extra}`
  return request('GET', `/admin/v2/servers${joined}`)
}

export function fetchServerLifecycleImpact(id: number, action: 'archive' | 'restore' | 'permanent-delete'): Promise<ServerLifecycleImpact> {
  const path = action === 'permanent-delete'
    ? `/admin/v2/servers/${String(id)}/permanent-deletion-impact`
    : `/admin/v2/servers/${String(id)}/lifecycle-impact${buildQuery({ action })}`
  return request('GET', path)
}

/** 区服结构树；namespaceId 省略表示「全部命名空间」（观测范围契约拒绝显式 0）。 */
export function fetchZoneTree(namespaceId?: number): Promise<ZoneTreeResponse> {
  return request('GET', `/admin/v2/zone-tree${buildQuery({ namespaceId })}`)
}

export function setIdentityEndpointOverride(
  identityId: string,
  endpointKey: string,
  overrideAddress: string | null,
  reason: string,
): Promise<AgentEndpoint> {
  return request('PUT', `/admin/v2/agent-identities/${identityId}/endpoints/${encodeURIComponent(endpointKey)}`, {
    overrideAddress,
    reason,
  })
}

// ---- 大厅集群（独立于 zone-tree）----

export function fetchLobbyClusters(namespaceId: number): Promise<LobbyClusterListResponse> {
  return request('GET', `/admin/v2/lobby-clusters${buildQuery({ namespaceId, pageSize: 1 })}`)
}

export function fetchLobbyClusterDetail(lobbyClusterId: number): Promise<LobbyClusterDetail> {
  return request('GET', `/admin/v2/lobby-clusters/${String(lobbyClusterId)}${buildQuery({ memberPageSize: 100 })}`)
}

export function transferServerPlacement(
  serverId: string,
  target: ServerPlacementTarget,
  reason: string,
): Promise<ServerPlacementTransferResponse> {
  return request('POST', '/admin/v2/server-placement-transfers', { serverId, target, reason })
}

export interface CreateClusterBody {
  namespaceId: number
  code: string
  displayName: string
  description?: string
}

export function createBcCluster(body: CreateClusterBody): Promise<unknown> {
  return request('POST', '/admin/v2/bc-clusters', body)
}

export interface CreateRegionBody {
  bcClusterId: number
  code: string
  displayName: string
  description?: string
}

export function createRegion(body: CreateRegionBody): Promise<unknown> {
  return request('POST', '/admin/v2/regions', body)
}

export interface CreateZoneBody {
  regionId: number
  code: string
  displayName: string
  description?: string
}

export function createZone(body: CreateZoneBody): Promise<unknown> {
  return request('POST', '/admin/v2/zones', body)
}

export interface UpdateDisplayNameBody {
  displayName: string
  description?: string
}

export function updateBcCluster(id: number, body: UpdateDisplayNameBody): Promise<unknown> {
  return request('PATCH', `/admin/v2/bc-clusters/${String(id)}`, body)
}

export function updateRegion(id: number, body: UpdateDisplayNameBody): Promise<unknown> {
  return request('PATCH', `/admin/v2/regions/${String(id)}`, body)
}

export function updateZone(id: number, body: UpdateDisplayNameBody): Promise<unknown> {
  return request('PATCH', `/admin/v2/zones/${String(id)}`, body)
}

export function updateServerDisplayName(id: number, displayName: string): Promise<unknown> {
  return request('PATCH', `/admin/v2/servers/${String(id)}`, { displayName })
}

/** 删除空的 BC 集群（无大区、无已分配代理）。 */
export function deleteBcCluster(id: number): Promise<void> {
  return request('DELETE', `/admin/v2/bc-clusters/${String(id)}`)
}

/** 删除空的大区（无小区）。 */
export function deleteRegion(id: number): Promise<void> {
  return request('DELETE', `/admin/v2/regions/${String(id)}`)
}

/** 删除空的小区（无已分配子服）。 */
export function deleteZone(id: number): Promise<void> {
  return request('DELETE', `/admin/v2/zones/${String(id)}`)
}

export interface AssignmentBody {
  serverIds: number[]
  target: { kind: 'zone' | 'bc_cluster'; id: number } | null
  isDefaultEntry?: boolean
  reason: string
}

export function assignServers(body: AssignmentBody): Promise<ApprovalTicket> {
  return request('POST', '/admin/v2/server-assignments', body)
}

export interface RezoneBody {
  serverIds: number[]
  target: { kind: 'zone' | 'bc_cluster'; id: number }
  reason: string
}

export function rezoneServers(body: RezoneBody): Promise<ApprovalTicket> {
  return request('POST', '/admin/v2/server-rezones', body)
}

export function setDefaultEntry(serverRowId: number, value: boolean): Promise<ServerItem> {
  return request('PUT', `/admin/v2/servers/${String(serverRowId)}/default-entry`, { value })
}

export function setDraining(serverId: string, draining: boolean, reason: string): Promise<ServerItem | ApprovalTicket> {
  return request('PUT', `/admin/v2/servers/${serverId}/draining`, { draining, reason })
}

// ---- server 键值标签（FR-227）----

/** 按 key 增改 server 标签（未出现的既有 key 保留）；返回更新后的 server 视图。 */
export function setServerTags(serverId: string, tags: Record<string, string>): Promise<ServerItem> {
  return request('PUT', `/admin/v2/servers/${encodeURIComponent(serverId)}/tags`, { tags })
}

/** 删除 server 单个标签（幂等）；返回更新后的 server 视图。 */
export function deleteServerTag(serverId: string, key: string): Promise<ServerItem> {
  return request('DELETE', `/admin/v2/servers/${encodeURIComponent(serverId)}/tags/${encodeURIComponent(key)}`)
}

// ---- 连接消息域（拓扑异常链路 / 类型汇总）----

export interface MessageEdgeResponse {
  edges: MessageEdgeStat[]
}

/** 按类型聚合（groupBy=type）；广播等不进 edge 时用于数据剖析空态说明 */
export interface MessageTypeStat {
  msgType: string
  total: number
  failed: number
}

export interface MessageTypeStatsResponse {
  types: MessageTypeStat[]
}

export function fetchMessageEdges(): Promise<MessageEdgeResponse> {
  return request('GET', '/admin/v2/messages/stats?groupBy=edge')
}

export function fetchMessageTypeStats(): Promise<MessageTypeStatsResponse> {
  return request('GET', '/admin/v2/messages/stats?groupBy=type')
}
