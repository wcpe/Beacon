import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import type { EnvListResponse, NamespaceListResponse } from '@beacon/contracts'
import { setMockScenario } from '../index'
import { callJson, resetMockWorld, server } from './msw-server'

beforeAll(() => { server.listen({ onUnhandledRequest: 'error' }) })
afterEach(resetMockWorld)
afterAll(() => { server.close() })

describe('资源目录与映射', () => {
  it('无参保留完整目录，指定主键可查询百条以外的环境与命名空间', async () => {
    setMockScenario('huge')
    for (const resource of ['envs', 'namespaces']) {
      const path = `/admin/v2/${resource}`
      const all = (await callJson('GET', path)).json as NamespaceListResponse
      expect(all.items.length).toBeGreaterThan(100)
      expect(all.items.length).toBe(all.total)
      const second = (await callJson('GET', `${path}?page=2&pageSize=100`)).json as NamespaceListResponse
      expect(second.items[0].id).toBe(all.items[100].id)
      expect((await callJson('GET', `${path}?id=${String(second.items[0].id)}`)).json).toMatchObject({ total: 1, items: [second.items[0]] })
    }
  })

  it('先按归属和信任方向过滤后分页，统计只含生效行', async () => {
    const prod = (await callJson('GET', '/admin/v2/namespaces?envId=1')).json as NamespaceListResponse
    expect(prod).toMatchObject({ total: 1, items: [{ id: 1, envId: 1, envName: '生产', outgoingTrustCount: 0, incomingTrustCount: 1 }] })
    expect((await callJson('GET', '/admin/v2/namespaces?unassigned=true')).json).toMatchObject({ total: 0 })
    expect((await callJson('GET', '/admin/v2/namespace-trusts?namespaceId=99')).json).toMatchObject({ total: 0 })
    expect((await callJson('GET', '/admin/v2/namespace-trusts?toNamespaceId=1&status=active&pageSize=1')).json).toMatchObject({ total: 1, items: [{ fromNamespaceId: 2, toNamespaceId: 1 }] })
  })

  it('已占用排除当前环境并在分页前筛选，与其它归属参数互斥', async () => {
    setMockScenario('huge')
    const path = '/admin/v2/namespaces?occupiedByOtherThan=1'
    expect((await callJson('GET', `${path}&pageSize=1`)).json).toMatchObject({ total: 129, items: [{ id: 2, envId: 2 }] })
    expect((await callJson('GET', `${path}&envId=2`)).status).toBe(400)
    expect((await callJson('GET', `${path}&unassigned=true`)).status).toBe(400)
  })

  it('信任、生命周期和含高危键的整批下发在审批执行前不改数据，审批后可回查结果', async () => {
    const verifyApproval = async (ticket: unknown) => {
      const { approvalRequestId } = ticket as { approvalRequestId: string }
      const path = `/admin/v2/approval-requests/${approvalRequestId}`
      expect((await callJson('GET', path)).json).toMatchObject({ status: 'pending' })
      expect((await callJson('POST', `${path}/approve`, {})).status).toBe(202)
      await callJson('GET', path)
      expect((await callJson('GET', path)).json).toMatchObject({ status: 'succeeded' })
    }
    const trust = await callJson('POST', '/admin/v2/namespace-trusts', { fromNamespaceId: 1, toNamespaceId: 2, capability: 'message', note: '跨域调试' })
    const trusts = '/admin/v2/namespace-trusts?fromNamespaceId=1&status=active'
    expect((await callJson('GET', trusts)).json).toMatchObject({ total: 0 })
    await verifyApproval(trust.json)
    expect((await callJson('GET', trusts)).json).toMatchObject({ total: 1 })
    const settings = '/admin/v2/agent-settings'
    const values = { 'timing.poll-timeout-ms': '19000', 'override.command-whitelist': 'reload' }
    const push = await callJson('PUT', settings, { namespaceId: 1, values, reason: '测试整批', confirmationScope: 'prod' })
    const readSettings = async () => {
      const { items } = (await callJson('GET', `${settings}?namespaceId=1`)).json as { items: { key: string; value: string }[] }
      return Object.fromEntries(items.map((row) => [row.key, row.value]))
    }
    expect(await readSettings()).toMatchObject({ 'timing.poll-timeout-ms': '25000', 'override.command-whitelist': '' })
    await verifyApproval(push.json)
    expect(await readSettings()).toMatchObject(values)
    const archive = await callJson('POST', '/admin/v2/approval-requests', { operationKey: 'namespace.archive', reason: '停止接入', parameters: { namespaceId: 2 } })
    const archived = '/admin/v2/namespaces?lifecycleStatus=archived'
    expect((await callJson('GET', archived)).json).toMatchObject({ total: 0 })
    await verifyApproval(archive.json)
    expect((await callJson('GET', archived)).json).toMatchObject({ total: 1, items: [{ id: 2, effectiveActive: false }] })
  })

  it('整体替换检测旧版本并保留最新映射，未提供版本的旧客户端可继续写入', async () => {
    const before = (await callJson('GET', '/admin/v2/envs?id=1')).json as EnvListResponse
    const path = '/admin/v2/envs/1/namespaces'
    const expectedVersion = before.items[0].mappingVersion
    expect(expectedVersion).toBeTruthy()
    expect((await callJson('PUT', path, { namespaceIds: [] })).status).toBe(200)
    expect((await callJson('PUT', path, { namespaceIds: [1], expectedVersion })).status).toBe(409)
    expect((await callJson('GET', '/admin/v2/namespaces?unassigned=true')).json).toMatchObject({ total: 1, items: [{ id: 1 }] })
  })
})
