// 页眉工具：搜索可点、刷新可点、语言/通知触发器存在（FR-193～196）
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import Header from '../../shell/header'
import OperatorMenu from '../../shell/operator-menu'
import { MIN_REFRESH_BUSY_MS } from '../../shell/page-refresh-button'
import { setLocale } from '../../state/locale'
import '../../i18n'

const server = setupServer(
  http.get('/admin/v1/system/status', () =>
    HttpResponse.json({
      version: '0.31.0',
      startedAt: '2026-07-22T00:00:00Z',
      uptimeSeconds: 1,
      db: { connected: true },
      onlineInstances: 0,
      samplerEnabled: true,
      runtime: { goroutines: 1, heapAlloc: 1, heapSys: 1 },
      cpuAvailable: false,
      cpuPercent: 0,
    }),
  ),
  http.get('/admin/v2/servers', () => HttpResponse.json({ items: [], total: 0 })),
  http.get('/admin/v2/agent-identities', () => HttpResponse.json({ items: [], total: 0 })),
  http.get('/admin/v1/alert-events', () => HttpResponse.json({ items: [], total: 0 })),
  http.get('/admin/v2/change-orders', () => HttpResponse.json({ items: [], total: 0 })),
  http.get('/admin/v2/envs', () => HttpResponse.json({ items: [], total: 0 })),
  // 通知中心（PR-C）：铃铛未读计数常驻轮询 + SSE 订阅，本文件只验证页眉工具存在性，
  // 计数恒 0、SSE 立即空帧关流（前端按契约回退轮询，不影响用例断言）
  http.get('/admin/v2/notifications/unread-count', () => HttpResponse.json({ count: 0 })),
  http.get('/admin/v2/notifications/events', () => {
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.close()
      },
    })
    return new HttpResponse(stream, {
      headers: { 'Content-Type': 'text/event-stream; charset=utf-8' },
    })
  }),
)

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
  setLocale('zh-CN')
})
afterAll(() => {
  server.close()
})

