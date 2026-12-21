// 审批理由、风险、时间线与标题共用同一套引用规则；不按显示名反查对象。
import type { ReactNode } from 'react'

import { ApprovalReference } from './approval-reference'
import type { ApprovalNameResolver } from './name-resolution'
import { approvalTarget, locationTarget, positiveId, serverTarget } from './reference-model'

interface ReferenceTextProps {
  text: string
  resolver: ApprovalNameResolver
  /** 当前申请编号：自身编号不再渲染成自链接 */
  currentRequestId?: string
}

// 必须一次消费完整标识：不能把 server_id=apr_foo 再识别成审批单，也不能取
// zone_id=30abc 的数字前缀、域名或网址路径中的一截。兼容历史摘要的 server/game-1。
const TOKEN = /(?<![\w./\\?&%+#=@-])(?:(server|zone|region|namespace|(?:bc|lobby)[_-]?cluster)[_-]?id\s*[=:＝：]\s*|server\/)?([\w-]+(?:\.[\w-]+)*)(?![\w/\\?&%+#=@-]|\.[\w-]|[,:]\d)/gi
const BARE_SERVER_ID = /^[a-zA-Z0-9]+(?:[._-][a-zA-Z0-9]+)+$/

function resolveReference(match: RegExpExecArray, resolver: ApprovalNameResolver, currentRequestId?: string) {
  const [token, field, value] = match
  const bare = token === value
  if (bare && value.startsWith('apr_')) {
    return { target: approvalTarget(value, currentRequestId), label: value }
  }
  if (bare && !BARE_SERVER_ID.test(value)) return null

  const resourcePath = /^server\//i.test(token)
  const kind = bare || resourcePath ? 'server' : field.toLowerCase().replace(/^(bc|lobby)[_-]?cluster$/, '$1_cluster')
  if (kind === 'server') {
    // 纯数字只按已知行号找；文字中的业务编号必须已经由快照或资产证实。
    const id = /^\d+$/.test(value) ? positiveId(value) : resolver.bareServerRef(value)
    if (id === null) return null
    return {
      target: serverTarget(resolver, id),
      label: bare || resourcePath ? token : (resolver.serverName(id) ?? token),
    }
  }
  const id = positiveId(value)
  if (id === null) return null
  const target = locationTarget(resolver, kind, id)
  return target !== null && 'name' in target ? { target, label: target.name } : null
}

export default function ReferenceText({ text, resolver, currentRequestId }: ReferenceTextProps) {
  const nodes: ReactNode[] = []
  let cursor = 0
  for (const match of text.matchAll(TOKEN)) {
    const reference = resolveReference(match, resolver, currentRequestId)
    // 未知或无法唯一定位时不移动游标，连同字段名、分隔符一起保留原文。
    if (!reference?.target) continue
    const token = match[0]
    const before = text.slice(cursor, match.index)
    if (before) nodes.push(before)
    // 名称已写在括注前时仍可查原编号，避免出现「area-1（area-1）」。
    let labelEnd = match.index
    while (labelEnd > 0 && /[（(\s]/u.test(text[labelEnd - 1])) labelEnd -= 1
    const duplicate = text.endsWith(reference.label, labelEnd)
    nodes.push(
      <ApprovalReference
        key={match.index}
        target={reference.target}
        token={token}
        className={reference.target.kind === 'approval' ? 'font-mono' : undefined}
      >
        {duplicate ? token : reference.label}
      </ApprovalReference>,
    )
    cursor = match.index + token.length
  }
  if (cursor < text.length) nodes.push(text.slice(cursor))
  return <>{nodes}</>
}
