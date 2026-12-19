// 审批详情面板（主从工作台右栏，常驻而不是模态弹窗）。
//
// 与旧实现的差别只在「壳」：内容分区（意图 / 理由 / 风险影响 / 目标状态证据 /
// 时间线 / 机器元信息 / 吸底操作条）全部沿用，改动是
//   1. 一句话意图从正文提为面板级标题（审批人第一眼要看到「要批什么」）；
//   2. 拓扑类操作新增「当前 → 审批后」归属对照块（payload 里的目标 + 快照里的现状）；
//   3. 吸底操作条改为 flex 兄弟节点而不是模态内的负边距 sticky。
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { AlertTriangle, Clock3, MoveRight, ShieldAlert } from 'lucide-react'

import type { ApprovalRequest } from '@beacon/contracts'

import {
  Badge,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  SectionLabel,
} from '@beacon/ui'

import EvidencePanel from './evidence-panel'
import IntentCard, { buildIntentModel, describeTarget, type IntentModel } from './intent-card'
import ReferenceText from './reference-text'
import { useApprovalNames, type ApprovalNameResolver } from './name-resolution'
import { aggregatedDriftCount } from './evidence'
import {
  compactId,
  formatTime,
  impactLabel,
  isApprovalExpired,
  operationLabel,
  principalLabel,
  riskBadgeLabel,
  riskBadgeVariant,
  statusLabel,
  summaryLabel,
  timelineTypeLabel,
} from './labels'

export type ApprovalAction = 'approve' | 'reject' | 'withdraw'

/**
 * 需要「归属对照」的操作：分配 / 换区 / 大厅成员迁移这三类共同点是
 * payload 里带 `targetId + targetKind`，而 `serverSnapshot` 里带当前归属，
 * 于是能同时给出「现在在哪」和「批完去哪」。其余操作没有这组字段，不渲染对照块。
 */
const TOPOLOGY_KINDS = new Set(['topology.server_assign', 'topology.server_rezone', 'topology.lobby_member.move'])

/** 服务器快照里的归属三元组（后端 serverTopologySnapshot 的脱敏投影）。 */
interface SnapshotAttribution {
  zoneId: number | null
  bcClusterId: number | null
  lobbyClusterId: number | null
}

