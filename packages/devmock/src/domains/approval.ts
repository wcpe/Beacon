// 统一审批中心 mock：全局审批请求列表、详情、批准并执行、拒绝、撤回。
// 数据只模拟统一审批读模型，不复制任何领域状态真源。

import { HttpResponse, type HttpHandler } from 'msw'
import type {
  ApprovalBatchRejectRequest,
  ApprovalBatchRejectResponse,
  ApprovalListResponse,
  ApprovalPrincipalType,
  ApprovalRequest,
  ApprovalRiskLevel,
  ApprovalSnapshotLine,
  ApprovalStatus,
  ApprovalTimelineItem,
  DemoApprovalRequestInput,
} from '@beacon/contracts'

import {
  jsonError,
  mockGet,
  mockPost,
  paginate,
  pathParam,
  queryStr,
  queryTimeMs,
  readBody,
  type MockRequestInfo,
} from '../http'
import { getClusterState } from '../data/cluster'
import { defineScenarioStore } from '../store'
import { getMockDataVolumeCount, type MockScenario } from '../scenario'
import { isoOffset, pseudoSha256 } from '../support'
import { deliveryApprovalSpecs } from './delivery-approval-bridge'
import { enqueueApprovedChangeOrder } from './delivery'
import { pushNotification } from './notification'

interface ApprovalState {
  rows: ApprovalRequest[]
  executionPolls: Record<string, number>
  demoGrantStatus: Record<string, 'active' | 'consumed'>
}

const HOUR = 3_600_000
const DAY = 24 * HOUR

function line(label: string, value: string): ApprovalSnapshotLine {
  return { label, value }
}

function event(
  type: ApprovalTimelineItem['type'],
  at: string,
  actorType: ApprovalPrincipalType | null,
  actorId: string | null,
  note: string | null = null,
): ApprovalTimelineItem {
  return { type, at, actorType, actorId, note }
}

function makeApproval(input: {
  ordinal: number
  requestId: string
  operationKey: string
  resourceType: string
  resourceId: string
  riskLevel: ApprovalRiskLevel
  status: ApprovalStatus
  requesterType: ApprovalPrincipalType
  requesterId: string
  namespaceId: number | null
  safeSummary: string
  requestReason?: string
  ageMs: number
  resultRef?: string | null
  evidenceStatus?: ApprovalRequest['evidenceStatus']
  driftStatus?: ApprovalRequest['driftStatus']
  /** 脱敏后的冻结载荷（仅详情投影输出；对齐真机字段形态，供意图卡与参数表消费） */
  frozenPayload?: Record<string, unknown>
  /** 执行前校验说明（真机在部分操作上输出） */
  preconditionSummary?: string
  /** 执行失败摘要（仅在 failed 终态有值） */
  failureSummary?: string | null
  /** 执行尝试次数 */
  attempt?: number
  /** 可覆盖到期时间；null 用于覆盖真实后端的无到期申请。 */
  expiresAt?: string | null
}): ApprovalRequest {
  const requestedAt = isoOffset(-input.ageMs)
  const updatedAt = input.status === 'pending' ? requestedAt : isoOffset(-Math.max(30 * 60_000, input.ageMs - HOUR))
  const timeline: ApprovalTimelineItem[] = [event('requested', requestedAt, input.requesterType, input.requesterId, '提交危险操作审批')]
  if (input.status !== 'pending') {
    const type = input.status === 'rejected' || input.status === 'withdrawn' || input.status === 'failed' ? input.status : input.status
    timeline.push(event(type, updatedAt, input.status === 'withdrawn' ? input.requesterType : 'human', input.status === 'withdrawn' ? input.requesterId : 'admin', decisionNote(input.status)))
  }
  return {
    id: input.ordinal,
    requestId: input.requestId,
    operationKey: input.operationKey,
    operationKind: input.operationKey,
    resourceType: input.resourceType,
    resourceId: input.resourceId,
    riskLevel: input.riskLevel,
    status: input.status,
    requestReason: input.requestReason ?? '按变更窗口执行，需统一审批留痕',
    safeSummary: input.safeSummary,
    frozenPayloadSha256: pseudoSha256(`${input.requestId}:${input.resourceId}`),
    evidenceStatus: input.evidenceStatus ?? 'available',
    driftStatus: input.driftStatus ?? 'none',
    requesterType: input.requesterType,
    requesterId: input.requesterId,
    requestedBy: input.requesterId,
    deciderType: input.status === 'pending' ? null : input.status === 'withdrawn' ? input.requesterType : 'human',
    deciderId: input.status === 'pending' ? null : input.status === 'withdrawn' ? input.requesterId : 'admin',
    approvedBy: input.status === 'succeeded' || input.status === 'executing' || input.status === 'failed' ? 'admin' : null,
    rejectReason: input.status === 'rejected' ? '风险窗口不匹配，需补充回滚计划' : null,
    decisionReason: input.status === 'pending' ? null : decisionNote(input.status),
    expiresAt: input.expiresAt !== undefined ? input.expiresAt : isoOffset(DAY - input.ageMs),
    version: 1,
    namespaceId: input.namespaceId,
    canApprove: input.status === 'pending' && input.requesterType !== 'mcp' && input.requesterType !== 'api_key' && input.requesterType !== 'system',
    canReject: input.status === 'pending' && input.requesterType !== 'mcp' && input.requesterType !== 'api_key' && input.requesterType !== 'system',
    canWithdraw: input.status === 'pending' && input.requesterId === 'admin',
    createdAt: requestedAt,
    updatedAt,
    resultRef: input.resultRef ?? null,
    // 冻结载荷：与真机详情投影同形态（已脱敏的扁平键值 + 内嵌 server 快照）
    frozenPayload: input.frozenPayload,
    preconditionSummary: input.preconditionSummary,
    failureSummary: input.failureSummary ?? null,
    attempt: input.attempt,
    frozenPayloadSummary: [
      line('目标资源', `${input.resourceType}:${input.resourceId}`),
      line('操作', input.operationKey),
      line('命名空间', input.namespaceId === null ? '全局' : String(input.namespaceId)),
      line('冻结摘要', input.safeSummary),
    ],
    currentFactsSummary: [
      line('当前状态', input.status === 'pending' ? '与冻结快照一致' : '已进入审批后状态'),
      line('漂移检查', input.driftStatus === 'detected' ? '发现资源漂移，审批被阻断' : '未发现阻断漂移'),
    ],
    currentDiff: [
      {
        label: '资源版本',
        snapshot: '冻结版本 v1',
        current: input.driftStatus === 'detected' ? '当前版本 v2' : '当前版本 v1',
        changed: input.driftStatus === 'detected',
      },
    ],
    riskSummary: `${input.riskLevel} 风险操作，需人工确认影响范围`,
    impactSummary: input.safeSummary,
    securitySummary: '敏感参数已脱敏，仅展示安全摘要与哈希',
    timeline,
  }
}

