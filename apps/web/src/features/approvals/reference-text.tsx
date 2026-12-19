// 审批自由文本里的机器标识富化。
//
// 理由与时间线是审批人真正在读的自然语言，但里面常混着 `apr_3ace…` 这类审批编号、
// `zone_id=1` / `server_id=26` 这类机器标识：编号点不开、id 看不出指的是谁。
// 这里做一次纯展示层的就地替换：
//   - `apr_*` 编号 → 指向该申请的深链（当前申请自身的编号不渲染自链接）；
//   - `zone_id` / `server_id` / `namespace_id` / `region_id` / `bc_cluster_id` /
//     `lobby_cluster_id` → 经名称解析器换成可读名，解析不到时原样保留 token。
// 只替换、不丢信息：原 token 始终保留在悬浮标题里，方便核对与复制。
import { Fragment, type ReactNode } from 'react'
import { Link } from 'react-router-dom'

import type { ApprovalNameResolver } from './name-resolution'

interface ReferenceTextProps {
  text: string
  resolver: ApprovalNameResolver
  /** 当前申请编号：自身编号不再渲染成自链接 */
  currentRequestId?: string
}

/** 一条匹配：审批编号，或 `kind=id` 形态的机器标识。 */
interface RefMatch {
  start: number
  end: number
  token: string
  approvalId?: string
  targetKind?: string
  targetId?: number | string
}

// 审批编号：apr_ 开头即可（apr_change_9101 / apr_ia_9200 并不都是纯十六进制）
const APPROVAL_ID = /\bapr_[A-Za-z0-9_]+\b/g
// 拓扑 / 命名空间标识：zone_id=1、zoneId: 30、bc-cluster_id=10……
const TOPOLOGY_ID =
  /\b(zone|region|namespace|bc[_-]?cluster|lobby[_-]?cluster)[_-]?id\s*[=:＝：]\s*(\d+)(?![A-Za-z0-9_])/gi
// 服务器标识：server_id=26（行主键）或 server_id=game-1（业务 id）
const SERVER_ID = /\bserver[_-]?id\s*[=:＝：]\s*([A-Za-z0-9_-]+)/gi

/** 把 `bc-cluster` / `lobby_cluster` 之类的写法归一到解析器认识的 kind。 */
function normalizeTargetKind(raw: string): string {
  return raw.toLowerCase().replaceAll('-', '_')
}

function collectMatches(text: string): RefMatch[] {
  const matches: RefMatch[] = []
  for (const match of text.matchAll(APPROVAL_ID)) {
    matches.push({
      start: match.index,
      end: match.index + match[0].length,
      token: match[0],
      approvalId: match[0],
    })
  }
  // 拆成两条正则而不是一条交替：交替里「哪个捕获组有值」在运行时是 undefined，
  // 类型上却当 string，判空容易把拓扑分支误判成 server 分支。
  for (const match of text.matchAll(TOPOLOGY_ID)) {
    matches.push({
      start: match.index,
      end: match.index + match[0].length,
      token: match[0],
      targetKind: normalizeTargetKind(match[1]),
      targetId: Number.parseInt(match[2], 10),
    })
  }
  for (const match of text.matchAll(SERVER_ID)) {
    matches.push({
      start: match.index,
      end: match.index + match[0].length,
      token: match[0],
      targetKind: 'server',
      targetId: match[1],
    })
  }
  // 不同模式理论上不重叠，仍按起点排序并让先者胜出，避免未来扩模式时切坏文本
  return matches.sort((a, b) => a.start - b.start || b.end - a.end)
}

/** 解析结果：可读名 + 可选站内引用（仅服务器业务 id 有）。 */
interface ResolvedRef {
  label: string
  serverRef: string | null
}

/**
 * 解析机器标识；解析不出可读名时返回 null（调用方回落原 token）。
 *
 * 服务器业务 id（如 `server_id=game-1`）即使名称解析与 id 同形也照样可渲染成
 * `/servers?keyword=<serverId>` 的站内引用——它本身就是服务器的可寻址标识。
 */
function resolveTarget(resolver: ApprovalNameResolver, kind: string, id: number | string): ResolvedRef | null {
  if (kind === 'namespace') {
    const name = typeof id === 'number' ? resolver.namespaceName(id) : null
    return name === null ? null : { label: name, serverRef: null }
  }
  if (kind === 'server') {
    if (typeof id === 'string' && !/^\d+$/.test(id)) {
      // 只有名称解析器确认过的业务 id 才允许生成服务器链接；未知 token 必须完整回落，
      // 避免把自由文本中的任意字符串带入站内 URL，且避免跨命名空间误命中。
      const serverRef = resolver.bareServerRef(id)
      if (serverRef === null) return null
      const resolved = resolver.serverName(serverRef)
      return { label: resolved ?? serverRef, serverRef }
    }
    // 纯数字的是行主键（`server_id=26`），传给 serverName 必须是 number，
    // 否则会被当成业务 serverId（`sid#26`）而解析不到
    const rowId = typeof id === 'string' ? Number.parseInt(id, 10) : id
    const resolved = resolver.serverName(rowId)
    // serverName 对未知 id 会原样返回字符串；那等于没解析，交给调用方回落 token
    return resolved === null || resolved === String(rowId) ? null : { label: resolved, serverRef: null }
  }
  if (typeof id !== 'number') return null
  const name = resolver.targetName(kind, id)
  return name === null ? null : { label: name, serverRef: null }
}

