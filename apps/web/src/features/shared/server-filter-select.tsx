// 服务器筛选选择器：下拉候选 + 关键字搜索，替代原先「手输服务器 ID」的文本输入。
//
// ## 为什么要换掉手输
//
// 原先这些筛选框是一个纯文本框：用户得记住 `region1-zone1-lobby-01` 这种完整
// ID 才能查，输错一个字符就是空结果，且无从判断「是这台没有数据」还是「我打错了」。
// 下拉候选把「可选范围」摆出来，配合关键字过滤，输入成本从「记住」变成「认出」。
//
// ## 为什么保留 allowCustom
//
// 起初我设成严格选择（只能在候选里选），但那是错的：这些页面查的是**历史**数据，
// 而历史里可能存在已经下线、或不在当前观测范围内的服务器 ID——严格选择会让这类
// 查询彻底做不了。所以候选只是「省去记忆与拼写」，手输仍是兜底路径。
//
// ## 候选来源与范围
//
// 走 /admin/v2/servers，默认跟随页眉观测范围（多 namespace 逐空间拉取合并）；
// 输入关键字时下推服务端 keyword 过滤——本地 200 条候选之外的服也必须能搜到。
//
// ## 复合身份
//
// serverId 仅 namespace 内唯一。点选候选时通过 onPickComposite 上报
// {serverId, namespaceId}，记录查询可同时提交两者；手输历史 ID 无复合身份可言，
// 保持原有裸 serverId 查询行为。

import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Combobox } from '@beacon/ui'

import type { ServerItem } from '@beacon/contracts'

import { fetchServers } from '../../api/cluster'
import { useEnvNamespaceScope } from '../env/use-env-scope'

export interface ServerCompositeSelection {
  serverId: string
  /** 点选候选时为该服归属 namespace；手输 / 清空时为 null */
  namespaceId: number | null
}

export interface ServerFilterSelectProps {
  /** 当前选中的 serverId（空串 = 不限） */
  value: string
  onChange: (value: string) => void
  /** 点选候选 / 手输 / 清空时的复合身份回调；页面需要按 namespace 精确过滤时必传 */
  onPickComposite?: (selection: ServerCompositeSelection) => void
  /** 无障碍标签与占位文案（各页面文案不同，由调用方注入） */
  label: string
  /** 只列某一类（proxy / backend）；缺省不限制 */
  kind?: 'proxy' | 'backend'
  /** 观测范围的命名空间；省略时跟随页眉观测范围，显式传 [] 表示不限 */
  namespaceIds?: number[]
  disabled?: boolean
  className?: string
  /** 是否提供一键清空（回到「不限」） */
  clearable?: boolean
  /** 是否允许输入候选外的新值（默认允许：历史查询可能涉及已下线服务器） */
  allowCustom?: boolean
}

/** 服务器筛选选择器：候选来自真实服务器列表，关键字下推服务端搜索。 */
export default function ServerFilterSelect({
  value,
  onChange,
  onPickComposite,
  label,
  kind,
  namespaceIds,
  disabled = false,
  className,
  clearable = true,
  allowCustom = true,
}: ServerFilterSelectProps) {
  const { t } = useTranslation()
  // 未显式指定范围时跟随页眉观测范围（FR-213）：命令历史 / 调度决策按环境查询记录，
  // 候选若仍列全部环境的服，选中即空结果。null = 全部环境，不逐 namespace 拆查。
  const headerScope = useEnvNamespaceScope()
  const effectiveScope = namespaceIds ?? headerScope
  // 服务端关键字搜索：本地候选只有一页，目标排在候选之后时本地过滤永远搜不到（FR 审查）。
  const [keyword, setKeyword] = useState('')
  const scopeKey = effectiveScope === null ? 'all' : effectiveScope.join(',')

  const query = useQuery({
    queryKey: ['server-filter-options', kind ?? 'all', scopeKey, keyword],
    queryFn: async () => {
      const base = {
        ...(kind === undefined ? {} : { kind }),
        ...(keyword.trim() === '' ? {} : { keyword: keyword.trim() }),
        pageSize: 200,
      }
      // null = 全部环境：一次请求即可；数组 = 逐 namespace 受限请求合并，
      // 与资产页同一纪律——绝不拉全量后客户端过滤冒充范围收窄。
      if (effectiveScope === null) {
        const page = await fetchServers(base)
        return page.items
      }
      const pages = await Promise.all(
        effectiveScope.map((namespaceId) => fetchServers({ ...base, namespaceId })),
      )
      return pages.flatMap((page) => page.items)
    },
    staleTime: 30_000,
    placeholderData: (previous) => previous,
  })

  // 候选项形如「serverId · 小区名」，让同名不同区的服也能区分；
  // value 必须携带 namespaceId 复合键——跨 namespace 同名服若共用裸 serverId 值，
  // combobox 会把两项视为同一候选，点选后无法还原用户到底选了哪一台。
  // 点选路径由 onPickOption 还原复合身份并把裸 serverId 回写给调用方。
  const options = useMemo(() => {
    const items: ServerItem[] = query.data ?? []
    const raw = items.map((s) => ({
      value: `${String(s.namespaceId)}:${s.serverId}`,
      namespaceId: s.namespaceId,
      label: s.zoneName === null ? s.serverId : `${s.serverId} · ${s.zoneName}`,
    }))
    // 跨 namespace 同名服且小区名也相同（或无小区）时标签完全一致：
    // 追加 namespace 后缀，否则用户无法判断自己点的是哪一台。
    const labelCounts = new Map<string, number>()
    for (const o of raw) {
      labelCounts.set(o.label, (labelCounts.get(o.label) ?? 0) + 1)
    }
    return raw.map((o) => ({
      value: o.value,
      label: (labelCounts.get(o.label) ?? 0) > 1 ? `${o.label} @ns${String(o.namespaceId)}` : o.label,
    }))
  }, [query.data])

  return (
    <Combobox
      value={value}
      onChange={(next) => {
        onChange(next)
        // 键入 / 清空路径没有复合身份；点选路径随后由 onPickOption 覆盖为精确身份。
        onPickComposite?.({ serverId: next, namespaceId: null })
      }}
      onSearchInput={(text) => {
        setKeyword(text)
      }}
      onPickOption={(opt) => {
        // 复合键 value 形如 "<namespaceId>:<serverId>"；还原点选精确身份。
        const sep = opt.value.indexOf(':')
        const namespaceId = sep > 0 ? Number(opt.value.slice(0, sep)) : Number.NaN
        const serverId = sep > 0 ? opt.value.slice(sep + 1) : opt.value
        onChange(serverId)
        onPickComposite?.({
          serverId,
          namespaceId: Number.isFinite(namespaceId) ? namespaceId : null,
        })
        // 点选后清空服务端关键字：下次打开应看到全量候选而不是只剩目标一台。
        setKeyword('')
      }}
      options={options}
      allowCustom={allowCustom}
      placeholder={label}
      aria-label={label}
      className={className}
      disabled={disabled}
      clearable={clearable}
      clearLabel={t('common.combobox.clear')}
      emptyText={t('common.combobox.noMatch')}
    />
  )
}
