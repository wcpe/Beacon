// 页眉铃铛双 Tab 迷你中心（PR-C + PR-E 行交互改版）：通知 / 告警并存，角标合计、
// 行内展开/收起（点击行不再跳走）、行尾直达跳转与展开区「前往审批」深链、
// 全部已读流、SSE 优先 + 断流回退 20s 轮询、zh/en 镜像。
// 告警 Tab 行为是原 FR-195 的保留面（预览 + 行内一键已读/处理），本文件一并锁住。
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { Toaster } from '@beacon/ui'
import { allHandlers, resetMockData, setMockScenario } from '@beacon/devmock'

import { parseNotificationSseFrame } from '../api/notifications'
import { useUnreadNotificationCount } from '../features/notifications/use-unread-count'
import { i18next } from '../i18n'
import { setLocale } from '../state/locale'
import NotificationsMenu from '../shell/notifications-menu'
import '../i18n'

const server = setupServer(...allHandlers)

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})

afterEach(async () => {
  server.resetHandlers()
  vi.useRealTimers()
  setLocale('zh-CN')
  await i18next.changeLanguage('zh-CN')
})

afterAll(() => {
  server.close()
})

// 默认种子为 4 条未读 + 4 条已读；超大量场景用于验证预览窗口截断。
function resetScenario(scenario: 'normal' | 'huge' = 'normal'): void {
  setMockScenario(scenario)
  resetMockData()
}

/** 渲染铃铛并挂载路径探针（深链断言用）与 Toaster（写操作反馈断言用） */
function renderMenu(scenario: 'normal' | 'huge' = 'normal') {
  resetScenario(scenario)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/dashboard']}>
        <PathProbe />
        <NotificationsMenu />
      </MemoryRouter>
      <Toaster position="top-center" richColors closeButton />
    </QueryClientProvider>,
  )
}

function PathProbe() {
  const location = useLocation()
  return <span data-testid="current-path">{location.pathname}</span>
}

/** 打开铃铛下拉并返回其作用域 */
async function openMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: '通知' }))
  const menu = await screen.findByRole('menu', {}, { timeout: 3000 }).catch(() => null)
  // radix DropdownMenuContent 不一定暴露 menu 角色（内部有自定义内容），退回 data-slot 定位
  const el = menu ?? document.querySelector('[data-slot="notifications-menu"]')
  if (!(el instanceof HTMLElement)) {
    throw new Error('通知菜单未打开')
  }
  return within(el)
}


/** 向上取铃铛通知行容器：用 instanceof 收窄而不是 as/! 断言（仓库 eslint 同时禁用两种写法） */
function menuNotificationRow(element: HTMLElement): HTMLElement {
  const row = element.closest('[data-slot="notification-row"]')
  if (!(row instanceof HTMLElement)) {
    throw new Error('未找到通知行容器')
  }
  return row
}

/** 把 /admin/v1/alert-events 钉成确定的 open/resolved 组合（角标合计断言需要确定数） */
function pinAlertEvents(open: number, resolved: number) {
  const items = [
    ...Array.from({ length: open }, (_, i) => ({
      id: i + 1,
      type: 'health-transition',
      level: 'warning' as const,
      serverId: `backend-${String(i + 1)}`,
      namespace: 'prod',
      message: `backend-${String(i + 1)} 状态 online → degraded`,
      detail: '35s 未心跳 > ttl 30s',
      createdAt: new Date().toISOString(),
      status: 'open' as const,
      handledBy: null,
      handledAt: null,
      handleNote: null,
    })),
    ...Array.from({ length: resolved }, (_, i) => ({
      id: 100 + i,
      type: 'health-transition',
      level: 'info' as const,
      serverId: `backend-r${String(i + 1)}`,
      namespace: 'prod',
      message: `backend-r${String(i + 1)} 状态 degraded → online`,
      detail: '',
      createdAt: new Date().toISOString(),
      status: 'resolved' as const,
      handledBy: 'ops-chen',
      handledAt: new Date().toISOString(),
      handleNote: '已处理',
    })),
  ]
  server.use(
    http.get('*/admin/v1/alert-events', () => HttpResponse.json({ items, total: items.length })),
  )
}

