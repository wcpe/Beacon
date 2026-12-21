// 审批「操作意图」卡：把冻结载荷里的机器参数重组成「谁 → 对什么 → 做什么 → 目标是什么」。
//
// 为什么需要它：真实数据的证据行只有 `当前服务数=1 / 命名空间=3 / 服务 26=game-1`
// 这类当前状态快照，**目标大厅 id 只存在于冻结载荷里**，证据行与旧详情都不输出它；
// 审批人此前只能靠申请人的自由文本理由猜要批什么。本卡把 payload 参数按白名单铺出来，
// 与证据区（「目标现在怎么样」）分离但同屏。
//
// 渲染边界：payload 已由服务端集中脱敏，前端仍只按白名单取键——嵌套的 serverSnapshot
// 是 10+ 字段的完整行快照，不递归平铺，只从中取 displayName / serverId 参与名称解析。
import { Fragment, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'

import type { ApprovalRequest } from '@beacon/contracts'

import { Collapsible, CollapsibleContent, CollapsibleTrigger, SectionLabel } from '@beacon/ui'

import ApprovalPages from './approval-pages'
import { ApprovalReference } from './approval-reference'
import { APPROVAL_LABEL_GRID } from './layout'
import { composeServerLabel, embeddedServerEntries, serverResourceIds, type ApprovalNameResolver } from './name-resolution'
import { locationTarget, orderTarget, positiveId, serverTarget, type ApprovalReferenceTarget } from './reference-model'

/** 保留原始标识和逐项文案，不能从翻译后的计数、显示名或分隔符反推标识。 */
interface IntentReference {
  id: number | string
  text: string
  target: ApprovalReferenceTarget | null
}

/** 参数表的单行。 */
export interface IntentParam {
  key: string
  label: string
  value: string
  references?: IntentReference[]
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

const SERVER_KEYS = ['serverId', 'serverIds', 'serverRowId', 'serverRowIds']
const INLINE_SERVER_LIMIT = 3

/** 数字是行号，字符串是业务标识；显式行号字段即使以十进制字符串传输也只按行号处理。 */
function serverIds(key: string, raw: unknown): (number | string)[] {
  if (key === 'targetId' && typeof raw === 'string') return serverResourceIds(raw)
  const items: unknown[] = Array.isArray(raw) ? raw : [raw]
  const rowsOnly = key === 'serverRowId' || key === 'serverRowIds'
  return items.flatMap((item): (number | string)[] => {
    if (!rowsOnly && typeof item === 'string' && item !== '' && !item.includes(',')) return [item]
    const rowId = positiveId(item)
    return rowId === null ? [] : [rowId]
  })
}

function serverSummary(t: TFunction, names: string[]): string {
  return names.length > INLINE_SERVER_LIMIT
    ? t('delivery.approvals.intent.serverCount', { count: names.length })
    : names.join(t('delivery.approvals.intent.listSeparator'))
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

/** 缺失或不合法的目标不代表取消归属；只有分配和迁移允许显式空类型配零编号。 */
function topologyTarget(
  t: TFunction,
  resolver: ApprovalNameResolver,
  operation: string,
  payload: Record<string, unknown>,
): string | null {
  const kind = payload.targetKind ?? payload.targetType
  if (kind === '' && (payload.targetId === 0 || payload.targetId === '0')) {
    return operation === 'topology.server_assign' || operation === 'topology.lobby_member.move'
      ? t('delivery.approvals.intent.targetUnassigned')
      : null
  }
  if (kind !== 'zone' && kind !== 'region' && kind !== 'bc_cluster' && kind !== 'lobby_cluster' && kind !== 'shared_pool') return null
  return describeTarget(t, resolver, kind, positiveId(payload.targetId))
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
  const named = new Map<number | string, string>()
  for (const key of SERVER_KEYS) {
    for (const id of serverIds(key, payload[key])) {
      const label = resolver.serverName(id)
      if (label !== null) named.set(resolver.serverRef(id)?.serverId ?? id, label)
    }
  }
  // 同一台服可能在参数中给行号、快照中给业务编号。按标识合并，而不是按显示名去重。
  for (const entry of embeddedServerEntries(payload)) {
    const id = entry.serverId ?? entry.rowId
    if (id === null) continue
    if (entry.serverId !== null && entry.rowId !== null) named.delete(entry.rowId)
    const label = entry.displayName === null ? resolver.serverName(id) : composeServerLabel(entry.displayName, entry.serverId)
    if (label !== null) named.set(id, label)
  }
  return named.size === 0 ? null : serverSummary(t, [...named.values()])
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
  if (row.resourceType === 'server' && row.resourceId !== '') return listResource(resolver, row)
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
    if (key === 'targetId' && positiveId(raw) !== null) return describeTarget(t, resolver, readString(payload, 'targetKind'), raw)
    return String(raw)
  }
  if (typeof raw === 'string') {
    if (raw === '') return null
    if (key === 'targetKind' || key === 'targetType') return targetKindLabel(t, raw) ?? raw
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
    if (numbers.length > 0) return numbers.join(t('delivery.approvals.intent.listSeparator'))
    const strings = raw.filter((item): item is string => typeof item === 'string')
    if (strings.length > 0) return strings.join(t('delivery.approvals.intent.listSeparator'))
    return null
  }
  // 嵌套对象（serverSnapshot / server）不递归平铺：只由名称解析层取 displayName 参与渲染
  return null
}

/** 只有白名单中的明确标识能生成引用；「更多参数」永远不走这里。 */
function intentParamValue(
  t: TFunction,
  resolver: ApprovalNameResolver,
  key: string,
  payload: Record<string, unknown>,
): Pick<IntentParam, 'value' | 'references'> | null {
  const raw = payload[key]
  const kind = key === 'targetId' ? readString(payload, 'targetKind') ?? readString(payload, 'targetType') : null
  if (SERVER_KEYS.includes(key) || kind === 'server') {
    const references = serverIds(key, raw).map((id) => ({
      id,
      text: resolver.serverName(id) ?? String(id),
      target: serverTarget(resolver, id),
    }))
    if (references.length > 0) return { value: serverSummary(t, references.map((ref) => ref.text)), references }
  }
  const value = renderParamValue(t, resolver, key, raw, payload)
  if (value === null) return null
  const id = positiveId(raw)
  if (id === null) return { value }
  let target: ApprovalReferenceTarget | null = null
  if (key === 'orderId' || kind === 'change_order' || kind === 'change-order') target = orderTarget(resolver, id)
  else if (key === 'namespaceId') target = locationTarget(resolver, 'namespace', id)
  else if (kind !== null) target = locationTarget(resolver, kind, id)
  if (target === null) return { value }
  const text = 'name' in target ? target.name : value
  return { value: text, references: [{ id, text, target }] }
}

/** 参数表构建：白名单有序 + 未收录键折叠。 */
function buildParams(
  t: TFunction,
  resolver: ApprovalNameResolver,
  payload: Record<string, unknown>,
  target: string | null = null,
): { params: IntentParam[]; extraParams: IntentParam[] } {
  const params: IntentParam[] = []
  const extraParams: IntentParam[] = []
  // 归档等申请可能只带快照；只取标识，不递归展示服务器快照，也不重复已列出的服务器。
  const fields = SERVER_KEYS.some((key) => serverIds(key, payload[key]).length > 0)
    ? payload
    : { ...payload, serverIds: embeddedServerEntries(payload).map((entry) => entry.rowId ?? entry.serverId) }
  for (const key of PARAM_ORDER) {
    const labelKey = PARAM_LABELS.get(key)
    if (labelKey === undefined) continue
    const param = intentParamValue(t, resolver, key, fields)
    if (param === null) continue
    if (key === 'targetId' && target !== null) param.value = target
    params.push({ key, label: t(`delivery.approvals.intent.params.${labelKey}`), ...param })
  }
  // 未收录但有值的键：机器可读但决策价值不明，折叠展示而不是静默丢弃
  for (const key of Object.keys(payload)) {
    if (META_KEYS.has(key) || PARAM_LABELS.has(key)) continue
    const value = renderParamValue(t, resolver, key, payload[key], payload)
    if (value !== null) extraParams.push({ key, label: key, value })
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
  orderId: number | null,
  target: string | null,
): string {
  const kind = row.operationKind
  const template = (name: string, vars: Record<string, string>): string =>
    t(`delivery.approvals.intent.templates.${name}`, vars)
  const order = orderId === null ? null : `#${String(orderId)}`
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
      return servers !== null && target !== null ? template('topologyServerAssign', { servers, target }) : fallback
    case 'topology.lobby_member.move':
      return server !== null && target !== null ? template('topologyLobbyMemberMove', { server, target }) : fallback
    case 'topology.server_rezone':
      return servers !== null && target !== null ? template('topologyServerRezone', { servers, target }) : fallback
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
  const isOrder = row.resourceType === 'change-order' || row.resourceType === 'change_order'
  const changeOrderId = positiveId(payload?.orderId) ?? (isOrder ? positiveId(row.resourceId) : null)
  if (payload === undefined || Object.keys(payload).length === 0) {
    // 旧申请没有冻结参数时仍保留摘要，只为能确认身份的服务器补充查询入口。
    const ids = row.resourceType === 'server' ? serverResourceIds(row.resourceId) : []
    const params = ids.some((id) => resolver.serverRef(id) !== null) ? buildParams(t, resolver, { serverIds: ids }).params : []
    return { sentence: fallback, params, extraParams: [], changeOrderId }
  }
  const target = topologyTarget(t, resolver, row.operationKind, payload)
  const { params, extraParams } = buildParams(t, resolver, payload, target)
  return {
    sentence: buildSentence(t, resolver, row, payload, fallback, changeOrderId, target),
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
  if (row.resourceType === 'server') {
    const ids = serverResourceIds(row.resourceId)
    if (ids.length > 0) return ids.map((id) => resolver.serverName(id) ?? String(id)).join(',')
  }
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

/** 折叠时不创建每台服务器的触发器。 */
function ParamReferences({ references }: { references: IntentReference[] }) {
  const { t } = useTranslation()
  const separator = t('delivery.approvals.intent.listSeparator')
  return references.map(({ id, target, text }, index) => (
    <Fragment key={`${String(id)}:${String(index)}`}>
      {index > 0 ? separator : null}
      <ApprovalReference token={String(id)} target={target}>{text}</ApprovalReference>
    </Fragment>
  ))
}

function ParamValue({ param }: { param: IntentParam }) {
  const { t } = useTranslation()
  const { references, value } = param
  if (!references?.length) return value
  if (references.length <= INLINE_SERVER_LIMIT) return <ParamReferences references={references} />
  return (
    <Collapsible className="min-w-0 gap-1">
      <CollapsibleTrigger level="plain">
        {value}
        <span className="group-data-[state=open]/trigger:hidden"> · {t('delivery.approvals.reference.showServers')}</span>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ApprovalPages items={references}>
          {(visible) => <ParamReferences references={visible} />}
        </ApprovalPages>
      </CollapsibleContent>
    </Collapsible>
  )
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
  const resolved = useMemo(
    () => model ?? buildIntentModel(t, resolver, row, fallbackSentence),
    [model, t, resolver, row, fallbackSentence],
  )
  const order = resolved.changeOrderId === null ? null : orderTarget(resolver, resolved.changeOrderId)
  return (
    <section key={row.requestId} data-slot="approval-intent-card" className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface-2/60 px-3 py-2.5">
      <div className="flex items-start gap-2">
        <SectionLabel>{t('delivery.approvals.intent.title')}</SectionLabel>
      </div>
      {hideSentence ? null : (
        <p data-slot="approval-intent-sentence" className="text-sm font-medium leading-5 text-ink-1">
          {resolved.sentence}
        </p>
      )}
      {/* 历史单据即使没有载荷和事实行，仍可从可靠的资源编号打开变更单。 */}
      {order?.kind === 'change-order' ? (
        <ApprovalReference
          data-slot="approval-intent-change-order-link"
          className="w-fit text-xs"
          token={String(order.id)}
          target={order}
        >
          {t('delivery.approvals.intent.openChangeOrder', { order: `#${String(order.id)}` })}
        </ApprovalReference>
      ) : null}
      {resolved.params.length > 0 ? (
        <dl data-slot="approval-intent-params" className="grid gap-1 text-sm">
          {resolved.params.map((param) => (
            <div className={APPROVAL_LABEL_GRID} key={param.key}>
              <dt className="text-ink-3">{param.label}</dt>
              <dd className="min-w-0 break-all text-ink-1"><ParamValue param={param} /></dd>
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
                  <dt className="min-w-0 break-all font-mono text-[11px] text-ink-4">{param.label}</dt>
                  <dd className="min-w-0 break-all text-ink-2">{param.value}</dd>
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