function decisionNote(status: ApprovalStatus): string {
  switch (status) {
    case 'executing':
      return '已批准，等待执行完成'
    case 'succeeded':
      return '执行已受理并完成'
    case 'failed':
      return '执行失败，保留结果引用'
    case 'rejected':
      return '风险过高，拒绝执行'
    case 'withdrawn':
      return '申请人撤回'
    case 'expired':
      return '申请已过期'
    default:
      return '等待审批'
  }
}

function buildApproval(scenario: MockScenario): ApprovalState {
  if (scenario === 'empty') {
    return { rows: [], executionPolls: {}, demoGrantStatus: {} }
  }
  const rows = [
    makeApproval({
      ordinal: 9101,
      requestId: 'apr_change_9101',
      // 对齐真机的交付审批：操作键 delivery.approve（提审），资源类型 change-order，资源号即变更单号
      operationKey: 'delivery.approve',
      resourceType: 'change-order',
      resourceId: '5002',
      riskLevel: 'high',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'ops-chen',
      namespaceId: 1,
      safeSummary: '提审变更单 #5002：经济系统配置调优',
      ageMs: 2 * HOUR,
      // 真机形态：delivery 类 payload 顶层即机器参数；pending_approval 下事实行为空的通道
      frozenPayload: { orderId: 5002, expectedStatus: 'pending_approval', snapshotHash: 'sha256:9f2c1d' },
      preconditionSummary: '变更单当前状态必须仍为待审批',
    }),
    makeApproval({
      ordinal: 9102,
      requestId: 'apr_server_9102',
      operationKey: 'server.archive',
      resourceType: 'server',
      resourceId: 'backend-37',
      riskLevel: 'critical',
      status: 'pending',
      requesterType: 'mcp',
      requesterId: 'mcp:auto-remediator',
      namespaceId: 1,
      safeSummary: '归档离线 backend-37，退出默认观测范围',
      ageMs: 30 * 60_000,
      // 真机 server.archive 形态：嵌套 server 快照自带 displayName（脱敏后仍保留展示名）
      frozenPayload: {
        archiveReason: '长期离线，退出默认观测范围',
        server: { id: 37, serverId: 'backend-37', displayName: '后端 37 号', lifecycle: 'active' },
      },
    }),
    makeApproval({
      ordinal: 9103,
      requestId: 'apr_config_9103',
      operationKey: 'config.publish',
      resourceType: 'config_version',
      resourceId: 'cfg-1842',
      riskLevel: 'medium',
      status: 'executing',
      requesterType: 'human',
      requesterId: 'admin',
      namespaceId: 1,
      safeSummary: '发布经济系统配置版本 cfg-1842',
      ageMs: 5 * HOUR,
      resultRef: '/configs?version=cfg-1842',
    }),
    makeApproval({
      ordinal: 9104,
      requestId: 'apr_namespace_9104',
      operationKey: 'namespace.restore',
      resourceType: 'namespace',
      resourceId: 'test',
      riskLevel: 'high',
      status: 'succeeded',
      requesterType: 'human',
      requesterId: 'ops-li',
      namespaceId: 2,
      safeSummary: '恢复测试命名空间只读归档状态',
      ageMs: 2 * DAY,
      resultRef: '/namespaces',
    }),
    makeApproval({
      ordinal: 9105,
      requestId: 'apr_upgrade_9105',
      operationKey: 'system.upgrade',
      resourceType: 'control_plane',
      resourceId: 'release-0.21.7',
      riskLevel: 'critical',
      status: 'failed',
      requesterType: 'api_key',
      requesterId: 'api-key:upgrade-bot',
      namespaceId: null,
      safeSummary: '控制面升级到 release-0.21.7',
      ageMs: 3 * DAY,
      resultRef: '/system/version',
      // 失败申请的失败摘要与尝试次数：详情顶部置顶、列表行红字
      failureSummary: '升级校验失败：控制面版本回滚点不可用，已自动回滚',
      attempt: 2,
    }),
    makeApproval({
      ordinal: 9106,
      requestId: 'apr_drift_9106',
      operationKey: 'server.archive',
      resourceType: 'server',
      resourceId: 'backend-drift',
      riskLevel: 'high',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'ops-drift',
      namespaceId: 1,
      safeSummary: '归档已发生资源变化的 backend-drift',
      ageMs: HOUR,
      driftStatus: 'detected',
    }),
    makeApproval({
      ordinal: 9107,
      requestId: 'apr_evidence_9107',
      operationKey: 'config.publish',
      resourceType: 'config_version',
      resourceId: 'cfg-evidence-expired',
      riskLevel: 'critical',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'ops-evidence',
      namespaceId: 2,
      safeSummary: '证据已过期的配置发布申请',
      ageMs: 2 * DAY,
      evidenceStatus: 'expired',
    }),
    makeApproval({
      ordinal: 9108,
      requestId: 'apr_withdraw_9108',
      operationKey: 'identity.enable',
      resourceType: 'agent_identity',
      resourceId: 'identity-disabled-8',
      riskLevel: 'high',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'admin',
      namespaceId: 1,
      safeSummary: '重新启用已禁用身份 identity-disabled-8',
      ageMs: 45 * 60_000,
    }),
    // 拓扑换区：唯一同时具备「payload 目标」与「快照当前归属」的操作类型，
    // 详情面板据此渲染「当前 → 审批后」归属对照（其余操作没有这组字段）。
    makeApproval({
      ordinal: 9109,
      requestId: 'apr_rezone_9109',
      operationKey: 'topology.server_rezone',
      resourceType: 'server',
      resourceId: 'game-1',
      riskLevel: 'high',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'ops-zhao',
      namespaceId: 1,
      safeSummary: '把 game-1 换区到华南大区',
      requestReason: '机房搬迁：game-1 与其依赖的代理需同区，关联申请 apr_change_9101',
      ageMs: 20 * 60_000,
      // 真机 topology.server_rezone 形态：目标在顶层，当前归属在 serverSnapshot 数组里
      frozenPayload: {
        targetId: 21,
        targetKind: 'region',
        serverIds: [1004],
        serverSnapshot: [{ id: 1004, serverId: 'game-1', namespaceId: 1, zoneId: 30, bcClusterId: 10, lobbyClusterId: null }],
      },
    }),
    // 排序回归样本：无到期时间的 pending 必须排在所有有 expiresAt 的 pending 之后。
    makeApproval({
      ordinal: 9110,
      requestId: 'apr_no_expiry_9110',
      operationKey: 'agent.command.tail_logs',
      resourceType: 'server',
      resourceId: 'backend-no-expiry',
      riskLevel: 'high',
      status: 'pending',
      requesterType: 'human',
      requesterId: 'ops-no-expiry',
      namespaceId: 1,
      safeSummary: '无到期时间的日志查看申请',
      ageMs: 10 * 60_000,
      expiresAt: null,
    }),
    // 与 9103 共享 createdAt，验证非 pending 的 ordinal/id 降序稳定打破平局。
    makeApproval({
      ordinal: 9111,
      requestId: 'apr_succeeded_tie_9111',
      operationKey: 'config.publish',
      resourceType: 'config_version',
      resourceId: 'cfg-1843',
      riskLevel: 'medium',
      status: 'succeeded',
      requesterType: 'human',
      requesterId: 'ops-tie',
      namespaceId: 1,
      safeSummary: '同一创建时间的配置发布申请',
      ageMs: 5 * HOUR,
      resultRef: '/configs?version=cfg-1843',
    }),
  ]
  if (scenario === 'huge') {
    const statuses: ApprovalStatus[] = ['pending', 'executing', 'succeeded', 'failed']
    for (let i = 0; i < 1000; i += 1) {
      rows.push(
        makeApproval({
          ordinal: 9200 + i,
          requestId: `apr_bulk_${String(i + 1).padStart(3, '0')}`,
          operationKey: i % 2 === 0 ? 'delivery.approve' : 'server.restore',
          resourceType: i % 2 === 0 ? 'change-order' : 'server',
          resourceId: i % 2 === 0 ? String(6000 + i) : `backend-${String(i + 1)}`,
          riskLevel: i % 3 === 0 ? 'critical' : 'high',
          status: statuses[i % statuses.length],
          requesterType: i % 5 === 0 ? 'mcp' : 'human',
          requesterId: i % 5 === 0 ? 'mcp:batch' : 'ops-chen',
          namespaceId: i % 4 === 0 ? 2 : 1,
          safeSummary: `批量审批演示 #${String(i + 1).padStart(3, '0')}`,
          ageMs: (i + 1) * HOUR,
        }),
      )
    }
  }
  const statuses: ApprovalStatus[] = ['pending', 'executing', 'succeeded', 'failed']
  for (let i = rows.length; i < getMockDataVolumeCount(); i += 1) {
    rows.push(
      makeApproval({
        ordinal: 20_000 + i,
        requestId: `apr_volume_${String(i + 1).padStart(4, '0')}`,
        operationKey: 'delivery.approve',
        resourceType: 'change-order',
        resourceId: String(10_000 + i),
        riskLevel: i % 3 === 0 ? 'critical' : 'high',
        status: statuses[i % statuses.length],
        requesterType: i % 5 === 0 ? 'mcp' : 'human',
        requesterId: i % 5 === 0 ? 'mcp:batch' : 'ops-chen',
        namespaceId: 1,
        safeSummary: `数据量验收审批 #${String(i + 1).padStart(4, '0')}`,
        ageMs: (i + 1) * HOUR,
      }),
    )
  }
  return { rows, executionPolls: {}, demoGrantStatus: {} }
}

