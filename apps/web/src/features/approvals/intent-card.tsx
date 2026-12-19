// 审批「操作意图」卡：把冻结载荷里的机器参数重组成「谁 → 对什么 → 做什么 → 目标是什么」。
//
// 为什么需要它：真实数据的证据行只有 `当前服务数=1 / 命名空间=3 / 服务 26=game-1`
// 这类当前状态快照，**目标大厅 id 只存在于冻结载荷里**，证据行与旧详情都不输出它；
// 审批人此前只能靠申请人的自由文本理由猜要批什么。本卡把 payload 参数按白名单铺出来，
// 与证据区（「目标现在怎么样」）分离但同屏。
//
// 渲染边界：payload 已由服务端集中脱敏，前端仍只按白名单取键——嵌套的 serverSnapshot
// 是 10+ 字段的完整行快照，不递归平铺，只从中取 displayName / serverId 参与名称解析。
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { ExternalLink } from 'lucide-react'

import type { ApprovalRequest } from '@beacon/contracts'

import { Collapsible, CollapsibleContent, CollapsibleTrigger, SectionLabel } from '@beacon/ui'

import { composeServerLabel, embeddedServerEntries, type ApprovalNameResolver } from './name-resolution'
import { APPROVAL_LABEL_GRID } from './layout'

/** 参数表的单行。 */
export interface IntentParam {
  key: string
  label: string
  value: string
}

/** 意图卡模型：纯函数产出，便于单测与列表行复用。 */
export interface IntentModel {
  /** 一句话意图；无 payload 时回落调用方给的既有摘要文案 */
  sentence: string
  /** 白名单内的决策参数（有序） */
  params: IntentParam[]
  /** 未收录进白名单的参数，默认折叠在「更多参数」里 */
  extraParams: IntentParam[]
  /** 交付变更单号（存在时渲染 `/changes?order=<id>` 深链） */
  changeOrderId: number | null
}

/**
 * 参数白名单：key → i18n 键。
 *
 * 只收「有决策价值」的键——审批人要判断的是批什么、对谁、多大范围；
 * `clientIP` / `operator` / `operationKey` / `schemaVersion` / 各类哈希属于元信息，
 * 不进参数表（元信息在详情底部固定一行）。未收录的键折叠进「更多参数」而不是丢弃。
 */
const PARAM_LABELS = new Map<string, string>([
  ['targetId', 'target'],
  ['targetKind', 'targetKind'],
  ['targetType', 'targetType'],
  ['serverId', 'server'],
  ['serverIds', 'servers'],
  ['serverRowId', 'server'],
  ['serverRowIds', 'servers'],
  ['isDefaultEntry', 'isDefaultEntry'],
  ['archiveReason', 'archiveReason'],
  ['reason', 'reason'],
  ['orderId', 'order'],
  ['batchNo', 'batch'],
  ['expectedStatus', 'expectedStatus'],
  ['expectedVersion', 'expectedVersion'],
  ['expectedLifecycle', 'expectedLifecycle'],
  ['forceUnbindOccupier', 'forceUnbindOccupier'],
  ['identityId', 'identity'],
  ['namespaceId', 'namespace'],
  ['namespaceCode', 'namespaceCode'],
  ['changeId', 'change'],
  ['draining', 'draining'],
  ['mode', 'mode'],
])

/** 元信息键：既不进参数表也不进「更多参数」——它们属于详情底部的机器元信息行。 */
const META_KEYS = new Set([
  'clientIP',
  'clientIp',
  'operator',
  'operationKey',
  'operationKind',
  'schemaVersion',
  'requestId',
  'snapshotHash',
  'payloadHash',
  'frozenPayloadSha256',
  'sha256',
])

/** 白名单顺序：先目标，再主体服务器，再动作修饰，最后其它。 */
const PARAM_ORDER = [
  'orderId',
  'batchNo',
  'targetId',
  'targetKind',
  'targetType',
  'serverId',
  'serverIds',
  'serverRowId',
  'serverRowIds',
  'identityId',
  'namespaceId',
  'namespaceCode',
  'changeId',
  'isDefaultEntry',
  'draining',
  'mode',
  'forceUnbindOccupier',
  'expectedStatus',
  'expectedVersion',
  'expectedLifecycle',
  'archiveReason',
  'reason',
]

