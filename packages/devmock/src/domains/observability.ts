// 可观测域 mock：审计（/audits）、命令观测（/commands）、告警事件（/alert-events）三页数据源。
// 契约形状与查询参数逐项对齐真后端 /admin/v1 handler
//（apps/server/internal/handler/{command_observe,audit,alert_event}_handler.go 为权威）：
// 分页参数 page/size、响应 total+items（与 v2 的 page/pageSize 不同——已在汇报列明）。

import { HttpResponse, type HttpHandler } from 'msw'
import type {
  AlertEventItem,
  AuditAnalytics,
  AuditItem,
  CommandAnalytics,
  CommandItem,
} from '@beacon/contracts'
import {
  coldRangeError,
  coldRequested,
  cursorPaginate,
  jsonError,
  mockGet,
  mockPost,
  paginate,
  pathParam,
  queryStr,
  queryTimeMs,
  readBody,
} from '../http'
import { getClusterState } from '../data/cluster'
import type { MockScenario } from '../scenario'
import { defineScenarioStore } from '../store'
import { scopedNamespaceCodes } from './observation-scope'
import { BASE_MS, createRng, pickOne } from '../support'

interface ObservabilityState {
  audits: AuditItem[]
  commands: CommandItem[]
  alertEvents: AlertEventItem[]
}

// 审计种子动作：仅用于生成 mock 审计行的「动作 + 目标类型」配对，是后端真实枚举的一个小子集，
// 不是筛选候选清单。审计页动作筛选的真源是 apps/server/internal/model/enums.go 的 model.Action*，
// 由 scripts/gen-audit-actions.mjs 生成到 apps/web/src/pages/audits/audit-actions.generated.ts，
// 并受 test/observability/audit-actions-source.test.ts 守护（issue #152）。
// 需要新的 mock 组合时在此追加即可，不必与生成物对齐——mock 只需覆盖有代表性的目标类型。
const AUDIT_ACTIONS: { action: string; targetType: string }[] = [
  { action: 'identity.approved', targetType: 'agent-identity' },
  { action: 'identity.rejected', targetType: 'agent-identity' },
  { action: 'identity.registered', targetType: 'agent-identity' },
  { action: 'zone.rezone.initiated', targetType: 'server' },
  { action: 'instance.offline', targetType: 'server' },
  { action: 'instance.online', targetType: 'server' },
  { action: 'cross_namespace.schedule', targetType: 'namespace-trust' },
  { action: 'message.payload.view', targetType: 'message' },
  { action: 'settings.update', targetType: 'setting' },
  { action: 'namespace_trust.grant', targetType: 'namespace-trust' },
  { action: 'namespace_trust.revoke', targetType: 'namespace-trust' },
  { action: 'namespace.archive', targetType: 'namespace' },
  { action: 'namespace.restore', targetType: 'namespace' },
  { action: 'scheduling.drain', targetType: 'server' },
  { action: 'instance.tail-logs', targetType: 'server' },
]

const COMMAND_TYPES = ['tail-logs', 'bc-directory-resync', 'fs-browse'] as const
const COMMAND_STATUSES = ['pending', 'fetched', 'done', 'done', 'done', 'done', 'failed', 'expired'] as const
const OPERATORS = ['admin', 'ops-chen', 'ops-wang', 'system'] as const
const MINUTE = 60_000

