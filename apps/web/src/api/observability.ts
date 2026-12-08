// 可观测域数据获取（/commands /audits /alert-events）：真后端 /admin/v1 端点（page/size 分页，响应 total+items）。
// 查询参数与响应形状以 apps/server/internal/handler/{command_observe,audit,alert_event}_handler.go 为权威。
// 读端点用于 useQuery，写端点（告警处理）用于 useMutation；错误按脱敏 message 抛出（ADR-0057）。

import type {
  AlertContext,
  AlertEventItem,
  AlertEventStatus,
  AuditAnalytics,
  AuditItem,
  CommandAnalytics,
  CommandItem,
  CursorPage,
  Paged,
} from '@beacon/contracts'

import { buildQuery, fetchAllPagedItems, request, type ColdListResult } from './http'

// ---- 命令观测（/commands）----

export interface CommandQuery {
  namespace?: string
  serverId?: string
  type?: string
  status?: string
  // 时间范围（RFC3339）；不传则全表分页（最新在前）
  from?: string
  to?: string
  page?: number
  size?: number
}

export function fetchCommands(query: CommandQuery): Promise<Paged<CommandItem>> {
  return request('GET', `/admin/v1/commands${buildQuery({ ...query })}`)
}

export function fetchCommandAnalytics(): Promise<CommandAnalytics> {
  return request('GET', '/admin/v1/commands/analytics')
}

// ---- 审计（/audits）----

export interface AuditQuery {
  namespace?: string
  operator?: string
  action?: string
  targetType?: string
  targetRef?: string
  detailKeyword?: string
  // 结果（成功 / 失败）：'ok' | 'fail'，其它值不过滤
  result?: string
  // 时间范围（RFC3339）；冷查询强制必填且跨度 ≤ 冷查询上限
  from?: string
  to?: string
  page?: number
  size?: number
  // 冷查询（FR-152）：为 true 时跨热 / 冷并表，分页改 keyset 游标（忽略 page，用 cursor）
  includeArchived?: boolean
  // 冷查询 keyset 游标（首页省略）
  cursor?: string
}

/**
 * 审计查询：默认热库 page/size 分页；includeArchived=true 时走冷查询 keyset 游标并表
 * （后端不回 total），两种形状归一为 ColdListResult。
 */
export async function fetchAudits(query: AuditQuery): Promise<ColdListResult<AuditItem>> {
  const { includeArchived, cursor, page, ...rest } = query
  if (includeArchived === true) {
    const cold = await request<CursorPage<AuditItem>>(
      'GET',
      `/admin/v1/audits${buildQuery({ ...rest, cursor, includeArchived: true })}`,
    )
    return { items: cold.items, total: null, nextCursor: cold.nextCursor }
  }
  const hot = await request<Paged<AuditItem>>('GET', `/admin/v1/audits${buildQuery({ ...rest, page })}`)
  return { items: hot.items, total: hot.total, nextCursor: null }
}

export function fetchAuditAnalytics(): Promise<AuditAnalytics> {
  return request('GET', '/admin/v1/audits/analytics')
}

/**
 * 审计导出（CSV / JSON）：必须带 Authorization Bearer，不能用 a 标签直链（否则 401 ADMIN_UNAUTHORIZED）。
 * 过滤口径与列表一致；成功后触发浏览器下载。
 */
