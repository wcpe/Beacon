// #193 审查修复回归：下钻链路与服务器筛选的精确性。
// 覆盖：决策失败原因下钻过滤、连接明细精确时间桶、服务器筛选的复合身份与服务端关键字搜索。

import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router-dom'

import ServerFilterSelect from '../../features/shared/server-filter-select'
import ConnectionsPage from '../../pages/connections'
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

  it('点选服务器候选后查询携带复合身份 namespaceId（跨 namespace 同名服不混查）', async () => {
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
      expect(urls.some((u) => u.searchParams.get('serverId') === 'lobby-1' && u.searchParams.get('namespaceId') === '1')).toBe(
        true,
      )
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
