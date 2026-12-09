// 连接消息域数据获取：/admin/v2/connections*（明细列表 / 详情 / 玩家流聚合）与
// /admin/v2/messages*（明细列表 / 详情），真后端均已交付。
// 聚合 / 列表永不含 payload；正文仅在明确请求并填写原因后直读。
// 列表查询防护（spec §4.3）：精确 ID 直查免时间范围；否则必须 serverId 或 playerUuid + 时间范围 ≤168h；
// includeArchived 冷查询强制时间范围 ≤ 冷查询上限（FR-152）。

import type {
  ConnectionItem,
  CursorPage,
  MessageDetail,
  MessageItem,
  MessagePayloadResponse,
} from '@beacon/contracts'

import { buildQuery, request } from './http'

/** 连接 / 玩家流时间桶（connections/stats 响应） */
export interface ConnStatsBucket {
  startAt: string
  opens: number
  closes: number
  abnormalCloses: number
  estimatedOpen: number
}

export interface ConnStatsResponse {
  buckets: ConnStatsBucket[]
}

export interface ConnStatsQuery {
  // 时间窗（RFC3339），缺省服务端按最近 1h
  from?: string
  to?: string
  // 时间桶粒度：1m / 5m
  bucket?: '1m' | '5m'
  // 限定代理服务器
  serverId?: string
  // 观测范围（FR-213）：与后端统一 scope 解析对齐
  envId?: number
  namespaceId?: number
}

/** 连接 / 玩家流时间桶聚合（dashboard 玩家流卡片） */
export function fetchConnStats(query: ConnStatsQuery): Promise<ConnStatsResponse> {
  return request('GET', `/admin/v2/connections/stats${buildQuery({ ...query })}`)
}

// ---- 连接明细列表 / 详情（FR-181）----

export interface ConnectionsQuery {
  // 精确 connId 直查（免时间范围与选择性过滤）
  connId?: string
  // 无精确 ID 时必须至少一个选择性过滤（serverId 匹配代理 / 首后端 / 末后端；playerUuid 精确）
  serverId?: string
  playerUuid?: string
  // 状态 / 断开类别过滤
  status?: string
  closeKind?: string
  // 观测范围（FR-213）：与后端统一 scope 解析对齐；与 serverId 过滤叠加而非互斥
  envId?: number
  namespaceId?: number
  // serverId 的复合身份伴随参数（FR-287）：点选候选带回的 namespaceId，跨 namespace 同名服精确匹配。
  // 与上面的 namespaceId（观测范围）语义不同——namespaceId 收窄范围，serverNamespaceId 钉死目标。
  serverNamespaceId?: number
  // 时间范围（RFC3339）：条件查询必填且跨度 ≤168h；冷查询 ≤ 冷查询上限
  from?: string
  to?: string
  // 游标（热 = 偏移量令牌；冷 = keyset 令牌。前端只透传不解析）
  cursor?: string
  limit?: number
  // 冷查询（FR-152）：为 true 时跨热 / 冷并表
  includeArchived?: boolean
}

/** 连接明细游标分页查询（/connections 页） */
export function fetchConnections(query: ConnectionsQuery): Promise<CursorPage<ConnectionItem>> {
  return request('GET', `/admin/v2/connections${buildQuery({ ...query })}`)
}

/** 单连接详情 */
export function fetchConnectionDetail(connId: string): Promise<ConnectionItem> {
  return request('GET', `/admin/v2/connections/${encodeURIComponent(connId)}`)
}

// ---- 消息链路列表 / 详情（FR-181；元数据永不含 payload）----

export interface MessagesQuery {
  // 精确 messageId / correlationId 直查（免时间范围与选择性过滤）
  messageId?: string
  correlationId?: string
  // 无精确 ID 时必须至少一个选择性过滤（serverId 匹配来源 / 解析目标 / 定向目标）
  serverId?: string
  playerUuid?: string
  // 状态 / 类型 / 寻址 / 跨域过滤
  status?: string
  msgType?: string
  targetKind?: string
  crossNamespace?: boolean
  namespaceId?: number
  // serverId 复合身份伴随参数（FR-287），同 ConnectionsQuery.serverNamespaceId
  serverNamespaceId?: number
  // 时间范围（RFC3339）：条件查询必填且跨度 ≤168h；冷查询 ≤ 冷查询上限
  from?: string
  to?: string
  cursor?: string
  limit?: number
  includeArchived?: boolean
}

/** 消息链路游标分页查询（/messages 页；元数据不含 payload） */
export function fetchMessages(query: MessagesQuery): Promise<CursorPage<MessageItem>> {
  return request('GET', `/admin/v2/messages${buildQuery({ ...query })}`)
}

/** 单消息详情（hops 链路 + 关联消息摘要） */
export function fetchMessageDetail(messageId: string): Promise<MessageDetail> {
  return request('GET', `/admin/v2/messages/${encodeURIComponent(messageId)}`)
}

/** 直读消息正文；后端在返回前记录读取元数据审计。 */
export function readMessagePayload(messageId: string, reason: string): Promise<MessagePayloadResponse> {
  return request<MessagePayloadResponse>(
    'POST',
    `/admin/v2/messages/${encodeURIComponent(messageId)}/payload`,
    { reason },
  )
}
