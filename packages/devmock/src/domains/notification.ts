// 通知中心 mock：分页列表（status/type 过滤、createdAt 倒序）、未读计数、单条/全部已读、SSE 变更事件。
// 种子覆盖审批闭环四类 type × 三种 level × 已读/未读混合；审批域写操作（批准/拒绝/批量拒绝）
// 经 pushNotification 联动产生 decided 通知，演示「审批动作 → 铃铛实时感知」的完整闭环。

import { HttpResponse, type HttpHandler } from 'msw'
import type {
  NotificationChangedEvent,
  NotificationItem,
  NotificationLevel,
  NotificationListResponse,
  NotificationReadAllResponse,
  NotificationType,
  NotificationUnreadCountResponse,
} from '@beacon/contracts'

import { jsonError, mockGet, mockPost, paginate, pathParam, queryStr, type MockRequestInfo } from '../http'
import { defineScenarioStore } from '../store'
import { getMockDataVolumeCount, type MockScenario } from '../scenario'
import { isoOffset } from '../support'

const HOUR = 3_600_000

interface NotificationState {
  rows: NotificationItem[]
  /** 自增 id（种子之后动态产生的通知用） */
  nextId: number
  /** 活跃 SSE 流控制器：已读等变更发生时向所有订阅方广播极瘦帧 */
  streams: Set<ReadableStreamDefaultController<Uint8Array>>
}

function makeNotification(input: {
  id: number
  type: NotificationType
  level: NotificationLevel
  summary: string
  reason?: string | null
  refType?: string | null
  refId?: string | null
  read: boolean
  ageMs: number
}): NotificationItem {
  const createdAt = isoOffset(-input.ageMs)
  return {
    id: input.id,
    type: input.type,
    level: input.level,
    summary: input.summary,
    reason: input.reason ?? null,
    refType: input.refType ?? null,
    refId: input.refId ?? null,
    recipient: null,
    // 已读条目标记为创建后约一刻钟内被读，避免「先读后建」的反直觉时间线
    readAt: input.read ? isoOffset(-input.ageMs + 15 * 60_000) : null,
    createdAt,
  }
}

