// FR-159 验收核心：各域代表性端点在四态场景下的响应形状。
// empty 空列表 / normal 有真实感数据 / huge total>1000 且分页真实生效 / error 统一错误体。
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import {
  BASE_MS,
  MOCK_TRACE_ID,
  setMockScenario,
  setMockDataVolume,
  setMockLatency,
} from '../index'
import { callJson, resetMockWorld, server } from './msw-server'

interface PagedShape {
  items: unknown[]
  total: number
}

function asPaged(json: unknown): PagedShape {
  return json as PagedShape
}

const FROM = new Date(BASE_MS - 3_600_000).toISOString()
const TO = new Date(BASE_MS + 60_000).toISOString()

// 各域代表性列表端点（统一 {items,total} 形状）
const LIST_ENDPOINTS: { domain: string; path: string }[] = [
  { domain: 'identity', path: '/admin/v2/agent-identities' },
  { domain: 'namespace', path: '/admin/v2/namespaces' },
  { domain: 'env', path: '/admin/v2/envs' },
  { domain: 'zone-authority', path: '/admin/v2/servers' },
  { domain: 'metrics-health', path: '/admin/v2/health' },
  { domain: 'archive', path: '/admin/v2/archive/jobs' },
  { domain: 'observability(legacy)', path: '/admin/v1/audits' },
]

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  resetMockWorld()
})
afterAll(() => {
  server.close()
})

describe('empty 场景：空列表引导态', () => {
  it.each(LIST_ENDPOINTS)('$domain $path 返回空 items 与 total=0', async ({ path }) => {
    setMockScenario('empty')
    const { status, json } = await callJson('GET', path)
    expect(status).toBe(200)
    const paged = asPaged(json)
    expect(paged.items).toEqual([])
    expect(paged.total).toBe(0)
  })

  it('zone-tree 返回空结构树', async () => {
    setMockScenario('empty')
    const { status, json } = await callJson('GET', '/admin/v2/zone-tree?namespaceId=1')
    expect(status).toBe(200)
    const tree = json as { clusters: unknown[]; unassignedCount: number }
    expect(tree.clusters).toEqual([])
    expect(tree.unassignedCount).toBe(0)
  })
})

describe('normal 场景：真实感中文运维数据', () => {
  it.each(LIST_ENDPOINTS)('$domain $path 返回非空数据', async ({ path }) => {
    const { status, json } = await callJson('GET', path)
    expect(status).toBe(200)
    const paged = asPaged(json)
    expect(paged.total).toBeGreaterThan(0)
    expect(paged.items.length).toBeGreaterThan(0)
  })

  it('身份列表覆盖状态机枚举值且形状符合契约', async () => {
    const { json } = await callJson('GET', '/admin/v2/agent-identities?pageSize=100')
    const paged = asPaged(json) as { items: { identityId: string; serverId: string | null; status: string }[]; total: number }
    const statuses = new Set(paged.items.map((item) => item.status))
    for (const expected of ['pending', 'active', 'rejected', 'expired', 'disabled', 'conflict', 'unbound']) {
      expect(statuses).toContain(expected)
    }
    const first = paged.items[0]
    expect(typeof first.identityId).toBe('string')
    expect(['string', 'object']).toContain(typeof first.serverId)
    expect(paged.items.some((item) => item.serverId === null)).toBe(true)
  })

  it('keyword 筛选在服务端真实生效', async () => {
    const { json } = await callJson('GET', '/admin/v2/agent-identities?keyword=lobby&pageSize=100')
    const paged = asPaged(json) as { items: { serverId: string | null }[] }
    expect(paged.items.length).toBeGreaterThan(0)
    for (const item of paged.items) {
      expect(item.serverId).not.toBeNull()
      expect(item.serverId).toContain('lobby')
    }
  })

  it('未分配篮：assigned=false 只返回未分配 server', async () => {
    const { json } = await callJson('GET', '/admin/v2/servers?assigned=false&namespaceId=1')
    const paged = asPaged(json) as { items: { assigned: boolean; zoneId: number | null }[] }
    expect(paged.items.length).toBeGreaterThan(0)
    for (const item of paged.items) {
      expect(item.assigned).toBe(false)
    }
  })

  it('消息查询防护：缺过滤或时间范围返回 400', async () => {
    const missing = await callJson('GET', '/admin/v2/messages')
    expect(missing.status).toBe(400)
    const ok = await callJson('GET', `/admin/v2/messages?serverId=lobby-1&from=${FROM}&to=${TO}`)
    expect(ok.status).toBe(200)
  })
})

