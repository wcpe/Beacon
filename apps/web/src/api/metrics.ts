// 指标健康调度域数据获取（/dashboard /service-analysis）：走真实 /admin/v2/metrics*、/health*、
// /sched-decisions*（FR-146/147 已实现，形状对齐 @beacon/contracts）。读端点用于 useQuery；
// 错误按脱敏 message 抛出（ADR-0057）。

import type {
  CursorPage,
  HealthDetail,
  HealthItem,
  HealthSnapshotsResponse,
  MetricsSeriesResponse,
  MetricsSummary,
  Paged,
  SchedDecisionDetail,
  SchedDecisionItem,
  SchedDecisionSummary,
} from '@beacon/contracts'

import { buildQuery, fetchAllPagedItems, request, type ColdListResult } from './http'

export interface ObservationScopeQuery {
  envId?: number
  namespaceId?: number
}

/** 集群聚合概览（dashboard 健康 / 调度总览） */
export function fetchMetricsSummary(scope: ObservationScopeQuery = {}): Promise<MetricsSummary> {
  return request('GET', `/admin/v2/metrics/summary${buildQuery({ ...scope })}`)
}

export interface HealthListQuery {
  envId?: number
  namespaceId?: number
  zone?: string
  level?: string
  schedulable?: boolean
  keyword?: string
  page?: number
  pageSize?: number
}

/** 集群健康列表（dashboard 服务器状态墙）：逐服健康分 / 等级 / 可调度。 */
export function fetchHealthList(query: HealthListQuery = {}): Promise<Paged<HealthItem>> {
  return request('GET', `/admin/v2/health${buildQuery({ ...query })}`)
}

/** 拉齐当前筛选下的全部健康行；仅用于小规模聚合统计，调用方不得再拿首页样本冒充全量。 */
export function fetchAllHealthList(query: HealthListQuery = {}): Promise<HealthItem[]> {
  return fetchAllPagedItems(200, (page, pageSize) => fetchHealthList({ ...query, page, pageSize }))
}

export interface MetricsSeriesQuery {
  // 逗号分隔的 serverId（必填，禁止全量扫描）
  serverId: string
  // 观测范围（FR-213）：服务端先校验 serverId 是否落在范围内；跨 namespace 同名隔离仍受裸 serverId 契约限制
  envId?: number
  namespaceId?: number
  // 聚合步长（秒）
  step?: number
  // 时间窗（RFC3339），缺省服务端按最近 1h；冷查询强制必填且跨度 ≤ 冷查询上限
  from?: string
  to?: string
  // 冷查询（FR-152）：为 true 时跨热 / 冷并表聚合（无分页，响应形状不变）
  includeArchived?: boolean
}

/** 单服 / 多服指标时序（service-analysis 多指标趋势与多服对比） */
export function fetchMetricsSeries(query: MetricsSeriesQuery): Promise<MetricsSeriesResponse> {
  return request('GET', `/admin/v2/metrics/series${buildQuery({ ...query })}`)
}

/** 大批量服务器分片拉时序，避免把上千个 serverId 拼进单个 URL 超过代理 / 服务限制。 */
export async function fetchMetricsSeriesForServers(
  serverIds: readonly string[],
  query: Omit<MetricsSeriesQuery, 'serverId'>,
): Promise<MetricsSeriesResponse> {
  if (serverIds.length === 0) {
    return { stepSec: query.step ?? 60, series: [] }
  }
  const chunkSize = 50
  const chunks: string[][] = []
  for (let index = 0; index < serverIds.length; index += chunkSize) {
    chunks.push(serverIds.slice(index, index + chunkSize))
  }
  const responses = await Promise.all(
    chunks.map((chunk) => fetchMetricsSeries({ ...query, serverId: chunk.join(',') })),
  )
  return {
    stepSec: responses[0].stepSec,
    series: responses.flatMap((response) => response.series),
  }
}

/** 单服健康详情（因子分解 + 权重版本）；跨 namespace 同名 serverId 时必须携带观测范围。 */
export function fetchHealthDetail(serverId: string, scope: ObservationScopeQuery = {}): Promise<HealthDetail> {
  return request('GET', `/admin/v2/health/${encodeURIComponent(serverId)}${buildQuery({ ...scope })}`)
}

/** 调度决策概览（成功率 / 失败原因 Top / 降级占比） */
export function fetchSchedSummary(window: string, scope: ObservationScopeQuery = {}): Promise<SchedDecisionSummary> {
  return request('GET', `/admin/v2/sched-decisions/summary${buildQuery({ window, ...scope })}`)
}

export interface SchedDecisionsQuery {
  // 起止毫秒时间戳（后端必填，范围 ≤60 天；冷查询收紧到 ≤archive.cold-query-max-days）
  from: number
  to: number
  namespaceId?: number
  envId?: number
  zone?: string
  // 匹配发起方或选中目标 serverId
  serverId?: string
  // 结果过滤：success / failed
  result?: string
  // 失败原因精确过滤（服务端分页前下推；与 result=failed 叠加使用）
  reason?: string
  page?: number
  pageSize?: number
  // 冷查询（FR-152）：为 true 时跨热 / 冷并表，分页改 keyset 游标（忽略 page，用 cursor）
  includeArchived?: boolean
  // 冷查询 keyset 游标（首页空串 / 省略）
  cursor?: string
}

/**
 * 调度决策记录查询（service-analysis 调度决策下钻）：默认热库 page/pageSize 分页；
 * includeArchived=true 时走冷查询 keyset 游标并表，两种形状归一为 ColdListResult。
 */
export async function fetchSchedDecisions(query: SchedDecisionsQuery): Promise<ColdListResult<SchedDecisionItem>> {
  const { from, to, namespaceId, envId, zone, serverId, result, reason, page, pageSize, includeArchived, cursor } = query
  if (includeArchived === true) {
    const cold = await request<CursorPage<SchedDecisionItem>>(
      'GET',
      `/admin/v2/sched-decisions${buildQuery({ from, to, namespaceId, envId, zone, serverId, result, reason, pageSize, cursor, includeArchived: true })}`,
    )
    return { items: cold.items, total: null, nextCursor: cold.nextCursor }
  }
  const hot = await request<Paged<SchedDecisionItem>>(
    'GET',
    `/admin/v2/sched-decisions${buildQuery({ from, to, namespaceId, envId, zone, serverId, result, reason, page, pageSize })}`,
  )
  return { items: hot.items, total: hot.total, nextCursor: null }
}

/** 单条调度决策详情（含逐台排除原因，可解释「为什么没选某台」） */
export function fetchSchedDecisionDetail(traceId: string): Promise<SchedDecisionDetail> {
  return request('GET', `/admin/v2/sched-decisions/${traceId}`)
}

export interface HealthSnapshotsQuery {
  // 目标服务器（必填）
  serverId: string
  // 时间窗（RFC3339），缺省服务端按最近 1h；冷查询强制必填且跨度 ≤ 冷查询上限
  from?: string
  to?: string
  // 冷查询（FR-152）：为 true 时跨热 / 冷并表回放（无分页，响应形状不变）
  includeArchived?: boolean
}

/** 健康快照回放（service-analysis 健康快照下钻：分数 / 等级随时间变化） */
export function fetchHealthSnapshots(query: HealthSnapshotsQuery): Promise<HealthSnapshotsResponse> {
  return request('GET', `/admin/v2/health/snapshots${buildQuery({ ...query })}`)
}
