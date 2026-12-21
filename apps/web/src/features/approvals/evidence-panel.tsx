// 审批证据区组件（详情与列表共用口径）：
//
// - 无变化（绝大多数已成功 / 无漂移申请）：压缩为「目标状态 · N 项一致」一行，不再铺三个同构区块；
// - 有变化：变化对照前置（三列 项目 / 申请时 / 现在），未变化事实折叠，快照独有行单独小字；
// - 证据不可用（config/file 类）：保持说明性空态，不做无效折叠。
import { Fragment } from 'react'
import { useTranslation } from 'react-i18next'

import type { ApprovalDiffLine, ApprovalRequest, ApprovalSnapshotLine } from '@beacon/contracts'

import { Badge, Collapsible, CollapsibleContent, CollapsibleTrigger, SectionLabel } from '@beacon/ui'

import ApprovalPages from './approval-pages'
import { ApprovalReference } from './approval-reference'
import { bucketEvidence, evidenceValueTarget, readableLabel, readableValue } from './evidence'
import { APPROVAL_DIFF_GRID, APPROVAL_LABEL_GRID } from './layout'
import type { ApprovalNameResolver } from './name-resolution'
import { serverTarget } from './reference-model'

interface EvidencePanelProps {
  detail: ApprovalRequest
  resolver: ApprovalNameResolver
  /** 漂移变化行数（父组件已聚合，用于禁用批准 + 徽标） */
  driftCount: number
  /** 是否整体判定为漂移（取或后端 driftStatus）：后端报漂移但没给逐行明细时仍要提示 */
  drifted: boolean
}

interface EvidenceCellProps {
  label: string
  resolver: ApprovalNameResolver
}

function EvidenceLabel({ label, resolver }: EvidenceCellProps) {
  const id = resolver.serverRowIdFromLabel(label)
  if (id === null) return label
  return (
    <ApprovalReference token={label} target={serverTarget(resolver, id)}>
      {readableLabel(label, resolver)}
    </ApprovalReference>
  )
}

function EvidenceValue({ label, value, resolver }: EvidenceCellProps & { value: string }) {
  const { t } = useTranslation()
  const target = evidenceValueTarget(label, value, resolver)
  if (Array.isArray(target)) {
    return (
      <ApprovalPages items={target}>
        {(parts) => parts.map((part, index) => (
          <Fragment key={`${part.token}:${String(index)}`}>
            {index === 0 ? target[0].prefix : part.prefix}
            <ApprovalReference token={part.token} target={part.target}>{part.token}</ApprovalReference>
          </Fragment>
        ))}
      </ApprovalPages>
    )
  }
  const text = readableValue(t, label, value, resolver)
  return target === null ? text : <ApprovalReference token={value} target={target}>{text}</ApprovalReference>
}

function LineRow({ label, value, resolver, muted }: EvidenceCellProps & { value: string; muted?: boolean }) {
  return (
    <div className={muted ? `${APPROVAL_LABEL_GRID} rounded-md bg-muted/50 px-2 py-1` : APPROVAL_LABEL_GRID}>
      <dt className="min-w-0 break-all text-ink-3"><EvidenceLabel label={label} resolver={resolver} /></dt>
      <dd className="min-w-0 break-all text-ink-1"><EvidenceValue label={label} value={value} resolver={resolver} /></dd>
    </div>
  )
}

/** 三列对照行：项目 / 申请时 / 现在；变化行用 destructive 底色（沿用既有视觉）。 */
function DiffRow({ line, resolver }: { line: ApprovalDiffLine; resolver: ApprovalNameResolver }) {
  return (
    <div
      className={[
        [APPROVAL_DIFF_GRID, 'rounded-md px-2 py-1'].join(' '),
        line.changed ? 'bg-destructive/10 text-destructive' : 'bg-muted/50',
      ].join(' ')}
    >
      <span className="min-w-0 break-all"><EvidenceLabel label={line.label} resolver={resolver} /></span>
      <div className="min-w-0 break-all"><EvidenceValue label={line.label} value={line.snapshot} resolver={resolver} /></div>
      <div className="min-w-0 break-all"><EvidenceValue label={line.label} value={line.current} resolver={resolver} /></div>
    </div>
  )
}

function EvidenceLines({ lines, resolver, className, muted }: {
  lines: ApprovalSnapshotLine[]
  resolver: ApprovalNameResolver
  className: string
  muted?: boolean
}) {
  return (
    <ApprovalPages items={lines}>
      {(visible) => (
        <dl className={className}>
          {visible.map((line) => (
            <LineRow key={line.label} label={line.label} value={line.value} resolver={resolver} muted={muted} />
          ))}
        </dl>
      )}
    </ApprovalPages>
  )
}