const getApprovalState: () => ApprovalState = defineScenarioStore(buildApproval)

// 交付域六类申请动作（提审 / 删除 / 继续 / 批次确认 / 回滚 / 结束回滚）在建申请时把票据登记进
// bridge；本域按登记项补行，保证「票据申请号 = 审批详情可读的申请号」（真机由交付服务直接建行）。
function materializeDeliveryApprovals(state: ApprovalState): void {
  for (const spec of deliveryApprovalSpecs()) {
    if (state.rows.some((row) => row.requestId === spec.requestId)) {
      continue
    }
    state.rows.unshift(
      makeApproval({
        ordinal: 20_000 + spec.orderId,
        requestId: spec.requestId,
        operationKey: spec.operationKey,
        // 真机真值见 model.TargetTypeChangeOrder（带连字符）；写错会让审批进度卡过滤不到本单
        resourceType: 'change-order',
        resourceId: String(spec.orderId),
        riskLevel: 'high',
        status: 'pending',
        requesterType: 'human',
        requesterId: 'admin',
        namespaceId: spec.namespaceId,
        requestReason: spec.reason,
        safeSummary: spec.safeSummary,
        ageMs: 0,
      }),
    )
  }
}


function advanceExecution(row: ApprovalRequest, state: ApprovalState): void {
  if (row.status !== 'executing') {
    return
  }
  const polls = (state.executionPolls[row.requestId] ?? 0) + 1
  state.executionPolls[row.requestId] = polls
  if (polls >= 2) {
    resourceEffects.get(row)?.()
    resourceEffects.delete(row)
    touch(row, 'succeeded', '执行已受理并完成', 'human', 'admin')
    projectDemoGrant(row, state)
  }
}

