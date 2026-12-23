// 全局 401 处理测试（FR-179）：同一登录态的并发请求只清一次、跳一次，迟到的响应不影响新会话。
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { login } from '../../api/auth'
import { ApiClientError, request } from '../../api/cluster'
import { subscribeChangeEvents } from '../../api/delivery-changes'
import { subscribeNotificationEvents } from '../../api/notifications'
import { exportAudits } from '../../api/observability'
import { clearAuth, currentToken, setAuth, setOnUnauthorized } from '../../state/auth'
import { fakeResponse } from './harness'

beforeEach(() => {
  localStorage.clear()
  setAuth('tok-live', 'admin')
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  setOnUnauthorized(() => {
    // 空操作
  })
})

describe('请求层鉴权注入与 401 处理', () => {
  it('有令牌时注入 Authorization: Bearer', async () => {
    const fetchMock = vi.fn().mockResolvedValue(fakeResponse(200, { ok: true }))
    vi.stubGlobal('fetch', fetchMock)

    await request('GET', '/admin/v2/servers')

    // GET 无请求体，故 headers 恰为单一鉴权头（无 Content-Type），可直接断言完整对象
    expect(fetchMock).toHaveBeenCalledWith(
      '/admin/v2/servers',
      expect.objectContaining({ headers: { Authorization: 'Bearer tok-live' } }),
    )
  })

  it.each([
    { scenario: '当前会话只失效一次', newToken: null },
    { scenario: '重新登录后不影响新令牌', newToken: 'tok-new' },
    { scenario: '重新登录即使令牌相同也不影响新会话', newToken: 'tok-live' },
  ])('普通请求、导出与两路事件流并发返回 401：$scenario', async ({ newToken }) => {
    const onUnauthorized = vi.fn()
    setOnUnauthorized(onUnauthorized)
    let respond!: () => void
    const pending = new Promise<Response>((resolve) => {
      respond = () => { resolve(fakeResponse(401, { code: 'UNAUTHORIZED', message: '登录已失效' })) }
    })
    const fetchMock = vi.fn<typeof fetch>().mockReturnValue(pending)
    vi.stubGlobal('fetch', fetchMock)

    const notifications = new Promise<unknown>((resolve) => {
      subscribeNotificationEvents({ onEvent: vi.fn(), onClose: resolve })
    })
    const changes = new Promise<unknown>((resolve) => {
      subscribeChangeEvents(7, { onEvent: vi.fn(), onClose: resolve })
    })
    const results = Promise.all([
      expect(request('GET', '/admin/v2/servers')).rejects.toMatchObject({ status: 401, message: '登录已失效' }),
      expect(exportAudits('csv')).rejects.toMatchObject({ status: 401, code: 'ADMIN_UNAUTHORIZED' }),
      expect(notifications).resolves.toMatchObject({ status: 401, code: 'notification_stream_unavailable' }),
      expect(changes).resolves.toMatchObject({ status: 401, code: 'event_stream_unavailable' }),
    ])
    await vi.waitFor(() => { expect(fetchMock).toHaveBeenCalledTimes(4) })
    for (const [, init] of fetchMock.mock.calls) {
      expect(init?.headers).toMatchObject({ Authorization: 'Bearer tok-live' })
    }
    if (newToken !== null) setAuth(newToken, '新操作者')
    const writes = vi.spyOn(Storage.prototype, 'setItem')
    respond()
    await results

    const invalidations = newToken === null ? 1 : 0
    expect(currentToken()).toBe(newToken ?? '')
    expect(onUnauthorized).toHaveBeenCalledTimes(invalidations)
    expect(writes.mock.calls.filter(([key]) => key === 'beacon.token')).toHaveLength(invalidations)
    expect(fetchMock).toHaveBeenCalledTimes(4)
  })

  it('没有携带令牌的请求收到 401 只抛错，不触发全局跳转', async () => {
    clearAuth()
    const onUnauthorized = vi.fn()
    setOnUnauthorized(onUnauthorized)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(fakeResponse(401)))
    await expect(request('GET', '/admin/v2/servers')).rejects.toMatchObject({ status: 401 })
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it('已有会话时登录凭据错误不失效现有会话', async () => {
    const onUnauthorized = vi.fn()
    setOnUnauthorized(onUnauthorized)
    const error = { code: 'BAD_CREDENTIALS', message: '用户名或口令错误' }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(fakeResponse(401, error)))
    await expect(login('admin', 'wrong')).rejects.toMatchObject(error)
    expect(currentToken()).toBe('tok-live')
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it('非 JSON 的 401 仍保留状态码，不能被当成可重试的解析失败', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('Unauthorized', { status: 401 })))
    await expect(request('GET', '/admin/v2/servers')).rejects.toMatchObject({ status: 401 })
  })

  it('遇 401：清令牌并触发全局跳登录回调，同时抛脱敏错误', async () => {
    const onUnauthorized = vi.fn()
    setOnUnauthorized(onUnauthorized)
    const fetchMock = vi
      .fn()
      .mockResolvedValue(fakeResponse(401, { code: 'UNAUTHORIZED', message: '缺少或非法的 token' }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(request('GET', '/admin/v2/servers')).rejects.toBeInstanceOf(ApiClientError)
    expect(currentToken()).toBe('')
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })
})
