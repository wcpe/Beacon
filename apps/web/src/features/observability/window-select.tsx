// 时间窗预设下拉（调度决策 / 健康快照共用）：必选项无「全部」，key → 相对「现在」的毫秒跨度。
// 派生取数（from/to 计算）由各板块持有，本组件只呈现。

import { useTranslation } from 'react-i18next'

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@beacon/ui'

// 预设时间窗 key（30d 供冷查询回溯，≤ 冷查询上限 31 天）
export type WindowKey = '1h' | '6h' | '24h' | '7d' | '30d'

// 时间窗 key → 毫秒跨度
export const WINDOW_MS: Record<WindowKey, number> = {
  '1h': 3_600_000,
  '6h': 21_600_000,
  '24h': 86_400_000,
  '7d': 604_800_000,
  '30d': 2_592_000_000,
}

interface WindowSelectProps {
  // 当前时间窗；'pinned' 表示下钻精确时段接管（此时展示 pinnedLabel 而非任何预设窗）
  value: WindowKey | 'pinned'
  // 精确时段接管时的展示文案（仅 value='pinned' 时使用）
  pinnedLabel?: string
  // 可选时间窗（各板块按需暴露子集）
  keys: readonly WindowKey[]
  // 变更回调
  onChange: (key: WindowKey) => void
}

export default function WindowSelect({ value, pinnedLabel, keys, onChange }: WindowSelectProps) {
  const { t } = useTranslation()
  return (
    <Select
      value={value}
      onValueChange={(next) => {
        // pinned 项只是占位展示：用户重新点它不代表任何语义变化，不得当作窗口选择。
        if (next === 'pinned') {
          return
        }
        onChange(next as WindowKey)
      }}
    >
      <SelectTrigger className="w-32" aria-label={t('observability.serviceAnalysis.window')}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {value === 'pinned' && (
          <SelectItem value="pinned">{pinnedLabel ?? t('observability.serviceAnalysis.windowPinned')}</SelectItem>
        )}
        {keys.map((key) => (
          <SelectItem key={key} value={key}>
            {t(`observability.serviceAnalysis.window${key}`)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