function projectDemoGrant(row: ApprovalRequest, state: ApprovalState): void {
  if (row.status !== 'succeeded' || !isSensitiveDemoOperation(row.operationKey)) {
    return
  }
  state.demoGrantStatus[row.requestId] ??= 'active'
}

function isSensitiveDemoOperation(operationKey: string): boolean {
  return operationKey === 'agent.command.fs_browse' || operationKey === 'message.payload.read'
}

function getApproval(info: MockRequestInfo): ApprovalRequest | undefined {
  const requestId = pathParam(info, 'requestId') || pathParam(info, 'id')
  const state = getApprovalState()
  materializeDeliveryApprovals(state)
  const row = state.rows.find((item) => item.requestId === requestId || String(item.id) === requestId)
  if (row) {
    advanceExecution(row, state)
  }
  return row
}

function notFound(): Response {
  return jsonError(404, 'approval_not_found', '审批申请不存在')
}

function isMachineRequest(request: Request): boolean {
  const token = request.headers.get('Authorization')?.toLowerCase() ?? ''
  return token.includes('mcp') || token.includes('api-key') || token.includes('system')
}

function touch(
  row: ApprovalRequest,
  status: Exclude<ApprovalStatus, 'pending'>,
  note: string,
  actor: ApprovalPrincipalType,
  actorId: string,
): void {
  row.status = status
  row.decisionReason = note
  row.deciderType = actor
  row.deciderId = actorId
  row.approvedBy = status === 'executing' || status === 'succeeded' ? actorId : row.approvedBy
  row.rejectReason = status === 'rejected' ? note : row.rejectReason
  row.updatedAt = isoOffset(0)
  row.version += 1
  row.timeline = [...(row.timeline ?? []), event(status, row.updatedAt, actor, actorId, note)]
  emitApprovalNotification(row, status, note)
}