function buildObservability(scenario: MockScenario): ObservabilityState {
  if (scenario === 'empty') {
    return { audits: [], commands: [], alertEvents: [] }
  }
  const cluster = getClusterState()
  const servers = cluster.servers
  if (servers.length === 0) {
    return { audits: [], commands: [], alertEvents: [] }
  }
  const rng = createRng(445566)
  const auditCount = scenario === 'huge' ? 5000 : 60
  const commandCount = scenario === 'huge' ? 3000 : 40
  const alertCount = scenario === 'huge' ? 1200 : 18

  const audits: AuditItem[] = []
  for (let i = 0; i < auditCount; i++) {
    const seed = AUDIT_ACTIONS[i % AUDIT_ACTIONS.length]
    const server = pickOne(rng, servers)
    const ok = rng() >= 0.06
    audits.push({
      id: auditCount - i,
      namespace: server.namespaceId === 1 ? 'prod' : 'test',
      operator: pickOne(rng, OPERATORS),
      action: seed.action,
      targetType: seed.targetType,
      targetRef: server.serverId,
      detail: ok ? `对 ${server.serverId} 执行 ${seed.action}（原因：例行运维）` : `对 ${server.serverId} 执行 ${seed.action} 失败：状态不允许`,
      result: ok ? 'ok' : 'fail',
      clientIp: `10.30.9.${String(1 + Math.floor(rng() * 200))}`,
      createdAt: new Date(BASE_MS - i * 7 * MINUTE).toISOString(),
    })
  }

  const commands: CommandItem[] = []
  for (let i = 0; i < commandCount; i++) {
    const server = pickOne(rng, servers)
    const status = COMMAND_STATUSES[i % COMMAND_STATUSES.length]
    const createdMs = BASE_MS - i * 11 * MINUTE
    commands.push({
      commandId: commandCount - i,
      namespace: server.namespaceId === 1 ? 'prod' : 'test',
      serverId: server.serverId,
      type: COMMAND_TYPES[i % COMMAND_TYPES.length],
      status,
      resultDetail: status === 'done' ? '执行成功' : status === 'failed' ? '执行失败：agent 回执超时' : status === 'expired' ? '命令过期未取走' : '',
      operator: pickOne(rng, OPERATORS),
      createdAt: new Date(createdMs).toISOString(),
      updatedAt: new Date(createdMs + 30_000).toISOString(),
      ageSeconds: Math.max(0, Math.floor((BASE_MS - createdMs) / 1000)),
    })
  }

  const alertEvents: AlertEventItem[] = []
  for (let i = 0; i < alertCount; i++) {
    const server = pickOne(rng, servers)
    const critical = rng() < 0.2
    // 前几条保持 open（待处理），便于展示未处理告警与写闭环入口
    const resolved = i >= 4 && rng() < 0.35
    alertEvents.push({
      id: alertCount - i,
      type: 'health-transition',
      level: critical ? 'critical' : 'warning',
      serverId: server.serverId,
      namespace: server.namespaceId === 1 ? 'prod' : 'test',
      message: critical ? `${server.serverId} 状态 lost → offline` : `${server.serverId} 状态 online → degraded`,
      detail: `${String(35 + Math.floor(rng() * 60))}s 未心跳 > ttl 30s`,
      createdAt: new Date(BASE_MS - i * 40 * MINUTE).toISOString(),
      status: resolved ? 'resolved' : 'open',
      handledBy: resolved ? 'ops-chen' : null,
      handledAt: resolved ? new Date(BASE_MS - i * 40 * MINUTE + 5 * MINUTE).toISOString() : null,
      handleNote: resolved ? '已重启 agent 恢复心跳' : null,
      // FR-232：部分行演示收敛计数与「最后触发」时刻
      occurrenceCount: i % 5 === 0 ? 3 : 1,
      lastAt: new Date(BASE_MS - i * 40 * MINUTE + 2 * MINUTE).toISOString(),
    })
  }

  return { audits, commands, alertEvents }
}

const getObservabilityState: () => ObservabilityState = defineScenarioStore(buildObservability)

function inWindow(createdAt: string, fromMs: number | null, toMs: number | null): boolean {
  const ts = Date.parse(createdAt)
  if (fromMs !== null && ts < fromMs) {
    return false
  }
  if (toMs !== null && ts > toMs) {
    return false
  }
  return true
}

function dayOf(createdAt: string): string {
  return createdAt.slice(0, 10)
}