function readString(payload: Record<string, unknown>, key: string): string | null {
  const raw = payload[key]
  return typeof raw === 'string' && raw !== '' ? raw : null
}

function readNumber(payload: Record<string, unknown>, key: string): number | null {
  const raw = payload[key]
  return typeof raw === 'number' && Number.isFinite(raw) ? raw : null
}

function readBoolean(payload: Record<string, unknown>, key: string): boolean | null {
  const raw = payload[key]
  return typeof raw === 'boolean' ? raw : null
}

function readNumberArray(payload: Record<string, unknown>, key: string): number[] {
  const raw = payload[key]
  if (!Array.isArray(raw)) return []
  return raw.filter((item): item is number => typeof item === 'number')
}

/** targetKind 的中文名（目标类型本身也是机器枚举，直接摆给审批人等于没解释）。 */
export function targetKindLabel(t: TFunction, kind: string | null): string | null {
  if (kind === null) return null
  return t(`delivery.approvals.intent.targetKinds.${kind}`, { defaultValue: kind })
}

/** 目标展示：解析到显示名就用名，否则回落 `{目标类型} #{id}` / `#{id}`。 */
export function describeTarget(
  t: TFunction,
  resolver: ApprovalNameResolver,
  kind: string | null,
  id: number | null,
): string | null {
  if (id === null) return null
  const named = resolver.targetName(kind, id)
  if (named !== null) return named
  const kindText = targetKindLabel(t, kind)
  return kindText === null ? `#${String(id)}` : `${kindText} #${String(id)}`
}

/**
 * 服务器展示：优先 payload 内嵌快照的 displayName（零额外请求），
 * 其次按 rowId / serverId 查解析层；列表超过 3 台时收敛为「N 台服务器」。
 */
function describeServers(
  t: TFunction,
  resolver: ApprovalNameResolver,
  payload: Record<string, unknown>,
): string | null {
  const named: string[] = []
  const rowIds = [...readNumberArray(payload, 'serverIds'), ...readNumberArray(payload, 'serverRowIds')]
  for (const id of rowIds) {
    const label = resolver.serverName(id)
    if (label !== null) named.push(label)
  }
  const singleServerId = readString(payload, 'serverId')
  if (singleServerId !== null) {
    const label = resolver.serverName(singleServerId)
    if (label !== null) named.push(label)
  }
  const singleRowId = readNumber(payload, 'serverRowId')
  if (singleRowId !== null) {
    const label = resolver.serverName(singleRowId)
    if (label !== null) named.push(label)
  }
  // 内嵌快照（server / serverSnapshot）自带 displayName：resolver 已优先采用，
  // 这里再兜一层是为了 serverIds 与快照条数不一致时仍能给出可读名
  for (const entry of embeddedServerEntries(payload)) {
    const label = composeServerLabel(entry.displayName, entry.serverId)
    if (label !== null) named.push(label)
  }
  const unique = [...new Set(named)].filter((item) => item !== '')
  if (unique.length === 0) return null
  if (unique.length <= 3) return unique.join(t('delivery.approvals.intent.listSeparator'))
  return t('delivery.approvals.intent.serverCount', { count: unique.length })
}

/** 单台服务器（move / archive / draining 这类以一台为目标的模板）。 */
function describeSingleServer(
  t: TFunction,
  resolver: ApprovalNameResolver,
  payload: Record<string, unknown>,
  row: ApprovalRequest,
): string | null {
  const snapshotServerId = readString(payload, 'serverId')
  if (snapshotServerId !== null) {
    const label = resolver.serverName(snapshotServerId)
    if (label !== null) return label
  }
  for (const embedded of embeddedServerEntries(payload)) {
    const label = composeServerLabel(embedded.displayName, embedded.serverId)
    if (label !== null) return label
  }
  const rowId = readNumber(payload, 'serverRowId')
  if (rowId !== null) {
    const label = resolver.serverName(rowId)
    if (label !== null) return label
  }
  // resourceType=server 时 resourceId 就是业务 serverId（game-1 本身已可读）
  if (row.resourceType === 'server' && row.resourceId !== '') {
    return resolver.serverName(row.resourceId) ?? row.resourceId
  }
  if (row.resourceId !== '') return row.resourceId
  return describeServers(t, resolver, payload)
}

