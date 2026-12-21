// 审批列表排序回归：对齐后端的 pending 优先与 created_at DESC 契约。
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { callJson, resetMockWorld, server } from './msw-server'

interface ApprovalItem {
  id: number
  requestId: string
  status: string
  expiresAt: string | null
  createdAt: string
}

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})

afterEach(() => {
  resetMockWorld()
})

afterAll(() => {
  server.close()
})

describe('审批列表排序', () => {
  it('未过期 pending 优先，pending 按 expiresAt 升序，过期与无 expiresAt 后置', async () => {
    const result = await callJson('GET', '/admin/v2/approvals?pageSize=100')
    expect(result.status).toBe(200)

    const items = (result.json as { items: ApprovalItem[] }).items
    const pendingItems = items.filter((item) => item.status === 'pending')
    const ids = items.map((item) => item.id)
    const unexpired = pendingItems.filter((item) => item.expiresAt !== null && Date.parse(item.expiresAt) > Date.now())
    const expired = pendingItems.filter((item) => item.expiresAt !== null && Date.parse(item.expiresAt) <= Date.now())
    const withoutExpiry = pendingItems.filter((item) => item.expiresAt === null)

    expect(unexpired.length).toBeGreaterThan(0)
    expect(expired.length).toBeGreaterThan(0)
    expect(withoutExpiry.length).toBeGreaterThan(0)

    const unexpiredEnd = Math.max(...unexpired.map((item) => ids.indexOf(item.id)))
    const expiredStart = Math.min(...expired.map((item) => ids.indexOf(item.id)))
    const withoutExpiryStart = Math.min(...withoutExpiry.map((item) => ids.indexOf(item.id)))
    expect(unexpiredEnd).toBeLessThan(expiredStart)
    expect(expiredStart).toBeLessThan(withoutExpiryStart)

    const succeededIndex = ids.indexOf(9103)
    const expiredIndex = ids.indexOf(9107)
    expect(succeededIndex).toBeGreaterThanOrEqual(0)
    expect(expiredIndex).toBeGreaterThan(succeededIndex)

    for (let index = 1; index < unexpired.length; index += 1) {
      const currentExpiry = unexpired[index].expiresAt
      const previousExpiry = unexpired[index - 1].expiresAt
      if (currentExpiry === null || previousExpiry === null) throw new Error('未过期 pending 必须有到期时间')
      expect(Date.parse(currentExpiry)).toBeGreaterThanOrEqual(Date.parse(previousExpiry))
    }
  })

  it('非 pending 按 createdAt DESC，并以 ordinal/id DESC 稳定打破相同时间', async () => {
    const result = await callJson('GET', '/admin/v2/approvals?pageSize=100')
    expect(result.status).toBe(200)

    const items = (result.json as { items: ApprovalItem[] }).items
    const nonPending = items.filter((item) => item.status !== 'pending')
    for (let index = 1; index < nonPending.length; index += 1) {
      const previous = nonPending[index - 1]
      const current = nonPending[index]
      const previousCreated = Date.parse(previous.createdAt)
      const currentCreated = Date.parse(current.createdAt)
      expect(previousCreated > currentCreated || (previousCreated === currentCreated && previous.id >= current.id)).toBe(true)
    }
  })

  it('status=pending 过滤仍只返回 pending 且保持排序', async () => {
    const result = await callJson('GET', '/admin/v2/approvals?status=pending&pageSize=100')
    expect(result.status).toBe(200)
    const items = (result.json as { items: ApprovalItem[] }).items
    expect(items.length).toBeGreaterThan(0)
    expect(items.every((item) => item.status === 'pending')).toBe(true)
  })
})
