// 复合身份字面量（FR-287）：`<namespaceId>:<serverId>`，与后端 ParseServerKey 同规则——
// 按首个冒号切分、前缀必须纯数字；否则整体按裸 serverId 处理。
// serverId 只在 namespace 内唯一：跨 namespace 同名服只有复合键才能精确互斥。

export interface ParsedServerKey {
  pinned: boolean
  namespaceId: number | null
  serverId: string
}

export function compositeKeyOf(namespaceId: number, serverId: string): string {
  return `${String(namespaceId)}:${serverId}`
}

export function parseServerKeyLiteral(literal: string): ParsedServerKey {
  const idx = literal.indexOf(':')
  if (idx > 0) {
    const prefix = literal.slice(0, idx)
    if (/^\d+$/.test(prefix)) {
      const ns = Number(prefix)
      if (ns > 0 && literal.slice(idx + 1) !== '') {
        return { pinned: true, namespaceId: ns, serverId: literal.slice(idx + 1) }
      }
    }
  }
  return { pinned: false, namespaceId: null, serverId: literal }
}

/** 选服键是否命中名册行（裸键按 serverId 合流旧语义；pinned 要求 namespace 精确匹配） */
export function keyMatchesRoster(literal: string, roster: readonly { namespaceId: number; serverId: string }[]): boolean {
  const key = parseServerKeyLiteral(literal)
  return roster.some((row) =>
    key.pinned
      ? row.namespaceId === key.namespaceId && row.serverId === key.serverId
      : row.serverId === key.serverId,
  )
}