function describeBooleanParam(t: TFunction, value: boolean): string {
  return value ? t('delivery.approvals.intent.booleanYes') : t('delivery.approvals.intent.booleanNo')
}

/** 参数值渲染：机器枚举 / id / 布尔一律换成审批人能看懂的东西。 */
function renderParamValue(
  t: TFunction,
  resolver: ApprovalNameResolver,
  key: string,
  raw: unknown,
  payload: Record<string, unknown>,
): string | null {
  if (raw === null || raw === undefined) return null
  if (typeof raw === 'boolean') return describeBooleanParam(t, raw)
  if (typeof raw === 'number') {
    if (key === 'orderId') return `#${String(raw)}`
    if (key === 'namespaceId') return resolver.namespaceName(raw) ?? `#${String(raw)}`
    if (key === 'targetId') return describeTarget(t, resolver, readString(payload, 'targetKind'), raw)
    if (key === 'serverRowId') return resolver.serverName(raw) ?? String(raw)
    return String(raw)
  }
  if (typeof raw === 'string') {
    if (raw === '') return null
    if (key === 'targetKind' || key === 'targetType') return targetKindLabel(t, raw) ?? raw
    if (key === 'serverId') return resolver.serverName(raw) ?? raw
    if (key === 'identityId') return raw.length > 16 ? `${raw.slice(0, 12)}…` : raw
    if (key === 'orderId') return `#${raw}`
    if (key === 'expectedStatus' || key === 'expectedLifecycle') {
      return t(`delivery.approvals.status.${raw}`, { defaultValue: raw })
    }
    if (key === 'draining') return raw
    return raw
  }
  if (Array.isArray(raw)) {
    const numbers = raw.filter((item): item is number => typeof item === 'number')
    if (numbers.length > 0) {
      if (key === 'serverIds' || key === 'serverRowIds') {
        const names = numbers.map((id) => resolver.serverName(id) ?? String(id))
        if (names.length <= 3) return names.join(t('delivery.approvals.intent.listSeparator'))
        return t('delivery.approvals.intent.serverCount', { count: names.length })
      }
      return numbers.join(t('delivery.approvals.intent.listSeparator'))
    }
    const strings = raw.filter((item): item is string => typeof item === 'string')
    if (strings.length > 0) return strings.join(t('delivery.approvals.intent.listSeparator'))
    return null
  }
  // 嵌套对象（serverSnapshot / server）不递归平铺：只由名称解析层取 displayName 参与渲染
  return null
}

/** 参数表构建：白名单有序 + 未收录键折叠。 */
function buildParams(
  t: TFunction,
  resolver: ApprovalNameResolver,
  payload: Record<string, unknown>,
): { params: IntentParam[]; extraParams: IntentParam[] } {
  const params: IntentParam[] = []
  const extraParams: IntentParam[] = []
  const seen = new Set<string>()
  const push = (target: IntentParam[], key: string) => {
    if (seen.has(key)) return
    const labelKey = PARAM_LABELS.get(key)
    if (labelKey === undefined) return
    const value = renderParamValue(t, resolver, key, payload[key], payload)
    if (value === null) return
    seen.add(key)
    target.push({
      key,
      label: t(`delivery.approvals.intent.params.${labelKey}`),
      value,
    })
  }
  for (const key of PARAM_ORDER) push(params, key)
  // 未收录但有值的键：机器可读但决策价值不明，折叠展示而不是静默丢弃
  for (const key of Object.keys(payload)) {
    if (seen.has(key) || META_KEYS.has(key) || PARAM_LABELS.has(key)) continue
    const value = renderParamValue(t, resolver, key, payload[key], payload)
    if (value === null) continue
    seen.add(key)
    extraParams.push({ key, label: key, value })
  }
  return { params, extraParams }
}

/**
 * 一句话意图模板：按 operationKind 取模板，参数取自 payload 与名称解析。
 *
 * 覆盖生产实测的 TOP 操作分布（delivery.* 占绝对大头，其次 identity / topology /
 * file / server）。未收录的 kind 走通用形态「操作中文名 · 资源」，绝不因为新操作上线就不显示。
 */
