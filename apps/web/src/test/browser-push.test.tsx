// 浏览器推送（PR-D）测试：
// - 偏好存储：默认值 / 读写 / 损坏 JSON 与缺字段兜底合并；
// - 游标 diff：首批建仓不推、增量按序触发、跨来源独立、游标不后退；
// - 推送引擎（useBrowserNotifications）：mock Notification 构造器，
//   验证增量触发、tag 去重键、document.hidden 门控、权限门控、分类开关门控、
//   Notification API 缺失时整体静默（零网络零异常）；
// - SSE 联动链：pushNotification → SSE 帧 → 列表失效 → 引擎触发（挂载 useUnreadNotificationCount 的真实链路）；
// - 铃铛菜单推送行权限三态；/settings 浏览器通知分区渲染与开关交互。
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { allHandlers, resetMockData, setMockScenario } from '@beacon/devmock'
import { pushNotification } from '@beacon/devmock'
import type { NotificationItem } from '@beacon/contracts'

import { useBrowserNotifications } from '../features/notifications/use-browser-notifications'
import { advanceCursor, parsePushCursor } from '../features/notifications/use-browser-notifications'
import PushSettingsBlock from '../features/notifications/push-settings'
import { useUnreadNotificationCount } from '../features/notifications/use-unread-count'
import { i18next } from '../i18n'
import SettingsPage from '../pages/settings'
import NotificationsMenu from '../shell/notifications-menu'
import { setLocale } from '../state/locale'
import {
  currentNotificationPrefs,
  parseNotificationPrefs,
  patchNotificationPrefs,
  setNotificationPrefs,
} from '../state/notification-prefs'
import '../i18n'

const server = setupServer(...allHandlers)

// ---- Notification 构造器 mock：jsdom 无 Notification API，测试全量打桩 ----

interface NotificationInstance {
  title: string
  options: NotificationOptions | undefined
  onclick: (() => void) | null
}

const instances: NotificationInstance[] = []

class NotificationMock {
  static permission: NotificationPermission = 'granted'

  static requestPermission: () => Promise<NotificationPermission> = () => Promise.resolve('granted')

  title: string

  options: NotificationOptions | undefined

  // 仅类型声明：实际属性在构造器内以 defineProperty 挂到实例（getter/setter 代理到记录项）
  declare onclick: (() => void) | null

  constructor(title: string, options?: NotificationOptions) {
    this.title = title
    this.options = options
    instances.push({ title, options, onclick: null })
    // 让实例数组里那一项跟随本实例的 onclick 赋值（点击深链断言用）
    const record = instances[instances.length - 1]
    Object.defineProperty(this, 'onclick', {
      get: () => record.onclick,
      set: (handler: (() => void) | null) => {
        record.onclick = handler
      },
    })
  }
}

/** 安装/重置 Notification 打桩：permission 默认 granted（各用例再按需覆盖） */
function stubNotification(permission: NotificationPermission = 'granted'): void {
  NotificationMock.permission = permission
  NotificationMock.requestPermission = () => Promise.resolve(permission)
  Object.defineProperty(globalThis, 'Notification', {
    value: NotificationMock,
    writable: true,
    configurable: true,
  })
}

function removeNotification(): void {
  Object.defineProperty(globalThis, 'Notification', {
    value: undefined,
    writable: true,
    configurable: true,
  })
}

/** 切换 document.hidden（jsdom 默认 false 即页面可见） */
function setDocumentHidden(hidden: boolean): void {
  Object.defineProperty(document, 'hidden', { value: hidden, configurable: true })
}

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})

beforeEach(() => {
  setMockScenario('normal')
  resetMockData()
  instances.length = 0
  stubNotification('granted')
  setDocumentHidden(true)
  // 偏好复位到「全开」基线（推送引擎测试主线）；各 UX 用例再按需覆盖
  setNotificationPrefs({ enabled: true, approvalEvents: true, criticalAlerts: true })
})

afterEach(async () => {
  server.resetHandlers()
  localStorage.clear()
  removeNotification()
  setDocumentHidden(false)
  setLocale('zh-CN')
  await i18next.changeLanguage('zh-CN')
})

afterAll(() => {
  server.close()
})

