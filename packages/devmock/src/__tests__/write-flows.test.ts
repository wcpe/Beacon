// 写操作闭环与场景重置：UI 操作后列表状态真的变化；切换场景 / 重置后回到初始数据；
// 非法状态迁移按规格回 409。
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { resetMockData, setMockScenario } from '../index'
import { uuidFrom } from '../support'
import { callJson, resetMockWorld, server } from './msw-server'

interface IdentityItem {
  identityId: string
  serverId: string | null
  status: string
}

// 提审测试用幂等键（对齐后端 validIdempotencyKey：非空、≤64、可打印 ASCII）
const SUBMIT_KEY = 'test-idem-key-0001'

async function findIdentity(serverId: string): Promise<IdentityItem | undefined> {
  const { json } = await callJson('GET', `/admin/v2/agent-identities?keyword=${serverId}&pageSize=100`)
  const paged = json as { items: IdentityItem[] }
  return paged.items.find((item) => item.serverId === serverId)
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

describe('身份确认闭环（approve）', () => {
  it('approve 待确认身份后列表状态变化，且未分配篮出现新 server', async () => {
    const pending = await findIdentity('game-new-1')
    expect(pending?.status).toBe('pending')

    const before = (await callJson('GET', '/admin/v2/servers?assigned=false&namespaceId=1&pageSize=100')).json as {
      items: { serverId: string }[]
      total: number
    }
    expect(before.items.some((s) => s.serverId === 'game-new-1')).toBe(false)

    const approve = await callJson('POST', `/admin/v2/agent-identities/${pending?.identityId ?? ''}/approve`, {
      serverId: 'game-new-1',
    })
    expect(approve.status).toBe(200)

    const after = await findIdentity('game-new-1')
    expect(after?.status).toBe('active')

    const basket = (await callJson('GET', '/admin/v2/servers?assigned=false&namespaceId=1&pageSize=100')).json as {
      items: { serverId: string }[]
    }
    expect(basket.items.some((s) => s.serverId === 'game-new-1')).toBe(true)
  })

  it('非法迁移返回 409：对 active 身份再 approve', async () => {
    const active = await findIdentity('game-1')
    expect(active?.status).toBe('active')
    const { status, json } = await callJson('POST', `/admin/v2/agent-identities/${active?.identityId ?? ''}/approve`, {})
    expect(status).toBe(409)
    expect((json as { code: string }).code).toBe('illegal_state')
  })

  it('原因必填的写操作缺原因返回 400', async () => {
    const pending = await findIdentity('game-new-1')
    const { status, json } = await callJson('POST', `/admin/v2/agent-identities/${pending?.identityId ?? ''}/reject`, {})
    expect(status).toBe(400)
    expect((json as { code: string }).code).toBe('missing_reason')
  })

  it('占用冲突（Q3）未勾选强制解绑的 approve 被 409 拒绝', async () => {
    const { json } = await callJson('GET', '/admin/v2/agent-identities?status=pending&pageSize=100')
    const paged = json as { items: (IdentityItem & { conflictReason: string | null })[] }
    const occupied = paged.items.find((item) => item.conflictReason === 'server-id-occupied')
    expect(occupied).toBeDefined()
    const denied = await callJson('POST', `/admin/v2/agent-identities/${occupied?.identityId ?? ''}/approve`, {
      serverId: 'lobby-2',
    })
    expect(denied.status).toBe(409)
    expect((denied.json as { code: string }).code).toBe('server_id_occupied')
    const forced = await callJson('POST', `/admin/v2/agent-identities/${occupied?.identityId ?? ''}/approve`, {
      serverId: 'lobby-2',
      forceUnbindOccupier: true,
    })
    expect(forced.status).toBe(200)
    // 旧占用身份被解绑
    const old = await findIdentity('lobby-2')
    expect(old?.status).toBe('unbound')
  })
})

describe('审批申请写闭环', () => {
  it('消息 payload 旧审批路径直接返回正文与元数据', async () => {
    const messageId = uuidFrom('msg:0')
    const result = await callJson('POST', `/admin/v2/messages/${encodeURIComponent(messageId)}/payload/approval-requests`, {
      reason: '排查异常链路失败样本',
    })
    expect(result.status).toBe(200)
    if (typeof result.json !== 'object' || result.json === null) {
      throw new Error('直读响应不是 JSON 对象')
    }
    const response = result.json as Record<string, unknown>
    if (typeof response.payload !== 'string' || typeof response.sha256 !== 'string' || typeof response.size !== 'number') {
      throw new Error('直读响应缺少正文或元数据')
    }
    expect(response.sha256).toMatch(/^[a-f0-9]{64}$/)
    expect(response).not.toHaveProperty('requestId')
    expect(response).not.toHaveProperty('status')
    expect(response.size).toBe(response.payload.length)
  })

  it('消息 payload 查看拒绝纯空白原因', async () => {
    const messageId = uuidFrom('msg:0')
    const result = await callJson('POST', `/admin/v2/messages/${encodeURIComponent(messageId)}/payload`, {
      reason: ' \t\n ',
    })
    expect(result.status).toBe(400)
    expect((result.json as { code: string }).code).toBe('missing_reason')
  })

  it('批准待审批申请时按路径参数定位并记录 executing 时间线', async () => {
    const requestId = 'apr_change_9101'
    const detail = await callJson('GET', `/admin/v2/approval-requests/${requestId}`)
    expect(detail.status).toBe(200)

    const approved = await callJson('POST', `/admin/v2/approval-requests/${requestId}/approve`, {
      decisionNote: '演示批准',
    })
    expect(approved.status).toBe(202)
    expect((approved.json as { status: string }).status).toBe('executing')

    const after = await callJson('GET', `/admin/v2/approval-requests/${requestId}`)
    const timeline = (after.json as { timeline: { type: string }[] }).timeline
    expect(timeline.at(-1)?.type).toBe('executing')
  })
})

describe('身份地址覆盖闭环（FR-204）', () => {
  it('仅 active endpoint 可设置覆盖；原因必填，清除覆盖恢复自动探测', async () => {
    const identity = await findIdentity('proxy-1')
    const detail = await callJson('GET', `/admin/v2/agent-identities/${identity?.identityId ?? ''}`)
    const endpoints = (detail.json as { endpoints: { endpointKey: string }[] }).endpoints
    expect(endpoints).toHaveLength(2)

    const missing = await callJson(
      'PUT',
      `/admin/v2/agent-identities/${identity?.identityId ?? ''}/endpoints/${encodeURIComponent(endpoints[0].endpointKey)}`,
      { overrideAddress: '198.51.100.20:25577' },
    )
    expect(missing.status).toBe(400)
    expect((missing.json as { code: string }).code).toBe('missing_reason')

    const updated = await callJson(
      'PUT',
      `/admin/v2/agent-identities/${identity?.identityId ?? ''}/endpoints/${encodeURIComponent(endpoints[0].endpointKey)}`,
      { overrideAddress: '198.51.100.20:25577', reason: '公网入口地址修正' },
    )
    expect(updated.status).toBe(200)
    expect((updated.json as { effectiveAddress: string; source: string }).effectiveAddress).toBe('198.51.100.20:25577')
    expect((updated.json as { source: string }).source).toBe('override')

    const cleared = await callJson(
      'PUT',
      `/admin/v2/agent-identities/${identity?.identityId ?? ''}/endpoints/${encodeURIComponent(endpoints[0].endpointKey)}`,
      { overrideAddress: null, reason: '恢复自动探测地址' },
    )
    expect(cleared.status).toBe(200)
    expect((cleared.json as { source: string }).source).toBe('detected')

    const inactiveIdentity = await findIdentity('proxy-2')
    const inactiveDetail = await callJson('GET', `/admin/v2/agent-identities/${inactiveIdentity?.identityId ?? ''}`)
    const inactive = (inactiveDetail.json as { endpoints: { endpointKey: string; active: boolean }[] }).endpoints.find(
      (endpoint) => !endpoint.active,
    )
    const denied = await callJson(
      'PUT',
      `/admin/v2/agent-identities/${inactiveIdentity?.identityId ?? ''}/endpoints/${encodeURIComponent(inactive?.endpointKey ?? '')}`,
      { overrideAddress: '198.51.100.20:25578', reason: '不得修改失活监听' },
    )
    expect(denied.status).toBe(409)
    const inactiveClear = await callJson(
      'PUT',
      `/admin/v2/agent-identities/${inactiveIdentity?.identityId ?? ''}/endpoints/${encodeURIComponent(inactive?.endpointKey ?? '')}`,
      { overrideAddress: null, reason: '清除失活监听残留覆盖' },
    )
    expect(inactiveClear.status).toBe(200)
  })
})

describe('场景切换与重置', () => {
  it('切换场景后数据集重置：approve 的变更不残留', async () => {
    const pending = await findIdentity('game-new-1')
    await callJson('POST', `/admin/v2/agent-identities/${pending?.identityId ?? ''}/approve`, { serverId: 'game-new-1' })
    expect((await findIdentity('game-new-1'))?.status).toBe('active')

    setMockScenario('huge')
    setMockScenario('normal')
    expect((await findIdentity('game-new-1'))?.status).toBe('pending')
  })

  it('resetMockData 直接重建当前场景数据', async () => {
    const pending = await findIdentity('game-new-1')
    await callJson('POST', `/admin/v2/agent-identities/${pending?.identityId ?? ''}/approve`, { serverId: 'game-new-1' })
    resetMockData()
    expect((await findIdentity('game-new-1'))?.status).toBe('pending')
  })

  it('未分配身份必须在 approve 请求中显式提供 serverId', async () => {
    const { json } = await callJson('GET', '/admin/v2/agent-identities?status=pending&pageSize=100')
    const pending = (json as { items: IdentityItem[] }).items.find((item) => item.serverId === null)
    expect(pending).toBeDefined()

    const missing = await callJson('POST', `/admin/v2/agent-identities/${pending?.identityId ?? ''}/approve`, {})
    expect(missing.status).toBe(400)
    expect((missing.json as { code: string }).code).toBe('invalid_param')
  })
})

describe('Legacy 运维设置契约', () => {
  it('返回与服务端一致的 35 项热设置及其审批标记', async () => {
    const { status, json } = await callJson('GET', '/admin/v1/settings')
    const items = (json as { items: { key: string; dangerous: boolean }[] }).items
    const directKeys = [
      'metric.enabled', 'log.level', 'debug.lock-db-guard-enabled', 'identity.conflict-window-sec',
      'archive.batch-rows', 'archive.batch-interval-ms', 'archive.verify-sample-size', 'archive.cold-query-max-days',
    ]
    const approvalKeys = [
      'health.degraded-after-sec', 'health.ttl-sec', 'health.offline-grace-sec', 'health.scan-interval-sec',
      'metric.sample-interval-sec', 'metric.retention-hours', 'longpoll.max-hold-ms',
      'alert.webhook-url', 'alert.webhook-timeout-ms', 'alert.orphan-timeout-hours',
      'alert.health-repeat-interval-sec', 'connection.clock-skew-warn-sec',
      'update.proxy-url', 'update.channel', 'update.auto-check-enabled', 'update.check-interval-hours',
      'archive.auto-enabled', 'archive.schedule-hour-utc', 'archive.retention-days.metric-sample',
      'archive.retention-days.health-snapshot', 'archive.retention-days.sched-decision', 'archive.retention-days.conn-detail',
      'archive.retention-days.msg-trace', 'archive.retention-days.msg-payload', 'archive.retention-days.audit',
      'archive.retention-days.mcp-invocation', 'archive.retention-days.alert-event',
    ]
    expect(status).toBe(200)
    expect(items).toHaveLength(35)
    const flags = new Map(items.map((item) => [item.key, item.dangerous]))
    for (const key of directKeys) expect(flags.get(key), key).toBe(false)
    for (const key of approvalKeys) expect(flags.get(key), key).toBe(true)
    for (const key of ['alert.health-repeat-interval-sec', 'connection.clock-skew-warn-sec']) {
      expect(items.find((item) => item.key === key)).toMatchObject({
        value: '300', default: '300', valueType: 'int', dangerous: true,
      })
    }
    expect(items.find((item) => item.key === 'debug.lock-db-guard-enabled')).toMatchObject({ valueType: 'bool', default: 'false' })
    expect(items.some((item) => item.key.startsWith('database.'))).toBe(false)
  })

  it.each([
    ['alert.health-repeat-interval-sec', '0'],
    ['connection.clock-skew-warn-sec', '1'],
  ])('高影响阈值 %s 要求原因、幂等键和整数值，合法申请只返回审批票据', async (key, value) => {
    const path = `/admin/v1/settings/${key}`
    const headers = { 'Idempotency-Key': SUBMIT_KEY }
    const body = { value, reason: '调整阈值' }
    expect((await callJson('PUT', path, body)).status).toBe(400)
    expect((await callJson('PUT', path, { value, reason: ' ' }, headers)).status).toBe(400)
    expect((await callJson('PUT', path, { ...body, value: '1.5' }, headers)).status).toBe(400)
    const ticket = await callJson('PUT', path, body, headers)
    expect(ticket.status).toBe(202)
    expect(ticket.json).toMatchObject({ status: 'pending', operationKey: 'settings.update.dangerous' })
    expect((ticket.json as { approvalRequestId: string }).approvalRequestId).toMatch(/\S/)
  })
})

describe('健康权重热更', () => {
  it('非法阈值 400，合法配置产生新 rev', async () => {
    const current = (await callJson('GET', '/admin/v2/settings/health-weights')).json as {
      current: { rev: number; config: { weights: Record<string, number>; normalize: Record<string, number>; levels: { healthyMin: number; degradedMin: number } } }
    }
    const bad = await callJson('PUT', '/admin/v2/settings/health-weights', {
      ...current.current.config,
      levels: { healthyMin: 40, degradedMin: 50 },
    })
    expect(bad.status).toBe(400)

    const good = await callJson('PUT', '/admin/v2/settings/health-weights', current.current.config)
    expect(good.status).toBe(200)
    expect((good.json as { current: { rev: number } }).current.rev).toBe(current.current.rev + 1)
  })
})

describe('env 展示维度写闭环（FR-178）', () => {
  interface EnvItemShape {
    id: number
    name: string
    description: string
    namespaceCount: number
  }

  async function listEnvs(): Promise<EnvItemShape[]> {
    const { json } = await callJson('GET', '/admin/v2/envs?pageSize=100')
    return (json as { items: EnvItemShape[] }).items
  }

  it('建 env → 抢占已占用 namespace 409 指明冲突方 → 删占用 env 释放后可映射', async () => {
    // 常规态已有「生产」映射 prod(ns=1)、「测试」映射 test(ns=2)
    const created = await callJson('POST', '/admin/v2/envs', { name: '预发布', description: '演示新增' })
    expect(created.status).toBe(201)
    const envId = (created.json as EnvItemShape).id
    expect((await listEnvs()).some((e) => e.name === '预发布')).toBe(true)

    // 抢占 prod(ns=1)（已属「生产」）→ 409 且 message 指明冲突方
    const conflict = await callJson('PUT', `/admin/v2/envs/${String(envId)}/namespaces`, { namespaceIds: [1] })
    expect(conflict.status).toBe(409)
    const body = conflict.json as { code: string; message: string }
    expect(body.code).toBe('ENV_NAMESPACE_CONFLICT')
    expect(body.message).toContain('生产')

    // 删「生产」env → 释放 ns=1，之后可映射
    const prod = (await listEnvs()).find((e) => e.name === '生产')
    expect((await callJson('DELETE', `/admin/v2/envs/${String(prod?.id ?? 0)}`)).status).toBe(204)
    const remap = await callJson('PUT', `/admin/v2/envs/${String(envId)}/namespaces`, { namespaceIds: [1] })
    expect(remap.status).toBe(200)
    expect((remap.json as EnvItemShape).namespaceCount).toBe(1)
  })

  it('同名 env 冲突 409；PATCH 局部改描述生效', async () => {
    const dup = await callJson('POST', '/admin/v2/envs', { name: '生产' })
    expect(dup.status).toBe(409)
    expect((dup.json as { code: string }).code).toBe('ENV_CONFLICT')

    const test = (await listEnvs()).find((e) => e.name === '测试')
    const patched = await callJson('PATCH', `/admin/v2/envs/${String(test?.id ?? 0)}`, { description: '改后描述' })
    expect(patched.status).toBe(200)
    expect((patched.json as { description: string }).description).toBe('改后描述')
    expect((patched.json as { name: string }).name).toBe('测试')
  })

  it('整体替换语义：去重 + 幂等', async () => {
    // 先删「生产」释放 ns=1，再把「测试」整体替换到 [1,1,2]（去重成 [1,2]）
    const prod = (await listEnvs()).find((e) => e.name === '生产')
    await callJson('DELETE', `/admin/v2/envs/${String(prod?.id ?? 0)}`)
    const test = (await listEnvs()).find((e) => e.name === '测试')
    const envId = test?.id ?? 0
    const replaced = await callJson('PUT', `/admin/v2/envs/${String(envId)}/namespaces`, { namespaceIds: [1, 1, 2] })
    expect(replaced.status).toBe(200)
    expect((replaced.json as EnvItemShape).namespaceCount).toBe(2)
    const again = await callJson('PUT', `/admin/v2/envs/${String(envId)}/namespaces`, { namespaceIds: [1, 2] })
    expect((again.json as EnvItemShape).namespaceCount).toBe(2)
  })

  it('待映射 namespace 不存在返回 400', async () => {
    const test = (await listEnvs()).find((e) => e.name === '测试')
    const bad = await callJson('PUT', `/admin/v2/envs/${String(test?.id ?? 0)}/namespaces`, { namespaceIds: [9999] })
    expect(bad.status).toBe(400)
    expect((bad.json as { code: string }).code).toBe('ENV_NAMESPACE_NOT_FOUND')
  })

  it('双名称创建、检索与仅展示名更新保持稳定 code', async () => {
    const created = await callJson('POST', '/admin/v2/envs', { code: 'preprod', displayName: '预发布环境' })
    expect(created.status).toBe(201)
    const item = created.json as EnvItemShape & { code: string; displayName: string }
    expect(item).toMatchObject({ name: 'preprod', code: 'preprod', displayName: '预发布环境' })
    expect((await callJson('GET', '/admin/v2/envs?keyword=预发布环境')).json).toMatchObject({ total: 1 })
    expect((await callJson('GET', '/admin/v2/envs?keyword=preprod')).json).toMatchObject({ total: 1 })
    const renamed = await callJson('PATCH', `/admin/v2/envs/${String(item.id)}`, { displayName: '预发布新名' })
    expect(renamed.json).toMatchObject({ code: 'preprod', displayName: '预发布新名' })
    const immutable = await callJson('PATCH', `/admin/v2/envs/${String(item.id)}`, { name: 'changed' })
    expect((immutable.json as { code: string }).code).toBe('IMMUTABLE_IDENTIFIER')
    const ambiguous = await callJson('POST', '/admin/v2/envs', { name: 'old', code: 'new' })
    expect((ambiguous.json as { code: string }).code).toBe('AMBIGUOUS_IDENTIFIER')
  })

  it('namespace 双名称创建、检索与仅展示名更新保持稳定 code', async () => {
    const created = await callJson('POST', '/admin/v2/namespaces', { code: 'preprod-ns', displayName: '预发布命名空间' })
    expect(created.status).toBe(201)
    const item = created.json as { id: number; code: string; displayName: string }
    expect(item).toMatchObject({ code: 'preprod-ns', displayName: '预发布命名空间' })
    expect((await callJson('GET', '/admin/v2/namespaces?keyword=预发布命名空间')).json).toMatchObject({ total: 1 })
    expect((await callJson('GET', '/admin/v2/namespaces?keyword=preprod-ns')).json).toMatchObject({ total: 1 })
    const renamed = await callJson('PATCH', `/admin/v2/namespaces/${String(item.id)}`, { displayName: '预发布新名' })
    expect(renamed.json).toMatchObject({ code: 'preprod-ns', displayName: '预发布新名' })
    const immutable = await callJson('PATCH', `/admin/v2/namespaces/${String(item.id)}`, { code: 'changed' })
    expect((immutable.json as { code: string }).code).toBe('IMMUTABLE_IDENTIFIER')
  })
})
