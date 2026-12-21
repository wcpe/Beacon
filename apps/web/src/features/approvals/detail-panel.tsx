// 审批详情面板（主从工作台右栏，常驻而不是模态弹窗）。
//
// 与旧实现的差别只在「壳」：内容分区（意图 / 理由 / 风险影响 / 目标状态证据 /
// 时间线 / 机器元信息 / 吸底操作条）全部沿用，改动是
//   1. 一句话意图从正文提为面板级标题（审批人第一眼要看到「要批什么」）；
//   2. 拓扑类操作新增「当前 → 审批后」归属对照块（payload 里的目标 + 快照里的现状）；
//   3. 吸底操作条改为 flex 兄弟节点而不是模态内的负边距 sticky。
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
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

import { useFeatureGates } from '../../shell/use-feature-gates'
import { ApprovalReference, ApprovalReferences } from './approval-reference'
import { approvalTarget, locationTarget, orderTarget, positiveId, serverTarget } from './reference-model'
import EvidencePanel from './evidence-panel'
import IntentCard, { buildIntentModel, describeTarget, type IntentModel } from './intent-card'
import ReferenceText from './reference-text'
import { serverResourceIds, serverSnapshotCandidates, useApprovalNames, type ApprovalNameResolver } from './name-resolution'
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

interface SnapshotAttribution {
  kind: string
  id: number | null
}

/** 来源取快照中的具体归属，不能拿申请目标的类型去筛选来源。 */
function snapshotLocation(snapshot: Record<string, unknown>): SnapshotAttribution | null {
  const { zoneId, lobbyClusterId, bcClusterId } = snapshot
  if (snapshot.sharedPoolId != null || (zoneId != null && lobbyClusterId != null)) return null
  // 三项都明确为空才是未分配；缺字段或非法编号不足以作此判断。
  if (zoneId === null && lobbyClusterId === null && bcClusterId === null) return { kind: 'unassigned', id: null }
  const id = positiveId(zoneId ?? lobbyClusterId ?? bcClusterId)
  if (id === null) return null
  const kind = zoneId != null ? 'zone' : lobbyClusterId != null ? 'lobby_cluster' : 'bc_cluster'
  return { kind, id }
}