describe('铃铛角标', () => {
  it('角标 = 未读通知数 + open 告警数合计', async () => {
    // 未读通知种子 4 条（id 1-4）；open 告警钉成 2 条 → 合计 6
    pinAlertEvents(2, 1)
    renderMenu()
    const badge = await screen.findByText('6', {}, { timeout: 3000 }).catch(() => null)
    expect(badge).not.toBeNull()
    expect(document.querySelector('[data-slot="notifications-badge"]')).toHaveTextContent('6')
  })

  it('未读通知为 0 且 open 告警为 0 时不显示角标', async () => {
    pinAlertEvents(0, 0)
    server.use(
      http.get('*/admin/v2/notifications/unread-count', () => HttpResponse.json({ count: 0 })),
      // SSE 初帧也给 0，避免流内计数把缓存又写回 4
      http.get('*/admin/v2/notifications/events', () => {
        const encoder = new TextEncoder()
        const stream = new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(encoder.encode('data: {"type":"changed","unreadCount":0}\n\n'))
          },
        })
        return new HttpResponse(stream, {
          headers: { 'Content-Type': 'text/event-stream; charset=utf-8' },
        })
      }),
    )
    renderMenu()
    // 等待计数查询落地（触发器存在即菜单已挂载），稍候角标不应出现
    await waitFor(() => {
      expect(document.querySelector('[data-slot="notifications-trigger"]')).not.toBeNull()
    })
    await waitFor(
      () => {
        expect(document.querySelector('[data-slot="notifications-badge"]')).toBeNull()
      },
      { timeout: 3000 },
    )
  })
})

describe('铃铛双 Tab', () => {
  it('默认展示通知 Tab：未读优先、本地化标题与摘要可见', async () => {
    renderMenu()
    const user = userEvent.setup()
    const menu = await openMenu(user)

    // 两个 Tab 都在；通知 Tab 带未读计数徽标
    expect(menu.getByRole('tab', { name: /通知/ })).toBeInTheDocument()
    expect(menu.getByRole('tab', { name: /告警/ })).toBeInTheDocument()
    expect(document.querySelector('[data-slot="notifications-tab-count"]')).toHaveTextContent('4')

    // 未读行排在已读行之前：第一行是未读的「新审批申请」（已读行不含未读点）
    const rows = await within(document.body).findAllByText('新审批申请', {}, { timeout: 3000 })
    expect(rows.length).toBeGreaterThan(0)
    const firstRow = document.querySelector('[data-slot="notification-row"]')
    expect(firstRow).toHaveAttribute('data-unread', 'true')
    expect(firstRow?.querySelector('[data-slot="notification-unread-dot"]')).not.toBeNull()

    // 摘要与相对时间渲染（种子里 2 小时前的申请）
    expect(menu.getByText('提审变更单 #5002：经济系统配置调优')).toBeInTheDocument()
    expect(menu.getAllByText(/小时前|分钟前|天前|刚刚/).length).toBeGreaterThan(0)
  })

  it('切到告警 Tab：保留告警预览与行内一键已读 / 一键处理', async () => {
    pinAlertEvents(2, 0)
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)

    await user.click(screen.getByRole('tab', { name: /告警/ }))
    // open 告警行渲染（serverId 作为主标题）
    expect(await screen.findByText('backend-1')).toBeInTheDocument()
    // 行内一键操作完整保留
    const ackButtons = await screen.findAllByRole('button', { name: '标记已读' })
    expect(ackButtons.length).toBeGreaterThan(0)
    expect(screen.getAllByRole('button', { name: '标记处理' }).length).toBeGreaterThan(0)
    // 底部「查看全部告警」入口仍在（radix DropdownMenuItem asChild 把 role=menuitem 合并到锚点上）
    expect(screen.getByRole('menuitem', { name: '查看全部告警' })).toHaveAttribute('href', '/alert-events')

    // 行内一键已读：点击后真的调用后端 handle 端点（id + acknowledged + 页眉固定备注语义）
    const handleCalls: { id: string; body: unknown }[] = []
    server.use(
      http.post('*/admin/v1/alert-events/:id/handle', async ({ params, request }) => {
        handleCalls.push({ id: String(params.id), body: await request.json() })
        return HttpResponse.json({ ok: true })
      }),
    )
    expect(ackButtons.length).toBeGreaterThan(0)
    await user.click(ackButtons[0])
    await waitFor(() => {
      expect(handleCalls.length).toBe(1)
    })
    expect(handleCalls[0]?.id).toBe('1')
    expect(handleCalls[0]?.body).toMatchObject({ status: 'acknowledged' })
  })
})

