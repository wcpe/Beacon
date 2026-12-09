// #193 审查修复回归：下钻链路与服务器筛选的精确性。
// 覆盖：决策失败原因下钻过滤、连接明细精确时间桶、服务器筛选的复合身份与服务端关键字搜索。

import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { http, HttpResponse } from 'msw'
import i18next from 'i18next'
import { MemoryRouter, useLocation } from 'react-router-dom'

import ServerFilterSelect from '../../features/shared/server-filter-select'
import AlertEventsPage from '../../pages/alert-events'
import ConnectionsPage from '../../pages/connections'
import ServersPage from '../../pages/servers'
import ServiceAnalysisPage from '../../pages/service-analysis'
import { createTestServer, renderPage, useScenario } from './harness'

const server = createTestServer()

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
})
afterAll(() => {
  server.close()
})

function renderAt(path: string) {
  return renderPage(<ServiceAnalysisPage />, [path])
}


describe('决策面板手动切换结果后清除互斥的失败原因', () => {
  it('深链带入 reason 后手动切到「成功」，后续请求不再携带 reason', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/sched-decisions', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderAt('/service-analysis?view=decisions&result=failed&reason=no_candidate')
    await screen.findByText('当前时间窗与筛选条件下无调度决策')

    const user = userEvent.setup()
    const resultFilter = await screen.findByRole('combobox', { name: /结果/ })
    await user.click(resultFilter)
    const successOption = await screen.findByRole('option', { name: /成功/ })
    await user.click(successOption)

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      const successReqs = urls.filter((u) => u.searchParams.get('result') === 'success')
      expect(successReqs.length).toBeGreaterThan(0)
      // 成功查询与失败原因互斥：切换后发出的请求一律不得再带 reason
      expect(successReqs.every((u) => u.searchParams.get('reason') === null)).toBe(true)
    })
  })
})

describe('指标趋势名册覆盖归档服务器', () => {
  it('series 名册请求使用资产列表 lifecycleStatus=all（归档服保留期指标不被交集隐藏）', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/servers', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderAt('/service-analysis?view=series')

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      expect(urls.length).toBeGreaterThan(0)
      expect(urls.some((u) => u.searchParams.get('lifecycleStatus') === 'all')).toBe(true)
    }, { timeout: 5000 })
  })
})

describe('调度失败原因下钻（不得混入成功与无关记录）', () => {
  it('?view=decisions&result=failed&reason=no_candidate 直达后请求携带 reason 精确过滤', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/sched-decisions', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderAt('/service-analysis?view=decisions&result=failed&reason=no_candidate')

    await screen.findByText('当前时间窗与筛选条件下无调度决策')
    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      expect(urls.some((u) => u.searchParams.get('reason') === 'no_candidate')).toBe(true)
    })
  })
})

describe('/connections 连接明细页', () => {
  it('URL 深链 ?from=&to= 进页即按该精确时段查询（趋势桶下钻语义）', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/connections', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], nextCursor: null })
      }),
    )
    const fromMs = Date.parse('2026-12-07T10:00:00Z')
    const toMs = Date.parse('2026-12-07T10:05:00Z')
    renderPage(<ConnectionsPage />, [`/connections?from=${String(fromMs)}&to=${String(toMs)}`])

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      expect(
        urls.some(
          (u) =>
            Date.parse(u.searchParams.get('from') ?? '') === fromMs &&
            Date.parse(u.searchParams.get('to') ?? '') === toMs,
        ),
      ).toBe(true)
    })
  })

  it('点选服务器候选后查询携带复合身份 serverNamespaceId（跨 namespace 同名服不混查）', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/connections', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], nextCursor: null })
      }),
    )
    renderPage(<ConnectionsPage />)
    const user = userEvent.setup()

    // 打开服务器筛选并点选 lobby-1（devmock normal 场景 namespace 1）
    const input = await screen.findByRole('combobox', { name: /服务器/ })
    await user.click(input)
    const option = await screen.findByRole('option', { name: /^lobby-1/ })
    await user.click(option)
    await user.click(screen.getByRole('button', { name: '查询' }))

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      // FR-287 契约拆分：复合身份走 serverNamespaceId，namespaceId 回归纯观测范围语义
      expect(
        urls.some((u) => u.searchParams.get('serverId') === 'lobby-1' && u.searchParams.get('serverNamespaceId') === '1'),
      ).toBe(true)
      expect(urls.every((u) => u.searchParams.get('namespaceId') === null)).toBe(true)
    })
  })
})

describe('连接明细下钻精确时段的接管与解除', () => {
  it('深链态时间窗显示「精确时段」而非误导预设窗；改选窗口后查询按窗口语义不再锁定历史桶', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/connections', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], nextCursor: null })
      }),
    )
    const fromMs = Date.parse('2026-12-07T10:00:00Z')
    const toMs = Date.parse('2026-12-07T10:05:00Z')
    renderPage(<ConnectionsPage />, [`/connections?from=${String(fromMs)}&to=${String(toMs)}`])
    const user = userEvent.setup()

    // 深链接管时选择器不得假装是「近 24 小时」
    const windowSelect = await screen.findByRole('combobox', { name: /时间范围/ })
    await waitFor(() => {
      expect(windowSelect).toHaveTextContent('精确时段')
    })

    // 改选「近 24 小时」再查询：解除接管，按窗口语义（不再使用桶边界）
    await user.click(windowSelect)
    const day = await screen.findByRole('option', { name: /近 24 小时/ })
    await user.click(day)
    await user.click(screen.getByRole('button', { name: '查询' }))

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      const latest = urls[urls.length - 1]
      expect(Date.parse(latest.searchParams.get('from') ?? '')).not.toBe(fromMs)
      expect(Date.parse(latest.searchParams.get('to') ?? '')).not.toBe(toMs)
    })
  })
})

