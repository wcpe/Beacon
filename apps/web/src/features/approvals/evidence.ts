// 审批证据区的纯函数层（不依赖 React，便于单测）：
// 三件事——漂移聚合、变化/未变化/快照独有行分桶、机器枚举与 id 的中文化。
//
// 为什么漂移要前端自算：后端 `driftStatus` 在生产是恒 `none` 的死字段，
// 而 `currentDiff[].changed` 是真实数据。批准禁用必须跟着真实变化走，否则永远拦不住。
import type { TFunction } from 'i18next'

import type { ApprovalDiffLine, ApprovalSnapshotLine } from '@beacon/contracts'

import { serverResourceIds, serverRowIdFromLabel, type ApprovalNameResolver } from './name-resolution'
import { locationTarget, orderTarget, positiveId, serverTarget, type ApprovalReferenceTarget } from './reference-model'

/** 证据分桶结果：变化行、未变化行、快照独有行。 */
export interface EvidenceBuckets {
  changed: ApprovalDiffLine[]
  unchanged: ApprovalDiffLine[]
  /** 只在申请时快照里出现、实时事实没有对应行的（如 delivery 的 `批次`/`暂停原因`） */
  snapshotOnly: ApprovalSnapshotLine[]
}

/**
 * 证据分桶。
 *
 * - `changed` 走对照表前置（三列：项目 / 申请时 / 现在）；
 * - `unchanged` 折叠成一行（与申请时一致，重复铺一遍等于没有信息）；
 * - `snapshotOnly` 是快照有、事实没有的行——它们本来就是信息，单独小字列出不丢。
 */
export function bucketEvidence(
  snapshotLines: ApprovalSnapshotLine[],
  factLines: ApprovalSnapshotLine[],
  diffLines: ApprovalDiffLine[],
): EvidenceBuckets {
  const factLabels = new Set([...factLines, ...diffLines].map((line) => line.label))
  return {
    changed: diffLines.filter((line) => line.changed),
    unchanged: diffLines.filter((line) => !line.changed),
    snapshotOnly: snapshotLines.filter((line) => !factLabels.has(line.label)),
  }
}

/**
 * 漂移聚合：只要有任意一行 changed=true 就算漂移。
 * 与后端 `driftStatus === 'detected'` 取或——两者任一为真都该拦批准。
 */
export function aggregatedDriftCount(diffLines: ApprovalDiffLine[]): number {
  return diffLines.filter((line) => line.changed).length
}

/** 生命周期 / 状态枚举的中文化；未知值原样返回，绝不渲染空。 */
const LIFECYCLE_LABEL_KEYS = new Map<string, string>([
  ['active', 'delivery.approvals.enums.lifecycle.active'],
  ['archived', 'delivery.approvals.enums.lifecycle.archived'],
  ['tombstoned', 'delivery.approvals.enums.lifecycle.tombstoned'],
])

/** 审批状态枚举的中文化（证据行 `当前状态=pending_approval` 这类值会出现在这里）。 */
const STATUS_LABEL_KEYS = new Map<string, string>([
  ['pending_approval', 'delivery.approvals.enums.orderStatus.pending_approval'],
  ['approved', 'delivery.approvals.enums.orderStatus.approved'],
  ['rolling', 'delivery.approvals.enums.orderStatus.rolling'],
  ['paused', 'delivery.approvals.enums.orderStatus.paused'],
  ['succeeded', 'delivery.approvals.enums.orderStatus.succeeded'],
  ['failed', 'delivery.approvals.enums.orderStatus.failed'],
  ['cancelled', 'delivery.approvals.enums.orderStatus.cancelled'],
  ['rolled_back', 'delivery.approvals.enums.orderStatus.rolled_back'],
])

/** 值形如 `pending_approval` / `active` 时按枚举翻译；其余保持原样。 */
export function readableEnumValue(t: TFunction, value: string): string {
  const lifecycleKey = LIFECYCLE_LABEL_KEYS.get(value)
  if (lifecycleKey !== undefined) return t(lifecycleKey, { defaultValue: value })
  const statusKey = STATUS_LABEL_KEYS.get(value)
  if (statusKey !== undefined) return t(statusKey, { defaultValue: value })
  return value
}

/**
 * 证据行 label 的中文化：
 * - `服务 26` / `服务 26 当前生命周期` 里的行主键 → 服务器显示名（保留行语义后缀）；
 * - `命名空间` 保持不变（值才需要解析）。
 */
export function readableLabel(label: string, resolver: ApprovalNameResolver): string {
  const rowId = serverRowIdFromLabel(label)
  if (rowId === null) return label
  const named = resolver.serverName(rowId)
  return named === null ? label : label.replace(String(rowId), () => named)
}

// 这些是后端证据投影的定位键，不是界面文案。旧版的「当前大区 / 当前小区」存的是编码，不是主键。
const NAMESPACE_LABELS = new Set(['命名空间', '来源命名空间', '目标命名空间'])

function isServerValue(label: string): boolean {
  if (label === '服务' || label === '服务器') return true
  const rowId = serverRowIdFromLabel(label)
  // 「服务 N 当前生命周期」只有标签引用服务器，值是状态枚举。
  return rowId !== null && label === `服务 ${String(rowId)}`
}

interface ServerResourcePart {
  prefix: string
  token: string
  target: ApprovalReferenceTarget | null
}

/** 只解释服务端明确给出的类型和标识；发生漂移时两列各自使用自己的业务编号。 */
export function evidenceValueTarget(
  label: string,
  value: string,
  resolver: ApprovalNameResolver,
): ApprovalReferenceTarget | ServerResourcePart[] | null {
  if (isServerValue(label)) return value === '' ? null : serverTarget(resolver, value)
  if (label === '目标' || label === '目标资源') {
    const parts = value.split(':')
    if (parts.length !== 2 || parts[1] === '') return null
    const [kind, rawId] = parts
    if (kind === 'server') {
      const ids = serverResourceIds(rawId)
      if (ids.length === 0) return null
      if (ids.length === 1) return serverTarget(resolver, ids[0])
      const tokens = rawId.split(',')
      return ids.map((id, index) => ({
        prefix: index === 0 ? `${kind}:` : ',',
        token: tokens[index],
        target: serverTarget(resolver, id),
      }))
    }
    const id = positiveId(rawId)
    if (id === null) return null
    return kind === 'change-order' || kind === 'change_order' ? orderTarget(resolver, id) : locationTarget(resolver, kind, id)
  }
  const id = positiveId(value)
  if (id === null) return null
  if (NAMESPACE_LABELS.has(label)) return locationTarget(resolver, 'namespace', id)
  if (label === '变更单') return orderTarget(resolver, id)
  return null
}

/**
 * 证据行 value 的中文化：
 * - `命名空间` 行的数字主键 → 命名空间显示名；
 * - `服务 {rowId}` 行的值本身是 serverId（已可读），补上 displayName；
 * - 生命周期 / 状态枚举 → 中文；
 * - 其余原样。
 */
export function readableValue(
  t: TFunction,
  label: string,
  value: string,
  resolver: ApprovalNameResolver,
): string {
  if (value === '') return value
  if (NAMESPACE_LABELS.has(label)) {
    const id = positiveId(value)
    const name = id === null ? null : resolver.namespaceName(id)
    return name === null ? value : t('delivery.approvals.evidence.namespaceValue', { name, id: value })
  }
  // 显示名解析器已包含业务标识，不再拼接一次，更不能用当前行号替换历史编号。
  if (isServerValue(label)) return resolver.serverName(value) ?? value
  return readableEnumValue(t, value)
}