function makeNotificationItem(id: number): NotificationItem {
  return {
    id,
    type: 'approval.requested',
    level: 'info',
    summary: `测试通知 ${String(id)}`,
    reason: null,
    refType: 'approval-request',
    refId: `apr_test_${String(id)}`,
    recipient: null,
    readAt: null,
    createdAt: new Date().toISOString(),
  }
}

function makeAlertRow(id: number, level: 'critical' | 'warning' = 'critical') {
  return {
    id,
    type: 'health-transition',
    level,
    serverId: `backend-${String(id)}`,
    namespace: 'prod',
    message: `backend-${String(id)} 状态 online → lost`,
    detail: '35s 未心跳 > ttl 30s',
    createdAt: new Date().toISOString(),
    status: 'open' as const,
    handledBy: null,
    handledAt: null,
    handleNote: null,
  }
}

/** 把通知列表第一页钉成给定 id 序列 */
function pinNotifications(ids: number[]): void {
  const items = ids.map(makeNotificationItem)
  server.use(
    http.get('*/admin/v2/notifications', ({ request }) => {
      const url = new URL(request.url)
      if (url.searchParams.get('page') === '1' || !url.searchParams.has('page')) {
        return HttpResponse.json({ items, total: items.length })
      }
      return HttpResponse.json({ items: [], total: items.length })
    }),
  )
}

/** 把 critical 告警查询钉成给定 id 序列（level=critical 过滤下的第一页） */
function pinCriticalAlerts(ids: number[]): void {
  server.use(
    http.get('*/admin/v1/alert-events', ({ request }) => {
      const url = new URL(request.url)
      if (url.searchParams.get('level') === 'critical') {
        const items = ids.map((id) => makeAlertRow(id))
        return HttpResponse.json({ items, total: items.length })
      }
      return HttpResponse.json({ items: [], total: 0 })
    }),
  )
}

/** 推送引擎探针：只挂 useBrowserNotifications（不带铃铛的 SSE 订阅） */
function PushProbe() {
  useBrowserNotifications()
  return null
}

function PathProbe() {
  const location = useLocation()
  return <span data-testid="current-path">{location.pathname}</span>
}


/** querySelector 断言辅助：元素必须存在且为 HTMLElement，否则直接让用例失败（避免非空断言与 as 双重违规） */
function mustQuery(selector: string): HTMLElement {
  const el = document.querySelector(selector)
  if (!(el instanceof HTMLElement)) {
    throw new Error(`元素不存在或不是 HTMLElement: ${selector}`)
  }
  return el
}

function renderPushProbe() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/dashboard']}>
        <PathProbe />
        <PushProbe />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return queryClient
}

/** 等待引擎完成首个数据批次（首批建仓不推；用查询落地后游标写入作为就绪信号） */
async function waitCursorSeeded(): Promise<void> {
  await waitFor(() => {
    expect(localStorage.getItem('beacon.browserPushCursor.v1')).not.toBeNull()
  })
}

describe('偏好存储', () => {
  it('缺键与损坏 JSON 兜底为默认值（enabled=false / 两个分类开）', () => {
    expect(parseNotificationPrefs(null)).toEqual({ enabled: false, approvalEvents: true, criticalAlerts: true })
    expect(parseNotificationPrefs('not-json')).toEqual({ enabled: false, approvalEvents: true, criticalAlerts: true })
    expect(parseNotificationPrefs('"a-string"')).toEqual({ enabled: false, approvalEvents: true, criticalAlerts: true })
  })

  it('缺字段按字段级兜底合并，不整组重置', () => {
    expect(parseNotificationPrefs('{"enabled":true}')).toEqual({
      enabled: true,
      approvalEvents: true,
      criticalAlerts: true,
    })
    expect(parseNotificationPrefs('{"enabled":true,"approvalEvents":false,"criticalAlerts":0}')).toEqual({
      enabled: true,
      approvalEvents: false,
      criticalAlerts: true,
    })
  })

  it('写入后可读取，补丁更新只改目标键', () => {
    setNotificationPrefs({ enabled: true, approvalEvents: false, criticalAlerts: true })
    expect(currentNotificationPrefs()).toEqual({ enabled: true, approvalEvents: false, criticalAlerts: true })
    patchNotificationPrefs({ criticalAlerts: false })
    expect(currentNotificationPrefs()).toEqual({ enabled: true, approvalEvents: false, criticalAlerts: false })
    // 持久化文本与内存态一致
    expect(JSON.parse(localStorage.getItem('beacon.notificationPrefs.v1') ?? '{}')).toMatchObject({
      enabled: true,
      criticalAlerts: false,
    })
  })

  it('游标解析：损坏数据按未初始化兜底', () => {
    expect(parsePushCursor(null)).toEqual({ notifications: null, alerts: null })
    expect(parsePushCursor('broken')).toEqual({ notifications: null, alerts: null })
    expect(parsePushCursor('{"notifications":12,"alerts":"x"}')).toEqual({ notifications: 12, alerts: null })
  })
})