function buildSentence(
  t: TFunction,
  resolver: ApprovalNameResolver,
  row: ApprovalRequest,
  payload: Record<string, unknown>,
  fallback: string,
): string {
  const kind = row.operationKind
  const template = (name: string, vars: Record<string, string>): string =>
    t(`delivery.approvals.intent.templates.${name}`, vars)
  const orderId = readNumber(payload, 'orderId') ?? (row.resourceType === 'change-order' ? Number.parseInt(row.resourceId, 10) : null)
  const order = orderId !== null && Number.isInteger(orderId) ? `#${String(orderId)}` : null
  const target = describeTarget(t, resolver, readString(payload, 'targetKind'), readNumber(payload, 'targetId'))
  const server = describeSingleServer(t, resolver, payload, row)
  const servers = describeServers(t, resolver, payload)
  const namespace =
    resolver.namespaceName(readNumber(payload, 'namespaceId') ?? row.namespaceId) ??
    readString(payload, 'namespaceCode') ??
    row.resourceId
  const identity = readString(payload, 'identityId') ?? row.resourceId

  switch (kind) {
    // ---- 交付：变更单号是唯一能看到变更内容的入口，模板必须带上它 ----
    case 'delivery.approve':
      return order !== null ? template('deliveryApprove', { order }) : fallback
    case 'delivery.resume':
      return order !== null ? template('deliveryResume', { order }) : fallback
    case 'delivery.confirm_batch': {
      const batch = readNumber(payload, 'batchNo')
      if (order === null) return fallback
      return batch !== null ? template('deliveryConfirmBatch', { order, batch: String(batch) }) : template('deliveryConfirmBatchNoBatch', { order })
    }
    case 'delivery.rollback':
      return order !== null ? template('deliveryRollback', { order }) : fallback
    case 'delivery.rollback_finish':
      return order !== null ? template('deliveryRollbackFinish', { order }) : fallback
    case 'delivery.draft_delete':
      return order !== null ? template('deliveryDraftDelete', { order }) : fallback
    // ---- 身份 ----
    case 'identity.approve':
      return template('identityApprove', { identity })
    case 'identity.unbind':
      return template('identityUnbind', { identity })
    case 'identity.enable':
      return template('identityEnable', { identity })
    case 'identity.resolve_conflict':
      return template('identityResolveConflict', { identity })
    case 'identity.allow_reapply':
      return template('identityAllowReapply', { identity })
    // ---- 拓扑 ----
    case 'topology.server_assign':
      return servers !== null
        ? template('topologyServerAssign', { servers, target: target ?? t('delivery.approvals.intent.targetUnassigned') })
        : fallback
    case 'topology.lobby_member.move':
      return server !== null
        ? template('topologyLobbyMemberMove', { server, target: target ?? t('delivery.approvals.intent.targetUnassigned') })
        : fallback
    case 'topology.server_rezone':
      return servers !== null
        ? template('topologyServerRezone', { servers, target: target ?? t('delivery.approvals.intent.targetUnassigned') })
        : fallback
    case 'topology.default_entry.change': {
      const value = readBoolean(payload, 'isDefaultEntry')
      if (server === null || value === null) return fallback
      return value
        ? template('topologyDefaultEntrySet', { server })
        : template('topologyDefaultEntryUnset', { server })
    }
    case 'topology.draining.disable':
      return server !== null ? template('topologyDrainingDisable', { server }) : fallback
    // ---- 文件 ----
    case 'file.import': {
      const filename = readString(payload, 'targetId') ?? readString(payload, 'path') ?? row.resourceId
      return template('fileImport', { target: filename })
    }
    // ---- 生命周期 ----
    case 'server.archive':
      return server !== null ? template('serverArchive', { server }) : fallback
    case 'server.restore':
      return server !== null ? template('serverRestore', { server }) : fallback
    case 'server.permanent_delete':
      return server !== null ? template('serverPermanentDelete', { server }) : fallback
    case 'namespace.archive':
      return template('namespaceArchive', { namespace })
    case 'namespace.restore':
      return template('namespaceRestore', { namespace })
    case 'namespace.permanent_delete':
      return template('namespacePermanentDelete', { namespace })
    // ---- 凭据 / MCP ----
    case 'mcp.client.create':
      return template('mcpClientCreate', { client: readString(payload, 'name') ?? row.resourceId })
    case 'mcp.client.rotate':
      return template('mcpClientRotate', { client: readString(payload, 'name') ?? row.resourceId })
    case 'credential.create':
      return template('credentialCreate', { name: readString(payload, 'name') ?? row.resourceId })
    case 'credential.rotate':
      return template('credentialRotate', { name: readString(payload, 'name') ?? row.resourceId })
    default:
      return fallback
  }
}

