// 审批中心视图模式持久化：`workbench`（主从工作台，默认）/ `table`（表格）。
//
// 只做「记住了哪个视图」这一件事：为什么不用 URL query 而用 localStorage ——
// 视图是使用者的个人偏好（有人习惯逐条看详情、有人习惯一次扫全表），
// 放进 URL 会让分享出来的深链把别人的布局也改掉；而 `/approvals/:requestId`
// 已经占用了 URL 表达「看哪一条」，再塞视图会与详情深链互相干扰。
//
// 模块级快照 + localStorage + 订阅集合（与 state/service-analysis-selection.ts 同构）。
import { useSyncExternalStore } from 'react'

const STORAGE_KEY = 'beacon.approvals.viewMode'

export type ApprovalViewMode = 'workbench' | 'table'

/** 默认保持工作台：首次访问不改变既有体验，只有使用者主动切换才写偏好。 */
const DEFAULT_MODE: ApprovalViewMode = 'workbench'

const listeners = new Set<() => void>()

let snapshot: ApprovalViewMode = readFromStorage()

function readFromStorage(): ApprovalViewMode {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    // 非法值（历史键名残留 / 手工改坏）一律回落默认，绝不把未识别的串送进渲染分支
    if (raw === 'workbench' || raw === 'table') {
      return raw
    }
  } catch {
    // 隐私模式等读取失败忽略
  }
  return DEFAULT_MODE
}

function subscribe(callback: () => void): () => void {
  listeners.add(callback)
  return () => {
    listeners.delete(callback)
  }
}

function getSnapshot(): ApprovalViewMode {
  return snapshot
}

/** 切换视图：立即生效（订阅者同步重渲染）并尽力持久化。 */
export function setApprovalViewMode(mode: ApprovalViewMode): void {
  if (mode === snapshot) return
  try {
    localStorage.setItem(STORAGE_KEY, mode)
  } catch {
    // 写入失败只影响下次访问的偏好恢复，本次切换照常生效
  }
  snapshot = mode
  for (const listener of listeners) {
    listener()
  }
}

/** 读取当前视图模式（非 React 环境用）。 */
export function getApprovalViewMode(): ApprovalViewMode {
  return snapshot
}

/**
 * 测试用：复位视图模式，避免跨用例串状态（setup.ts 不清 localStorage）。
 *
 * 不传参数 = 回到默认并清掉持久化；传参数 = 把该模式写进 localStorage 并同步内存快照，
 * 用于「预置偏好后首屏就是某个视图」这类用例——模块级快照只在 import 时读过一次 storage，
 * 直接改 localStorage 不会让快照变化。
 */
export function resetApprovalsViewModeForTests(mode?: ApprovalViewMode): void {
  try {
    if (mode === undefined) {
      localStorage.removeItem(STORAGE_KEY)
    } else {
      localStorage.setItem(STORAGE_KEY, mode)
    }
  } catch {
    // 忽略
  }
  snapshot = mode ?? DEFAULT_MODE
  for (const listener of listeners) {
    listener()
  }
}

/** React hook：`[当前模式, 切换函数]`。 */
export function useApprovalViewMode(): [ApprovalViewMode, (mode: ApprovalViewMode) => void] {
  const mode = useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
  return [mode, setApprovalViewMode]
}