describe('游标 diff（advanceCursor）', () => {
  it('首批数据只建仓不产出；增量按 id 升序返回；两个来源游标独立', () => {
    const seed = [{ id: 5 }, { id: 3 }, { id: 8 }]
    expect(advanceCursor('notifications', seed)).toEqual([])
    // 第二批混入乱序增量：只取 id > 8 且升序
    const fresh = advanceCursor('notifications', [{ id: 8 }, { id: 11 }, { id: 9 }, { id: 2 }])
    expect(fresh.map((i) => i.id)).toEqual([9, 11])
    // alerts 来源独立：首批同样建仓不产出
    expect(advanceCursor('alerts', [{ id: 5 }])).toEqual([])
    expect(advanceCursor('alerts', [{ id: 5 }, { id: 7 }]).map((i) => i.id)).toEqual([7])
    // 持久化游标两键各自落定
    expect(parsePushCursor(localStorage.getItem('beacon.browserPushCursor.v1'))).toEqual({
      notifications: 11,
      alerts: 7,
    })
  })

  it('窗口内最大 id 后退时游标不后退（窗口只装最新一页）', () => {
    advanceCursor('notifications', [{ id: 10 }])
    const fresh = advanceCursor('notifications', [{ id: 4 }])
    expect(fresh).toEqual([])
    expect(parsePushCursor(localStorage.getItem('beacon.browserPushCursor.v1')).notifications).toBe(10)
  })
})

