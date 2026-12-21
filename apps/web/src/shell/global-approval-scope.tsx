// 审批页页眉的静态范围标记：审批是全局闸门，汇总所有范围的待审批申请，
// 不继承观测环境 / 命名空间筛选。因此这里刻意不是下拉、不可聚焦，
// 只用一段文字 + 图标表达「本页范围是全局」，悬停说明由 title / aria-description 承担。
import { useTranslation } from 'react-i18next'
import { Globe } from 'lucide-react'

export default function GlobalApprovalScope() {
  const { t } = useTranslation()
  const description = t('common.envFilter.globalApprovalScope.description')
  return (
    <span
      data-slot="global-approval-scope"
      title={description}
      aria-description={description}
      className="flex h-8 min-w-0 items-center gap-1.5 rounded-lg px-2 text-[13px] text-ink-1"
    >
      <Globe className="size-3.5 shrink-0 text-ink-4" aria-hidden />
      <span className="truncate">{t('common.envFilter.globalApprovalScope.label')}</span>
    </span>
  )
}
