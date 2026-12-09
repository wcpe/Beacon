// FR-287 对比矩阵复合身份回归：pinned 选服后健康分/属性/因子不得整列占位符。
// 修复前 serverMap/healthMap/detailMap 全按裸 serverId 索引，复合键查询全部 miss（审查 round-1 BUG-1）。

import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import ComparePanel from '../../pages/service-analysis/compare-panel'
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

// 两台跨 namespace 同名服：ns1 健康 80，ns2 健康 20——特征值区分，占位符 dash 为 -
function overrideCompositeData() {
  server.use(
    http.get('/admin/v2/servers', ({ request }) => {
      const url = new URL(request.url)
      const ns = Number(url.searchParams.get('namespaceId'))
      const all = [
        { serverId: 'lobby-1', namespaceId: 1, kind: 'backend', regionName: 'r1', zoneName: 'z1', draining: false, isDefaultEntry: false, tags: [] },
        { serverId: 'lobby-1', namespaceId: 2, kind: 'backend', regionName: 'r2', zoneName: 'z2', draining: true, isDefaultEntry: true, tags: [] },
      ]
      const items = Number.isFinite(ns) && ns > 0 ? all.filter((s) => s.namespaceId === ns) : all
      return HttpResponse.json({ items, total: items.length })
    }),
    http.get('/admin/v2/health', ({ request }) => {
      const url = new URL(request.url)
      const ns = Number(url.searchParams.get('namespaceId'))
      const all = [
        { serverId: 'lobby-1', namespaceId: 1, score: 80, level: 'healthy', schedulable: true, reasons: [], version: 'v1' },
        { serverId: 'lobby-1', namespaceId: 2, score: 20, level: 'critical', schedulable: false, reasons: ['draining'], version: 'v1' },
      ]
      const items = Number.isFinite(ns) && ns > 0 ? all.filter((h) => h.namespaceId === ns) : all
      return HttpResponse.json({ items, total: items.length })
    }),
    http.get('/admin/v2/health/:serverKey', ({ params }) => {
      const raw = decodeURIComponent(String(params.serverKey))
      const ns = raw.startsWith('1:') ? 1 : raw.startsWith('2:') ? 2 : 1
      const score = ns === 1 ? 80 : 20
      return HttpResponse.json({
        serverId: 'lobby-1',
        namespaceId: ns,
        score,
        level: ns === 1 ? 'healthy' : 'critical',
        schedulable: ns === 1,
        reasons: [],
        factors: [{ factor: 'cpu', applicable: true, normalized: score, weight: 1, contribution: score }],
        version: 'v1',
        calculatedAt: new Date().toISOString(),
      })
    }),
  )
}

describe('数据对比矩阵复合身份（round-1 BUG-1 回归）', () => {
  it('pinned 两台同名跨 namespace 服：各自特征值分列呈现，不出现整列占位符', async () => {
    useScenario('normal')
    overrideCompositeData()
    renderPage(<ComparePanel serverIds={['1:lobby-1', '2:lobby-1']} />)

    await waitFor(() => {
      // ns1 特征值 80 与 ns2 特征值 20 都必须出现——
      // 修复前两列都是占位符 dash，两个断言同时失败。
      expect(screen.getAllByText('80').length).toBeGreaterThan(0)
      expect(screen.getAllByText('20').length).toBeGreaterThan(0)
    }, { timeout: 8000 })
    // 属性维度同样复合命中：r1/z1 与 r2/z2 各归各列
    await waitFor(() => {
      expect(screen.getAllByText('r1').length).toBeGreaterThan(0)
      expect(screen.getAllByText('r2').length).toBeGreaterThan(0)
    })
  })
})