describe('推送引擎', () => {
  it('首批建仓不推；新增条目触发一次推送，标题/正文/tag/图标正确', async () => {
    pinNotifications([1, 2, 3])
    pinCriticalAlerts([])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()
    expect(instances).toHaveLength(0)

    // 新通知 id=4 到达 → 触发恰好一条
    pinNotifications([4, 3, 2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await waitFor(() => {
      expect(instances).toHaveLength(1)
    })
    expect(instances[0]?.title).toBe('新审批申请')
    expect(instances[0]?.options?.body).toBe('测试通知 4')
    expect(instances[0]?.options?.tag).toBe('beacon-notification-approval.requested-4')
    expect(instances[0]?.options?.icon).toBe('/logo.svg')
  })

  it('重复刷新不重复弹出（游标幂等）', async () => {
    pinNotifications([1])
    pinCriticalAlerts([])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinNotifications([2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await waitFor(() => {
      expect(instances).toHaveLength(1)
    })
    // 数据不变再刷两轮：游标已推进，不再触发
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(1)
  })

  it('页面可见（document.hidden=false）时不推送', async () => {
    setDocumentHidden(false)
    pinNotifications([1])
    pinCriticalAlerts([])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinNotifications([2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)
  })

  it('权限非 granted 时不推送', async () => {
    stubNotification('denied')
    pinNotifications([1])
    pinCriticalAlerts([])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinNotifications([2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)
  })

  it('审批事件分类开关关闭时审批通知不推；总开关关闭时全部不推', async () => {
    pinNotifications([1])
    pinCriticalAlerts([])
    // 先关掉审批分类开关建仓（游标推进不受影响——关闭期间的事件重开不补推）
    patchNotificationPrefs({ approvalEvents: false })
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinNotifications([2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)

    // 重开分类开关：关闭期间产生的 id=2 不补推（游标已过）
    patchNotificationPrefs({ approvalEvents: true })
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)

    // 总开关关闭：新条目也不推
    patchNotificationPrefs({ enabled: false })
    pinNotifications([3, 2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)
  })

  it('critical 告警走独立游标：新增 critical 告警触发推送，标题带级别前缀', async () => {
    pinNotifications([])
    pinCriticalAlerts([10])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinCriticalAlerts([11, 10])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['alert-events', 'push-feed'] })
    })
    await waitFor(() => {
      expect(instances).toHaveLength(1)
    })
    expect(instances[0]?.title).toBe('严重告警：backend-11')
    expect(instances[0]?.options?.tag).toBe('beacon-alert-health-transition-11')
  })

  it('严重告警分类开关关闭时 critical 告警不推', async () => {
    pinNotifications([])
    pinCriticalAlerts([10])
    patchNotificationPrefs({ criticalAlerts: false })
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinCriticalAlerts([11, 10])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['alert-events', 'push-feed'] })
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(instances).toHaveLength(0)
  })

  it('Notification API 缺失（undefined）时整体静默：不挂载查询、不抛异常', async () => {
    removeNotification()
    let notificationsCalls = 0
    let alertsCalls = 0
    server.use(
      http.get('*/admin/v2/notifications', () => {
        notificationsCalls += 1
        return HttpResponse.json({ items: [], total: 0 })
      }),
      http.get('*/admin/v1/alert-events', () => {
        alertsCalls += 1
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPushProbe()
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(instances).toHaveLength(0)
    expect(notificationsCalls).toBe(0)
    expect(alertsCalls).toBe(0)
  })

  it('点击通知聚焦窗口并深链跳转（审批 → /approvals/:id）', async () => {
    pinNotifications([1])
    pinCriticalAlerts([])
    const queryClient = renderPushProbe()
    await waitCursorSeeded()

    pinNotifications([2, 1])
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ['notifications', 'list', 'push-feed'] })
    })
    await waitFor(() => {
      expect(instances).toHaveLength(1)
    })
    const focusSpy = vi.spyOn(window, 'focus').mockImplementation(() => {
      // jsdom focus 为空操作，桩住只为断言调用
    })
    instances[0]?.onclick?.()
    expect(focusSpy).toHaveBeenCalled()
    await waitFor(() => {
      expect(screen.getByTestId('current-path')).toHaveTextContent('/approvals/apr_test_2')
    })
    focusSpy.mockRestore()
  })

  it('SSE 联动链：pushNotification → unread-count 失效列表 → 引擎触发（不重复订阅 SSE）', async () => {
    // 引擎 + 未读数 hook 同挂（与真实 shell 一致）：SSE 帧到达时由 unread-count hook 代为失效列表查询
    function ShellProbe() {
      useBrowserNotifications()
      const { live } = useUnreadNotificationCount()
      return <span data-testid="sse-live">{live ? 'live' : 'polling'}</span>
    }
    pinCriticalAlerts([])
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <ShellProbe />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    // devmock normal 种子 8 条通知：首批建仓不推
    await waitCursorSeeded()
    expect(instances).toHaveLength(0)
    // 等 SSE 真正连上再推：广播帧只送达已注册的控制器，未连接时推会丢帧
    await waitFor(() => {
      expect(screen.getByTestId('sse-live')).toHaveTextContent('live')
    })

    // 审批域写操作联动产生新通知（devmock 广播 SSE 帧）
    act(() => {
      pushNotification({
        type: 'approval.decided',
        level: 'warning',
        summary: '发布经济系统配置版本 cfg-9999',
        reason: '风险窗口不匹配',
        refType: 'approval-request',
        refId: 'apr_config_9999',
      })
    })
    await waitFor(() => {
      expect(instances).toHaveLength(1)
    })
    expect(instances[0]?.title).toBe('审批已裁决')
    expect(instances[0]?.options?.body).toBe('发布经济系统配置版本 cfg-9999')
  })
})