describe('通知行交互', () => {
  it('点击未读通知行：就地展开并标记已读，但不跳走（菜单保持打开、路径不变）', async () => {
    pinAlertEvents(2, 0)
    renderMenu()
    const user = userEvent.setup()
    const menu = await openMenu(user)

    // 找到「提审变更单 #5002」所在行（refId apr_change_9101）并点击
    const summaryEl = await menu.findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = menuNotificationRow(summaryEl)
    expect(row).toHaveAttribute('aria-expanded', 'false')
    await user.click(row)

    // 就地展开：紧凑版详情区出现（状态描述句 + 前往审批按钮），菜单保持打开
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(await menu.findByText('该申请已提交，正等待审批人裁决', {}, { timeout: 3000 })).toBeInTheDocument()
    expect(menu.getByText('前往审批')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="notifications-menu"]')).not.toBeNull()

    // 点击行绝不跳走：路径仍是 /dashboard
    expect(screen.getByTestId('current-path')).toHaveTextContent('/dashboard')

    // 已读生效：未读计数从 4 变 3（角标 6 → 5；SSE 广播写缓存，轮询路径由 invalidate 兜底）
    await waitFor(
      () => {
        expect(document.querySelector('[data-slot="notifications-badge"]')).toHaveTextContent('5')
      },
      { timeout: 3000 },
    )

    // 再点收起：详情区消失、aria-expanded 复位
    await user.click(row)
    await waitFor(() => {
      expect(document.querySelectorAll('[data-slot="notification-detail"]').length).toBe(0)
    })
  })

  it('未读超过五条时，点击摘要后详情留在原位，点击标题收起后恢复未读优先，全程不跳转', async () => {
    renderMenu('huge')
    const user = userEvent.setup()
    const menu = await openMenu(user)
    const summary = await menu.findByText('提审变更单 #5002：经济系统配置调优')
    const row = menuNotificationRow(summary)
    const rows = () => Array.from(document.querySelectorAll('[data-slot="notification-row"]'))
    const index = rows().indexOf(row)
    expect(rows()).toHaveLength(5)
    expect(row).toHaveAttribute('data-unread', 'true')

    await user.click(summary)
    // 等待已读回写并重排，不能只检查点击瞬间出现的详情。
    await waitFor(() => {
      expect(row).toHaveAttribute('data-unread', 'false')
    }, { timeout: 3000 })
    expect(rows()).toHaveLength(5)
    expect(rows()[index]).toBe(row)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('current-path')).toHaveTextContent(/^\/dashboard$/)

    const reason = menu.getByText('按变更窗口执行，需统一审批留痕')
    expect(reason).toBeVisible()
    await user.click(reason)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    await user.click(within(row).getByText('新审批申请'))
    expect(row).not.toBeInTheDocument()
    expect(rows()).toHaveLength(5)
    for (const previewRow of rows()) expect(previewRow).toHaveAttribute('data-unread', 'true')
    expect(menu.getByRole('tab', { name: /通知/ })).toBeInTheDocument()
    expect(screen.getByTestId('current-path')).toHaveTextContent(/^\/dashboard$/)
  })

  it('行尾直达图标按钮：一键深链审批详情并关闭菜单，不触发展开与已读', async () => {
    pinAlertEvents(2, 0)
    renderMenu()
    const user = userEvent.setup()
    const menu = await openMenu(user)

    const summaryEl = await menu.findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = menuNotificationRow(summaryEl)
    const jump = row.parentElement?.querySelector('[data-slot="notification-jump"]')
    if (!(jump instanceof HTMLElement)) {
      throw new Error('未找到行尾直达跳转图标按钮')
    }
    await user.click(jump)

    // 直达深链 → /approvals/apr_change_9101；菜单随跳转关闭
    await waitFor(() => {
      expect(screen.getByTestId('current-path')).toHaveTextContent('/approvals/apr_change_9101')
    })
    await waitFor(() => {
      expect(document.querySelector('[data-slot="notifications-menu"]')).toBeNull()
    })
  })

  it('展开区内「前往审批」按钮：展开后跳转深链并关闭菜单', async () => {
    pinAlertEvents(2, 0)
    renderMenu()
    const user = userEvent.setup()
    const menu = await openMenu(user)

    const summaryEl = await menu.findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = menuNotificationRow(summaryEl)
    await user.click(row)
    const goButton = await menu.findByText('前往审批', {}, { timeout: 3000 })
    await user.click(goButton)

    await waitFor(() => {
      expect(screen.getByTestId('current-path')).toHaveTextContent('/approvals/apr_change_9101')
    })
    await waitFor(() => {
      expect(document.querySelector('[data-slot="notifications-menu"]')).toBeNull()
    })
  })

  it('全部已读：未读清零、toast 汇总、行不再标未读', async () => {
    pinAlertEvents(0, 0)
    renderMenu()
    const user = userEvent.setup()
    await openMenu(user)

    const readAll = await screen.findByRole('button', { name: '全部已读' }, { timeout: 3000 })
    await user.click(readAll)

    // toast 汇总受影响条数（种子未读 4 条）
    expect(await screen.findByText('已将 4 条通知标记为已读', {}, { timeout: 3000 })).toBeInTheDocument()
    // 角标消失（未读 0 + open 告警 0）
    await waitFor(() => {
      expect(document.querySelector('[data-slot="notifications-badge"]')).toBeNull()
    })
    // 全部已读按钮随之禁用（没有未读可标）
    await waitFor(() => {
      expect(screen.getByRole('button', { name: '全部已读' })).toBeDisabled()
    })
  })
})

