// 审批域共用的「机器值 → 人类文案」纯函数层。
//
// 为什么单独成文件：列表行（pages/approvals.tsx）与详情面板（detail-panel.tsx）
// 必须用同一套口径翻译状态 / 风险 / 主体 / 摘要，否则同一个申请在两处显示不同文案；
// 而页面反过来 import 组件会形成环依赖，故把这些无状态函数抽到独立模块。
import type { TFunction } from 'i18next'

import type { ApprovalRequest, ApprovalStatus } from '@beacon/contracts'

import { buildListSummary } from './intent-card'
import { aggregatedDriftCount } from './evidence'
import type { ApprovalNameResolver } from './name-resolution'

// 状态 / 风险 / 主体一律「值 → i18n key」翻译；未知值回退原串，避免把 key 渲进界面。
export function statusLabel(t: TFunction, status: ApprovalStatus): string {
  return t(`delivery.approvals.status.${status}`, { defaultValue: status })
}

// 时间线条目类型：requested / approved 有专属文案，其余条目类型本身就是申请状态。
export function timelineTypeLabel(t: TFunction, type: string): string {
  if (type === 'requested' || type === 'approved') {
    return t(`delivery.approvals.timeline.${type}`, { defaultValue: type })
  }
  return statusLabel(t, type as ApprovalStatus)
}

export function riskLabel(t: TFunction, risk: ApprovalRequest['riskLevel']): string {
  return t(`delivery.approvals.risk.${risk}`, { defaultValue: risk })
}

// 风险徽标：语序由两侧译文决定（中文「高风险」/ 英文「High risk」）
export function riskBadgeLabel(t: TFunction, risk: ApprovalRequest['riskLevel']): string {
  return t('delivery.approvals.riskBadge', { risk: riskLabel(t, risk) })
}

export function principalLabel(t: TFunction, type: ApprovalRequest['requesterType']): string {
  return t(`delivery.approvals.principal.${type}`, { defaultValue: type })
}

/**
 * 操作名：把服务端 authz `Operation.Kind` 翻成人类可读文案。
 *
 * ## 为什么不能直接显示 safeSummary
 *
 * `safe_summary` / `impact_summary` 是**提审时刻写库的纯文本**，服务端只做
 * `kind + " " + resource + "/" + resourceId` 拼接（见 approval_service.go 的
 * safeSummary），不含任何文案。历史申请已经落库、改不回去，所以未翻译时
 * 界面上就会出现 `identity.allow_reapply agent-identity/7d16b419-...`。
 *
 * ## 为什么按 operationKind 而不是 safeSummary 前缀匹配
 *
 * 后端同时投影了 `operationKind` / `resourceType` / `resourceId` 三个结构化字段，
 * 直接按键查表即可；拿文本前缀去猜会在资源名含空格时误判。
 * 键未收录时回落到服务端原文（而不是报错），保证新操作上线后界面不空白。
 */
export function operationLabel(t: TFunction, operationKind: string): string | null {
  if (!operationKind) return null
  const key = `delivery.approvals.operations.${operationKind}`
  const label = t(key, { defaultValue: '' })
  return label === '' ? null : label
}

/**
 * 摘要展示：只在服务端走「回落」时替换成翻译文案，其余情况原样展示。
 *
 * ## 为什么不能无条件替换
 *
 * `safe_summary` 有两种来源：业务侧写入的人类可读摘要（如「提审变更单 #5002：
 * 经济系统配置调优」），以及后端在没给摘要时的回落 —— `kind + " " + resource/id`
 * （approval_service.go 的 safeSummary）。前者信息量更大，绝不能丢；后者才是
 * 该翻译成人类语言的原始 key。
 *
 * ## 回落的识别口径
 *
 * 按后端同一规则重建回落串再比对：`<kind> <resourceType>/<resourceId>`，
 * 资源为空时只有 `<kind>`。相等即说明服务端当年就是拼出来的，不是人写的。
 * 不用「是否包含 kind」判断：人类摘要完全可能合法地提到 `identity.allow_reapply`。
 */
export function isKindFallback(row: ApprovalRequest): boolean {
  if (!row.operationKind) return false
  const resource =
    row.resourceType === '' && row.resourceId === ''
      ? ''
      : `${row.resourceType}/${row.resourceId}`
  const fallback = resource === '' ? row.operationKind : `${row.operationKind} ${resource}`
  return row.safeSummary === fallback
}

export function summaryLabel(t: TFunction, row: ApprovalRequest, resolver?: ApprovalNameResolver): string {
  if (!isKindFallback(row)) return row.safeSummary
  const label = operationLabel(t, row.operationKind)
  // 字典没收录（新操作上线）时保持原样，而不是把界面变成空白
  if (label === null) return row.safeSummary
  // 有名称解析器时走语义化短模板：把 `server/game-1` 这类机器尾巴换成人话；
  // 没有解析器（详情已用意图卡）时保持「操作名 + 资源路径」的旧形态
  if (resolver !== undefined) return buildListSummary(t, resolver, row, label)
  const resource =
    row.resourceType === '' && row.resourceId === ''
      ? ''
      : `${row.resourceType}/${row.resourceId}`
  return resource === '' ? label : `${label} ${resource}`
}