describe('铃铛菜单推送行', () => {
  function renderMenu() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/dashboard']}>
          <NotificationsMenu />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }

  async function openMenu(user: ReturnType<typeof userEvent.setup>) {
    await user.click(screen.getByRole('button', { name: '通知' }))
    await waitFor(() => {
      expect(document.querySelector('[data-slot="push-menu-row"]')).not.toBeNull()
    })
  }

  it('permission=default：显「开启提醒」按钮，授权后自动打开总开关', async () => {
    stubNotification('default')
    NotificationMock.requestPermission = () => {
      NotificationMock.permission = 'granted'
      return Promise.resolve('granted' as NotificationPermission)
    }
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)

    const enableButton = mustQuery('[data-slot="push-enable-button"]')
    expect(document.querySelector('[data-slot="push-master-switch"]')).toBeNull()

    await user.click(enableButton)
    // 授权通过 → 按钮位替换为开关且总开关自动置开
    await waitFor(() => {
      expect(document.querySelector('[data-slot="push-master-switch"]')).not.toBeNull()
    })
    expect(currentNotificationPrefs().enabled).toBe(true)
    expect(document.querySelector('[data-slot="push-master-switch"]')).toHaveAttribute('data-state', 'checked')
  })

  it('permission=denied：开关禁用并显引导文案', async () => {
    stubNotification('denied')
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)

    const switchEl = document.querySelector('[data-slot="push-master-switch"]')
    expect(switchEl).not.toBeNull()
    expect(switchEl).toBeDisabled()
    expect(document.querySelector('[data-slot="push-denied-hint"]')).not.toBeNull()
    expect(screen.getByText(/浏览器站点设置中解除阻止/)).toBeInTheDocument()
  })

  it('permission=granted：正常开关，点击写偏好且菜单不收起', async () => {
    stubNotification('granted')
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)
    // 基线偏好 enabled=true
    expect(document.querySelector('[data-slot="push-master-switch"]')).toHaveAttribute('data-state', 'checked')

    await user.click(mustQuery('[data-slot="push-master-switch"]'))
    await waitFor(() => {
      expect(currentNotificationPrefs().enabled).toBe(false)
    })
    // 菜单不因开关点击而关闭
    expect(document.querySelector('[data-slot="push-menu-row"]')).not.toBeNull()
  })

  it('Notification API 缺失：显不支持文案', async () => {
    removeNotification()
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)
    expect(document.querySelector('[data-slot="push-unsupported-hint"]')).not.toBeNull()
  })
})

describe('运维设置页浏览器通知分区', () => {
  it('分区导航新增「浏览器通知」，点击渲染总开关与分类子开关', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <SettingsPage />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    await user.click(await screen.findByRole('button', { name: '浏览器通知' }))
    expect(document.querySelector('[data-slot="push-settings-block"]')).not.toBeNull()
    // granted + enabled 基线：总开关开、子开关可交互
    expect(document.querySelector('[data-slot="push-master-switch"]')).toHaveAttribute('data-state', 'checked')
    expect(document.querySelector('[data-slot="push-approval-switch"]')).not.toBeDisabled()
    expect(document.querySelector('[data-slot="push-critical-switch"]')).not.toBeDisabled()
    // 权限状态说明（granted 态）
    expect(document.querySelector('[data-slot="push-permission-status"]')).toHaveTextContent('已获浏览器授权')
  })

  it('子开关交互写偏好；总开关关闭后子开关禁用但保留选择', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <PushSettingsBlock />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    // 关掉审批事件子开关
    await user.click(mustQuery('[data-slot="push-approval-switch"]'))
    await waitFor(() => {
      expect(currentNotificationPrefs().approvalEvents).toBe(false)
    })

    // 关总开关：子开关禁用，但 approvalEvents=false 的选择被保留
    await user.click(mustQuery('[data-slot="push-master-switch"]'))
    await waitFor(() => {
      expect(document.querySelector('[data-slot="push-approval-switch"]')).toBeDisabled()
    })
    expect(document.querySelector('[data-slot="push-approval-switch"]')).toHaveAttribute('data-state', 'unchecked')
    // 重新打开总开关：子开关恢复可交互且仍是关闭态（未清除选择）
    await user.click(mustQuery('[data-slot="push-master-switch"]'))
    await waitFor(() => {
      expect(document.querySelector('[data-slot="push-approval-switch"]')).not.toBeDisabled()
    })
    expect(currentNotificationPrefs().approvalEvents).toBe(false)
  })

  it('英文 locale 下分区与状态文案渲染英文键', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <SettingsPage />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    setLocale('en')
    await i18next.changeLanguage('en')

    await user.click(await screen.findByRole('button', { name: 'Browser notifications' }))
    expect(await screen.findByText('Categories')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="push-permission-status"]')).toHaveTextContent(
      'Permission granted',
    )
    expect(screen.getByText('Approval events')).toBeInTheDocument()
    expect(screen.getByText('Critical alerts')).toBeInTheDocument()
  })
})
