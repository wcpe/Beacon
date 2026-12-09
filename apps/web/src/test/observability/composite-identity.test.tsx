// FR-287 复合身份前端回归：字面量解析矩阵、连接/消息页 serverNamespaceId 伴随参数、
// 服务分析页复合选服直通时序查询。跨 namespace 同名服混读的防线钉。

import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { compositeKeyOf, keyMatchesRoster, parseServerKeyLiteral } from '../../features/shared/composite-server-key'
import ConnectionsPage from '../../pages/connections'
import MessagesPage from '../../pages/messages'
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

describe('复合身份字面量解析（与后端 ParseServerKey 同规则）', () => {
  it('解析矩阵：复合 / 裸 / 含冒号 serverId', () => {
    expect(parseServerKeyLiteral('1:lobby-1')).toEqual({ pinned: true, namespaceId: 1, serverId: 'lobby-1' })
    expect(parseServerKeyLiteral('42:game-x')).toEqual({ pinned: true, namespaceId: 42, serverId: 'game-x' })
    expect(parseServerKeyLiteral('lobby-1')).toEqual({ pinned: false, namespaceId: null, serverId: 'lobby-1' })
    // serverId 含冒号：首个冒号切分，rest 原样保留
    expect(parseServerKeyLiteral('3:weird:colon')).toEqual({ pinned: true, namespaceId: 3, serverId: 'weird:colon' })
    // 非数字前缀的冒号属 serverId 合法字符 → 裸语义
    expect(parseServerKeyLiteral('weird:colon')).toEqual({ pinned: false, namespaceId: null, serverId: 'weird:colon' })
    // 非法形态回落裸语义（前端不做 400 判定，权威校验在服务端）
    expect(parseServerKeyLiteral('0:x').pinned).toBe(false)
    expect(compositeKeyOf(7, 's-1')).toBe('7:s-1')
  })

  it('名册求交：pinned 要求 (ns, serverId) 双命中，裸键按 serverId 合流', () => {
    const roster = [
      { namespaceId: 1, serverId: 'lobby-1' },
      { namespaceId: 2, serverId: 'lobby-1' },
    ]
    expect(keyMatchesRoster('1:lobby-1', roster)).toBe(true)
    expect(keyMatchesRoster('lobby-1', roster)).toBe(true)
    // pinned 到不存在的 namespace：即使同名他服在册也不命中
    expect(keyMatchesRoster('9:lobby-1', roster)).toBe(false)
    expect(keyMatchesRoster('ghost', roster)).toBe(false)
    // 窄名册（只含 ns2）：pinned ns1 不得被 ns2 同名行误放——审查回归的核心断言
    const narrow = [{ namespaceId: 2, serverId: 'lobby-1' }]
    expect(keyMatchesRoster('1:lobby-1', narrow)).toBe(false)
    expect(keyMatchesRoster('2:lobby-1', narrow)).toBe(true)
  })
})

describe('/connections 复合身份伴随参数', () => {
  it('点选下拉候选后查询携带 serverNamespaceId，不借用范围参数 namespaceId', async () => {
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

    const input = screen.getByRole('combobox', { name: /服务器/ })
    await user.click(input)
    // devmock normal 场景候选：点第一个候选即带回其 (serverId, namespaceId)
    // devmock 里同名候选可能跨 namespace 并列——恰是本 FR 的场景；取第一个即可
    const options = await screen.findAllByRole('option', { name: /proxy-1/ })
    await user.click(options[0])
    await user.click(screen.getByRole('button', { name: '查询' }))

    await waitFor(() => {
      const hit = seen.map((u) => new URL(u)).find((u) => u.searchParams.get('serverId') !== null)
      expect(hit).toBeDefined()
      const params = hit?.searchParams
      // 复合身份走独立参数：不再借用观测范围 namespaceId（FR-287 契约拆分）
      expect(params?.get('serverNamespaceId')).toMatch(/^\d+$/)
      expect(params?.get('namespaceId')).toBeNull()
    })
  })
})

describe('/messages 复合身份伴随参数', () => {
  it('点选下拉候选后查询携带 serverNamespaceId', async () => {
    useScenario('normal')
    const seen: string[] = []
    server.use(
      http.get('/admin/v2/messages', ({ request }) => {
        seen.push(request.url)
        return HttpResponse.json({ items: [], nextCursor: null })
      }),
    )
    renderPage(<MessagesPage />)
    const user = userEvent.setup()

    const input = screen.getByRole('combobox', { name: /服务器/ })
    await user.click(input)
    // devmock 里同名候选可能跨 namespace 并列——恰是本 FR 的场景；取第一个即可
    const options = await screen.findAllByRole('option', { name: /proxy-1/ })
    await user.click(options[0])
    await user.click(screen.getByRole('button', { name: '查询' }))

    await waitFor(() => {
      const hit = seen.map((u) => new URL(u)).find((u) => u.searchParams.get('serverId') !== null)
      expect(hit).toBeDefined()
      expect(hit?.searchParams.get('serverNamespaceId')).toMatch(/^\d+$/)
      expect(hit?.searchParams.get('namespaceId')).toBeNull()
    })
  })
})
