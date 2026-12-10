// 通知中心 API：分页列表、未读计数、单条/全部已读、SSE 变更事件订阅。
// 角标计数走 SSE 优先（变更帧极瘦，只含 unreadCount），断流由调用方回退轮询。

import type {
  NotificationChangedEvent,
  NotificationItem,
  NotificationListResponse,
  NotificationReadAllResponse,
  NotificationReadFilter,
  NotificationType,
  NotificationUnreadCountResponse,
} from '@beacon/contracts'

import { ApiClientError, buildQuery, request } from './http'
import { clearAuth, currentToken, notifyUnauthorized } from '../state/auth'

export type { NotificationChangedEvent, NotificationItem } from '@beacon/contracts'

export interface NotificationListQuery {
  status?: NotificationReadFilter
  type?: NotificationType | 'all'
  page?: number
  pageSize?: number
}

export function fetchNotifications(query: NotificationListQuery): Promise<NotificationListResponse> {
  return request(
    'GET',
    `/admin/v2/notifications${buildQuery({
      // status=all 与 type=all 表示不过滤，不传给服务端
      status: query.status === 'all' || query.status === undefined ? undefined : query.status,
      type: query.type === 'all' || query.type === undefined ? undefined : query.type,
      page: query.page,
      pageSize: query.pageSize,
    })}`,
  )
}

export function fetchUnreadNotificationCount(): Promise<NotificationUnreadCountResponse> {
  return request('GET', '/admin/v2/notifications/unread-count')
}

/** 单条已读（幂等：重复调用返回同一条目，不报错） */
export function markNotificationRead(id: number): Promise<NotificationItem> {
  return request('POST', `/admin/v2/notifications/${String(id)}/read`)
}

/** 全部已读（幂等）；affected 为本次新标记的条数 */
export function markAllNotificationsRead(): Promise<NotificationReadAllResponse> {
  return request('POST', '/admin/v2/notifications/read-all')
}

// ---- SSE 变更事件订阅 ----

/** SSE 订阅回调：onOpen 连接建立、onEvent 每帧变更（含初帧快照）、onClose 失败或流结束 */
export interface NotificationEventStreamHandlers {
  onOpen?: () => void
  onEvent: (event: NotificationChangedEvent) => void
  onClose?: (error: unknown) => void
}

/**
 * 订阅通知变更事件流（GET /admin/v2/notifications/events + Accept: text/event-stream）。
 *
 * 不用 EventSource 的原因与变更单事件流一致：后端鉴权只认 Authorization 头，
 * EventSource 无法自定义请求头，故用 fetch + ReadableStream 手工读帧。
 * 返回值为退订函数（中止流并释放连接）。
 */
export function subscribeNotificationEvents(handlers: NotificationEventStreamHandlers): () => void {
  const controller = new AbortController()
  void readNotificationEventStream(handlers, controller.signal)
  return () => {
    controller.abort()
  }
}

// 读流：逐帧切分（空行分隔），保活注释行（":" 前缀）与非法帧直接丢弃。
async function readNotificationEventStream(
  handlers: NotificationEventStreamHandlers,
  signal: AbortSignal,
): Promise<void> {
  try {
    const headers: Record<string, string> = { Accept: 'text/event-stream' }
    const token = currentToken()
    if (token !== '') {
      headers.Authorization = `Bearer ${token}`
    }
    const response = await fetch('/admin/v2/notifications/events', { headers, signal })
    if (response.status === 401) {
      // 与统一请求层同口径：令牌失效即清登录态并通知跳登录
      clearAuth()
      notifyUnauthorized()
    }
    if (!response.ok || response.body === null) {
      throw new ApiClientError(
        response.status,
        'notification_stream_unavailable',
        `通知变更事件流不可用（HTTP ${String(response.status)}）`,
      )
    }
    handlers.onOpen?.()
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    for (;;) {
      const chunk = await reader.read()
      if (chunk.done) {
        break
      }
      buffer += decoder.decode(chunk.value, { stream: true })
      const frames = buffer.split('\n\n')
      // 末段可能是不完整帧，留待下一块拼接
      buffer = frames.pop() ?? ''
      for (const frame of frames) {
        const event = parseNotificationSseFrame(frame)
        if (event !== null) {
          handlers.onEvent(event)
        }
      }
    }
    handlers.onClose?.(null)
  } catch (error) {
    // 调用方主动退订（卸载）不算断线，不通知回退
    if (signal.aborted) {
      return
    }
    handlers.onClose?.(error)
  }
}

/** 解析一帧 SSE 的 data 负载为变更事件；保活注释 / 空负载 / 非事件 JSON 返回 null。 */
export function parseNotificationSseFrame(frame: string): NotificationChangedEvent | null {
  const payload = frame
    .split('\n')
    .filter((line) => line.startsWith('data:'))
    .map((line) => line.slice('data:'.length).trim())
    .join('')
  if (payload === '') {
    return null
  }
  try {
    // 按可选字段形状解析再逐一验型：直接 as 成目标类型会让 type 比较被 lint 判为恒假
    const parsed = JSON.parse(payload) as { type?: unknown; unreadCount?: unknown }
    if (parsed.type !== 'changed' || typeof parsed.unreadCount !== 'number') {
      return null
    }
    return { type: 'changed', unreadCount: parsed.unreadCount }
  } catch {
    return null
  }
}
