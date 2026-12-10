// 通知中心响应契约（/admin/v2/notifications*）。
// 真源：审批闭环四类事件的通知读模型；条目只存结构化快照字段（type+refId+summary+reason），
// 不存成品文案——i18n 由前端按 type 渲染，与全站一致。

import type { Paged } from './common'

/** 通知类型：v1 只覆盖审批闭环四类 */
export type NotificationType =
  | 'approval.requested'
  | 'approval.decided'
  | 'approval.finished'
  | 'approval.expired'

/** 通知级别语义：info 常态、warning 需留意、critical 执行失败等高危 */
export type NotificationLevel = 'info' | 'warning' | 'critical'

/** 列表已读状态过滤：all 全部 / unread 未读 / read 已读 */
export type NotificationReadFilter = 'all' | 'unread' | 'read'

export interface NotificationItem {
  id: number
  type: NotificationType
  level: NotificationLevel
  /** 安全摘要（快照字段，非成品文案；前端与本地化标题并列展示） */
  summary: string
  /** 申请理由 / 结果说明等补充内容；无则 null */
  reason: string | null
  /** 关联对象类型（审批类为 approval-request）；无关联为 null */
  refType: string | null
  /** 关联对象标识（审批类为 approval requestId）；与 refType 配对 */
  refId: string | null
  /** 定向接收者（预留；NULL = 全员广播，v1 不写值） */
  recipient: string | null
  /** 已读时间（RFC3339）；null = 未读 */
  readAt: string | null
  createdAt: string
}

export type NotificationListResponse = Paged<NotificationItem>

/** GET /admin/v2/notifications/unread-count：铃铛角标高频读取 */
export interface NotificationUnreadCountResponse {
  count: number
}

/** POST /admin/v2/notifications/read-all：返回本次标记为已读的条数 */
export interface NotificationReadAllResponse {
  affected: number
}

/**
 * SSE 变更帧（GET /admin/v2/notifications/events）：
 * 初帧为当前 unreadCount 快照，后续帧同形极瘦——客户端收到即按 count 更新角标并失效列表，
 * 不在帧内携带条目本体。25s 保活为注释行，不构成本类型实例。
 */
export interface NotificationChangedEvent {
  type: 'changed'
  unreadCount: number
}
