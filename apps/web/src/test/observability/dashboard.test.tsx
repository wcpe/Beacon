// /dashboard 运维总览页测试：健康 / 玩家流 / 告警 / 调度四区渲染、空态、下钻链接。
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { setObservationScope } from '../../features/env/observation-scope'
import DashboardPage from '../../pages/dashboard'
import { createTestServer, renderPage, useScenario } from './harness'

const server = createTestServer()

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
  setObservationScope({ kind: 'all' })
})
afterAll(() => {
  server.close()
})

describe('/dashboard 运维总览页', () => {
  it('常规态渲染健康 / 玩家流 / 告警 / 调度四区', async () => {
    useScenario('normal')
    renderPage(<DashboardPage />)

    // E5：健康区不再渲染区段标题（页面身份在页眉面包屑），仅 KPI 卡行
    expect(await screen.findByText('可调度服务器')).toBeInTheDocument()
    expect(screen.queryByText('集群健康总览')).not.toBeInTheDocument()
    expect(await screen.findByText('玩家流 / 连接流')).toBeInTheDocument()
    expect(await screen.findByText('告警概览')).toBeInTheDocument()
    expect(await screen.findByText('调度概览')).toBeInTheDocument()
  })

  it('服务器页入口由状态墙承担，健康区不再重复提供', async () => {
    useScenario('normal')
    renderPage(<DashboardPage />)

    // 健康区的「前往服务器」已移除（同页不留重复入口）
    expect(await screen.findByText('可调度服务器')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: '前往服务器' })).not.toBeInTheDocument()
    // /servers 入口仍可达：状态墙卡的「查看全部」
    expect(screen.getByRole('link', { name: '查看全部' })).toHaveAttribute('href', '/servers')
  })

  it('空态健康区给出接入引导', async () => {
    useScenario('empty')
    renderPage(<DashboardPage />)

    expect(
      await screen.findByText('暂无健康数据，接入服务器后展示集群健康总览'),
    ).toBeInTheDocument()
  })

  it('调度区提供下钻到告警事件页的入口', async () => {
    useScenario('normal')
    renderPage(<DashboardPage />)

    const card = (await screen.findByText('调度概览')).closest('section')
    if (card === null) {
      throw new Error('未找到调度概览卡')
    }
    const link = within(card).getByRole('link', { name: '前往告警事件' })
    expect(link).toHaveAttribute('href', '/alert-events?status=open')
  })

  it('KPI 下钻携带指标与选服参数，且不再指向不存在的生命周期页', async () => {
    useScenario('normal')
    renderPage(<DashboardPage />)

    expect(await screen.findByText('可调度服务器')).toBeInTheDocument()
    const tps = screen.getByRole('link', { name: '平均 TPS' })
    const tpsUrl = new URL(tps.getAttribute('href') ?? '', 'http://beacon.test')
    expect(tpsUrl.pathname).toBe('/service-analysis')
    expect(tpsUrl.searchParams.get('metric')).toBe('tps')
    expect(tpsUrl.searchParams.get('serverIds')).toBeTruthy()
    const cpu = screen.getByRole('link', { name: '平均 CPU' })
    const cpuUrl = new URL(cpu.getAttribute('href') ?? '', 'http://beacon.test')
    expect(cpuUrl.pathname).toBe('/service-analysis')
    expect(cpuUrl.searchParams.get('metric')).toBe('cpu')
    expect(cpuUrl.searchParams.get('serverIds')).toBeTruthy()
    expect(screen.queryByRole('link', { name: /系统生命周期/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /生命周期/ })).not.toBeInTheDocument()
  })

  it('选择具体环境后，指标 / 玩家流 / 告警 / 调度请求携带 envId 观测范围', async () => {
    useScenario('normal')
    const seenByPath = new Map<string, string[]>()
    const record = (path: string, url: string) => {
      seenByPath.set(path, [...(seenByPath.get(path) ?? []), url])
    }
    server.use(
      http.get('*/admin/v2/metrics/summary', ({ request }) => {
        record('metrics', request.url)
        return HttpResponse.json({
          generatedAt: new Date().toISOString(),
          byKind: { proxy: { total: 0, online: 0 }, backend: { total: 0, online: 0 } },
          playersOnline: 0,
          avgTps: 0,
          avgCpuPct: 0,
          levelDistribution: { healthy: 0, degraded: 0, unhealthy: 0 },
          schedulable: { yes: 0, no: 0 },
        })
      }),
      http.get('*/admin/v2/connections/stats', ({ request }) => {
        record('conn', request.url)
        return HttpResponse.json({ buckets: [] })
      }),
      http.get('*/admin/v1/alert-events', ({ request }) => {
        record('alerts', request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
      http.get('*/admin/v2/sched-decisions/summary', ({ request }) => {
        record('sched', request.url)
        return HttpResponse.json({
          window: '1h',
          total: 0,
          successCount: 0,
          successRatePercent: 0,
          failReasonTop: [],
          localFallbackPercent: 0,
        })
      }),
    )
    setObservationScope({ kind: 'env', envId: 1 })
    renderPage(<DashboardPage />)

    await waitFor(() => {
      for (const key of ['metrics', 'conn', 'alerts', 'sched']) {
        expect((seenByPath.get(key) ?? []).some((url) => new URL(url).searchParams.get('envId') === '1')).toBe(true)
      }
    })
  })

  it('健康状态墙计数覆盖分页后的全量，不用首页样本冒充集群总量', async () => {
    useScenario('normal')
    const total = 201
    const healthItem = (index: number) => ({
      serverId: `game-${String(index)}`,
      namespaceId: 1,
      kind: 'backend',
      zoneName: 'lobby',
      score: 96,
      level: 'healthy',
      schedulable: true,
      reasons: [],
      sampledAtMs: Date.now(),
    })
    server.use(
      http.get('*/admin/v2/health', ({ request }) => {
        const url = new URL(request.url)
        const page = Number(url.searchParams.get('page') ?? '1')
        const pageSize = Number(url.searchParams.get('pageSize') ?? '50')
        const start = (page - 1) * pageSize
        return HttpResponse.json({
          items: Array.from({ length: Math.max(0, Math.min(pageSize, total - start)) }, (_, index) => healthItem(start + index + 1)),
          total,
        })
      }),
    )
    renderPage(<DashboardPage />)

    expect(await screen.findByText('共 201 台')).toBeInTheDocument()
  })

  it('告警概览计数覆盖分页后的全部 open 告警', async () => {
    useScenario('normal')
    const total = 201
    const alertItem = (index: number) => ({
      id: index,
      type: 'health-transition',
      level: 'critical',
      serverId: `game-${String(index)}`,
      namespace: 'prod',
      message: '健康等级变化',
      detail: '',
      createdAt: new Date(Date.now() + index).toISOString(),
      status: 'open',
      handledBy: null,
      handledAt: null,
      handleNote: null,
    })
    server.use(
      http.get('*/admin/v1/alert-events', ({ request }) => {
        const url = new URL(request.url)
        const page = Number(url.searchParams.get('page') ?? '1')
        const size = Number(url.searchParams.get('size') ?? '50')
        const start = (page - 1) * size
        return HttpResponse.json({
          items: Array.from({ length: Math.max(0, Math.min(size, total - start)) }, (_, index) => alertItem(start + index + 1)),
          total,
        })
      }),
    )
    renderPage(<DashboardPage />)

    const card = (await screen.findByText('告警概览')).closest('section')
    if (card === null) {
      throw new Error('未找到告警概览卡')
    }
    expect(await within(card).findByText('待处理 201')).toBeInTheDocument()
  })

})