describe('未读数订阅（SSE 优先 + 回退轮询）', () => {
  it('SSE 帧解析：忽略保活注释与非法负载，只取 data 内的变更事件', () => {
    expect(parseNotificationSseFrame(': keepalive')).toBeNull()
    expect(parseNotificationSseFrame('event: changed')).toBeNull()
    expect(parseNotificationSseFrame('data: not-json')).toBeNull()
    expect(parseNotificationSseFrame('data: {"unreadCount":3}')).toBeNull()
    expect(parseNotificationSseFrame('data: {"type":"changed","unreadCount":3}')).toEqual({
      type: 'changed',
      unreadCount: 3,
    })
  })

  it('SSE 不可用（500）时回退 20s 轮询：按间隔重复取计数', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })

    let jsonCalls = 0
    server.use(
      http.get('*/admin/v2/notifications/events', ({ request }) => {
        if ((request.headers.get('Accept') ?? '').includes('text/event-stream')) {
          return HttpResponse.json({ code: 'internal_error', message: '事件流不可用' }, { status: 500 })
        }
        return HttpResponse.json({ type: 'changed', unreadCount: 0 })
      }),
      http.get('*/admin/v2/notifications/unread-count', () => {
        jsonCalls += 1
        return HttpResponse.json({ count: 4 })
      }),
    )
    resetScenario()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <CountProbe />
      </QueryClientProvider>,
    )

    // 首屏取到计数；SSE 500 → live=false → 回退轮询
    await vi.waitFor(() => {
      expect(screen.getByTestId('unread-count')).toHaveTextContent('4')
    })
    expect(screen.getByTestId('live')).toHaveTextContent('polling')

    const before = jsonCalls
    await vi.advanceTimersByTimeAsync(20_500)
    // 20s 回退间隔到点即再取一次计数
    expect(jsonCalls).toBeGreaterThan(before)
  }, 20_000)

  it('SSE 推送的变更帧直接更新角标计数', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    // 流先给快照 4；第二帧由测试在计数落定后手动推入——模拟另一处产生了新通知。
    // 不能入队即连发两帧：初始 unread-count 查询仍在途时会用后到的快照覆盖 SSE 写入。
    let pushFrame: ((count: number) => void) | undefined
    server.use(
      http.get('*/admin/v2/notifications/events', () => {
        const encoder = new TextEncoder()
        const stream = new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(encoder.encode('data: {"type":"changed","unreadCount":4}\n\n'))
            pushFrame = (count: number) => {
              controller.enqueue(encoder.encode(`data: {"type":"changed","unreadCount":${String(count)}}\n\n`))
            }
          },
        })
        return new HttpResponse(stream, {
          headers: { 'Content-Type': 'text/event-stream; charset=utf-8' },
        })
      }),
    )
    resetScenario()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <CountProbe />
      </QueryClientProvider>,
    )

    await vi.waitFor(() => {
      expect(screen.getByTestId('live')).toHaveTextContent('live')
    })
    // 初帧快照与轮询计数一致（种子未读 4）
    await vi.waitFor(() => {
      expect(screen.getByTestId('unread-count')).toHaveTextContent('4')
    })
    // 服务端随后广播新计数（真机在读操作 / 新通知后推送）：帧内计数写缓存即反映
    expect(pushFrame).toBeDefined()
    pushFrame?.(7)
    await vi.waitFor(() => {
      expect(screen.getByTestId('unread-count')).toHaveTextContent('7')
    })
  }, 20_000)
})

// 未读数 hook 探针：直读 count/live 便于断言 SSE 与轮询两态
function CountProbe() {
  const { count, live } = useUnreadNotificationCount()
  return (
    <div>
      <span data-testid="live">{live ? 'live' : 'polling'}</span>
      <span data-testid="unread-count">{count ?? 'null'}</span>
    </div>
  )
}

describe('i18n 镜像', () => {
  it('英文 locale 下 Tab 与通知标题渲染英文键', async () => {
    renderMenu()
    setLocale('en')
    await i18next.changeLanguage('en')
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Notifications' }))

    expect(await screen.findByRole('tab', { name: /Notifications/ }, { timeout: 3000 })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Alerts/ })).toBeInTheDocument()
    expect((await screen.findAllByText('New approval request')).length).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: 'Mark all read' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'View all' })).toHaveAttribute('href', '/notifications')

    // 行内展开区的英文镜像：状态描述句与「Go to approval」按钮
    const summaryEl = await screen.findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = menuNotificationRow(summaryEl)
    await user.click(row)
    expect(await screen.findByText('The request was submitted and awaits a decision', {}, { timeout: 3000 })).toBeInTheDocument()
    // 「Go to approval」在行尾直达图标与展开区按钮上共用，取全部存在即可
    expect(screen.getAllByRole('button', { name: 'Go to approval' }).length).toBeGreaterThan(0)
  })
})