function renderHeader(initialEntry = '/') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Header />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('页眉工具 FR-193～196', () => {
  beforeEach(() => {
    setLocale('zh-CN')
  })

  it('单层页眉显示独立的控制面资源指示器', async () => {
    renderHeader()
    const resourcesLink = await screen.findByRole('link', {
      name: '控制面 CPU —，堆内存 1/1 B，点击查看健康详情',
    })
    expect(resourcesLink).toHaveAttribute('href', '/system')
  })

  it('窄屏保留关键入口并收敛次要页眉项', () => {
    renderHeader()
    const header = document.querySelector('[data-slot="app-header"] header')
    const status = document.querySelector('[data-slot="control-plane-status"]')
    const statusLabel = document.querySelector('[data-slot="control-plane-status-label"]')
    const namespace = document.querySelector('[data-slot="observation-scope-namespace"]')
    const envTrigger = screen.getByRole('button', { name: '观测环境' })

    expect(header).toHaveClass('h-12', 'px-3', 'sm:px-4')
    expect(envTrigger).toHaveClass('max-w-[7rem]')
    expect(envTrigger.querySelector('span.truncate')).toHaveTextContent('全部环境')
    expect(document.querySelector('[data-slot="header-search"]')).toHaveAttribute('aria-label', '搜索')
    expect(document.querySelector('[data-slot="notifications-trigger"]')).toHaveAttribute('aria-label', '通知')
    expect(status).toHaveAttribute('aria-label')
    expect(statusLabel).toHaveClass('hidden', 'xl:inline')
    expect(namespace).toHaveClass('hidden', 'sm:flex')
    expect(screen.getByRole('button', { name: '环境与命名空间' })).toBeInTheDocument()
    // 语言是硬功能入口，sm 起就保留（平板/手机横屏可用）；刷新仅 lg 起，小屏靠下拉整页刷新。
    expect(document.querySelector('[data-slot="header-language-compact"]')).toHaveClass('hidden', 'sm:inline-flex')
    expect(document.querySelector('[data-slot="header-refresh-compact"]')).toHaveClass('hidden', 'lg:inline-flex')
    // 右侧工具区必须按内容实际宽度占位，剩余宽度由独立 spacer 吸收；
    // 若工具区自身 flex-1 + min-w-0，320px 下会被压窄并借 justify-end 向左溢出，
    // 让搜索按钮盖住 EnvFilter 箭头（Devin Review 回归）。
    const tools = document.querySelector('[data-slot="theme-menu-trigger"]')?.closest('div.flex.items-center.justify-end')
    expect(tools).toHaveClass('flex-none')
    expect(tools).not.toHaveClass('min-w-0')
    expect(tools?.previousElementSibling).toHaveClass('min-w-0', 'flex-1')
  })

  it('窄屏账户入口保留可访问的头像触发器', () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <OperatorMenu />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const account = screen.getByRole('button', { name: '账户菜单' })
    expect(account).toBeEnabled()
    expect(account).toHaveClass('w-8', 'px-0', 'sm:w-auto')
    expect(account.querySelector('span.size-7')).not.toBeNull()
    expect(account.querySelector('svg')).toHaveClass('hidden', 'sm:inline')
  })

  it('搜索按钮可点并打开命令面板', async () => {
    const user = userEvent.setup()
    renderHeader()
    await user.click(screen.getByRole('button', { name: '搜索' }))
    expect(await screen.findByRole('listbox', { name: '全局搜索' })).toBeInTheDocument()
    expect(screen.getByLabelText('搜索页面、服务器、审计动作…')).toBeInTheDocument()
  })

  it('刷新按钮可点（不整页 reload）', async () => {
    const user = userEvent.setup()
    renderHeader()
    const btn = await screen.findByRole('button', { name: '刷新' })
    expect(btn).toBeEnabled()
    await user.click(btn)
    // 仍在文档中（未 unload）
    expect(screen.getByRole('button', { name: '刷新' })).toBeInTheDocument()
  })

  it('用户刷新时页眉指标保留旧值并显示忙碌，刷新结束后恢复', async () => {
    const user = userEvent.setup()
    const initialStatus = {
      version: '0.31.0',
      startedAt: '2026-07-22T00:00:00Z',
      uptimeSeconds: 1,
      db: { connected: true },
      onlineInstances: 0,
      samplerEnabled: true,
      runtime: { goroutines: 1, heapAlloc: 1, heapSys: 1 },
      cpuAvailable: true,
      cpuPercent: 42.4,
    }
    server.use(
      http.get('/admin/v1/system/status', () => HttpResponse.json(initialStatus)),
    )
    renderHeader('/system')

    const resources = await screen.findByRole('link', {
      name: '控制面 CPU 42%，堆内存 1/1 B，点击查看健康详情',
    })
    const cpuBar = resources.querySelector('[data-slot="resource-cpu"] > span[aria-hidden="true"] > span')
    expect(cpuBar).toHaveStyle({ width: '42.4%' })

    const pendingResponses: (() => void)[] = []
    server.use(
      http.get(
        '/admin/v1/system/status',
        () =>
          new Promise((resolve) => {
            pendingResponses.push(() => {
              resolve(
                HttpResponse.json({
                  ...initialStatus,
                  runtime: { ...initialStatus.runtime, heapAlloc: 2, heapSys: 2 },
                  cpuPercent: 75.2,
                }),
              )
            })
          }),
      ),
    )

    await user.click(screen.getByRole('button', { name: '刷新' }))
    await waitFor(() => {
      expect(pendingResponses).toHaveLength(2)
    })

    // 刷新中：容器标记忙碌供读屏；视觉反馈由数值跳动承担（不再用透明度变淡，
    // 页眉数值常在 0%~1% 间波动，变淡肉眼不可察觉）。
    expect(resources).toHaveAttribute('aria-busy', 'true')
    expect(screen.getByText('42%')).toBeInTheDocument()
    expect(screen.getByText('1/1 B')).toBeInTheDocument()
    expect(cpuBar).toHaveStyle({ width: '42.4%' })

    // 状态本体现在是链接（点它进控制面健康页），故按 link 角色查询
    const status = screen.getByRole('link', { name: /控制面在线/ })
    expect(status).toHaveAttribute('aria-busy', 'true')

    await act(async () => {
      for (const finish of pendingResponses) {
        finish()
      }
      await Promise.resolve()
    })
    await waitFor(() => expect(resources).not.toHaveAttribute('aria-busy'))
    expect(screen.getByText('75%')).toBeInTheDocument()
    expect(screen.getByText('2/2 B')).toBeInTheDocument()
  })

  it('语言与通知触发器启用', async () => {
    renderHeader()
    expect(await screen.findByRole('button', { name: '语言' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '通知' })).toBeEnabled()
  })
})

// 本机 / 内网请求常在数十毫秒内返回。若忙碌态只跟随请求耗时，用户看不到任何反馈，
// 故设最短展示时长；此用例用「立即返回」的响应验证下限确实生效。
describe('刷新忙碌态最短展示时长', () => {
  it('请求秒回时，忙碌态仍持续到最短时长', async () => {
    const user = userEvent.setup()
    server.use(
      http.get('/admin/v1/system/status', () =>
        HttpResponse.json({
          version: '0.31.0',
          startedAt: '2026-07-22T00:00:00Z',
          uptimeSeconds: 1,
          db: { connected: true },
          onlineInstances: 0,
          samplerEnabled: true,
          runtime: { goroutines: 1, heapAlloc: 1, heapSys: 1 },
          cpuAvailable: true,
          cpuPercent: 10,
        }),
      ),
    )
    renderHeader('/system')
    const resources = await screen.findByRole('link', { name: /控制面 CPU/ })

    const startedAt = Date.now()
    await user.click(screen.getByRole('button', { name: '刷新' }))
    // 请求是立即返回的，但忙碌态应仍在
    expect(resources).toHaveAttribute('aria-busy', 'true')

    await waitFor(() => expect(resources).not.toHaveAttribute('aria-busy'), {
      timeout: MIN_REFRESH_BUSY_MS + 1500,
    })
    const elapsed = Date.now() - startedAt
    expect(elapsed).toBeGreaterThanOrEqual(MIN_REFRESH_BUSY_MS)
  })
})