describe('数据量与接口延时正交切换', () => {
  it.each([
    ['small', 10],
    ['large', 500],
  ] as const)('%s 档按目标规模扩展审批与 MCP 流水', async (volume, expectedCount) => {
    setMockDataVolume(volume)

    const approvals = asPaged(
      (await callJson('GET', '/admin/v2/approvals?pageSize=1')).json,
    )
    const mcpLastPage = (await callJson(
      'GET',
      `/admin/v2/mcp/invocations?cursor=${String(expectedCount - 1)}&limit=1`,
    )).json as { items: unknown[]; nextCursor: string }
    const mcpPastEnd = (await callJson(
      'GET',
      `/admin/v2/mcp/invocations?cursor=${String(expectedCount)}&limit=1`,
    )).json as { items: unknown[]; nextCursor: string }

    expect(approvals.total).toBeGreaterThanOrEqual(expectedCount)
    expect(mcpLastPage.items).toHaveLength(1)
    expect(mcpLastPage.nextCursor).toBe('')
    expect(mcpPastEnd.items).toEqual([])
    expect(mcpPastEnd.nextCursor).toBe('')
  })

  it('xlarge 档的 MCP 流水可翻到第 5000 条', async () => {
    setMockDataVolume('xlarge')
    const last = (await callJson('GET', '/admin/v2/mcp/invocations?cursor=4999&limit=1')).json as {
      items: unknown[]
      nextCursor: string
    }
    expect(last.items).toHaveLength(1)
    expect(last.nextCursor).toBe('')
  })

  it('empty 场景优先于 xlarge 数据量', async () => {
    setMockDataVolume('xlarge')
    setMockScenario('empty')
    const approvals = asPaged((await callJson('GET', '/admin/v2/approvals?namespaceId=1')).json)
    expect(approvals.total).toBe(0)
  })

  it('fast 延时作用于正常响应与 error 场景', async () => {
    setMockLatency('fast')
    const normalStart = Date.now()
    expect((await callJson('GET', '/admin/v2/namespaces')).status).toBe(200)
    expect(Date.now() - normalStart).toBeGreaterThanOrEqual(180)

    setMockScenario('error')
    const errorStart = Date.now()
    expect((await callJson('GET', '/admin/v2/namespaces')).status).toBe(500)
    expect(Date.now() - errorStart).toBeGreaterThanOrEqual(180)
  })
})

describe('huge 场景：1000+ 规模且分页真实生效', () => {
  it('servers total 超过 1200，翻页返回不同数据', async () => {
    setMockScenario('huge')
    const page1 = asPaged((await callJson('GET', '/admin/v2/servers?page=1&pageSize=50')).json) as {
      items: { serverId: string }[]
      total: number
    }
    const page2 = asPaged((await callJson('GET', '/admin/v2/servers?page=2&pageSize=50')).json) as {
      items: { serverId: string }[]
      total: number
    }
    expect(page1.total).toBeGreaterThan(1200)
    expect(page1.items).toHaveLength(50)
    expect(page2.items).toHaveLength(50)
    expect(page1.items[0].serverId).not.toBe(page2.items[0].serverId)
    expect(page2.total).toBe(page1.total)
  })

  it('sched-decisions 达到超大量级', async () => {
    setMockScenario('huge')
    const decisions = asPaged((await callJson('GET', '/admin/v2/sched-decisions')).json)
    expect(decisions.total).toBeGreaterThan(1000)
  })

  it('末页分页切片正确', async () => {
    setMockScenario('huge')
    const probe = asPaged((await callJson('GET', '/admin/v2/servers?page=1&pageSize=100')).json)
    const lastPage = Math.ceil(probe.total / 100)
    const tail = asPaged((await callJson('GET', `/admin/v2/servers?page=${String(lastPage)}&pageSize=100`)).json)
    expect(tail.items.length).toBe(probe.total - (lastPage - 1) * 100)
  })
})

describe('error 场景：统一错误体', () => {
  it.each(LIST_ENDPOINTS)('$domain $path 返回 500 与 {code,message,traceId}', async ({ path }) => {
    setMockScenario('error')
    const { status, json } = await callJson('GET', path)
    expect(status).toBe(500)
    const body = json as { code: string; message: string; traceId: string }
    expect(body.code).toBe('internal_error')
    expect(body.message.length).toBeGreaterThan(0)
    expect(body.traceId).toBe(MOCK_TRACE_ID)
  })

  it('更新检查在 error 场景降级为带原因的 200 响应', async () => {
    setMockScenario('error')
    const { status, json } = await callJson('GET', '/admin/v1/system/update-check')
    const check = json as { status: string; failureReason?: string; hasUpdate: boolean }
    expect(status).toBe(200)
    expect(check.status).toBe('check-failed')
    expect(check.failureReason).toContain('无法连接更新源')
    expect(check.hasUpdate).toBe(false)
  })

  it('写端点在 error 场景同样返回统一错误体', async () => {
    setMockScenario('error')
    const { status, json } = await callJson('POST', '/admin/v2/namespaces', { name: 'x' })
    expect(status).toBe(500)
    expect((json as { code: string }).code).toBe('internal_error')
  })
})
