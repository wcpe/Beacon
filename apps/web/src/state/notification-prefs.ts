// 浏览器推送偏好（PR-D）：localStorage 持久 + useSyncExternalStore 订阅，与 theme/locale 同构。
// 三键语义：
// - enabled：总开关（默认 false——未授权前无意义，且推送是增量打扰，默认应由用户显式开启）；
// - approvalEvents：审批闭环事件（通知中心的 approval.* 条目）；
// - criticalAlerts：critical 级告警事件（alert-events 流）。
// 两个分类开关独立于总开关记忆：关总开关不清分类选择，重开后原样恢复。
import { useSyncExternalStore } from 'react'

const PREFS_KEY = 'beacon.notificationPrefs.v1'

export interface NotificationPrefs {
  enabled: boolean
  approvalEvents: boolean
  criticalAlerts: boolean
}

/** 缺键 / 损坏数据时的兜底默认值 */
export const DEFAULT_NOTIFICATION_PREFS: NotificationPrefs = {
  enabled: false,
  approvalEvents: true,
  criticalAlerts: true,
}

/**
 * 把持久化文本解析为偏好对象：损坏 JSON / 非对象 / 缺字段一律按默认值兜底合并，
 * 不允许局部坏数据把整个偏好打回出厂（如 enabled=true 但丢了 approvalEvents 字段）。
 * 独立导出便于直接做单测（模块级单例的初始读取时机不可控）。
 */
export function parseNotificationPrefs(raw: string | null): NotificationPrefs {
  if (raw === null) {
    return { ...DEFAULT_NOTIFICATION_PREFS }
  }
  try {
    const parsed = JSON.parse(raw) as Partial<Record<keyof NotificationPrefs, unknown>> | null
    if (parsed === null || typeof parsed !== 'object') {
      return { ...DEFAULT_NOTIFICATION_PREFS }
    }
    return {
      enabled: typeof parsed.enabled === 'boolean' ? parsed.enabled : DEFAULT_NOTIFICATION_PREFS.enabled,
      approvalEvents:
        typeof parsed.approvalEvents === 'boolean' ? parsed.approvalEvents : DEFAULT_NOTIFICATION_PREFS.approvalEvents,
      criticalAlerts:
        typeof parsed.criticalAlerts === 'boolean' ? parsed.criticalAlerts : DEFAULT_NOTIFICATION_PREFS.criticalAlerts,
    }
  } catch {
    return { ...DEFAULT_NOTIFICATION_PREFS }
  }
}

const listeners = new Set<() => void>()
let snapshot: NotificationPrefs = readFromStorage()

function readFromStorage(): NotificationPrefs {
  try {
    return parseNotificationPrefs(localStorage.getItem(PREFS_KEY))
  } catch {
    // 隐私模式等存储不可用场景：按默认值运行，推送功能自然处于关闭态
    return { ...DEFAULT_NOTIFICATION_PREFS }
  }
}

function persist(next: NotificationPrefs): void {
  try {
    localStorage.setItem(PREFS_KEY, JSON.stringify(next))
  } catch {
    // 写入失败仅影响持久化，内存态照常更新（本次会话内一致）
  }
  snapshot = next
  for (const listener of listeners) {
    listener()
  }
}

/** 整组更新偏好；两处设置入口（铃铛行 / 运维设置页）共用，useSyncExternalStore 天然互相同步 */
export function setNotificationPrefs(next: NotificationPrefs): void {
  persist(next)
}

/** 单键补丁式更新（开关逐个 toggle 的典型用法） */
export function patchNotificationPrefs(patch: Partial<NotificationPrefs>): void {
  persist({ ...snapshot, ...patch })
}

export function currentNotificationPrefs(): NotificationPrefs {
  return snapshot
}

function subscribe(callback: () => void): () => void {
  listeners.add(callback)
  return () => {
    listeners.delete(callback)
  }
}

function getSnapshot(): NotificationPrefs {
  return snapshot
}

export function useNotificationPrefs(): NotificationPrefs {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}
