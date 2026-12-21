import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import type { ApprovalReferenceTarget } from '../features/approvals/reference-model'
import { ReferenceQuery } from '../features/approvals/reference-query'
import { i18next } from '../i18n'

const api = setupServer()
const asset = {
  id: 42, namespaceId: 3, serverId: 'game-1', displayName: '北岸一服', kind: 'backend',
  regionName: '北岸', zoneName: '一区', online: false, draining: true, lifecycle: 'archived',
  tags: [{ key: 'secret', value: '不应显示' }], address: '不应显示',
}
const health = {
  namespaceId: 3, serverId: 'game-1', level: 'healthy', score: 91, sampledAtMs: 1770000000000,
  reasons: ['不应显示'], players: ['不应显示'],
}
const target: ApprovalReferenceTarget = {
  kind: 'server', server: { namespaceId: 3, serverId: 'game-1', rowId: 42, source: 'snapshot', online: true },
}

beforeAll(() => {
  api.listen({ onUnhandledRequest: 'error' })
})
afterEach(async () => {
  api.resetHandlers()
  await i18next.changeLanguage('zh-CN')
})
afterAll(() => {
  api.close()
})

function show(initial: ApprovalReferenceTarget, client = new QueryClient()) {
  const contents = (current?: ApprovalReferenceTarget) => (
    <QueryClientProvider client={client}>
      {current && <ReferenceQuery target={current} />}
    </QueryClientProvider>
  )
  const { rerender } = render(contents(initial))
  return { client, change: (next?: ApprovalReferenceTarget) => { rerender(contents(next)) } }
}

