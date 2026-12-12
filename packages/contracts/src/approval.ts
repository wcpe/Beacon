// 统一审批中心响应契约（/admin/v2/approval-requests*）。
// 真源：docs/specs/approval-center.md 与后端 approval_handler.go；前端只消费统一审批读模型。

import type { Paged } from './common'

export type ApprovalStatus = 'pending' | 'executing' | 'succeeded' | 'failed' | 'rejected' | 'withdrawn' | 'expired'
export type ApprovalRiskLevel = 'low' | 'medium' | 'high' | 'critical'
export type ApprovalPrincipalType = 'human' | 'api_key' | 'mcp' | 'system'
export type ApprovalQueue = 'mine_todo' | 'mine_requested' | 'all'

export interface ApprovalTimelineItem {
  at: string
  type: 'requested' | 'approved' | 'rejected' | 'withdrawn' | 'executing' | 'succeeded' | 'failed' | 'expired'
  actorType: ApprovalPrincipalType | null
  actorId: string | null
  note: string | null
}

export interface ApprovalSnapshotLine {
  label: string
  value: string
}

export type ApprovalEvidenceStatus = 'available' | 'unavailable' | 'expired'
export type ApprovalDriftStatus = 'none' | 'detected'

export interface ApprovalDiffLine {
  label: string
  snapshot: string
  current: string
  changed: boolean
}

/** 成功敏感内容审批仅向原申请主体返回的一次性消费授权引用。 */
export interface SensitiveAccessGrantReference {
  grantId: string
}

export interface ApprovalRequest {
  id: number | string
  requestId: string
  operationKey: string
  operationKind: string
  resourceType: string
  resourceId: string
  riskLevel: ApprovalRiskLevel
  status: ApprovalStatus
  requestReason: string
  safeSummary: string
  frozenPayloadSha256: string
  /**
   * 脱敏后的冻结载荷（仅详情接口输出）：审批人据此看到「要做什么」的结构化参数。
   * 服务端已做集中脱敏（敏感 key 替换 + 超长截断 + 深度上限），前端只按白名单取键渲染，
   * 绝不整段透出；历史申请可能缺失该字段，所有消费点必须有回落。
   */
  frozenPayload?: Record<string, unknown>
  /** 执行前校验说明（服务端投影）；无则为空，前端按「一行小字」展示。 */
  preconditionSummary?: string
  /** 执行失败摘要；仅在 failed 终态有值，前端置顶展示（比埋时间线 note 更醒目）。 */
  failureSummary?: string | null
  /** 执行尝试次数；缺失表示服务端未投影，前端不展示 0 次的假象。 */
  attempt?: number
  evidenceStatus?: ApprovalEvidenceStatus
  driftStatus?: ApprovalDriftStatus
  frozenPayloadSummary?: ApprovalSnapshotLine[]
  currentFactsSummary?: ApprovalSnapshotLine[]
  currentDiff?: ApprovalDiffLine[]
  riskSummary?: string
  impactSummary?: string
  securitySummary?: string
  requesterType: ApprovalPrincipalType
  requesterId: string
  requestedBy?: string
  deciderType: ApprovalPrincipalType | null
  deciderId: string | null
  approvedBy?: string | null
  rejectReason: string | null
  decisionReason: string | null
  expiresAt: string | null
  version: number
  namespaceId?: number | null
  canApprove?: boolean
  canReject?: boolean
  canWithdraw?: boolean
  createdAt?: string
  updatedAt?: string
  resultRef?: string | null
  sensitiveAccessGrant?: SensitiveAccessGrantReference
  timeline?: ApprovalTimelineItem[]
}

export type ApprovalListResponse = Paged<ApprovalRequest>

/** 批量拒绝单条结果：逐条继续式执行，单条失败不阻断其余。 */
export interface ApprovalBatchRejectResultItem {
  requestId: string
  ok: boolean
  error?: string
}

/** POST /admin/v2/approval-requests/batch-reject 请求体：非空、≤50 条、reason 必填。 */
export interface ApprovalBatchRejectRequest {
  requestIds: string[]
  reason: string
}

export interface ApprovalBatchRejectResponse {
  results: ApprovalBatchRejectResultItem[]
}

/** 仅演示模式的领域入口申请载荷；生产仍由领域 adapter 规范化。 */
export interface DemoApprovalRequestInput {
  operationKey: 'agent.command.resync' | 'agent.command.tail_logs' | 'agent.command.fs_browse' | 'config.sensitive_plaintext_read' | 'message.payload.read'
  resourceType: string
  resourceId: string
  requestReason: string
  safeSummary: string
}