export async function exportAudits(format: 'csv' | 'json', query: AuditQuery = {}): Promise<void> {
  // 导出不带分页游标；与 List 同口径过滤字段。
  // 分页四个字段显式置 undefined 交给 buildQuery 跳过（它按 undefined 过滤），
  // 避免解构出仅用于丢弃的未使用变量——那需要 void 语句，而
  // @typescript-eslint/no-meaningless-void-operator 已禁止该写法。
  const filters: AuditQuery = { ...query }
  filters.includeArchived = undefined
  filters.cursor = undefined
  filters.page = undefined
  filters.size = undefined
  const path = `/admin/v1/audits/export${buildQuery({ format, ...filters })}`
  const { clearAuth, currentToken, notifyUnauthorized } = await import('../state/auth')
  const { ApiClientError } = await import('./cluster')
  const headers: Record<string, string> = {}
  const token = currentToken()
  if (token !== '') {
    headers.Authorization = `Bearer ${token}`
  }
  const response = await fetch(path, { method: 'GET', headers })
  if (response.status === 401) {
    clearAuth()
    notifyUnauthorized()
    throw new ApiClientError(401, 'ADMIN_UNAUTHORIZED', '缺少或非法的登录令牌')
  }
  if (!response.ok) {
    const text = await response.text()
    let message = `导出失败（HTTP ${String(response.status)}）`
    try {
      const parsed = JSON.parse(text) as { message?: string }
      if (typeof parsed.message === 'string' && parsed.message !== '') {
        message = parsed.message
      }
    } catch {
      // 非 JSON 体保持通用文案
    }
    throw new ApiClientError(response.status, 'export_failed', message)
  }
  const blob = await response.blob()
  const disposition = response.headers.get('Content-Disposition') ?? ''
  const match = /filename="?([^";]+)"?/i.exec(disposition)
  const filename = match?.[1] ?? `audit-export.${format}`
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}

// ---- 告警事件（/alert-events）----

export interface AlertEventQuery {
  type?: string
  level?: string
  status?: string
  serverId?: string
  namespace?: string
  envId?: number
  namespaceId?: number
  page?: number
  size?: number
}

export function fetchAlertEvents(query: AlertEventQuery): Promise<Paged<AlertEventItem>> {
  return request('GET', `/admin/v1/alert-events${buildQuery({ ...query })}`)
}

/** 拉齐当前筛选下的全部告警事件；仪表盘类型分布需要真实全量，不能用首页样本冒充。 */
export function fetchAllAlertEvents(query: AlertEventQuery): Promise<AlertEventItem[]> {
  return fetchAllPagedItems(200, (page, size) => fetchAlertEvents({ ...query, page, size }))
}

export interface HandleAlertBody {
  status: Extract<AlertEventStatus, 'acknowledged' | 'resolved'>
  note?: string
}

/** 处理告警事件（标记已读 / 标记处理）：写闭环，返回更新后的行 */
export function handleAlertEvent(id: number, body: HandleAlertBody): Promise<AlertEventItem> {
  return request('POST', `/admin/v1/alert-events/${String(id)}/handle`, body)
}

/** 告警按筛选批量处理（FR-229）：对当前筛选命中的全部未处理（open）条目一次性处理。 */
export interface HandleAlertBatchBody {
  filter: {
    type?: string
    level?: string
    namespace?: string
    serverId?: string
    from?: string
    to?: string
  }
  status: Extract<AlertEventStatus, 'acknowledged' | 'resolved'>
  note?: string
}

export function handleAlertEventsBatch(body: HandleAlertBatchBody, scope: { envId?: number; namespaceId?: number } = {}): Promise<{ affected: number }> {
  // 观测范围（FR-213）经 query 交服务端解析，确保批量不越出当前范围（FR-229 guard）。
  return request('POST', `/admin/v1/alert-events/handle${buildQuery({ envId: scope.envId, namespaceId: scope.namespaceId })}`, body)
}

/** 告警详情聚合（FR-230）：该服近期状态 + 该服告警时间线。 */
export function fetchAlertContext(id: number): Promise<AlertContext> {
  return request('GET', `/admin/v1/alert-events/${String(id)}/context`)
}

/** 人工升降告警级别（FR-231）：写覆盖列 + 落审计。 */
export function overrideAlertLevel(id: number, level: AlertEventItem['level']): Promise<AlertEventItem> {
  return request('POST', `/admin/v1/alert-events/${String(id)}/level`, { level })
}