/**
 * 审批状态迁移联动通知（对齐真机 PR-C 产生器语义）：
 * - executing = 已批准待执行 → approval.decided（info）
 * - rejected / withdrawn / expired → approval.decided（warning）
 * - succeeded → approval.finished（info）；failed → approval.finished（critical）
 * refType/refId 对齐真机约定（approval-request + requestId），铃铛深链据此跳审批详情。
 */
function emitApprovalNotification(
  row: ApprovalRequest,
  status: Exclude<ApprovalStatus, 'pending'>,
  note: string,
): void {
  if (status === 'executing' || status === 'rejected' || status === 'withdrawn' || status === 'expired') {
    pushNotification({
      type: 'approval.decided',
      level: status === 'executing' ? 'info' : 'warning',
      summary: row.safeSummary,
      reason: note,
      refType: 'approval-request',
      refId: row.requestId,
    })
    return
  }
  // 走到这里只剩 succeeded / failed（其余四种已在上方 return），无需再判类型
  pushNotification({
    type: 'approval.finished',
    level: status === 'succeeded' ? 'info' : 'critical',
    summary: row.safeSummary,
    reason: note,
    refType: 'approval-request',
    refId: row.requestId,
  })
}

function compareApprovalRows(left: ApprovalRequest, right: ApprovalRequest): number {
  const now = Date.now()
  const leftExpires = left.status === 'pending' && left.expiresAt !== null ? Date.parse(left.expiresAt) : null
  const rightExpires = right.status === 'pending' && right.expiresAt !== null ? Date.parse(right.expiresAt) : null
  const leftHasExpiry = leftExpires !== null && !Number.isNaN(leftExpires)
  const rightHasExpiry = rightExpires !== null && !Number.isNaN(rightExpires)
  // 仅未过期 pending 进入首桶；过期 pending 与终态共同按历史创建时间排序。
  const leftBucket = left.status === 'pending' && leftHasExpiry && leftExpires > now ? 0 : left.status === 'pending' && !leftHasExpiry ? 2 : 1
  const rightBucket = right.status === 'pending' && rightHasExpiry && rightExpires > now ? 0 : right.status === 'pending' && !rightHasExpiry ? 2 : 1
  if (leftBucket !== rightBucket) return leftBucket - rightBucket
  if (leftBucket === 0 && rightBucket === 0 && leftExpires !== rightExpires) {
    const leftExpiry = leftExpires ?? Number.POSITIVE_INFINITY
    const rightExpiry = rightExpires ?? Number.POSITIVE_INFINITY
    return leftExpiry - rightExpiry
  }

  const leftCreated = Date.parse(left.createdAt ?? '')
  const rightCreated = Date.parse(right.createdAt ?? '')
  if (leftCreated !== rightCreated) return rightCreated - leftCreated
  return Number(right.id) - Number(left.id)
}

