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
// ## 候选来源
//
// 走 /admin/v2/servers（按当前观测范围收窄），一次最多取 200 台——筛选器只需要
// 「能认出目标」，不需要枚举到最后一台；超出时靠关键字收窄，而不是继续翻页。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Combobox } from '@beacon/ui'

import { fetchServers } from '../../api/cluster'

export interface ServerFilterSelectProps {
  /** 当前选中的 serverId（空串 = 不限） */
  value: string
  onChange: (value: string) => void
  /** 无障碍标签与占位文案（各页面文案不同，由调用方注入） */
  label: string
  /** 只列某一类（proxy / backend）；缺省不限制 */
  kind?: 'proxy' | 'backend'
  /** 观测范围的命名空间；0 / 省略表示全部 */
  namespaceIds?: number[]
  disabled?: boolean
  className?: string
  /** 是否提供一键清空（回到「不限」） */
  clearable?: boolean
  /** 是否允许输入候选外的新值（默认允许：历史查询可能涉及已下线服务器） */
  allowCustom?: boolean
}

/** 服务器筛选选择器：候选来自真实服务器列表，按关键字过滤。 */
export default function ServerFilterSelect({
  value,
  onChange,
  label,
  kind,
  namespaceIds,
  disabled = false,
  className,
  clearable = true,
  allowCustom = true,
}: ServerFilterSelectProps) {
  const { t } = useTranslation()

  // 一次取一页（200 台）足够覆盖筛选场景；再多就靠关键字收窄。
  const query = useQuery({
    queryKey: ['server-filter-options', kind ?? 'all', namespaceIds ?? 'all'],
    queryFn: () =>
      fetchServers({
        ...(kind === undefined ? {} : { kind }),
        ...(namespaceIds !== undefined && namespaceIds.length === 1 ? { namespaceId: namespaceIds[0] } : {}),
        pageSize: 200,
      }),
    staleTime: 60_000,
  })

  // 候选项形如「serverId · 小区名」，让同名不同区的服也能区分
  const options = useMemo(() => {
    const items = query.data?.items ?? []
    return items
      .filter((s) => namespaceIds === undefined || namespaceIds.length !== 1 || namespaceIds.includes(s.namespaceId))
      .map((s) => ({
        value: s.serverId,
        label: s.zoneName === null ? s.serverId : `${s.serverId} · ${s.zoneName}`,
      }))
  }, [query.data, namespaceIds])

  return (
    <Combobox
      value={value}
      onChange={onChange}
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