/**
 * 影响摘要：后端 `approvalImpactSummary` 在申请方没写影响说明时**直接回落成
 * safeSummary**（同样含原始 operation kind 串）。两个字段相等即说明走了回落，
 * 此时改用翻译后的摘要；否则保留申请人写的影响说明原文。
 *
 * 用「相等」而不是「是否含 kind」判断：影响说明是自由文本，可能合法地提到
 * `identity.allow_reapply` 这类字样，按内容猜会误改用户原话。
 */
export function impactLabel(t: TFunction, row: ApprovalRequest): string | undefined {
  if (row.impactSummary === undefined) return undefined
  // 仅当服务端把影响摘要回落成同一条原始 key 串时才改写；申请人写的影响说明原样保留
  if (row.impactSummary === row.safeSummary && isKindFallback(row)) return summaryLabel(t, row)
  return row.impactSummary
}

export function formatTime(value?: string | null): string {
  if (!value) return '—'
  return new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' }).format(new Date(value))
}

/**
 * 相对时间（列表扫读用；绝对时间放 title 悬浮查看）。
 * 手写分档而不用 Intl.RelativeTimeFormat：输出要跟随 i18n 字典语言而不是浏览器语言。
 */
export function formatRelativeTime(t: TFunction, value?: string | null): string {
  if (!value) return '—'
  const ms = Date.parse(value)
  if (Number.isNaN(ms)) return '—'
  const diffMin = Math.round((Date.now() - ms) / 60000)
  if (diffMin < 1) return t('delivery.approvals.timeAgo.justNow')
  if (diffMin < 60) return t('delivery.approvals.timeAgo.minutes', { count: diffMin })
  const diffHour = Math.round(diffMin / 60)
  if (diffHour < 24) return t('delivery.approvals.timeAgo.hours', { count: diffHour })
  return t('delivery.approvals.timeAgo.days', { count: Math.round(diffHour / 24) })
}

/** 距过期的倒计时文案；已过期返回 null（由「已过期」徽标表达，不再重复倒计时） */
export function formatExpiryCountdown(t: TFunction, expiresAt: string | null): string | null {
  if (expiresAt === null) return null
  const ms = Date.parse(expiresAt)
  if (Number.isNaN(ms)) return null
  const diffMs = ms - Date.now()
  if (diffMs <= 0) return null
  const diffMin = Math.round(diffMs / 60000)
  if (diffMin < 60) return t('delivery.approvals.timeUntil.minutes', { count: Math.max(1, diffMin) })
  const diffHour = Math.round(diffMin / 60)
  if (diffHour < 24) return t('delivery.approvals.timeUntil.hours', { count: diffHour })
  return t('delivery.approvals.timeUntil.days', { count: Math.round(diffHour / 24) })
}

/**
 * 申请是否已过期：服务端把 pending 迁移为 expired 是异步动作，
 * 在迁移完成前列表若只看 status 会把失效申请当成可审批项——以本地时钟即时判定为准。
 */
export function isApprovalExpired(row: ApprovalRequest): boolean {
  return row.expiresAt !== null && Date.parse(row.expiresAt) <= Date.now()
}

/**
 * 风险徽标的语义色变体：critical/high 用实心语义色成为扫读锚点，
 * medium/low 回落描边——清一色灰徽章等于没有风险信息。
 */
export function riskBadgeVariant(risk: ApprovalRequest['riskLevel']): 'crit' | 'warn' | 'outline' {
  if (risk === 'critical') return 'crit'
  if (risk === 'high') return 'warn'
  return 'outline'
}

/** MCP / API 密钥主体 id 是长随机串，截断展示，完整值放 title */
export function compactId(id: string): string {
  return id.length > 12 ? `${id.slice(0, 8)}…` : id
}

/**
 * 批准资格（详情口径）：canApprove + 未漂移 + 证据可用 + 未过期。
 * 漂移按前端聚合判定（后端 driftStatus 生产恒 none，只信它等于没拦）。
 *
 * 详情面板的按钮禁用与页面快捷键共用这一处判定，避免两处口径漂移。
 */
export function approveEligible(row: ApprovalRequest): boolean {
  const drifted = aggregatedDriftCount(row.currentDiff ?? []) > 0 || (row.driftStatus ?? 'none') === 'detected'
  return (
    row.canApprove === true &&
    !drifted &&
    (row.evidenceStatus ?? 'available') === 'available' &&
    !isApprovalExpired(row)
  )
}