function listApprovals(request: Request): Response {
  const url = new URL(request.url)
  const state = getApprovalState()
  materializeDeliveryApprovals(state)
  const status = queryStr(url, 'status')
  const queue = queryStr(url, 'queue')
  const operationKey = queryStr(url, 'operationKey')
  const riskLevel = queryStr(url, 'riskLevel')
  const requesterType = queryStr(url, 'requesterType')
  const requesterId = queryStr(url, 'requesterId')
  const namespaceId = queryStr(url, 'namespaceId')
  const keyword = queryStr(url, 'keyword')?.toLowerCase() ?? null
  const createdFrom = queryTimeMs(url, 'createdFrom')
  const createdTo = queryTimeMs(url, 'createdTo')
  const expiresFrom = queryTimeMs(url, 'expiresFrom')
  const expiresTo = queryTimeMs(url, 'expiresTo')
  const rows = state.rows.filter((row) => {
    if (status !== null && row.status !== status) return false
    if (operationKey !== null && row.operationKey !== operationKey) return false
    if (riskLevel !== null && row.riskLevel !== riskLevel) return false
    if (requesterType !== null && row.requesterType !== requesterType) return false
    if (requesterId !== null && row.requesterId !== requesterId) return false
    if (namespaceId !== null && String(row.namespaceId ?? '') !== namespaceId) return false
    if (queue === 'mine_todo' && row.status !== 'pending') return false
    if (queue === 'mine_requested' && row.requesterId !== 'admin') return false
    if (keyword !== null && !`${row.safeSummary} ${row.operationKey} ${row.resourceId}`.toLowerCase().includes(keyword)) return false
    const createdAt = Date.parse(row.createdAt ?? '')
    const expiresAt = Date.parse(row.expiresAt ?? '')
    if (createdFrom !== null && (Number.isNaN(createdAt) || createdAt < createdFrom)) return false
    if (createdTo !== null && (Number.isNaN(createdAt) || createdAt > createdTo)) return false
    if (expiresFrom !== null && (Number.isNaN(expiresAt) || expiresAt < expiresFrom)) return false
    if (expiresTo !== null && (Number.isNaN(expiresAt) || expiresAt > expiresTo)) return false
    return true
  }).sort(compareApprovalRows)
  const { items, total } = paginate(rows, url)
  return HttpResponse.json({ items, total } satisfies ApprovalListResponse)
}

function detailApproval(info: MockRequestInfo): Response {
  const row = getApproval(info)
  return row ? HttpResponse.json(row) : notFound()
}

async function approve(info: MockRequestInfo): Promise<Response> {
  if (isMachineRequest(info.request)) {
    return jsonError(403, 'approval_machine_forbidden', '机器主体不能批准或拒绝审批')
  }
  const row = getApproval(info)
  if (!row) return notFound()
  if (row.status !== 'pending') return jsonError(409, 'approval_state_changed', '审批状态已变化')
  if (row.driftStatus === 'detected' || row.evidenceStatus !== 'available' || (row.expiresAt !== null && Date.parse(row.expiresAt) <= Date.now())) {
    return jsonError(409, 'approval_not_eligible', '审批证据不可用、已漂移或已过期')
  }
  const body = await readBody<{ decision_note?: string; decisionNote?: string }>(info.request)
  touch(row, 'executing', body.decision_note ?? body.decisionNote ?? '批准并执行', 'human', 'admin')
  enqueueApprovedChangeOrder(row.requestId)
  return HttpResponse.json(row, { status: 202 })
}

async function reject(info: MockRequestInfo): Promise<Response> {
  if (isMachineRequest(info.request)) {
    return jsonError(403, 'approval_machine_forbidden', '机器主体不能批准或拒绝审批')
  }
  const row = getApproval(info)
  if (!row) return notFound()
  if (row.status !== 'pending') return jsonError(409, 'approval_state_changed', '审批状态已变化')
  const body = await readBody<{ reason?: string; decision_note?: string; decisionNote?: string }>(info.request)
  const reason = body.reason ?? body.decision_note ?? body.decisionNote ?? ''
  if (reason.trim() === '') return jsonError(400, 'missing_reason', '拒绝审批必须填写原因')
  touch(row, 'rejected', reason, 'human', 'admin')
  return HttpResponse.json(row)
}

async function withdraw(info: MockRequestInfo): Promise<Response> {
  const row = getApproval(info)
  if (!row) return notFound()
  if (row.status !== 'pending') return jsonError(409, 'approval_state_changed', '审批状态已变化')
  const principal = info.request.headers.get('X-Principal-Id')
  if (principal !== null && principal !== row.requesterId) {
    return jsonError(403, 'approval_withdraw_forbidden', '只能撤回自己的审批申请')
  }
  const body = await readBody<{ reason?: string; decision_note?: string; decisionNote?: string }>(info.request)
  touch(row, 'withdrawn', body.reason ?? body.decision_note ?? body.decisionNote ?? '申请人撤回', row.requesterType, row.requesterId)
  return HttpResponse.json(row)
}