describe('ServerFilterSelect 服务器筛选', () => {
  function Harness() {
    const [value, setValue] = useState('')
    const [picked, setPicked] = useState<{ serverId: string; namespaceId: number | null } | null>(null)
    return (
      <div>
        <ServerFilterSelect
          value={value}
          onChange={setValue}
          onPickComposite={setPicked}
          label="服务器"
        />
        <output data-testid="picked">{picked === null ? 'none' : `${picked.serverId}@${String(picked.namespaceId)}`}</output>
      </div>
    )
  }

  function renderSelect() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    return render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <Harness />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }

  it('输入关键字时下推服务端 keyword 查询（候选 200 条之外的服也能搜到）', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/servers', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], total: 0, page: 1, pageSize: 200 })
      }),
    )
    renderSelect()
    const user = userEvent.setup()

    const input = screen.getByRole('combobox', { name: '服务器' })
    await user.click(input)
    await user.type(input, 'ga')

    await waitFor(() => {
      const urls = seen.map((u) => new URL(u))
      expect(urls.some((u) => u.searchParams.get('keyword') === 'ga')).toBe(true)
    })
  })

  it('点选候选上报复合身份 {serverId, namespaceId}；手输保持裸 serverId', async () => {
    useScenario('normal')
    renderSelect()
    const user = userEvent.setup()

    const input = screen.getByRole('combobox', { name: '服务器' })
    await user.click(input)
    const option = await screen.findByRole('option', { name: /^lobby-1/ })
    await user.click(option)

    await waitFor(() => {
      expect(screen.getByTestId('picked').textContent).toBe('lobby-1@1')
    })

    // 手输候选外 ID（历史已下线服）保持裸 serverId、namespaceId 为 null
    await user.clear(input)
    await user.type(input, 'legacy-offline-9')
    await waitFor(() => {
      expect(screen.getByTestId('picked').textContent).toBe('legacy-offline-9@null')
    })
  })
})

describe('仪表盘 i18n 键完整性回归（墙悬停不得回退原始键）', () => {
  it('zh/en dashboard.wall 的 tipComputedAt / tipLiveness / tipLost 均有翻译', () => {
    for (const lang of ['zh', 'en'] as const) {
      for (const key of ['tipComputedAt', 'tipLiveness', 'tipLost']) {
        const text = i18next.t(`dashboard.wall.${key}`, { lng: lang })
        expect(text, `${lang} dashboard.wall.${key} 不得回退为原始键`).not.toBe(`dashboard.wall.${key}`)
        expect(text.length).toBeGreaterThan(0)
      }
    }
  })
})

describe('告警状态手动切换与 URL 同步', () => {
  it('手动切到 open 后 URL status=open；切回全部后参数移除', async () => {
    useScenario('normal')
    // MemoryRouter 不写 window.location：用探针组件捕获路由内 location。
    let currentSearch = ''
    function LocationProbe() {
      currentSearch = useLocation().search
      return null
    }
    renderPage(
      <>
        <AlertEventsPage />
        <LocationProbe />
      </>,
      ['/alert-events'],
    )
    const user = userEvent.setup()

    // 等筛选控件就绪后操作（列表数据异步加载不阻塞筛选条渲染）
    const statusFilter = await screen.findByRole('combobox', { name: /状态/ })
    await user.click(statusFilter)
    const openOption = await screen.findByRole('option', { name: /^待处理$/ })
    await user.click(openOption)

    await waitFor(() => {
      expect(new URLSearchParams(currentSearch).get('status')).toBe('open')
    })

    // 切回全部后参数移除（回退即深链语义一致）
    await user.click(statusFilter)
    const allOption = await screen.findByRole('option', { name: /全部/ })
    await user.click(allOption)
    await waitFor(() => {
      expect(new URLSearchParams(currentSearch).get('status')).toBeNull()
    })
  })
})

describe('服务器页健康等级深链清除徽标', () => {
  it('?level=unhealthy 落页显示激活筛选徽标，点 × 后恢复全量', async () => {
    useScenario('normal')
    renderPage(<ServersPage />, ['/servers?level=unhealthy'])

    const resetBtn = await screen.findByRole('button', { name: '重置筛选' }, { timeout: 5000 })
    expect(resetBtn).toBeInTheDocument()
    const user = userEvent.setup()
    await user.click(resetBtn)
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: '重置筛选' })).not.toBeInTheDocument()
    })
  })

  it('点 × 清除徽标时同步摘除 URL ?level（刷新后深链不再复活过滤）', async () => {
    useScenario('normal')
    let currentSearch = ''
    function LocationProbe() {
      currentSearch = useLocation().search
      return null
    }
    renderPage(
      <>
        <ServersPage />
        <LocationProbe />
      </>,
      ['/servers?level=unhealthy'],
    )

    const resetBtn = await screen.findByRole('button', { name: '重置筛选' }, { timeout: 5000 })
    const user = userEvent.setup()
    await user.click(resetBtn)
    await waitFor(() => {
      expect(new URLSearchParams(currentSearch).get('level')).toBeNull()
    })
  })
})