function buildNotifications(scenario: MockScenario): NotificationState {
  const streams = new Set<ReadableStreamDefaultController<Uint8Array>>()
  if (scenario === 'empty') {
    return { rows: [], nextId: 100, streams }
  }
  const rows = [
    // 未读：新审批申请（info）——refId 对齐审批域种子单，铃铛点过去能命中详情
    makeNotification({
      id: 1,
      type: 'approval.requested',
      level: 'info',
      summary: '提审变更单 #5002：经济系统配置调优',
      reason: '按变更窗口执行，需统一审批留痕',
      refType: 'approval-request',
      refId: 'apr_change_9101',
      read: false,
      ageMs: 2 * HOUR,
    }),
    // 未读：归档申请（高危但仍是申请本身，info）
    makeNotification({
      id: 2,
      type: 'approval.requested',
      level: 'info',
      summary: '归档离线 backend-37，退出默认观测范围',
      reason: '实例长期离线，归档后不再接收流量',
      refType: 'approval-request',
      refId: 'apr_server_9102',
      read: false,
      ageMs: 30 * 60_000,
    }),
    // 未读：执行失败（critical）
    makeNotification({
      id: 3,
      type: 'approval.finished',
      level: 'critical',
      summary: '控制面升级到 release-0.21.7',
      reason: '执行失败：滚动升级第一批次健康检查未通过',
      refType: 'approval-request',
      refId: 'apr_upgrade_9105',
      read: false,
      ageMs: 5 * HOUR,
    }),
    // 未读：申请过期（warning）
    makeNotification({
      id: 4,
      type: 'approval.expired',
      level: 'warning',
      summary: '证据已过期的配置发布申请',
      reason: '申请超过有效期未裁决，已自动过期',
      refType: 'approval-request',
      refId: 'apr_evidence_9107',
      read: false,
      ageMs: 26 * HOUR,
    }),
    // 已读：执行成功（info）
    makeNotification({
      id: 5,
      type: 'approval.finished',
      level: 'info',
      summary: '恢复测试命名空间只读归档状态',
      reason: '执行已受理并完成',
      refType: 'approval-request',
      refId: 'apr_namespace_9104',
      read: true,
      ageMs: 2 * 24 * HOUR,
    }),
    // 已读：被拒绝（warning）
    makeNotification({
      id: 6,
      type: 'approval.decided',
      level: 'warning',
      summary: '发布经济系统配置版本 cfg-1842',
      reason: '风险窗口不匹配，需补充回滚计划',
      refType: 'approval-request',
      refId: 'apr_config_9103',
      read: true,
      ageMs: 6 * HOUR,
    }),
    // 已读：批准（info）
    makeNotification({
      id: 7,
      type: 'approval.decided',
      level: 'info',
      summary: '重新启用已禁用身份 identity-disabled-8',
      reason: '批准并执行',
      refType: 'approval-request',
      refId: 'apr_withdraw_9108',
      read: true,
      ageMs: 45 * 60_000,
    }),
    // 已读：无关联对象的广播型通知（refType 为 null 的形态也覆盖到）
    makeNotification({
      id: 8,
      type: 'approval.expired',
      level: 'warning',
      summary: '历史审批申请批量过期迁移完成',
      reason: '过期迁移巡检把 9 条陈年待审批申请迁移为已过期',
      read: true,
      ageMs: 3 * 24 * HOUR,
    }),
  ]
  if (scenario === 'huge') {
    const types: NotificationType[] = ['approval.requested', 'approval.decided', 'approval.finished', 'approval.expired']
    const levels: NotificationLevel[] = ['info', 'warning', 'critical']
    for (let i = 0; i < 1000; i += 1) {
      rows.push(
        makeNotification({
          id: 100 + i,
          type: types[i % types.length],
          level: levels[i % levels.length],
          summary: `批量通知演示 #${String(i + 1).padStart(4, '0')}`,
          reason: `超大量场景的第 ${String(i + 1)} 条通知`,
          refType: 'approval-request',
          refId: `apr_bulk_${String((i % 100) + 1).padStart(3, '0')}`,
          read: i % 3 !== 0,
          ageMs: (i + 1) * HOUR,
        }),
      )
    }
  }
  // 数据量档位扩容（数据量验收用）：与审批域同口径补齐到目标条目数
  const types: NotificationType[] = ['approval.requested', 'approval.decided', 'approval.finished', 'approval.expired']
  for (let i = rows.length; i < getMockDataVolumeCount(); i += 1) {
    rows.push(
      makeNotification({
        id: 20_000 + i,
        type: types[i % types.length],
        level: i % 3 === 0 ? 'warning' : 'info',
        summary: `数据量验收通知 #${String(i + 1).padStart(4, '0')}`,
        reason: `第 ${String(i + 1)} 条数据量验收通知`,
        refType: 'approval-request',
        refId: `apr_volume_${String(i + 1).padStart(4, '0')}`,
        read: i % 2 === 0,
        ageMs: (i + 1) * HOUR,
      }),
    )
  }
  return { rows, nextId: 30_000, streams }
}

const getNotificationState: () => NotificationState = defineScenarioStore(buildNotifications)

function unreadCount(state: NotificationState): number {
  return state.rows.filter((row) => row.readAt === null).length
}

/** SSE 帧编码：与后端同形（data 一行 JSON + 空行），保活注释由真机链路负责，mock 不发 */
function encodeFrame(event: NotificationChangedEvent): Uint8Array {
  return new TextEncoder().encode(`data: ${JSON.stringify(event)}\n\n`)
}

/** 向全部活跃 SSE 订阅广播最新未读数（已读 / 全部已读 / 新增通知后调用） */
function broadcastChanged(state: NotificationState): void {
  const frame = encodeFrame({ type: 'changed', unreadCount: unreadCount(state) })
  for (const controller of state.streams) {
    try {
      controller.enqueue(frame)
    } catch {
      // 已关闭/已取消的流：从注册表剔除，不阻断其余订阅方
      state.streams.delete(controller)
    }
  }
}

