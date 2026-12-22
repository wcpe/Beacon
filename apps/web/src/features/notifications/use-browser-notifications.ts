// 浏览器推送引擎（PR-D）：页内 Notification API（非真 Web Push），只在页面不可见时打扰用户。
//
// 数据链路：
// - 审批事件源：react-query 缓存里的 ['notifications','list','push-feed'] 查询数据。SSE 变更帧
//   到达时 use-unread-count 会失效 ['notifications','list']（invalidateQueries 前缀匹配覆盖本
//   key），实时触发重取；20s refetchInterval 兜底断流场景。**不重复订阅 SSE**。
// - critical 告警源：alert-events 没有 SSE，独立 20s 轮询 level=critical 第一页。
// - 游标：ref + localStorage（beacon.browserPushCursor.v1）双写，两个来源各一条独立游标；
//   首批数据只建游标不推送（否则首次开页面会把存量全弹一遍），之后只对 id > 游标的增量触发。
//   游标推进与总开关/分类开关无关——关闭期间产生的事件在重新开启时**不**补推。
//
// 触发条件（全部满足才 new Notification）：
//   prefs.enabled && 类别开关命中 && document.hidden && Notification.permission === 'granted'
// 点击通知：window.focus() + 深链跳转（审批 → /approvals/:id；告警 → /alert-events）。
// 环境守卫：Notification API 不存在（SSR / 旧浏览器 / jsdom）时整体静默跳过，查询也不挂。
import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import type { AlertEventItem, NotificationItem } from '@beacon/contracts'

import { fetchNotifications } from '../../api/notifications'
import { fetchAlertEvents } from '../../api/observability'
import { retryQueryOnce } from '../../lib/query-retry'
import { useNotificationPrefs } from '../../state/notification-prefs'
import { alertSubtitle } from '../observability/alert-transition'
import { notificationDeepLink, notificationTitle } from './present'

/** 推送源数据兜底轮询间隔（ms）：与未读数回退轮询同节奏 */
export const PUSH_FEED_POLL_MS = 20_000

/** 拉取窗口：增量 diff 只需要最新一页 */
const PUSH_FEED_PAGE_SIZE = 20

const CURSOR_KEY = 'beacon.browserPushCursor.v1'

export interface PushCursor {
  /** null = 尚未初始化（首批数据只建游标不推送）；number = 已推送到的最大 id */
  notifications: number | null
  alerts: number | null
}

/** 解析游标持久化文本：损坏 / 缺字段按「未初始化」兜底（等价于首次使用） */
export function parsePushCursor(raw: string | null): PushCursor {
  const empty: PushCursor = { notifications: null, alerts: null }
  if (raw === null) {
    return empty
  }
  try {
    const parsed = JSON.parse(raw) as Partial<Record<keyof PushCursor, unknown>> | null
    if (parsed === null || typeof parsed !== 'object') {
      return empty
    }
    const pick = (value: unknown): number | null =>
      typeof value === 'number' && Number.isInteger(value) && value >= 0 ? value : null
    return { notifications: pick(parsed.notifications), alerts: pick(parsed.alerts) }
  } catch {
    return empty
  }
}

// 游标读写：每次从 localStorage 现读现写。读-改-写在单个同步函数内完成，
// JS 单线程下两个来源的 effect 不可能交错（无竞态）；不缓存内存副本，
// 跨标签页/测试场景都以持久化值为准。
function loadCursor(): PushCursor {
  try {
    return parsePushCursor(localStorage.getItem(CURSOR_KEY))
  } catch {
    return { notifications: null, alerts: null }
  }
}

function persistCursor(cursor: PushCursor): void {
  try {
    localStorage.setItem(CURSOR_KEY, JSON.stringify(cursor))
  } catch {
    // 写入失败仅影响持久化：极端情况下下次会话重复推一次，可接受
  }
}

/**
 * 推进某个来源的游标并按 id 升序返回增量条目。
 * - 首批数据（游标 null）：游标直接建到当前最大 id，返回空数组（存量不推送）。
 * - 之后：id > 游标的条目按升序返回（先发生的先弹），游标推进到窗口内最大 id。
 * - 游标推进与「是否真弹」无关：关闭期间的事件不补推，这是有意语义。
 */
export function advanceCursor<T extends { id: number }>(
  source: keyof PushCursor,
  items: readonly T[],
): T[] {
  if (items.length === 0) {
    return []
  }
  const cursor = loadCursor()
  const maxId = items.reduce((acc, item) => Math.max(acc, item.id), 0)
  if (cursor[source] === null) {
    cursor[source] = maxId
    persistCursor(cursor)
    return []
  }
  const fresh = items.filter((item) => item.id > (cursor[source] ?? 0)).sort((a, b) => a.id - b.id)
  cursor[source] = Math.max(cursor[source] ?? 0, maxId)
  persistCursor(cursor)
  return fresh
}