describe('审批引用只读查询', () => {
  it('精确读取当前资产和健康；重开复用短期缓存，刷新才重新查询，两次都不扩大范围', async () => {
    const urls: URL[] = []
    api.use(
      http.get('*/admin/v2/servers', ({ request }) => {
        urls.push(new URL(request.url))
        return HttpResponse.json({ items: [{ ...asset, namespaceId: 8, displayName: '不应显示' }, asset], total: 2 })
      }),
      http.get('*/admin/v2/health/game-1', ({ request }) => {
        urls.push(new URL(request.url))
        return HttpResponse.json(health)
      }),
    )
    const { client, change } = show(target)
    expect(screen.getByRole('status')).toHaveTextContent(/查询中/)
    expect(await screen.findByText('北岸一服')).toBeInTheDocument()
    expect(await screen.findByText(/健康.*91/)).toBeInTheDocument()
    expect(screen.getByText('采样时间').nextElementSibling).not.toHaveTextContent('—')
    expect(screen.getByText('北岸 / 一区')).toBeInTheDocument()
    expect(screen.getByText('资产编号').nextElementSibling).toHaveTextContent('#42')
    expect(screen.getByText('离线')).toBeInTheDocument()
    expect(screen.getByText('排空中')).toBeInTheDocument()
    expect(screen.getByText('已归档')).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('不应显示')
    change()
    change(target)
    expect(screen.getByText('北岸一服')).toBeInTheDocument()
    expect(client.isFetching()).toBe(0)
    expect(urls).toHaveLength(2)
    await userEvent.setup().click(screen.getByRole('button', { name: '刷新' }))
    await waitFor(() => { expect(urls).toHaveLength(4) })
    for (const url of urls) {
      expect(url.searchParams.get('namespaceId')).toBe('3')
      expect(url.searchParams.has('envId')).toBe(false)
      if (url.pathname.endsWith('/servers')) {
        expect(url.searchParams.get('serverIds')).toBe('game-1')
        expect(url.searchParams.get('lifecycleStatus')).toBe('all')
        expect(url.searchParams.has('keyword')).toBe(false)
      }
    }
  })

  it('健康查询被拒仍可核对资产，重试后显示健康；刷新报错不能继续显示旧健康', async () => {
    let attempts = 0
    api.use(
      http.get('*/admin/v2/servers', () => HttpResponse.json({ items: [asset], total: 1 })),
      http.get('*/admin/v2/health/game-1', () => ++attempts === 2
        ? HttpResponse.json(health)
        : HttpResponse.json({ message: '不应显示' }, { status: 403 })),
    )
    const user = userEvent.setup()
    show(target)
    expect(await screen.findByText(/无权/)).toBeInTheDocument()
    expect(await screen.findByText('北岸一服')).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('不应显示')
    await user.click(screen.getByRole('button', { name: '重试' }))
    expect(await screen.findByText(/健康.*91/)).toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: '刷新' }))
    expect(await screen.findByText(/无权/)).toBeInTheDocument()
    expect(screen.queryByText(/健康.*91/)).not.toBeInTheDocument()
  })

  it('不带行号时资产查询失败，仍可独立查看范围与业务编号均匹配的健康', async () => {
    api.use(
      http.get('*/admin/v2/servers', () => HttpResponse.json({ message: '不应显示' }, { status: 503 })),
      http.get('*/admin/v2/health/game-1', () => HttpResponse.json(health)),
    )
    show({ kind: 'server', server: { namespaceId: 3, serverId: 'game-1', source: 'request' } })
    expect(await screen.findByText(/健康.*91/)).toBeInTheDocument()
    expect(await screen.findByText(/查询失败/)).toBeInTheDocument()
  })

  it('带行号时仅在资产核对成功后展示健康，刷新失败不能沿用旧的核对结果', async () => {
    api.use(
      http.get('*/admin/v2/servers', () => HttpResponse.json({ message: '不应显示' }, { status: 503 })),
      http.get('*/admin/v2/health/game-1', () => HttpResponse.json(health)),
    )
    const user = userEvent.setup()
    const expectUnverified = async (message: RegExp) => {
      expect(await screen.findByText(message)).toBeInTheDocument()
      await waitFor(() => { expect(screen.getByRole('button', { name: '重试' })).toBeEnabled() })
      expect(screen.queryByText('北岸一服')).not.toBeInTheDocument()
      expect(screen.queryByText(/健康.*91/)).not.toBeInTheDocument()
      expect(screen.queryByText('采样时间')).not.toBeInTheDocument()
    }
    show(target)
    await expectUnverified(/查询失败/)
    for (const items of [[], [{ ...asset, id: 99 }], [asset, { ...asset, id: 99 }]]) {
      api.use(http.get('*/admin/v2/servers', () => HttpResponse.json({ items, total: items.length })))
      await user.click(screen.getByRole('button', { name: '重试' }))
      await expectUnverified(items.length === 0 ? /未找到/ : /无法唯一匹配/)
    }
    api.use(http.get('*/admin/v2/servers', () => HttpResponse.json({ items: [asset], total: 1 })))
    await user.click(screen.getByRole('button', { name: '重试' }))
    expect(await screen.findByText('北岸一服')).toBeInTheDocument()
    expect(await screen.findByText(/健康.*91/)).toBeInTheDocument()
    expect(screen.getByText('采样时间')).toBeInTheDocument()
    api.use(http.get('*/admin/v2/servers', () => HttpResponse.json({ message: '不应显示' }, { status: 403 })))
    await user.click(screen.getByRole('button', { name: '刷新' }))
    await expectUnverified(/无权/)
  })

  it('切到同名异命名空间的服务器，不复用前一范围或误收跨范围回包', async () => {
    api.use(
      http.get('*/admin/v2/servers', () => HttpResponse.json({ items: [asset], total: 1 })),
      http.get('*/admin/v2/health/game-1', () => HttpResponse.json(health)),
    )
    const { client, change } = show(target)
    expect(await screen.findByText(/健康.*91/)).toBeInTheDocument()
    change({ kind: 'server', server: { namespaceId: 8, serverId: 'game-1', source: 'request' } })
    expect(document.body).not.toHaveTextContent(/北岸一服|健康.*91/)
    await waitFor(() => { expect(client.isFetching()).toBe(0) })
    expect(document.body).not.toHaveTextContent(/北岸一服|健康.*91/)
    expect(screen.getByRole('button', { name: '重试' })).toBeEnabled()
  })

  it('关联审批仅展示并缓存安全投影；慢请求不串单，回包编号不符时不显示', async () => {
    const requested: string[] = []
    let releaseOld: (() => void) | undefined
    const holdOld = new Promise<void>((resolve) => { releaseOld = resolve })
    api.use(http.get('*/admin/v2/approval-requests/:id', async ({ params }) => {
      const id = String(params.id)
      requested.push(id)
      if (id === 'apr_old') await holdOld
      return HttpResponse.json({
        requestId: id === 'apr_other' ? 'apr_new' : id, safeSummary: `摘要 ${id}`, status: 'pending', riskLevel: 'high',
        createdAt: '2026-01-05T03:04:00Z', requestReason: '不应显示', frozenPayload: { field: '不应显示' },
        sensitiveAccessGrant: { grantId: '不应显示' }, canApprove: true,
      })
    }))
    const { client, change } = show({ kind: 'approval', requestId: 'apr_old' })
    try {
      await waitFor(() => { expect(requested).toContain('apr_old') })
      change({ kind: 'approval', requestId: 'apr_new' })
      expect(await screen.findByText('摘要 apr_new')).toBeInTheDocument()
    } finally {
      releaseOld?.()
    }
    await waitFor(() => { expect(client.isFetching()).toBe(0) })
    expect(document.body).not.toHaveTextContent(/不应显示|摘要 apr_old/)
    expect(document.body).toHaveTextContent('待审批')
    expect(document.body).toHaveTextContent('高风险')
    expect(JSON.stringify(client.getQueriesData({}))).not.toMatch(/不应显示|canApprove/)
    expect(client.getQueryData(['approvals', 'detail', 'apr_new'])).toBeUndefined()
    change({ kind: 'approval', requestId: 'apr_other' })
    expect(await screen.findByRole('button', { name: '重试' })).toBeEnabled()
    expect(document.body).not.toHaveTextContent(/摘要 apr_/)
  })

  it('英文缺失态可原位重试，错误体不直接进入界面', async () => {
    await i18next.changeLanguage('en')
    api.use(http.get('*/admin/v2/approval-requests/apr_missing', () => HttpResponse.json({ message: '不应显示' }, { status: 404 })))
    show({ kind: 'approval', requestId: 'apr_missing' })
    expect(await screen.findByText(/not found/i)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeEnabled()
    expect(document.body).not.toHaveTextContent('不应显示')
  })

  it.each(['disabled', 'readonly', 'enabled'])('变更单遵守 %s 门禁，跨范围不回显，只展示条目、批次与目标总数', async (mode) => {
    let reads = 0
    api.use(
      http.get('*/admin/v1/system/status', () => HttpResponse.json({
        configDeliveryEnabled: mode === 'enabled', configDeliveryReadOnly: mode === 'readonly',
      })),
      http.get('*/admin/v2/change-orders/18', () => {
        reads++
        return HttpResponse.json({
          id: 18, namespaceId: 3, status: 'rolling', title: '灰度配置', description: '不应显示',
          batches: [{}, {}], items: [{ path: '不应显示' }], targetCounts: { pending: 12, activated: 15 },
        })
      }),
    )
    const { client, change } = show({ kind: 'change-order', id: 18, namespaceId: 3 })
    if (mode === 'disabled') {
      expect(await screen.findByText(/未开放/)).toBeInTheDocument()
      expect(reads).toBe(0)
      return
    }
    expect(await screen.findByText('灰度配置')).toBeInTheDocument()
    expect(screen.getByText('批次数').nextElementSibling).toHaveTextContent('2')
    expect(screen.getByText('变更项数').nextElementSibling).toHaveTextContent('1')
    expect(screen.getByText('目标总数').nextElementSibling).toHaveTextContent('27')
    expect(JSON.stringify(client.getQueriesData({}))).not.toContain('不应显示')
    change({ kind: 'change-order', id: 18, namespaceId: 8 })
    expect(await screen.findByRole('button', { name: '重试' })).toBeEnabled()
    expect(screen.queryByText('灰度配置')).not.toBeInTheDocument()
  })

  it('全局申请按变更单唯一编号查询并显示实际命名空间，错误编号不回显', async () => {
    api.use(
      http.get('*/admin/v1/system/status', () => HttpResponse.json({ configDeliveryReadOnly: true })),
      http.get('*/admin/v2/change-orders/:id', () => HttpResponse.json({
        id: 18, namespaceId: 7, title: '历史变更', status: 'completed', batches: [], items: [], targetCounts: {},
      })),
    )
    const { change } = show({ kind: 'change-order', id: 18, namespaceId: null })
    expect(await screen.findByText('历史变更')).toBeInTheDocument()
    expect(screen.getByText('命名空间').nextElementSibling).toHaveTextContent('#7')
    change({ kind: 'change-order', id: 19, namespaceId: null })
    expect(await screen.findByText(/无法唯一匹配/)).toBeInTheDocument()
    expect(screen.queryByText('历史变更')).not.toBeInTheDocument()
  })

  it('范围或标识不可靠时不创建查询，也不把多个业务编号拼成一次查询', () => {
    const { client, change } = show({ kind: 'server', server: { namespaceId: 0, serverId: 'game-1', source: 'request' } })
    const invalid: ApprovalReferenceTarget[] = [
      { kind: 'server', server: { namespaceId: 3, serverId: 'game-1,game-2', source: 'request' } },
      { kind: 'server', server: { namespaceId: 3, serverId: '  ', source: 'request' } },
      { kind: 'zone', id: 2, namespaceId: 0, name: '小区二' },
      { kind: 'change-order', id: 1.5, namespaceId: null },
      { kind: 'approval', requestId: 'unknown' },
    ]
    for (const item of invalid) {
      change(item)
      expect(screen.getByRole('alert')).toHaveTextContent(/无法唯一匹配/)
    }
    expect(client.getQueryCache().getAll()).toHaveLength(0)
  })

  it('树和大厅重新查询时核对返回范围，不把同编号的外部节点当成本地节点', async () => {
    api.use(
      http.get('*/admin/v2/zone-tree', () => HttpResponse.json({
        namespaceId: 9, clusters: [{ id: 2, name: '不应显示', regions: [] }],
      })),
      http.get('*/admin/v2/lobby-clusters', () => HttpResponse.json({
        items: [{ id: 2, namespaceId: 9, namespaceName: '不应显示' }],
      })),
    )
    const { change } = show({ kind: 'bc_cluster', id: 2, namespaceId: 3, name: '测试集群' })
    expect(await screen.findByText(/无法唯一匹配/)).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('不应显示')
    change({ kind: 'lobby_cluster', id: 2, namespaceId: 3, name: '大厅' })
    expect(await screen.findByText(/未找到/)).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('不应显示')
  })

  it('命名空间、树和大厅使用已有按范围缓存，按节点类型及编号重新选择而非靠名称猜测', async () => {
    const client = new QueryClient()
    client.setQueryData(['approvals', 'names', 'namespaces'], { items: [{ id: 3, name: 'north', serverCount: 13 }] })
    client.setQueryData(['approvals', 'names', 'zone-tree', 3], { namespaceId: 3, clusters: [{
      id: 1, name: 'C1', proxyCount: 8, regions: [{ id: 1, name: 'R1', zones: [{ id: 1, name: 'Z1', serverCount: 7 }] }],
    }] })
    client.setQueryData(['approvals', 'names', 'lobby-clusters', 3], { items: [
      { id: 1, namespaceId: 3, namespaceName: 'north', memberCount: 17, ready: true, schedulableCount: 15 },
    ] })
    const { change } = show({ kind: 'namespace', id: 3, name: '北部' }, client)
    expect(document.body).toHaveTextContent('13')
    for (const [kind, path] of [['bc_cluster', 'C1'], ['region', 'C1 / R1'], ['zone', 'C1 / R1 / Z1']] as const) {
      change({ kind, id: 1, namespaceId: 3, name: '旧名' })
      expect(screen.getByText(path)).toBeInTheDocument()
    }
    change({ kind: 'lobby_cluster', id: 1, namespaceId: 3, name: '大厅' })
    expect(document.body).toHaveTextContent('17')
    expect(document.body).toHaveTextContent('15')
    expect(client.isFetching()).toBe(0)
    change({ kind: 'zone', id: 99, namespaceId: 3, name: 'Z1' })
    expect(await screen.findByText(/未找到/)).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('C1 / R1 / Z1')
  })
})