function readId(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

/**
 * 收集 payload 内嵌的快照候选。
 *
 * 后端把同一份 `serverTopologySnapshot` 放在 `server`（单台）或 `serverSnapshot`
 * （数组 / 单对象）下。这里统一摊平成 unknown[]，由调用方按字段存在性挑选——
 * 用显式 unknown[] 承接数组，避免 `any[]` 在类型规则里扩散。
 */
function collectSnapshotCandidates(payload: Record<string, unknown>): unknown[] {
  const out: unknown[] = []
  for (const key of ['server', 'serverSnapshot']) {
    const raw: unknown = payload[key]
    if (Array.isArray(raw)) {
      const items: unknown[] = raw
      out.push(...items)
      continue
    }
    if (raw !== undefined) out.push(raw)
  }
  return out
}

/**
 * 从 payload 内嵌快照里取当前归属。
 *
 * 取第一条带归属字段的快照即可——对照块的目标是「这批服务器现在在哪」，
 * 多台时差异留给「目标状态」证据区逐行说明。
 * 三个 id 全为 null 是**有效值**（未分配），不能当作「没取到」而放弃渲染。
 */
function readSnapshotAttribution(payload: Record<string, unknown> | undefined): SnapshotAttribution | null {
  if (payload === undefined) return null
  for (const candidate of collectSnapshotCandidates(payload)) {
    if (typeof candidate !== 'object' || candidate === null) continue
    const shape = candidate as Record<string, unknown>
    const hasAttribution = 'zoneId' in shape || 'bcClusterId' in shape || 'lobbyClusterId' in shape
    if (!hasAttribution) continue
    // 第一条带归属字段的快照就是「当前」，其余是同一批的兄弟台
    return {
      zoneId: readId(shape.zoneId),
      bcClusterId: readId(shape.bcClusterId),
      lobbyClusterId: readId(shape.lobbyClusterId),
    }
  }
  return null
}

/**
 * 当前归属的可读文案：维度与目标类型对齐（换到小区就看小区，换到大区就看大区），
 * 否则「当前 A / 审批后 B」两栏说的不是同一件事，对照失去意义。
 */
function currentAttributionLabel(
  t: TFunction,
  resolver: ApprovalNameResolver,
  snapshot: SnapshotAttribution,
  targetKind: string | null,
): string {
  const unassigned = t('delivery.approvals.detail.compare.unassigned')
  switch (targetKind) {
    case 'zone':
      return snapshot.zoneId === null ? unassigned : (describeTarget(t, resolver, 'zone', snapshot.zoneId) ?? unassigned)
    case 'region': {
      // 快照只带小区：大区要反查（zone-tree 里小区挂在大区下）
      if (snapshot.zoneId !== null) {
        const region = resolver.zoneRegionName(snapshot.zoneId)
        if (region !== null) return region
        const zone = describeTarget(t, resolver, 'zone', snapshot.zoneId)
        if (zone !== null) return zone
      }
      if (snapshot.bcClusterId !== null) {
        return describeTarget(t, resolver, 'bc_cluster', snapshot.bcClusterId) ?? unassigned
      }
      return unassigned
    }
    case 'bc_cluster':
      return snapshot.bcClusterId === null
        ? unassigned
        : (describeTarget(t, resolver, 'bc_cluster', snapshot.bcClusterId) ?? unassigned)
    case 'lobby_cluster':
      return snapshot.lobbyClusterId === null
        ? unassigned
        : (describeTarget(t, resolver, 'lobby_cluster', snapshot.lobbyClusterId) ?? unassigned)
    default:
      return unassigned
  }
}

interface CompareBlockProps {
  detail: ApprovalRequest
  resolver: ApprovalNameResolver
}

/** 「当前 → 审批后」归属对照：只在拓扑类操作且两侧都有据可依时渲染。 */
function AttributionCompare({ detail, resolver }: CompareBlockProps) {
  const { t } = useTranslation()
  const payload = detail.frozenPayload
  const targetKind = typeof payload?.targetKind === 'string' ? payload.targetKind : null
  const targetId = readId(payload?.targetId)
  const snapshot = useMemo(() => readSnapshotAttribution(payload), [payload])

  if (!TOPOLOGY_KINDS.has(detail.operationKind)) return null
  if (payload === undefined || targetKind === null || targetId === null) return null
  if (snapshot === null) return null

  const current = currentAttributionLabel(t, resolver, snapshot, targetKind)
  const after = describeTarget(t, resolver, targetKind, targetId) ?? t('delivery.approvals.intent.targetUnassigned')

  return (
    <section data-slot="approval-compare" className="grid gap-2 rounded-lg border border-border bg-surface-2/60 px-3 py-2.5">
      <SectionLabel>{t('delivery.approvals.detail.compare.title')}</SectionLabel>
      <div className="flex items-stretch gap-2">
        <div data-slot="approval-compare-current" className="grid min-w-0 flex-1 gap-0.5 rounded-md bg-muted/60 px-2.5 py-2">
          <span className="text-[11px] text-ink-4">{t('delivery.approvals.detail.compare.current')}</span>
          <span className="break-all text-sm text-ink-2">{current}</span>
        </div>
        <MoveRight className="mt-4 size-5 shrink-0 self-start text-ink-4" aria-hidden />
        <div data-slot="approval-compare-after" className="grid min-w-0 flex-1 gap-0.5 rounded-md bg-brand-50 px-2.5 py-2">
          <span className="text-[11px] text-ink-4">{t('delivery.approvals.detail.compare.after')}</span>
          <span className="break-all text-sm font-medium text-ink-1">{after}</span>
        </div>
      </div>
      <p data-slot="approval-compare-note" className="text-[11px] leading-4 text-ink-4">
        {t('delivery.approvals.detail.compare.note')}
      </p>
    </section>
  )
}

function DetailSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-2">
      <SectionLabel>{title}</SectionLabel>
      {children}
    </section>
  )
}