/** 当前环境是否具备 Notification API（SSR / 旧浏览器 / 测试环境一律 false） */
export function browserNotificationSupported(): boolean {
  return typeof Notification !== 'undefined'
}

/** 通用触发门控：页面不可见才打扰（可见时界面本身已反馈，硬编码不做开关） */
function gatesOpen(): boolean {
  if (!browserNotificationSupported()) {
    return false
  }
  if (Notification.permission !== 'granted') {
    return false
  }
  return typeof document !== 'undefined' && document.hidden
}

function notificationTag(kind: 'notification' | 'alert', type: string, id: number): string {
  // tag 去重键：同一条目重复进入 diff 视野时浏览器复用同一通知而不是叠加弹出
  return `beacon-${kind}-${type}-${String(id)}`
}

/**
 * 浏览器推送引擎：shell 层（Header）挂载一次。
 * 订阅两路数据并按游标 diff 增量触发页内 Notification；点击聚焦窗口并深链跳转。
 */
export function useBrowserNotifications(): void {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const prefs = useNotificationPrefs()
  const supported = browserNotificationSupported()

  // 审批事件源：key 必须落在 ['notifications','list'] 前缀之下——SSE 帧到达时
  // use-unread-count 以该前缀失效，本查询随之即时重取（这是实时链路的要害，
  // 用平行的 ['notifications','push-feed'] 会完全断掉 SSE 提速、只剩 20s 轮询）。
  // 20s refetchInterval 覆盖断流回退场景。只在 API 可用时挂载查询（测试/旧浏览器零请求）。
  const notificationsQuery = useQuery({
    queryKey: ['notifications', 'list', 'push-feed'],
    queryFn: () => fetchNotifications({ page: 1, pageSize: PUSH_FEED_PAGE_SIZE }),
    enabled: supported,
    refetchInterval: PUSH_FEED_POLL_MS,
    staleTime: 10_000,
    retry: retryQueryOnce,
  })

  // critical 告警源：alert-events 无 SSE，独立 20s 轮询
  const alertsQuery = useQuery({
    queryKey: ['alert-events', 'push-feed'],
    queryFn: () => fetchAlertEvents({ level: 'critical', page: 1, size: PUSH_FEED_PAGE_SIZE }),
    enabled: supported,
    refetchInterval: PUSH_FEED_POLL_MS,
    staleTime: 10_000,
    retry: retryQueryOnce,
  })

  const items = notificationsQuery.data?.items
  useEffect(() => {
    if (!items || !browserNotificationSupported()) {
      return
    }
    for (const item of advanceCursor('notifications', items)) {
      if (!prefs.enabled || !prefs.approvalEvents || !gatesOpen()) {
        continue
      }
      fireApprovalNotification(item, t, navigate)
    }
  }, [items, prefs.enabled, prefs.approvalEvents, t, navigate])

  const alertItems = alertsQuery.data?.items
  useEffect(() => {
    if (!alertItems || !browserNotificationSupported()) {
      return
    }
    for (const item of advanceCursor('alerts', alertItems)) {
      if (!prefs.enabled || !prefs.criticalAlerts || !gatesOpen()) {
        continue
      }
      fireCriticalAlertNotification(item, t, navigate)
    }
  }, [alertItems, prefs.enabled, prefs.criticalAlerts, t, navigate])
}

/** 弹出审批闭环事件通知：标题 = 本地化类型名，正文 = 摘要快照 */
function fireApprovalNotification(
  item: NotificationItem,
  t: Parameters<typeof notificationTitle>[1],
  navigate: ReturnType<typeof useNavigate>,
): void {
  const target = notificationDeepLink(item)
  const notification = new Notification(notificationTitle(item, t), {
    body: item.summary,
    tag: notificationTag('notification', item.type, item.id),
    icon: '/logo.svg',
  })
  notification.onclick = () => {
    window.focus()
    if (target !== null) {
      void navigate(target)
    }
  }
}

/** 弹出 critical 告警通知：标题带级别前缀，正文用与铃铛一致的本地化状态流转描述 */
function fireCriticalAlertNotification(
  item: AlertEventItem,
  t: Parameters<typeof alertSubtitle>[1],
  navigate: ReturnType<typeof useNavigate>,
): void {
  const subject =
    item.serverId !== '' ? item.serverId : t(`observability.alertEvents.type.${item.type}`, { defaultValue: item.type })
  const notification = new Notification(t('notifications.push.alertTitle', { subject }), {
    body: alertSubtitle(item, t),
    tag: notificationTag('alert', item.type, item.id),
    icon: '/logo.svg',
  })
  notification.onclick = () => {
    window.focus()
    void navigate('/alert-events')
  }
}