/** 快照独有行：实时事实没有对应行，单独小字列出（这些本来就是信息，不该丢）。 */
function SnapshotOnlyBlock({ lines, resolver }: { lines: ApprovalSnapshotLine[]; resolver: ApprovalNameResolver }) {
  const { t } = useTranslation()
  return (
    <div data-slot="approval-snapshot-only" className="grid gap-1">
      <Collapsible className="gap-1">
        <CollapsibleTrigger level="plain">
          {t('delivery.approvals.evidence.snapshotOnly', { count: lines.length })}
        </CollapsibleTrigger>
        <CollapsibleContent>
          <EvidenceLines lines={lines} resolver={resolver} className="grid gap-1 text-xs" />
        </CollapsibleContent>
      </Collapsible>
    </div>
  )
}

export default function EvidencePanel({ detail, resolver, driftCount, drifted }: EvidencePanelProps) {
  const { t } = useTranslation()
  const evidenceStatus = detail.evidenceStatus ?? 'available'
  const evidenceUnavailable = evidenceStatus !== 'available'
  const snapshotLines = detail.frozenPayloadSummary ?? []
  const factLines = detail.currentFactsSummary ?? []
  const diffLines = detail.currentDiff ?? []
  const buckets = bucketEvidence(snapshotLines, factLines, diffLines)
  // 无 diff 时把事实行当作「一致」的项数：它们与申请时相同（没有 diff 就没有变化）
  const consistentLines = diffLines.length === 0
    ? factLines
    : buckets.unchanged.map(({ label, current }) => ({ label, value: current }))
  const consistentCount = consistentLines.length
  // 变化对照前置只在真的有逐行变化时成立；后端只报 driftStatus=detected 而没有逐行明细时，
  // 退回「一致 + 漂移提示」形态——绝不为一个空对照表铺三列表头
  const hasChangedRows = buckets.changed.length > 0

  return (
    <section key={detail.requestId} className="grid min-w-0 gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <SectionLabel>{t('delivery.approvals.detail.sections.targetState')}</SectionLabel>
        {/* 漂移警示：前端从 currentDiff 聚合，不依赖后端死字段 driftStatus */}
        {drifted ? (
          <Badge data-slot="approval-drift-badge" variant="destructive" className="text-[10px]">
            {driftCount > 0
              ? t('delivery.approvals.evidence.driftBadge', { count: driftCount })
              : t('delivery.approvals.evidence.driftBadgeGeneric')}
          </Badge>
        ) : null}
      </div>
      {evidenceUnavailable ? (
        // 证据不可用（config/file 等无实时读取器的类型）：说明性空态保留，不做折叠
        <p className="rounded-md bg-muted px-2.5 py-2 text-xs leading-5 text-ink-3">
          {t('delivery.approvals.detail.evidenceUnavailable')}
        </p>
      ) : hasChangedRows ? (
        <>
          {/* 有变化：变化对照前置且是唯一的对照形态 */}
          <div data-slot="approval-evidence-changed" className="grid gap-1">
            <ApprovalPages items={buckets.changed}>
              {(visible) => (
                <>
                  <div className={[APPROVAL_DIFF_GRID, 'px-2 text-[11px] text-ink-4'].join(' ')}>
                    <span>{t('delivery.approvals.evidence.columns.item')}</span>
                    <span>{t('delivery.approvals.evidence.columns.atRequest')}</span>
                    <span>{t('delivery.approvals.evidence.columns.now')}</span>
                  </div>
                  {visible.map((line) => <DiffRow key={line.label} line={line} resolver={resolver} />)}
                </>
              )}
            </ApprovalPages>
          </div>
          {consistentCount > 0 ? (
            <div data-slot="approval-evidence-unchanged" className="grid gap-1">
              <Collapsible className="gap-1">
                <CollapsibleTrigger level="plain">
                  {t('delivery.approvals.evidence.unchangedCollapsed', { count: consistentCount })}
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <EvidenceLines lines={consistentLines} resolver={resolver} className="grid gap-1" muted />
                </CollapsibleContent>
              </Collapsible>
            </div>
          ) : null}
        </>
      ) : (
        <Collapsible data-slot="approval-evidence-consistent" className="gap-1">
          <CollapsibleTrigger level="plain">
            {factLines.length === 0 && diffLines.length === 0 && snapshotLines.length === 0
              ? t('delivery.approvals.evidence.noFacts')
              : t('delivery.approvals.evidence.consistent', { count: consistentCount })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <EvidenceLines lines={consistentLines} resolver={resolver} className="grid gap-1 text-sm" />
          </CollapsibleContent>
        </Collapsible>
      )}
      {!evidenceUnavailable && buckets.snapshotOnly.length > 0 ? (
        <SnapshotOnlyBlock lines={buckets.snapshotOnly} resolver={resolver} />
      ) : null}
    </section>
  )
}
