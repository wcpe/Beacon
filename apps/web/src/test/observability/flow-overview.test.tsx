// FlowOverview 卡（/dashboard 玩家流 / 连接流）测试：
// 1) 禁用演示数据包后，组件仍可按连接统计响应计算指标并下钻；
// 2) 时间窗按「挂载时刻 5 分钟取整」本地计算（to = 取整基准，from = to − 1h），不再取 mock 包的 BASE_MS；
// 3) 缺端点降级：连接流端点未提供时（SPA 回退 HTML / 404）展示中性占位，不显误导性错误；真错误仍如实展示。
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { setupServer } from 'msw/node'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import FlowOverview from '../../pages/dashboard/flow-overview'
import '../../i18n'

// 共享 harness 依赖演示数据包。这里独立提供两个 HTTP 端点，阻止组件直接或间接加载演示模块。
const rejectDemo = vi.hoisted(() => () => {
  throw new Error('FlowOverview 不应加载演示数据')
})
vi.mock('@beacon/devmock', rejectDemo)
vi.mock('@beacon/devmock/scenario', rejectDemo)
vi.mock('@beacon/devmock/support', rejectDemo)

const server = setupServer(
  http.get('/admin/v2/envs', () => HttpResponse.json({ items: [], total: 0 })),
  http.get('/admin/v2/connections/stats', () => HttpResponse.json({ buckets: [] })),
)

function renderFlow() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <FlowOverview />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
  vi.restoreAllMocks()
})
afterAll(() => {
  server.close()
})

describe('FlowOverview 玩家流 / 连接流卡', () => {
  it('从连接统计运行时响应渲染指标和桶下钻', async () => {
    const bucketStart = '2026-07-12T08:05:00.000Z'
    server.use(
      http.get('/admin/v2/connections/stats', () =>
        HttpResponse.json({
          buckets: [
            { startAt: '2026-07-12T08:00:00.000Z', estimatedOpen: 12, opens: 6, closes: 0 },
            { startAt: bucketStart, estimatedOpen: 7, opens: 3, closes: 1 },
          ],
        }),
      ),
    )

    renderFlow()

    const drilldown = await screen.findByRole('link', { name: /在线 7 · 新建 3/ })
    expect(drilldown).toHaveAttribute(
      'href',
      `/connections?from=${String(Date.parse(bucketStart))}&to=${String(Date.parse(bucketStart) + 300_000)}`,
    )
    expect(screen.getByText('当前玩家').parentElement).toHaveTextContent('7')
    expect(screen.getByText('当前连接').parentElement).toHaveTextContent('3')
    expect(screen.getByText('峰值在线').parentElement).toHaveTextContent('12')
  })

  it('时间窗按挂载时刻 5 分钟取整计算：to = 取整基准、from = to − 1h', async () => {
    // 固定「当前时刻」为一个非 5 分钟整点，验证组件自行做取整
    const fixedNowMs = Date.UTC(2026, 6, 12, 8, 7, 23)
    vi.spyOn(Date, 'now').mockReturnValue(fixedNowMs)

    const capturedUrls: string[] = []
    server.use(
      http.get('/admin/v2/connections/stats', ({ request }) => {
        capturedUrls.push(request.url)
        return HttpResponse.json({ buckets: [] })
      }),
    )

    renderFlow()
    // 空桶 → 空态文案出现即请求已完成
    expect(await screen.findByText('当前时间窗内无连接活动')).toBeInTheDocument()

    const captured = capturedUrls.at(0)
    if (captured === undefined) {
      throw new Error('未捕获 connections/stats 请求')
    }
    const url = new URL(captured)
    const expectedBaseMs = Math.floor(fixedNowMs / 300_000) * 300_000
    expect(url.searchParams.get('to')).toBe(new Date(expectedBaseMs).toISOString())
    expect(url.searchParams.get('from')).toBe(new Date(expectedBaseMs - 3_600_000).toISOString())
    expect(url.searchParams.get('bucket')).toBe('5m')
  })

  it('端点未提供（真后端 SPA 回退返回 HTML）时展示中性占位而非错误', async () => {
    server.use(
      http.get('/admin/v2/connections/stats', () =>
        HttpResponse.html('<!doctype html><html><body>SPA</body></html>'),
      ),
    )

    renderFlow()
    expect(await screen.findByText('连接流数据暂未开放（随后续版本提供）')).toBeInTheDocument()
    expect(screen.queryByText(/加载失败/)).not.toBeInTheDocument()
  })

  it('端点未提供（404）时同样归一为中性占位', async () => {
    server.use(
      http.get('/admin/v2/connections/stats', () =>
        HttpResponse.json({ code: 'not_found', message: '端点不存在' }, { status: 404 }),
      ),
    )

    renderFlow()
    expect(await screen.findByText('连接流数据暂未开放（随后续版本提供）')).toBeInTheDocument()
    expect(screen.queryByText(/加载失败/)).not.toBeInTheDocument()
  })

  it('真实错误（500）仍如实展示脱敏错误文案，不被占位吞掉', async () => {
    server.use(
      http.get('/admin/v2/connections/stats', () =>
        HttpResponse.json({ code: 'internal', message: '数据库连接失败' }, { status: 500 }),
      ),
    )

    renderFlow()
    expect(await screen.findByText(/加载失败：数据库连接失败/)).toBeInTheDocument()
    expect(screen.queryByText('连接流数据暂未开放（随后续版本提供）')).not.toBeInTheDocument()
  })

  it('「明细」是可达链接并带 1h 时间窗（此前为无链接死标签，点击无任何跳转）', async () => {
    renderFlow()

    const detail = await screen.findByRole('link', { name: /明细/ })
    // 必须指向连接明细页并带上与卡片一致的时间窗，使下钻后观测窗不漂移
    expect(detail).toHaveAttribute('href', '/connections?window=1h')
  })
})