export const observabilityHandlers: HttpHandler[] = [
  // 审计导出（CSV / JSON 全量，Legacy 形状）
  mockGet('/admin/v1/audits/export', ({ request }) => {
    const url = new URL(request.url)
    const format = queryStr(url, 'format') ?? 'csv'
    if (format !== 'csv' && format !== 'json') {
      return jsonError(400, 'INVALID_PARAM', 'format 仅支持 csv / json')
    }
    const rows = getObservabilityState().audits
    if (format === 'json') {
      return HttpResponse.json(rows)
    }
    const header = 'id,namespace,operator,action,targetType,targetRef,detail,result,clientIp,createdAt'
    const lines = rows.map((r) =>
      [r.id, r.namespace, r.operator, r.action, r.targetType, r.targetRef, JSON.stringify(r.detail), r.result, r.clientIp, r.createdAt].join(','),
    )
    return new HttpResponse([header, ...lines].join('\n'), {
      headers: {
        'Content-Type': 'text/csv',
        'Content-Disposition': 'attachment; filename="audits-mock.csv"',
      },
    })
  }),

  // 审计活动聚合
  mockGet('/admin/v1/audits/analytics', ({ request }) => {
    const url = new URL(request.url)
    const toMs = queryTimeMs(url, 'to') ?? BASE_MS
    const fromMs = queryTimeMs(url, 'from') ?? toMs - 30 * 86_400_000
    const rows = getObservabilityState().audits.filter((r) => inWindow(r.createdAt, fromMs, toMs))
    const byAction = new Map<string, number>()
    const byDay = new Map<string, number>()
    for (const row of rows) {
      byAction.set(row.action, (byAction.get(row.action) ?? 0) + 1)
      byDay.set(dayOf(row.createdAt), (byDay.get(dayOf(row.createdAt)) ?? 0) + 1)
    }
    const analytics: AuditAnalytics = {
      from: new Date(fromMs).toISOString(),
      to: new Date(toMs).toISOString(),
      total: rows.length,
      okCount: rows.filter((r) => r.result === 'ok').length,
      failCount: rows.filter((r) => r.result === 'fail').length,
      byAction: [...byAction.entries()].map(([action, count]) => ({ action, count })).sort((a, b) => b.count - a.count),
      byDay: [...byDay.entries()].map(([date, count]) => ({ date, count })).sort((a, b) => (a.date < b.date ? -1 : 1)),
    }
    return HttpResponse.json(analytics)
  }),

  // 分页审计（Legacy page/size 参数；includeArchived=true 冷查询改游标分页，FR-152）
  mockGet('/admin/v1/audits', ({ request }) => {
    const url = new URL(request.url)
    const cold = coldRequested(url)
    if (cold) {
      const rangeError = coldRangeError(queryTimeMs(url, 'from'), queryTimeMs(url, 'to'))
      if (rangeError !== null) {
        return rangeError
      }
    }
    const namespace = queryStr(url, 'namespace')
    const operator = queryStr(url, 'operator')
    const action = queryStr(url, 'action')
    const targetType = queryStr(url, 'targetType')
    const targetRef = queryStr(url, 'targetRef')
    const detailKeyword = queryStr(url, 'detailKeyword')
    const result = queryStr(url, 'result')
    const fromMs = queryTimeMs(url, 'from')
    const toMs = queryTimeMs(url, 'to')
    const rows = getObservabilityState().audits.filter((row) => {
      if (namespace !== null && row.namespace !== namespace) {
        return false
      }
      if (operator !== null && row.operator !== operator) {
        return false
      }
      if (action !== null && row.action !== action) {
        return false
      }
      if (targetType !== null && row.targetType !== targetType) {
        return false
      }
      // 与真后端一致：targetRef 子串匹配（lobby-1 可命中 realhost/lobby-1）
      if (targetRef !== null && !row.targetRef.includes(targetRef)) {
        return false
      }
      if (detailKeyword !== null && !row.detail.includes(detailKeyword)) {
        return false
      }
      // 结果过滤：只认 ok / fail 精确匹配；'all' 与缺省等价于不过滤
      if ((result === 'ok' || result === 'fail') && row.result !== result) {
        return false
      }
      return inWindow(row.createdAt, fromMs, toMs)
    })
    if (cold) {
      const { items, nextCursor } = cursorPaginate(rows, url, { sizeParam: 'size' })
      return HttpResponse.json({ items, nextCursor, includeArchived: true })
    }
    const { items, total } = paginate(rows, url, { sizeParam: 'size' })
    return HttpResponse.json({ items, total })
  }),

  // 命令活动聚合
  mockGet('/admin/v1/commands/analytics', ({ request }) => {
    const url = new URL(request.url)
    const toMs = queryTimeMs(url, 'to') ?? BASE_MS
    const fromMs = queryTimeMs(url, 'from') ?? toMs - 30 * 86_400_000
    const rows = getObservabilityState().commands.filter((r) => inWindow(r.createdAt, fromMs, toMs))
    const byStatus = new Map<string, number>()
    const byType = new Map<string, number>()
    const byServer = new Map<string, number>()
    const byDay = new Map<string, { issued: number; done: number; failed: number }>()
    for (const row of rows) {
      byStatus.set(row.status, (byStatus.get(row.status) ?? 0) + 1)
      byType.set(row.type, (byType.get(row.type) ?? 0) + 1)
      byServer.set(row.serverId, (byServer.get(row.serverId) ?? 0) + 1)
      const day = dayOf(row.createdAt)
      const entry = byDay.get(day) ?? { issued: 0, done: 0, failed: 0 }
      entry.issued += 1
      if (row.status === 'done') {
        entry.done += 1
      }
      if (row.status === 'failed' || row.status === 'expired') {
        entry.failed += 1
      }
      byDay.set(day, entry)
    }
    const analytics: CommandAnalytics = {
      from: new Date(fromMs).toISOString(),
      to: new Date(toMs).toISOString(),
      total: rows.length,
      byStatus: [...byStatus.entries()].map(([status, count]) => ({ status, count })).sort((a, b) => b.count - a.count),
      byType: [...byType.entries()].map(([type, count]) => ({ type, count })).sort((a, b) => b.count - a.count),
      byServer: [...byServer.entries()]
        .map(([serverId, count]) => ({ serverId, count }))
        .sort((a, b) => b.count - a.count)
        .slice(0, 10),
      byDay: [...byDay.entries()].map(([date, entry]) => ({ date, ...entry })).sort((a, b) => (a.date < b.date ? -1 : 1)),
    }
    return HttpResponse.json(analytics)
  }),

  // 分页命令元数据（实时队列复用：status=pending / fetched）
  mockGet('/admin/v1/commands', ({ request }) => {
    const url = new URL(request.url)
    const namespace = queryStr(url, 'namespace')
    const serverId = queryStr(url, 'serverId')
    const type = queryStr(url, 'type')
    const status = queryStr(url, 'status')
    const fromMs = queryTimeMs(url, 'from')
    const toMs = queryTimeMs(url, 'to')
    const rows = getObservabilityState().commands.filter((row) => {
      if (namespace !== null && row.namespace !== namespace) {
        return false
      }
      if (serverId !== null && row.serverId !== serverId) {
        return false
      }
      if (type !== null && row.type !== type) {
        return false
      }
      if (status !== null && row.status !== status) {
        return false
      }
      return inWindow(row.createdAt, fromMs, toMs)
    })
    const { items, total } = paginate(rows, url, { sizeParam: 'size' })
    return HttpResponse.json({ items, total })
  }),

  // 告警事件分页列表（持久化告警历史）
  mockGet('/admin/v1/alert-events', ({ request }) => {
    const url = new URL(request.url)
    const type = queryStr(url, 'type')
    const level = queryStr(url, 'level')
    const namespace = queryStr(url, 'namespace')
    const status = queryStr(url, 'status')
    const serverId = queryStr(url, 'serverId')
    const scopedCodes = scopedNamespaceCodes(url)
    const fromMs = queryTimeMs(url, 'from')
    const toMs = queryTimeMs(url, 'to')
    const rows = getObservabilityState().alertEvents.filter((row) => {
      if (type !== null && row.type !== type) {
        return false
      }
      if (level !== null && row.level !== level) {
        return false
      }
      if (namespace !== null && row.namespace !== namespace) {
        return false
      }
      if (status !== null && row.status !== status) {
        return false
      }
      if (serverId !== null && row.serverId !== serverId) {
        return false
      }
      if (scopedCodes !== null && !scopedCodes.has(row.namespace)) {
        return false
      }
      return inWindow(row.createdAt, fromMs, toMs)
    })
    const { items, total } = paginate(rows, url, { sizeParam: 'size' })
    return HttpResponse.json({ items, total })
  }),

  // 告警按筛选批量处理（FR-229）：对当前筛选命中的全部 open 条目一条 UPDATE 语义，返回命中数。
  // 注意与下方 `:id/handle`（5 段）不同路径长度（4 段），不会误匹配。
  mockPost('/admin/v1/alert-events/handle', async (info) => {
    const body = await readBody<{ filter?: { type?: string; level?: string; namespace?: string; serverId?: string }; status?: string; note?: string }>(info.request)
    const status = body.status
    if (status !== 'acknowledged' && status !== 'resolved') {
      return jsonError(400, 'INVALID_PARAM', 'status 仅支持 acknowledged / resolved')
    }
    const filter = body.filter ?? {}
    const scopedCodes = scopedNamespaceCodes(new URL(info.request.url))
    const note = body.note?.trim() ?? ''
    let affected = 0
    for (const row of getObservabilityState().alertEvents) {
      if (row.status !== 'open') {
        continue
      }
      if (filter.type !== undefined && row.type !== filter.type) {
        continue
      }
      if (filter.level !== undefined && row.level !== filter.level) {
        continue
      }
      if (filter.namespace !== undefined && row.namespace !== filter.namespace) {
        continue
      }
      if (filter.serverId !== undefined && row.serverId !== filter.serverId) {
        continue
      }
      if (scopedCodes !== null && !scopedCodes.has(row.namespace)) {
        continue
      }
      row.status = status
      row.handledBy = 'admin'
      row.handledAt = new Date(BASE_MS).toISOString()
      row.handleNote = note === '' ? null : note
      affected += 1
    }
    return HttpResponse.json({ affected })
  }),

  // 告警人工分级覆盖（FR-231）：改 level + 记录覆盖人 / 时刻。
  mockPost('/admin/v1/alert-events/:id/level', async (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const row = getObservabilityState().alertEvents.find((r) => r.id === id)
    if (!row) {
      return jsonError(404, 'NOT_FOUND', '告警事件不存在')
    }
    const body = await readBody<{ level?: string }>(info.request)
    const level = body.level
    if (level !== 'info' && level !== 'warning' && level !== 'critical') {
      return jsonError(400, 'INVALID_PARAM', 'level 仅支持 info / warning / critical')
    }
    row.level = level
    row.severityOverride = level
    row.overriddenBy = 'admin'
    row.overriddenAt = new Date(BASE_MS).toISOString()
    return HttpResponse.json(row)
  }),

  // 告警详情聚合（FR-230）：该服近期状态 + 该服告警时间线（24h / 上限 20）。
  mockGet('/admin/v1/alert-events/:id/context', (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const state = getObservabilityState()
    const row = state.alertEvents.find((r) => r.id === id)
    if (!row) {
      return jsonError(404, 'NOT_FOUND', '告警事件不存在')
    }
    const sinceMs = BASE_MS - 24 * 3_600_000
    const timeline = state.alertEvents
      .filter((r) => (row.serverId === '' ? r.namespace === row.namespace : r.serverId === row.serverId))
      .filter((r) => Date.parse(r.createdAt) >= sinceMs)
      .sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))
      .slice(0, 20)
    // mock 无健康真源接线：按该服最新告警级别合成一个可辨识状态；无 serverId 时 server 为 null。
    const latest = timeline[0]
    const server =
      row.serverId === ''
        ? null
        : {
            serverId: row.serverId,
            online: latest.level !== 'critical',
            level: latest.level === 'critical' ? 'unhealthy' : latest.level === 'warning' ? 'degraded' : 'healthy',
            score: latest.level === 'critical' ? 40 : latest.level === 'warning' ? 65 : 95,
            schedulable: latest.level !== 'critical',
            reasons: [],
            sampledAtMs: BASE_MS,
          }
    return HttpResponse.json({ server, timeline, timelineLimit: 20, timelineWindowHours: 24 })
  }),

  // 处理告警事件（确认 / 处理写闭环）：更新状态 + 处理人 / 时间 / 备注，返回更新后的行。
  // 对齐真后端行为（alert_event_handler.go Handle）：备注非必填（必填约束在前端面板），空备注落 null。
  mockPost('/admin/v1/alert-events/:id/handle', async (info) => {
    const id = Number.parseInt(pathParam(info, 'id'), 10)
    const row = getObservabilityState().alertEvents.find((r) => r.id === id)
    if (!row) {
      return jsonError(404, 'NOT_FOUND', '告警事件不存在')
    }
    const body = await readBody<{ status?: string; note?: string }>(info.request)
    const status = body.status
    if (status !== 'acknowledged' && status !== 'resolved') {
      return jsonError(400, 'INVALID_PARAM', 'status 仅支持 acknowledged / resolved')
    }
    const note = body.note?.trim() ?? ''
    row.status = status
    row.handledBy = 'admin'
    row.handledAt = new Date(BASE_MS).toISOString()
    row.handleNote = note === '' ? null : note
    return HttpResponse.json(row)
  }),
]
