// 审批证据区组件（详情与列表共用口径）：
//
// - 无变化（绝大多数已成功 / 无漂移申请）：压缩为「目标状态 · N 项一致」一行，不再铺三个同构区块；
// - 有变化：变化对照前置（三列 项目 / 申请时 / 现在），未变化事实折叠，快照独有行单独小字；
// - 证据不可用（config/file 类）：保持说明性空态，不做无效折叠。
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown } from 'lucide-react'

import type { ApprovalDiffLine, ApprovalRequest, ApprovalSnapshotLine } from '@beacon/contracts'

import { Badge } from '@beacon/ui'

import { bucketEvidence, readableLabel, readableValue } from './evidence'
import type { ApprovalNameResolver } from './name-resolution'

interface EvidencePanelProps {
  detail: ApprovalRequest
  resolver: ApprovalNameResolver
  /** 漂移变化行数（父组件已聚合，用于禁用批准 + 徽标） */
  driftCount: number
  /** 是否整体判定为漂移（取或后端 driftStatus）：后端报漂移但没给逐行明细时仍要提示 */
  drifted: boolean
}

function LineRow({
  label,
  value,
  resolver,
}: {
  label: string
  value: string
  resolver: ApprovalNameResolver
}) {
  const { t } = useTranslation()
  return (
    <div className="grid grid-cols-[7rem_1fr] gap-2">
      <dt className="text-ink-3">{readableLabel(label, resolver)}</dt>
      <dd className="break-all text-ink-1">{readableValue(t, label, value, resolver)}</dd>
    </div>
  )
}

/** 三列对照行：项目 / 申请时 / 现在；变化行用 destructive 底色（沿用既有视觉）。 */
function DiffRow({ line, resolver }: { line: ApprovalDiffLine; resolver: ApprovalNameResolver }) {
  const { t } = useTranslation()
  return (
    <div
      className={[
        'grid grid-cols-[7rem_1fr_1fr] gap-2 rounded-md px-2 py-1',
        line.changed ? 'bg-destructive/10 text-destructive' : 'bg-muted/50',
      ].join(' ')}
    >
      <span>{readableLabel(line.label, resolver)}</span>
      <span className="break-all">{readableValue(t, line.label, line.snapshot, resolver)}</span>
      <span className="break-all">{readableValue(t, line.label, line.current, resolver)}</span>
    </div>
  )
}

/** 快照独有行：实时事实没有对应行，单独小字列出（这些本来就是信息，不该丢）。 */
function SnapshotOnlyBlock({ lines, resolver }: { lines: ApprovalSnapshotLine[]; resolver: ApprovalNameResolver }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <div data-slot="approval-snapshot-only" className="grid gap-1">
      <button
        type="button"
        className="flex w-fit cursor-pointer items-center gap-1 text-xs text-ink-3 hover:text-ink-2"
        aria-expanded={open}
        onClick={() => {
          setOpen((prev) => !prev)
        }}
      >
        <ChevronDown className={['size-3 transition-transform duration-200', open ? 'rotate-0' : '-rotate-90'].join(' ')} aria-hidden />
        {t('delivery.approvals.evidence.snapshotOnly', { count: lines.length })}
      </button>
      {open ? (
        <dl className="grid gap-1 text-xs">
          {lines.map((line) => (
            <LineRow key={line.label} label={line.label} value={line.value} resolver={resolver} />
          ))}
        </dl>
      ) : null}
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
  const consistentCount = diffLines.length === 0 ? factLines.length : buckets.unchanged.length
  const [unchangedOpen, setUnchangedOpen] = useState(false)
  // 变化对照前置只在真的有逐行变化时成立；后端只报 driftStatus=detected 而没有逐行明细时，
  // 退回「一致 + 漂移提示」形态——绝不为一个空对照表铺三列表头
  const hasChangedRows = buckets.changed.length > 0

  return (
    <section className="grid gap-2 border-b border-border pb-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-xs font-semibold uppercase tracking-wide text-ink-3">
          {t('delivery.approvals.detail.sections.targetState')}
        </h3>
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
            <div className="grid grid-cols-[7rem_1fr_1fr] gap-2 px-2 text-[11px] text-ink-4">
              <span>{t('delivery.approvals.evidence.columns.item')}</span>
              <span>{t('delivery.approvals.evidence.columns.atRequest')}</span>
              <span>{t('delivery.approvals.evidence.columns.now')}</span>
            </div>
            {buckets.changed.map((line) => (
              <DiffRow key={line.label} line={line} resolver={resolver} />
            ))}
          </div>
          {consistentCount > 0 ? (
            <div data-slot="approval-evidence-unchanged" className="grid gap-1">
              <button
                type="button"
                className="flex w-fit cursor-pointer items-center gap-1 text-xs text-ink-3 hover:text-ink-2"
                aria-expanded={unchangedOpen}
                onClick={() => {
                  setUnchangedOpen((prev) => !prev)
                }}
              >
                <ChevronDown
                  className={['size-3 transition-transform duration-200', unchangedOpen ? 'rotate-0' : '-rotate-90'].join(' ')}
                  aria-hidden
                />
                {t('delivery.approvals.evidence.unchangedCollapsed', { count: consistentCount })}
              </button>
              {unchangedOpen ? (
                <div className="grid gap-1">
                  {diffLines.length > 0
                    ? buckets.unchanged.map((line) => (
                        // 未变化行与申请时相同，不再重复快照列，只给 label + 当前值
                        <div className="grid grid-cols-[7rem_1fr] gap-2 rounded-md bg-muted/50 px-2 py-1" key={line.label}>
                          <span>{readableLabel(line.label, resolver)}</span>
                          <span className="break-all">{readableValue(t, line.label, line.current, resolver)}</span>
                        </div>
                      ))
                    : factLines.map((line) => (
                        <div className="grid grid-cols-[7rem_1fr] gap-2 rounded-md bg-muted/50 px-2 py-1" key={line.label}>
                          <span>{readableLabel(line.label, resolver)}</span>
                          <span className="break-all">{readableValue(t, line.label, line.value, resolver)}</span>
                        </div>
                      ))}
                </div>
              ) : null}
            </div>
          ) : null}
        </>
      ) : (
        <>
          {/* 无变化：压缩为一行摘要 + 可展开明细（不再铺 快照/事实/diff 三个同构区块） */}
          <details data-slot="approval-evidence-consistent" className="text-xs text-ink-3">
            <summary className="cursor-pointer select-none">
              {factLines.length === 0 && diffLines.length === 0 && snapshotLines.length === 0
                ? t('delivery.approvals.evidence.noFacts')
                : t('delivery.approvals.evidence.consistent', { count: consistentCount })}
            </summary>
            <dl className="mt-1.5 grid gap-1 text-sm">
              {diffLines.length > 0
                ? buckets.unchanged.map((line) => (
                    <LineRow key={line.label} label={line.label} value={line.current} resolver={resolver} />
                  ))
                : factLines.map((line) => (
                    <LineRow key={line.label} label={line.label} value={line.value} resolver={resolver} />
                  ))}
            </dl>
          </details>
          {buckets.snapshotOnly.length > 0 ? (
            <SnapshotOnlyBlock lines={buckets.snapshotOnly} resolver={resolver} />
          ) : null}
        </>
      )}
    </section>
  )
}
