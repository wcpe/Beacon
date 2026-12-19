// 通知条目的展示派生（铃铛迷你中心与 /notifications 全量页共用）：
// 类型 → 图标/语义色/本地化标题，显式跳转入口 → 深链目标，时间 → 相对分档。
// 后端只存结构化快照，本文所有文案都按 type/字段在前端渲染，不消费成品文案。

import type { TFunction } from 'i18next'
import { CircleAlert, CircleCheck, Clock, FilePlus2, Info, TriangleAlert, type LucideIcon } from 'lucide-react'

import type { NotificationItem, NotificationLevel, NotificationType } from '@beacon/contracts'

/** 通知类型 → 语义图标（级别着色由 levelIconClass 负责） */
export function notificationIcon(type: NotificationType): LucideIcon {
  switch (type) {
    case 'approval.requested':
      return FilePlus2
    case 'approval.decided':
      return CircleCheck
    case 'approval.finished':
      return CircleCheck
    case 'approval.expired':
      return Clock
    default:
      return Info
  }
}

/** 级别 → 图标语义色（crit/warn/brand 与全站告警色板一致） */
export function notificationLevelIconClass(level: NotificationLevel): string {
  if (level === 'critical') {
    return 'text-crit'
  }
  if (level === 'warning') {
    return 'text-warn'
  }
  return 'text-brand'
}

/** 级别 → 徽章 variant（与告警级别同一语义：严重危急、警告注意、提示次要） */
export function notificationLevelBadgeVariant(level: NotificationLevel): 'crit' | 'warn' | 'off' {
  if (level === 'critical') {
    return 'crit'
  }
  if (level === 'warning') {
    return 'warn'
  }
  return 'off'
}

/** 备用图标（行内级别语义需要在类型图标之外表达时用） */
export function notificationLevelIcon(level: NotificationLevel): LucideIcon {
  if (level === 'critical') {
    return CircleAlert
  }
  if (level === 'warning') {
    return TriangleAlert
  }
  return Info
}

/** 按 type 渲染的本地化行首标题；未知类型回退原始 type 串不白屏 */
export function notificationTitle(item: NotificationItem, t: TFunction): string {
  return t(`notifications.types.${item.type}`, { defaultValue: item.type })
}

/** 按 type 渲染的本地化状态描述句（仅展开区展示）；未知类型回退空串（不渲染该行） */
export function notificationStatusDesc(item: NotificationItem, t: TFunction): string {
  return t(`notifications.statusDesc.${item.type}`, { defaultValue: '' })
}

/** refType 本地化标签（展开区 meta「关联对象」前半段）；未知类型回退原始 refType 串 */
export function notificationRefTypeLabel(item: NotificationItem, t: TFunction): string {
  if (item.refType === null || item.refType === '') {
    return ''
  }
  return t(`notifications.refTypes.${item.refType}`, { defaultValue: item.refType })
}

/**
 * 行点击深链目标：审批类 → /approvals/{requestId}（已注册子路由，命中详情聚焦）；
 * 无关联对象或未知 refType 返回 null（只标已读、不跳转）。
 */
export function notificationDeepLink(item: NotificationItem): string | null {
  if (item.refType === 'approval-request' && item.refId !== null && item.refId !== '') {
    return `/approvals/${encodeURIComponent(item.refId)}`
  }
  return null
}

/**
 * 相对时间（列表扫读用；绝对时间放 title 悬浮查看）。
 * 手写分档而不用 Intl.RelativeTimeFormat：输出要跟随 i18n 字典语言而不是浏览器语言。
 */
export function formatNotificationTimeAgo(t: TFunction, value?: string | null): string {
  if (!value) return '—'
  const ms = Date.parse(value)
  if (Number.isNaN(ms)) return '—'
  const diffMin = Math.round((Date.now() - ms) / 60_000)
  if (diffMin < 1) return t('notifications.timeAgo.justNow')
  if (diffMin < 60) return t('notifications.timeAgo.minutes', { count: diffMin })
  const diffHour = Math.round(diffMin / 60)
  if (diffHour < 24) return t('notifications.timeAgo.hours', { count: diffHour })
  return t('notifications.timeAgo.days', { count: Math.round(diffHour / 24) })
}

/** 未读判定（readAt 为 null 即未读；空串防御性视为未读） */
export function isUnread(item: NotificationItem): boolean {
  return item.readAt === null || item.readAt === ''
}