/** 批量拒绝单条上限：与后端 PR-A 口径一致（非空、≤50、reason 必填）。 */
const BATCH_REJECT_LIMIT = 50

/**
 * 批量拒绝：整批校验先行（数组非空 / ≤50 / reason 必填），通过后逐条继续式执行，
 * 单条失败（不存在 / 状态已变化）不阻断其余，结果矩阵逐行回传。
 */
async function batchReject(info: MockRequestInfo): Promise<Response> {
  if (isMachineRequest(info.request)) {
    return jsonError(403, 'approval_machine_forbidden', '机器主体不能批准或拒绝审批')
  }
  const body = await readBody<ApprovalBatchRejectRequest>(info.request)
  const requestIds = Array.isArray(body.requestIds) ? body.requestIds : []
  const reason = typeof body.reason === 'string' ? body.reason.trim() : ''
  if (requestIds.length === 0) {
    return jsonError(400, 'empty_request_ids', '批量拒绝必须至少包含一条申请编号')
  }
  if (requestIds.length > BATCH_REJECT_LIMIT) {
    return jsonError(400, 'too_many_request_ids', `批量拒绝单批不能超过 ${String(BATCH_REJECT_LIMIT)} 条`)
  }
  if (reason === '') {
    return jsonError(400, 'missing_reason', '批量拒绝必须填写共用原因')
  }
  const state = getApprovalState()
  materializeDeliveryApprovals(state)
  const results: ApprovalBatchRejectResponse['results'] = requestIds.map((requestId) => {
    const row = state.rows.find((item) => item.requestId === requestId || String(item.id) === requestId)
    if (!row) {
      return { requestId, ok: false, error: '审批申请不存在' }
    }
    if (row.status !== 'pending') {
      return { requestId, ok: false, error: '审批状态已变化' }
    }
    touch(row, 'rejected', reason, 'human', 'admin')
    return { requestId, ok: true }
  })
  return HttpResponse.json({ results } satisfies ApprovalBatchRejectResponse)
}

// 资源域的申请与审批中心使用同一票据；仅当审批执行完成才实际更新模拟数据。
const resourceEffects = new WeakMap<ApprovalRequest, () => void>()

export function createResourceApproval(operationKey: string, target: number | { resourceType: string; resourceId: string }, reason: string, summary: string, apply: () => void): Response {
  const state = getApprovalState()
  const ordinal = 10_000 + state.rows.length
  const requestId = `apr_resource_${String(ordinal)}`
  const namespaceId = typeof target === 'number' ? target : null
  const resource = typeof target === 'number' ? { resourceType: 'namespace', resourceId: String(target) } : target
  const row = makeApproval({ ordinal, requestId, operationKey, ...resource,
    requestReason: reason, riskLevel: 'high', status: 'pending', requesterType: 'human', requesterId: 'admin', namespaceId,
    safeSummary: summary, ageMs: 0 })
  state.rows.unshift(row)
  resourceEffects.set(row, apply)
  return HttpResponse.json({ approvalRequestId: requestId, operationKey, status: row.status }, { status: 202 })
}

// MCP 管理台的申请与历史流水均使用此处的审批读模型；只接收脱敏摘要，不接收明文凭据。
export function registerMcpApproval(
  input: Omit<Parameters<typeof makeApproval>[0], 'ordinal'>,
  apply?: () => void,
): ApprovalRequest {
  const state = getApprovalState()
  const existing = state.rows.find((row) => row.requestId === input.requestId)
  if (existing) return existing
  const row = makeApproval({ ...input, ordinal: 10_000 + state.rows.length })
  state.rows.unshift(row)
  if (apply) resourceEffects.set(row, apply)
  return row
}