/**
 * 构建意图模型。
 *
 * @param row 审批申请（详情投影带 frozenPayload；列表行没有，走 fallback）
 * @param fallback 无 payload / 模板不覆盖时的既有摘要文案（operationKind 中文化 + 资源）
 */
export function buildIntentModel(
  t: TFunction,
  resolver: ApprovalNameResolver,
  row: ApprovalRequest,
  fallback: string,
): IntentModel {
  const payload = row.frozenPayload
  const hasPayload = payload !== undefined && Object.keys(payload).length > 0
  if (!hasPayload) {
    return { sentence: fallback, params: [], extraParams: [], changeOrderId: null }
  }
  const { params, extraParams } = buildParams(t, resolver, payload)
  const rawOrderId = readNumber(payload, 'orderId')
  const orderFromResource =
    row.resourceType === 'change-order' ? Number.parseInt(row.resourceId, 10) : Number.NaN
  const changeOrderId = Number.isInteger(rawOrderId)
    ? rawOrderId
    : Number.isInteger(orderFromResource)
      ? orderFromResource
      : null
  return {
    sentence: buildSentence(t, resolver, row, payload, fallback),
    params,
    extraParams,
    changeOrderId,
  }
}

/**
 * 列表行的**简短语义摘要**（列表没有 payload，只有 resourceType / resourceId）。
 *
 * 与详情意图卡的分工：详情要「谁 → 对什么 → 做什么 → 目标是什么」，列表只求一行看明白在干什么，
 * 所以只渲染动作动词 + 资源，目标部分省略（详情去看）。
 *
 * 只在 `safeSummary` 是后端回落串时启用——人写摘要（如「提审变更单 #5002：经济系统配置调优」）
 * 信息量更大，原文优先。回落串的两处机器感都要去掉：原始 operationKind 换中文（由调用方传入
 * 已翻译的 label），`resourceType/resourceId` 前缀换成可读资源名。
 */
const LIST_SUMMARY_TEMPLATES = new Map<string, string>([
  ['delivery.approve', 'delivery.approvals.intent.listTemplates.deliveryApprove'],
  ['delivery.resume', 'delivery.approvals.intent.listTemplates.deliveryResume'],
  ['delivery.confirm_batch', 'delivery.approvals.intent.listTemplates.deliveryConfirmBatch'],
  ['delivery.rollback', 'delivery.approvals.intent.listTemplates.deliveryRollback'],
  ['delivery.rollback_finish', 'delivery.approvals.intent.listTemplates.deliveryRollbackFinish'],
  ['delivery.draft_delete', 'delivery.approvals.intent.listTemplates.deliveryDraftDelete'],
  ['topology.lobby_member.move', 'delivery.approvals.intent.listTemplates.lobbyMemberMove'],
  ['server.archive', 'delivery.approvals.intent.listTemplates.serverArchive'],
  ['server.restore', 'delivery.approvals.intent.listTemplates.serverRestore'],
  ['server.permanent_delete', 'delivery.approvals.intent.listTemplates.serverPermanentDelete'],
  ['topology.draining.disable', 'delivery.approvals.intent.listTemplates.drainingDisable'],
])

/** 资源展示：server 类资源过一遍名称解析，其余直接用 resourceId（业务 id 本身可读）。 */
function listResource(resolver: ApprovalNameResolver, row: ApprovalRequest): string {
  if (row.resourceId === '') return ''
  if (row.resourceType === 'server') return resolver.serverName(row.resourceId) ?? row.resourceId
  return row.resourceId
}