/** 只展示整批可验证的共同归属。快照缺失、跨命名空间或归属不同都交给逐服证据。 */
function commonAttribution(detail: ApprovalRequest, resolver: ApprovalNameResolver, kind: string): SnapshotAttribution | null {
  const payload = detail.frozenPayload
  if (payload === undefined || resolver.namespaceConflict === true) return null
  const rows = new Set<number>()
  let common: SnapshotAttribution | null = null
  for (const candidate of serverSnapshotCandidates(payload)) {
    if (typeof candidate !== 'object' || candidate === null) return null
    const snapshot = candidate as Record<string, unknown>
    if ('namespaceId' in snapshot && positiveId(snapshot.namespaceId) !== resolver.namespaceId) return null
    const location = snapshotLocation(snapshot)
    if (location === null || (common !== null && (common.kind !== location.kind || common.id !== location.id))) return null
    common = location
    const rowId = positiveId(snapshot.id)
    if (rowId !== null) rows.add(rowId)
  }
  const resourceRows = detail.resourceType === 'server'
    ? serverResourceIds(detail.resourceId).filter((id) => typeof id === 'number') : []
  for (const ids of [payload.serverIds, payload.serverRowIds, resourceRows]) {
    if (Array.isArray(ids) && ids.some((id: unknown) => !rows.has(positiveId(id) ?? 0))) return null
  }
  // 先核对实际小区一致，再按区树取父级；不能把同一大区下的不同小区合并成同一来源。
  if (kind === 'region' && common?.kind === 'zone' && common.id !== null) {
    const id = resolver.zoneRegionId(common.id)
    if (id !== null) return { kind, id }
  }
  return common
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
  const targetId = positiveId(payload?.targetId)
  if (!TOPOLOGY_KINDS.has(detail.operationKind) || targetKind === null || targetId === null) return null
  if (!['zone', 'region', 'bc_cluster', 'lobby_cluster'].includes(targetKind)) return null
  const current = commonAttribution(detail, resolver, targetKind)
  if (current === null) return null

  const location = (kind: string, id: number | null) => id === null ? (
    t('delivery.approvals.detail.compare.unassigned')
  ) : (
    <ApprovalReference target={locationTarget(resolver, kind, id)} token={String(id)}>
      {describeTarget(t, resolver, kind, id)}
    </ApprovalReference>
  )

  return (
    <section data-slot="approval-compare" className="grid gap-2 rounded-lg border border-border bg-surface-2/60 px-3 py-2.5">
      <SectionLabel>{t('delivery.approvals.detail.compare.title')}</SectionLabel>
      <div className="flex items-stretch gap-2">
        <div data-slot="approval-compare-current" className="grid min-w-0 flex-1 gap-0.5 rounded-md bg-muted/60 px-2.5 py-2">
          <span className="text-[11px] text-ink-4">{t('delivery.approvals.detail.compare.current')}</span>
          <span className="break-all text-sm text-ink-2">{location(current.kind, current.id)}</span>
        </div>
        <MoveRight className="mt-4 size-5 shrink-0 self-start text-ink-4" aria-hidden />
        <div data-slot="approval-compare-after" className="grid min-w-0 flex-1 gap-0.5 rounded-md bg-brand-50 px-2.5 py-2">
          <span className="text-[11px] text-ink-4">{t('delivery.approvals.detail.compare.after')}</span>
          <span className="break-all text-sm font-medium text-ink-1">{location(targetKind, targetId)}</span>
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

const SENSITIVE_RESULT = /(?:token|secret|password|passwd|pwd|api[_-]?key|access[_-]?key|credential|signature|sig|authorization|grant[_-]?id)\s*[:=]/i

/** 只检查结果地址，不访问它。带凭据或领取授权的旧回执连提示和复制入口都不能展示原值。 */
function resultAddress(value: string): URL | 'masked' | null {
  try {
    const decoded = decodeURIComponent(value)
    if (SENSITIVE_RESULT.test(decoded) || /^agent-sensitive-operation[:/]|\/\/[^/?#\s]+@|\b(?:bearer|basic)\s+/i.test(decoded)) {
      return 'masked'
    }
    if (!/^(?:https?:\/\/|\/)[^/\\]/i.test(value) || /[\s\\]/.test(value)) {
      return /[?#]|^(?:[\\/]|https?:)/i.test(decoded) ? 'masked' : null
    }
    const url = new URL(value, window.location.origin)
    return url.username || url.password ? 'masked' : url
  } catch {
    // 编码异常时无法排除被转义的凭据。
    return 'masked'
  }
}

/** 只有明确的站内深链与领域回执才有查询对象，不存在通用的结果查询接口。 */
function resultTarget(value: string, url: URL | null, resolver: ApprovalNameResolver, requestId: string) {
  if (url === null) {
    const orderId = positiveId(/^change-order-(\d+)(?:-batch-\d+)?$/.exec(value)?.[1])
    return orderId === null ? approvalTarget(value, requestId) : orderTarget(resolver, orderId)
  }
  if (url.origin !== window.location.origin || url.hash) return null
  const params = url.searchParams
  const approval = /^\/approvals\/(apr_\w+)$/.exec(url.pathname)
  if (approval !== null && !url.search) return approvalTarget(approval[1], requestId)
  if (url.pathname === '/changes' && params.size === 1) {
    const orderId = positiveId(params.get('order'))
    return orderId === null ? null : orderTarget(resolver, orderId)
  }
  if (url.pathname !== '/servers') return null
  const scoped = params.size === 2 && resolver.namespaceId !== null && positiveId(params.get('healthNamespaceId')) === resolver.namespaceId
  const keyword = scoped ? params.get('health') : params.size === 1 ? params.get('keyword') : null
  const id = keyword === null ? null : resolver.bareServerRef(keyword)
  return id === null ? null : serverTarget(resolver, id)
}

function ResultRefBlock({ resultRef, resolver, requestId }: {
  resultRef: string
  resolver: ApprovalNameResolver
  requestId: string
}) {
  const { t } = useTranslation()
  const { configDelivery } = useFeatureGates()
  const url = resultAddress(resultRef)
  if (url === 'masked') return <span className="text-ink-3">{t('delivery.configs.masked')}</span>

  const target = resultTarget(resultRef, url, resolver, requestId)
  if (url === null) {
    return (
      <>
        <span className="text-ink-3">{t('delivery.approvals.detail.resultRef')}</span>
        <code className="min-w-0 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-ink-2">
          <ApprovalReference target={target} token={resultRef}>{resultRef}</ApprovalReference>
        </code>
        <CopyButton value={resultRef} />
      </>
    )
  }
  const label = t('delivery.approvals.detail.resultLink')
  if (target !== null) return <ApprovalReference target={target} token={resultRef}>{label}</ApprovalReference>

  const external = url.origin !== window.location.origin
  const path = url.pathname + url.search + url.hash
  const knownPage = path === '/namespaces' || path === '/system/version' ||
    (configDelivery && /^\/configs(?:\?version=[\w.-]+)?$/.test(path))
  if (!external && !knownPage) {
    // 未识别的地址不复制、不拼链接；查询参数可能携带与审批无关的隐私信息。
    return <span className="text-ink-3">{t('delivery.approvals.detail.resultRef')} · {url.pathname}</span>
  }
  return (
    <>
      {external && (url.search || url.hash) ? (
        <Button type="button" size="xs" variant="outline" onClick={() => {
          window.open(url.href, '_blank', 'noopener,noreferrer')
        }}>
          {label}
        </Button>
      ) : (
        <a className="text-brand underline-offset-2 hover:underline" href={resultRef} target="_blank" rel="noopener noreferrer">
          {label}
        </a>
      )}
      {external ? <span className="text-xs text-ink-3">{t('delivery.approvals.reference.external')} · {url.host}</span> : null}
    </>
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
  queue: readonly ApprovalRequest[]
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
export default function ApprovalDetail({ detail, queue, onAction, actionPending, canApprove }: ApprovalDetailProps) {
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
    <ApprovalReferences queue={queue}>
      <div
        data-slot="approval-detail-scroll"
        role="region"
        aria-label={t('delivery.approvals.detail.title')}
        tabIndex={0}
        className="min-h-0 flex-1 overflow-y-auto focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        <div className="grid min-w-0 grid-cols-1 gap-5 px-3 py-3 wrap-anywhere sm:px-4">
          {/* 面板级标题：一句话意图（无 payload 时回落既有摘要）+ 状态/风险徽标同行。
              这里不再重复「审批详情」这种无信息量的标题——面板里只有一条申请。 */}
          <div className="grid gap-1.5">
            <h2 data-slot="approval-detail-headline" className="text-base font-semibold leading-6 text-ink-1">
              <ReferenceText text={intentModel.sentence} resolver={resolver} currentRequestId={detail.requestId} />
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
          {detail.resultRef ? (
            <div data-slot="approval-result-ref" className="flex flex-wrap items-center gap-2 text-sm">
              <ResultRefBlock resultRef={detail.resultRef} resolver={resolver} requestId={detail.requestId} />
            </div>
          ) : null}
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
          <span data-slot="approval-shortcuts-hint" className="ml-auto hidden text-[11px] text-ink-4 xl:inline">
            {t('delivery.approvals.shortcuts.hint')}
          </span>
        </div>
      ) : null}
    </ApprovalReferences>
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