/** 一键复制：clipboard 在非安全上下文 / 测试环境可能缺失，缺失时静默不报错。 */
function CopyButton({ value }: { value: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  return (
    <Button
      type="button"
      size="xs"
      variant="ghost"
      onClick={() => {
        const clipboard = navigator.clipboard as unknown as Clipboard | undefined
        if (clipboard === undefined) return
        void clipboard.writeText(value).then(
          () => {
            setCopied(true)
          },
          () => {
            // 复制失败不阻断：用户仍可手动选中文本
          },
        )
      }}
    >
      {copied ? t('delivery.approvals.detail.copied') : t('delivery.approvals.detail.copy')}
    </Button>
  )
}

/**
 * resultRef 渲染：只有「能真正打开」的引用才给链接。
 *
 * 真机的 `resultRef` 是形如 `apr-result-<id>` 的不透明引用，当 `<a href>` 渲染必 404。
 * 判定口径：`http(s)://` 外链与以单斜杠开头的站内路由都可点（mock / 部分领域确实回这种
 * 深链），其余一律渲染成等宽小字 + 复制，绝不做「点了必然 404」的假链接。
 */
function ResultRefBlock({ resultRef }: { resultRef: string }) {
  const { t } = useTranslation()
  const isLink = /^https?:\/\//i.test(resultRef) || /^\/[^/]/.test(resultRef)
  if (isLink) {
    return (
      <a className="text-sm text-brand underline-offset-2 hover:underline" href={resultRef}>
        {t('delivery.approvals.detail.resultLink')}
      </a>
    )
  }
  return (
    <div data-slot="approval-result-ref" className="flex flex-wrap items-center gap-2 text-sm">
      <span className="text-ink-3">{t('delivery.approvals.detail.resultRef')}</span>
      <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-ink-2">{resultRef}</code>
      <CopyButton value={resultRef} />
    </div>
  )
}

/**
 * 机器元信息：申请编号常驻可复制；载荷哈希 / 版本 / 过期时间收进折叠区。
 * 这些是追溯信息，不是每次审批都要看的决策依据，默认不占视觉。
 */
function MachineMeta({ detail }: { detail: ApprovalRequest }) {
  const { t } = useTranslation()
  const parts = [
    detail.requestId,
    t('delivery.approvals.detail.payloadHash', { hash: compactId(detail.frozenPayloadSha256) }),
    t('delivery.approvals.detail.version', { version: String(detail.version) }),
    detail.expiresAt !== null ? t('delivery.approvals.detail.expiresAt', { time: formatTime(detail.expiresAt) }) : null,
  ].filter((part): part is string => part !== null && part !== '')
  const joined = parts.join(' · ')
  return (
    <Collapsible data-slot="approval-machine-meta" className="gap-1">
      <div className="flex flex-wrap items-center gap-2 text-[10px] text-ink-4">
        <code className="break-all font-mono">{detail.requestId}</code>
        <CopyButton value={detail.requestId} />
        <CollapsibleTrigger level="plain" className="ml-auto">
          {t('delivery.approvals.detail.machineInfo')}
        </CollapsibleTrigger>
      </div>
      <CollapsibleContent>
        <div className="flex flex-wrap items-center gap-2 text-[10px] text-ink-4">
          <span className="break-all font-mono">{joined}</span>
          <CopyButton value={joined} />
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

export interface ApprovalDetailProps {
  detail: ApprovalRequest
  onAction: (action: ApprovalAction) => void
  actionPending: boolean
  /** 批准是否可用（父组件与快捷键共用同一判定，避免两处口径漂移） */
  canApprove: boolean
}

/**
 * 详情正文 + 吸底操作条。
 *
 * 只返回「滚动正文 + 底部操作条」两个兄弟节点，外层高度与列布局由调用方（右栏容器）给：
 * 操作条因此是常驻底部的 flex 兄弟，不依赖任何负边距，换到右栏 / 移动端覆盖层都能直接复用。
 */
export default function ApprovalDetail({ detail, onAction, actionPending, canApprove }: ApprovalDetailProps) {
  const { t } = useTranslation()
  const resolver = useApprovalNames(detail)
  const evidenceStatus = detail.evidenceStatus ?? 'available'
  const isPending = detail.status === 'pending'
  const expired = isApprovalExpired(detail)
  // 漂移由前端从 currentDiff 聚合：后端 driftStatus 在生产恒 none（死字段），
  // 只信它会让「事实已经变了」的申请照样能批。取或保留对老后端的兼容。
  const driftCount = aggregatedDriftCount(detail.currentDiff ?? [])
  const drifted = driftCount > 0 || (detail.driftStatus ?? 'none') === 'detected'
  const blockedReason = drifted
    ? t('delivery.approvals.detail.blocked.drift')
    : evidenceStatus !== 'available'
      ? t('delivery.approvals.detail.blocked.evidence')
      : expired
        ? t('delivery.approvals.detail.blocked.expired')
        : null

  // 风险与影响三段文案：过滤空串、去重、剔除与头部摘要同文的行——
  // 服务端快照回落（kind + 资源路径）与摘要逐字相同，重复铺三遍等于没有信息。
  const summary = summaryLabel(t, detail)
  const intentModel: IntentModel = useMemo(
    () => buildIntentModel(t, resolver, detail, summary),
    [t, resolver, detail, summary],
  )
  const riskLines = [detail.riskSummary, impactLabel(t, detail), detail.securitySummary]
    .filter((line): line is string => typeof line === 'string' && line !== '')
    .filter((line, index, all) => line !== summary && all.indexOf(line) === index)

  const timeline = detail.timeline ?? []
  // 时间线默认折叠（下面给出的「最后一条结果」例外）：审批人是来看「现在要批什么」，
  // 流转记录是补充追溯。失败申请的 failureSummary 则在顶部醒目展示，不靠用户展开时间线去找。
  const [timelineOpen, setTimelineOpen] = useState(false)
  const lastTimelineItem = timeline.length > 0 ? timeline[timeline.length - 1] : undefined
  const failed = detail.status === 'failed'
  const failureSummary = detail.failureSummary ?? null

  return (
    <>
      <div data-slot="approval-detail-scroll" className="min-h-0 flex-1 overflow-y-auto">
        <div className="grid gap-5 px-3 py-3 sm:px-4">
          {/* 面板级标题：一句话意图（无 payload 时回落既有摘要）+ 状态/风险徽标同行。
              这里不再重复「审批详情」这种无信息量的标题——面板里只有一条申请。 */}
          <div className="grid gap-1.5">
            <h2 data-slot="approval-detail-headline" className="text-base font-semibold leading-6 text-ink-1">
              {intentModel.sentence}
            </h2>
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={riskBadgeVariant(detail.riskLevel)}>{riskBadgeLabel(t, detail.riskLevel)}</Badge>
              {expired && isPending ? (
                <Badge variant="crit">{statusLabel(t, 'expired')}</Badge>
              ) : (
                <Badge variant="outline">{statusLabel(t, detail.status)}</Badge>
              )}
              {operationLabel(t, detail.operationKind) !== null ? (
                <span className="text-[11px] text-ink-4">{operationLabel(t, detail.operationKind)}</span>
              ) : null}
            </div>
          </div>
          {/* 过期横幅：失效申请的「已过期」是比快照内容更重要的第一信息，
              放最顶部而不是埋在按钮上方的一行小字里 */}
          {expired && isPending ? (
            <p className="flex items-start gap-2 rounded-md border border-crit-bd bg-crit-bg px-2.5 py-2 text-sm text-crit">
              <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
              {t('delivery.approvals.detail.expiredBanner')}
            </p>
          ) : null}
          {/* 执行失败摘要置顶：失败原因埋在时间线的 note 里等于没人看 */}
          {failed && (failureSummary !== null || detail.attempt !== undefined) ? (
            <div
              data-slot="approval-failure-summary"
              className="flex items-start gap-2 rounded-md border border-crit-bd bg-crit-bg px-2.5 py-2 text-sm text-crit"
            >
              <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
              <span>
                <ReferenceText
                  text={failureSummary ?? t('delivery.approvals.detail.failedNoReason')}
                  resolver={resolver}
                  currentRequestId={detail.requestId}
                />
                {detail.attempt !== undefined ? (
                  <span className="ml-1 text-xs">
                    {t('delivery.approvals.detail.attemptCount', { count: detail.attempt })}
                  </span>
                ) : null}
              </span>
            </div>
          ) : null}
          {/* 归属变化对照：比参数表更快回答「从哪搬到哪」，参数表仍然是唯一详尽来源 */}
          <AttributionCompare detail={detail} resolver={resolver} />
          {/* 操作意图：参数表（要做什么），与下方证据区（目标现在怎么样）分离但同屏。
              一句话已经提到面板标题，卡内不再重复。 */}
          <IntentCard row={detail} resolver={resolver} fallbackSentence={summary} model={intentModel} hideSentence />
          {/* 申请理由独立成卡：它是最长最有信息量的自由文本，不截断、不与机器元信息抢位置 */}
          <section data-slot="approval-reason-card" className="grid gap-1.5">
            <div className="flex flex-wrap items-baseline gap-2">
              <SectionLabel>{t('delivery.approvals.detail.sections.reason')}</SectionLabel>
              <span className="text-[11px] text-ink-4">
                {t('delivery.approvals.detail.requestedBy', {
                  principal: principalLabel(t, detail.requesterType),
                  name: compactId(detail.requesterId),
                })}
                {detail.createdAt !== undefined ? ` · ${formatTime(detail.createdAt)}` : ''}
              </span>
            </div>
            <p
              className={[
                'whitespace-pre-wrap text-sm leading-5',
                detail.requestReason ? 'text-ink-1' : 'text-ink-4 italic',
              ].join(' ')}
            >
              {detail.requestReason ? (
                <ReferenceText text={detail.requestReason} resolver={resolver} currentRequestId={detail.requestId} />
              ) : (
                t('delivery.approvals.list.reasonEmpty')
              )}
            </p>
          </section>
          {/* 分组分隔：决策（意图 / 理由）与证据、追溯之间各一道，其余区块只靠间距分层 */}
          <div aria-hidden className="border-t border-border" />
          {riskLines.length > 0 ? (
            <DetailSection title={t('delivery.approvals.detail.sections.riskImpact')}>
              {riskLines.map((line) => (
                <p className="text-sm text-ink-2" key={line}>
                  <ReferenceText text={line} resolver={resolver} currentRequestId={detail.requestId} />
                </p>
              ))}
            </DetailSection>
          ) : null}
          {/* 目标状态：快照 / 事实 / 对照合并为单一分区（内部按有无变化分两种形态） */}
          <EvidencePanel detail={detail} resolver={resolver} driftCount={driftCount} drifted={drifted} />
          <div aria-hidden className="border-t border-border" />
          {/* 流转记录：默认折叠。终态申请折叠时仍露最后一条结果（那一条就是结局），
              pending 申请折叠时只留标题——审批人是来看「现在要批什么」，流转是补充追溯。
              失败申请已在顶部展示 failureSummary，折叠不会丢关键信息。 */}
          {timeline.length > 0 ? (
            <Collapsible open={timelineOpen} onOpenChange={setTimelineOpen} className="gap-2">
              <CollapsibleTrigger
                heading
                aria-label={t('delivery.approvals.detail.sections.timeline')}
                count={`(${String(timeline.length)})`}
              >
                {t('delivery.approvals.detail.sections.timeline')}
              </CollapsibleTrigger>
              {timelineOpen ? (
                <ol data-slot="approval-timeline" className="grid gap-2 text-sm">
                  {timeline.map((item, index) => (
                    <li className="grid grid-cols-[auto_1fr] gap-2" key={`${item.at}-${String(index)}`}>
                      <Clock3 className="mt-0.5 size-4 text-ink-4" aria-hidden />
                      <span>
                        <strong>{timelineTypeLabel(t, item.type)}</strong> · {formatTime(item.at)}
                        {item.note ? (
                          <>
                            {' · '}
                            <ReferenceText text={item.note} resolver={resolver} currentRequestId={detail.requestId} />
                          </>
                        ) : null}
                      </span>
                    </li>
                  ))}
                </ol>
              ) : !isPending && lastTimelineItem !== undefined ? (
                // 终态申请折叠态只露最后一条：结局本身就是信息，不必让用户先点一下
                <ol data-slot="approval-timeline" className="grid gap-2 text-sm">
                  <li className="grid grid-cols-[auto_1fr] gap-2">
                    <Clock3 className="mt-0.5 size-4 text-ink-4" aria-hidden />
                    <span>
                      <strong>{timelineTypeLabel(t, lastTimelineItem.type)}</strong> · {formatTime(lastTimelineItem.at)}
                      {lastTimelineItem.note ? (
                        <>
                          {' · '}
                          <ReferenceText
                            text={lastTimelineItem.note}
                            resolver={resolver}
                            currentRequestId={detail.requestId}
                          />
                        </>
                      ) : null}
                    </span>
                  </li>
                </ol>
              ) : null}
            </Collapsible>
          ) : null}
          {/* resultRef 不是 URL（形如 `apr-result-<id>` 的不透明引用），当 <a href> 渲染必 404；
              http(s) 才给链接，其余渲染成等宽小字 + 一键复制。 */}
          {detail.resultRef ? <ResultRefBlock resultRef={detail.resultRef} /> : null}
          {blockedReason && !(expired && isPending) ? (
            <p className="flex items-start gap-2 rounded-md bg-muted px-2.5 py-2 text-sm text-ink-2">
              <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
              {blockedReason}
            </p>
          ) : null}
          {isPending && !detail.canApprove && !detail.canReject && !detail.canWithdraw ? (
            <p className="text-sm text-ink-3">{t('delivery.approvals.detail.noActions')}</p>
          ) : null}
          {/* 机器元信息固定详情最底部：编号 / 哈希 / 版本 / 过期时间合并一行等宽小字，可复制 */}
          <MachineMeta detail={detail} />
        </div>
      </div>
      {isPending ? (        // 吸底操作条：面板的 flex 兄弟节点，正文滚动时始终可见；右侧常驻快捷键提示
        <div
          data-slot="detail-actions-footer"
          className="flex shrink-0 flex-wrap items-center gap-2 border-t border-border bg-card/95 px-3 py-3 sm:px-4"
        >
          {detail.canApprove ? (
            <Button
              type="button"
              disabled={!canApprove || actionPending}
              onClick={() => {
                onAction('approve')
              }}
            >
              {t('delivery.approvals.actions.approve')}
            </Button>
          ) : null}
          {detail.canReject ? (
            <Button
              type="button"
              variant="outline"
              disabled={actionPending}
              onClick={() => {
                onAction('reject')
              }}
            >
              {t('delivery.approvals.actions.reject')}
            </Button>
          ) : null}
          {detail.canWithdraw ? (
            <Button
              type="button"
              variant="ghost"
              disabled={actionPending}
              onClick={() => {
                onAction('withdraw')
              }}
            >
              {t('delivery.approvals.actions.withdraw')}
            </Button>
          ) : null}
          <span data-slot="approval-shortcuts-hint" className="ml-auto hidden text-[11px] text-ink-4 lg:inline">
            {t('delivery.approvals.shortcuts.hint')}
          </span>
        </div>
      ) : null}
    </>
  )
}

/** 右栏空态：没有选中（无数据 / 首次进入）与「选中项被筛掉」是两种不同原因，分开表达。 */
export function ApprovalDetailPlaceholder({ kind }: { kind: 'none' | 'filtered' }) {
  const { t } = useTranslation()
  return (
    <div
      data-slot="approval-detail-empty"
      data-kind={kind}
      className="grid flex-1 place-content-center justify-items-center gap-3 px-6 py-10 text-center text-sm text-ink-3"
    >
      <AlertTriangle className="size-6 text-ink-4" aria-hidden />
      <p className="max-w-xs leading-5">
        {kind === 'filtered' ? t('delivery.approvals.panel.filteredOut') : t('delivery.approvals.panel.noSelection')}
      </p>
    </div>
  )
}

/** 详情加载骨架：与面板同高，避免切换申请时右侧高度跳动。 */
export function ApprovalDetailSkeleton() {
  return (
    <div data-slot="approval-detail-skeleton" className="grid gap-3 px-3 py-3 sm:px-4">
      <div className="h-6 w-2/3 animate-pulse rounded bg-muted" />
      <div className="h-4 w-1/3 animate-pulse rounded bg-muted" />
      <div className="h-24 animate-pulse rounded bg-muted" />
      <div className="h-16 animate-pulse rounded bg-muted" />
    </div>
  )
}
