// Notification 权限状态读取与申请（PR-D 设置 UX 共用）：
// 权限值没有浏览器事件可订阅——组件重挂载（铃铛菜单开合）时自然重读；
// requestPermission 完成后手动同步最新值。三态之外的第四种状态 unsupported
// 表示 API 不存在（SSR / 旧浏览器 / 测试环境），UI 层据此降级为说明文案。
import { useCallback, useState } from 'react'

import { browserNotificationSupported } from './use-browser-notifications'

export type NotificationPermissionState = 'unsupported' | NotificationPermission

function readPermission(): NotificationPermissionState {
  if (!browserNotificationSupported()) {
    return 'unsupported'
  }
  return Notification.permission
}

/**
 * 读取当前 Notification 权限并给出申请动作。
 * 申请结果经返回值与内部 state 双通道同步：调用方据此决定是否联动打开推送总开关。
 */
export function useNotificationPermission(): {
  permission: NotificationPermissionState
  /** 调起浏览器授权弹窗；返回最终权限态（用户拒绝/关闭弹窗也会落定一个值） */
  requestPermission: () => Promise<NotificationPermissionState>
} {
  const [permission, setPermission] = useState<NotificationPermissionState>(() => readPermission())

  const requestPermission = useCallback(async (): Promise<NotificationPermissionState> => {
    if (!browserNotificationSupported()) {
      return 'unsupported'
    }
    try {
      const result = await Notification.requestPermission()
      setPermission(result)
      return result
    } catch {
      // 非安全上下文等场景授权调用本身会抛错：按当前态原样回报，不破坏调用链
      return readPermission()
    }
  }, [])

  return { permission, requestPermission }
}

/** 非 hook 场景的即时读取（如一次性判断），不具备响应性 */
export { readPermission as currentNotificationPermission }