/**
 * 新增一条通知（审批域写操作联动调用）：插入队首（最新），广播未读数变化。
 * refId/refType 由调用方给出；reason 可空。
 */
export function pushNotification(input: {
  type: NotificationType
  level: NotificationLevel
  summary: string
  reason?: string | null
  refType?: string | null
  refId?: string | null
}): void {
  const state = getNotificationState()
  const row: NotificationItem = {
    id: state.nextId,
    type: input.type,
    level: input.level,
    summary: input.summary,
    reason: input.reason ?? null,
    refType: input.refType ?? null,
    refId: input.refId ?? null,
    recipient: null,
    readAt: null,
    createdAt: new Date().toISOString(),
  }
  state.nextId += 1
  state.rows.unshift(row)
  broadcastChanged(state)
}

function listNotifications(request: Request): Response {
  const url = new URL(request.url)
  const state = getNotificationState()
  const status = queryStr(url, 'status')
  const type = queryStr(url, 'type')
  const rows = state.rows
    .filter((row) => {
      if (status === 'unread' && row.readAt !== null) return false
      if (status === 'read' && row.readAt === null) return false
      if (type !== null && row.type !== type) return false
      return true
    })
    // 契约：列表恒按 createdAt 倒序（最新在前），过滤不改变排序
    .sort((left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt))
  const { items, total } = paginate(rows, url)
  return HttpResponse.json({ items, total } satisfies NotificationListResponse)
}

function unreadCountResponse(): Response {
  const state = getNotificationState()
  return HttpResponse.json({ count: unreadCount(state) } satisfies NotificationUnreadCountResponse)
}

function markRead(info: MockRequestInfo): Response {
  const state = getNotificationState()
  const id = Number.parseInt(pathParam(info, 'id'), 10)
  const row = state.rows.find((item) => item.id === id)
  if (!row) {
    return jsonError(404, 'notification_not_found', '通知不存在')
  }
  // 幂等：已读行直接原样返回，不再刷新 readAt
  if (row.readAt === null) {
    row.readAt = new Date().toISOString()
    broadcastChanged(state)
  }
  return HttpResponse.json(row)
}

function markAllRead(): Response {
  const state = getNotificationState()
  const readAt = new Date().toISOString()
  let affected = 0
  for (const row of state.rows) {
    if (row.readAt === null) {
      row.readAt = readAt
      affected += 1
    }
  }
  if (affected > 0) {
    broadcastChanged(state)
  }
  return HttpResponse.json({ affected } satisfies NotificationReadAllResponse)
}

/**
 * 变更事件流（SSE）：按 Accept 内容协商。
 * - text/event-stream → 长连流：初帧即当前未读数快照，之后读操作触发的变化实时广播；
 *   演示模式无后台推进进程，不产生额外的自发帧。
 * - 否则 → 一次性 JSON 快照帧（便于排障与非 SSE 客户端读取当前计数）。
 */
function eventsStream(info: MockRequestInfo): Response {
  const state = getNotificationState()
  const snapshot: NotificationChangedEvent = { type: 'changed', unreadCount: unreadCount(state) }
  if (!(info.request.headers.get('Accept') ?? '').includes('text/event-stream')) {
    return HttpResponse.json(snapshot)
  }
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(encodeFrame(snapshot))
      state.streams.add(controller)
      // 连接中止（页面卸载 / 主动退订）时移出注册表，避免泄漏与向死流写入
      info.request.signal.addEventListener('abort', () => {
        state.streams.delete(controller)
      })
    },
  })
  return new HttpResponse(stream, {
    headers: {
      'Content-Type': 'text/event-stream; charset=utf-8',
      'Cache-Control': 'no-cache',
      'X-Accel-Buffering': 'no',
    },
  })
}

export const notificationHandlers: HttpHandler[] = [
  mockGet('/admin/v2/notifications', ({ request }) => listNotifications(request)),
  mockGet('/admin/v2/notifications/unread-count', () => unreadCountResponse()),
  mockGet('/admin/v2/notifications/events', eventsStream),
  mockPost('/admin/v2/notifications/read-all', () => markAllRead()),
  mockPost('/admin/v2/notifications/:id/read', markRead),
]
