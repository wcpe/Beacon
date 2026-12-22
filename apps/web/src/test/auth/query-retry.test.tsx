// 使用真实查询和轮询钩子核对请求次数，禁用等待间隔而不关闭重试。
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { request } from '../../api/cluster'
import { useChangeEvents } from '../../features/delivery/use-change-events'
import { useUnreadNotificationCount } from '../../features/notifications/use-unread-count'
import { retryQuery } from '../../lib/query-retry'
import { useControlPlaneResources } from '../../shell/use-control-plane-resources'
import { fakeResponse } from './harness'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('通知和交付流收到 401 后不再建立连接或回退轮询', async () => {
  vi.useFakeTimers()
  const fetchMock = vi.fn<typeof fetch>((_path, init) => {
    const stream = new Headers(init?.headers).get('Accept') === 'text/event-stream'
    return Promise.resolve(stream ? fakeResponse(401) : fakeResponse(200, { count: 0, events: [] }))
  })
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient()
  renderHook(() => {
    useUnreadNotificationCount()
    useChangeEvents(7)
  }, {
    wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  })
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  // 两个初始快照 + 两个事件流；跨过 5 秒与 20 秒回退周期都不应再请求。
  expect(fetchMock).toHaveBeenCalledTimes(4)
  await act(async () => { await vi.advanceTimersByTimeAsync(21_000) })
  expect(fetchMock).toHaveBeenCalledTimes(4)
})

describe('全局查询的默认重试', () => {
  it.each([[401, 1], [403, 4], [500, 4]])('收到 %i 时共请求 %i 次', async (status, attempts) => {
    const fetchMock = vi.fn().mockResolvedValue(fakeResponse(status))
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient({ defaultOptions: { queries: { retry: retryQuery, retryDelay: 0 } } })
    await expect(client.query({
      queryKey: ['servers'],
      queryFn: () => request('GET', '/admin/v2/servers'),
    })).rejects.toMatchObject({ status })
    expect(fetchMock).toHaveBeenCalledTimes(attempts)
  })
})

describe('页眉资源轮询的显式重试', () => {
  it.each([[401, 1], [500, 2]])('收到 %i 时共请求 %i 次', async (status, attempts) => {
    const fetchMock = vi.fn().mockResolvedValue(fakeResponse(status))
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient({ defaultOptions: { queries: { retryDelay: 0 } } })
    const { result } = renderHook(useControlPlaneResources, {
      wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    })
    await waitFor(() => { expect(result.current.isFetching).toBe(false) })
    expect(fetchMock).toHaveBeenCalledTimes(attempts)
  })
})