// 裸服务器业务 id 的候选形态：`lobby-1` / `backend-37` 这类「字母开头 + 连字符段」。
// 只作候选——必须再经 bareServerRef 证实确实是已知服务器才替换，绝不凭形态猜。
const BARE_SERVER_TOKEN = /\b[a-zA-Z][a-zA-Z0-9]*(?:-[a-zA-Z0-9]+)+\b/g

/**
 * 扫描普通文本段里的裸服务器 id 并替换为站内引用。
 *
 * 时间线 note 常直接写 `lobby-1 已迁入 zone1` 而不带 `server_id=` 前缀；
 * 形态匹配 + bareServerRef 双闸（后者证明 token 确实是已知服务器），
 * 避免把 `zone-foo` 或英文术语误认成服务器。
 */
function renderBareServerRefs(text: string, resolver: ApprovalNameResolver, keyPrefix: string): ReactNode[] {
  const nodes: ReactNode[] = []
  let cursor = 0
  let index = 0
  for (const match of text.matchAll(BARE_SERVER_TOKEN)) {
    const serverRef = resolver.bareServerRef(match[0])
    if (serverRef === null) continue
    if (match.index > cursor) nodes.push(text.slice(cursor, match.index))
    cursor = match.index + match[0].length
    nodes.push(
      <Link
        key={`${keyPrefix}-bare-${String(index)}`}
        to={`/servers?keyword=${encodeURIComponent(serverRef)}`}
        className="text-brand underline-offset-2 hover:underline"
        title={serverRef}
      >
        {match[0]}
      </Link>,
    )
    index += 1
  }
  if (nodes.length === 0) return [text]
  if (cursor < text.length) nodes.push(text.slice(cursor))
  return nodes
}
export default function ReferenceText({ text, resolver, currentRequestId }: ReferenceTextProps) {
  const nodes: ReactNode[] = []
  let cursor = 0
  // 普通文本段再走一遍裸服务器扫描：note 常写 `lobby-1` 而无 `server_id=` 前缀
  const pushPlainText = (segment: string): void => {
    if (segment === '') return
    nodes.push(...renderBareServerRefs(segment, resolver, `seg${String(nodes.length)}`))
  }
  for (const match of collectMatches(text)) {
    if (match.start < cursor) continue
    if (match.start > cursor) pushPlainText(text.slice(cursor, match.start))
    cursor = match.end
    if (match.approvalId !== undefined) {
      const approvalId = match.approvalId
      nodes.push(
        approvalId === currentRequestId ? (
          <Fragment key={`${String(match.start)}-self`}>{approvalId}</Fragment>
        ) : (
          <Link
            key={`${String(match.start)}-apr`}
            to={`/approvals/${approvalId}`}
            className="break-all font-mono text-brand underline-offset-2 hover:underline"
            title={approvalId}
          >
            {approvalId}
          </Link>
        ),
      )
      continue
    }
    const kind = match.targetKind ?? ''
    const resolved = match.targetId === undefined ? null : resolveTarget(resolver, kind, match.targetId)
    if (resolved === null) {
      nodes.push(<Fragment key={`${String(match.start)}-raw`}>{match.token}</Fragment>)
      continue
    }
    // 去重：`area-1（zone_id=30）` 这种人写前缀已经给出可读名时，
    // 再替换会让括注里重复同一个名字（area-1（area-1）），此时保留原 token 更诚实
    const preceding = text.slice(0, match.start).replace(/[（(\s]+$/u, '')
    if (preceding.endsWith(resolved.label)) {
      nodes.push(<Fragment key={`${String(match.start)}-dup`}>{match.token}</Fragment>)
      continue
    }
    if (resolved.serverRef !== null) {
      nodes.push(
        <Link
          key={`${String(match.start)}-srv`}
          to={`/servers?keyword=${encodeURIComponent(resolved.serverRef)}`}
          className="text-brand underline-offset-2 hover:underline"
          title={match.token}
        >
          {resolved.label}
        </Link>,
      )
      continue
    }
    nodes.push(
      <span key={`${String(match.start)}-ref`} className="text-ink-2" title={match.token}>
        {resolved.label}
      </span>,
    )
  }
  if (cursor < text.length) pushPlainText(text.slice(cursor))
  return <>{nodes}</>
}