/**
 * @param operationName 已翻译的操作中文名；字典未收录时为 null（此时退回后端原文摘要，不硬造）
 */
export function buildListSummary(
  t: TFunction,
  resolver: ApprovalNameResolver,
  row: ApprovalRequest,
  operationName: string | null,
): string {
  const templateKey = LIST_SUMMARY_TEMPLATES.get(row.operationKind)
  const resource = listResource(resolver, row)
  if (templateKey !== undefined) {
    return t(templateKey, { resource })
  }
  if (operationName === null) return row.safeSummary
  // 通用形态：操作中文名 + 资源；不再拼 `类型/` 前缀（那正是要看不懂的机器尾巴）
  return resource === '' ? operationName : `${operationName} ${resource}`
}

interface IntentCardProps {
  row: ApprovalRequest
  resolver: ApprovalNameResolver
  /** 无 payload / 未覆盖模板时的一句话回落文案 */
  fallbackSentence: string
  /** 外部已算好的模型（详情面板把同一模型用作面板标题，避免重复构建） */
  model?: IntentModel
  /** 一句话已提为面板级标题时置 true，卡内不再重复渲染同一句 */
  hideSentence?: boolean
}

/**
 * 操作意图卡（详情第一屏，过期横幅之下、证据之上）：
 * 一句话意图 + 参数表 + 执行前校验说明（preconditionSummary）。
 */
export default function IntentCard({ row, resolver, fallbackSentence, model, hideSentence = false }: IntentCardProps) {
  const { t } = useTranslation()
  const computed = useMemo(
    () => buildIntentModel(t, resolver, row, fallbackSentence),
    [t, resolver, row, fallbackSentence],
  )
  const resolved = model ?? computed
  return (
    <section data-slot="approval-intent-card" className="grid gap-2 rounded-lg border border-border bg-surface-2/60 px-3 py-2.5">
      <div className="flex items-start gap-2">
        <SectionLabel>{t('delivery.approvals.intent.title')}</SectionLabel>
      </div>
      {hideSentence ? null : (
        <p data-slot="approval-intent-sentence" className="text-sm font-medium leading-5 text-ink-1">
          {resolved.sentence}
        </p>
      )}
      {/* 变更单深链：delivery 类 pending_approval 下事实行为空，这是审批人看到变更内容的唯一通道 */}
      {resolved.changeOrderId !== null ? (
        <a
          data-slot="approval-intent-change-order-link"
          className="inline-flex w-fit items-center gap-1 text-xs text-brand underline-offset-2 hover:underline"
          href={`/changes?order=${String(resolved.changeOrderId)}`}
        >
          {t('delivery.approvals.intent.openChangeOrder', { order: `#${String(resolved.changeOrderId)}` })}
          <ExternalLink className="size-3" aria-hidden />
        </a>
      ) : null}
      {resolved.params.length > 0 ? (
        <dl data-slot="approval-intent-params" className="grid gap-1 text-sm">
          {resolved.params.map((param) => (
                <div className={APPROVAL_LABEL_GRID} key={param.key}>
              <dt className="text-ink-3">{param.label}</dt>
              <dd className="break-all text-ink-1">{param.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
      {resolved.extraParams.length > 0 ? (
        <Collapsible className="gap-1">
          <CollapsibleTrigger level="plain">
            {t('delivery.approvals.intent.moreParams', { count: resolved.extraParams.length })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <dl className="grid gap-1">
              {resolved.extraParams.map((param) => (
            <div className={APPROVAL_LABEL_GRID} key={param.key}>
                  <dt className="font-mono text-[11px] text-ink-4">{param.label}</dt>
                  <dd className="break-all text-ink-2">{param.value}</dd>
                </div>
              ))}
            </dl>
          </CollapsibleContent>
        </Collapsible>
      ) : null}
      {row.preconditionSummary !== undefined && row.preconditionSummary !== '' ? (
        <p data-slot="approval-precondition" className="text-xs leading-5 text-ink-3">
          {t('delivery.approvals.intent.precondition', { text: row.preconditionSummary })}
        </p>
      ) : null}
    </section>
  )
}