async function createDemoApproval(info: MockRequestInfo): Promise<Response> {
  const body = await readBody<Omit<DemoApprovalRequestInput, 'operationKey'> & {
    operationKey: string; reason?: string; parameters?: { namespaceId?: number; confirmationCode?: string }
  }>(info.request)
  if (body.operationKey && ['namespace.archive', 'namespace.restore', 'namespace.permanent_delete'].includes(body.operationKey)) {
    const item = getClusterState().namespaces.find((row) => row.id === body.parameters?.namespaceId)
    if (!item || !body.reason?.trim()) return jsonError(400, 'invalid_param', '必须指定命名空间和原因')
    const permanent = body.operationKey === 'namespace.permanent_delete'
    const archive = body.operationKey === 'namespace.archive'
    if ((item.lifecycle ?? 'active') !== (archive ? 'active' : 'archived') || (permanent && body.parameters?.confirmationCode !== (item.code ?? item.name))) {
      return jsonError(409, 'illegal_state', '当前状态或确认标识不符合要求')
    }
    return createResourceApproval(body.operationKey, item.id, body.reason, `${body.operationKey} · ${item.name}`, () => {
      item.lifecycle = permanent ? 'tombstoned' : archive ? 'archived' : 'active'
    })
  }
  const allowed = new Set<string>(['agent.command.resync', 'agent.command.tail_logs', 'agent.command.fs_browse', 'config.sensitive_plaintext_read', 'message.payload.read'])
  const { operationKey, resourceType, resourceId, requestReason, safeSummary } = body
  if (!operationKey || !resourceType || !resourceId || !requestReason || !safeSummary || !allowed.has(operationKey) || resourceId.trim() === '' || requestReason.trim() === '' || safeSummary.trim() === '') {
    return jsonError(400, 'invalid_demo_approval', '演示审批申请参数无效')
  }
  return createApproval(operationKey, resourceType, resourceId, requestReason, safeSummary)
}

function createApproval(
  operationKey: string,
  resourceType: string,
  resourceId: string,
  requestReason: string,
  safeSummary: string,
): Response {
  const state = getApprovalState()
  const ordinal = 10_000 + state.rows.length
  const requestId = `apr_demo_${String(ordinal)}`
  const row = makeApproval({ ordinal, requestId, operationKey, resourceType, resourceId, requestReason, riskLevel: 'high', status: 'pending', requesterType: 'human', requesterId: 'admin', namespaceId: null, safeSummary, ageMs: 0 })
  state.rows.unshift(row)
  // 新申请进队列即有通知（requested，info）：铃铛与通知页实时感知
  pushNotification({
    type: 'approval.requested',
    level: 'info',
    summary: safeSummary,
    reason: requestReason,
    refType: 'approval-request',
    refId: row.requestId,
  })
  return HttpResponse.json(row, { status: 202 })
}

function consumeDemoGrant(info: MockRequestInfo): Response {
  const row = getApproval(info)
  if (!row) return notFound()
  if (row.status !== 'succeeded') {
    return jsonError(409, 'demo_grant_not_active', '审批尚未执行成功，演示授权不可消费')
  }
  if (!isSensitiveDemoOperation(row.operationKey)) {
    return jsonError(409, 'demo_grant_not_available', '该审批操作不提供敏感内容演示授权')
  }
  const state = getApprovalState()
  projectDemoGrant(row, state)
  if (state.demoGrantStatus[row.requestId] === 'consumed') {
    return jsonError(409, 'demo_grant_consumed', '演示授权已消费，请重新提交审批申请')
  }
  if (state.demoGrantStatus[row.requestId] !== 'active') {
    return jsonError(409, 'demo_grant_not_active', '演示授权尚未生成')
  }
  state.demoGrantStatus[row.requestId] = 'consumed'
  return HttpResponse.json({
    approvalRequestId: row.requestId,
    operationKey: row.operationKey,
    targetRef: `${row.resourceType}:${row.resourceId}`,
    contentVersionHash: row.frozenPayloadSha256,
    summary: '演示授权已一次性消费；Mock 不保存或展示敏感正文。',
  })
}

export const approvalHandlers: HttpHandler[] = [
  mockPost('/admin/v2/approval-requests', createDemoApproval),
  mockPost('/admin/v2/approval-requests/batch-reject', batchReject),
  mockPost('/_demo/approval-requests/:requestId/sensitive-access/consume', consumeDemoGrant),
  mockGet('/admin/v2/approval-requests', ({ request }) => listApprovals(request)),
  mockGet('/admin/v2/approvals', ({ request }) => listApprovals(request)),
  mockGet('/admin/v2/approval-requests/:requestId', detailApproval),
  mockGet('/admin/v2/approvals/:id', detailApproval),
  mockPost('/admin/v2/approval-requests/:requestId/approve', approve),
  mockPost('/admin/v2/approvals/:id/approve', approve),
  mockPost('/admin/v2/approval-requests/:requestId/reject', reject),
  mockPost('/admin/v2/approvals/:id/reject', reject),
  mockPost('/admin/v2/approval-requests/:requestId/withdraw', withdraw),
  mockPost('/admin/v2/approvals/:id/withdraw', withdraw),
]
