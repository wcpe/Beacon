import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Search, SlidersHorizontal } from 'lucide-react'
import { Button, Input } from '@beacon/ui'
import FilterSelect from '../../features/observability/filter-select'
import { EMPTY_FILTERS, REASONS, RESULTS, RISKS, WINDOWS, type Filters } from './use-invocations'

interface FilterProps {
  filters: Filters
  update: (patch: Partial<Filters>) => void
}

export default function InvocationFilters({ filters, update }: FilterProps) {
  const { t } = useTranslation()
  const { riskLevel, reason, result, tool, client, window, dangerOnly } = filters
  const hasAdvanced = riskLevel !== 'all' || reason !== 'all' || window === '6h' || window === '30d'
  const [open, setOpen] = useState(hasAdvanced)
  const active = hasAdvanced || result !== 'all' || tool !== '' || client !== '' || window !== 'all' || dangerOnly
  return (
    <div className="grid min-w-0 gap-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-ink-1">{t('system.mcpInvocations.listTitle')}</h2>
        {active && <Button variant="ghost" size="sm" onClick={() => { update(EMPTY_FILTERS) }}>{t('observability.common.filterReset')}</Button>}
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <label className="relative min-w-0 flex-[1_1_12rem]">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-ink-4" />
          <Input className="pl-8" aria-label={t('system.mcpInvocations.filters.tool')} value={tool}
            placeholder={t('system.mcpInvocations.filters.toolPlaceholder')} onChange={(event) => { update({ tool: event.target.value }) }} />
        </label>
        <Input className="min-w-0 flex-[1_1_11rem]" aria-label={t('system.mcpInvocations.filters.clientId')} value={client}
          placeholder={t('system.mcpInvocations.filters.clientIdPlaceholder')} onChange={(event) => { update({ client: event.target.value }) }} />
        <FilterSelect label={t('system.mcpInvocations.filters.result')} value={result}
          options={RESULTS.map((value) => ({ value, label: t(`system.mcpInvocations.result.${value}`) }))}
          onChange={(value) => { update({ result: value }) }} />
        <Button variant={open ? 'secondary' : 'outline'} size="sm" aria-expanded={open} aria-controls="invocation-advanced"
          onClick={() => { setOpen(!open) }}><SlidersHorizontal />{t('system.mcpInvocations.advanced')}</Button>
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-1 text-[11px] font-medium text-ink-4">{t('system.mcpInvocations.quick')}</span>
        {['all', '1h', '24h', '7d'].map((key) => (
          <Button key={key} size="sm" variant="outline" aria-pressed={window === key}
            className="h-7 rounded-full px-2.5 text-xs aria-pressed:border-brand/40 aria-pressed:bg-brand-50 aria-pressed:text-brand"
            onClick={() => { update({ window: key }) }}>{t(`system.mcpInvocations.window.${key}`)}</Button>
        ))}
        <Button size="sm" variant="outline" aria-pressed={dangerOnly}
          className="h-7 rounded-full px-2.5 text-xs aria-pressed:border-crit-bd aria-pressed:bg-crit-bg aria-pressed:text-crit"
          onClick={() => { update({ dangerOnly: !dangerOnly }) }}>{t('system.mcpInvocations.danger.quick')}</Button>
      </div>
      {!open && hasAdvanced && <p className="flex flex-wrap gap-2 text-xs text-brand">
        {riskLevel !== 'all' && <span>{t('system.mcpInvocations.filters.riskLevel')} · {t(`system.mcpInvocations.riskLevel.${riskLevel}`)}</span>}
        {reason !== 'all' && <span>{t('system.mcpInvocations.filters.reason')} · {t(`system.mcpInvocations.reason.${reason}`)}</span>}
        {(window === '6h' || window === '30d') && <span>{t(`system.mcpInvocations.window.${window}`)}</span>}
      </p>}
      {open && <div id="invocation-advanced" className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-2/70 p-2.5">
        <FilterSelect label={t('system.mcpInvocations.filters.riskLevel')} value={riskLevel}
          options={RISKS.map((value) => ({ value, label: t(`system.mcpInvocations.riskLevel.${value}`) }))}
          onChange={(value) => { update({ riskLevel: value }) }} />
        <FilterSelect label={t('system.mcpInvocations.filters.reason')} value={reason}
          options={REASONS.map((value) => ({ value, label: t(`system.mcpInvocations.reason.${value}`) }))}
          onChange={(value) => { update({ reason: value }) }} />
        <FilterSelect label={t('system.mcpInvocations.filters.window')} value={window}
          options={WINDOWS.map((value) => ({ value, label: t(`system.mcpInvocations.window.${value}`) }))}
          onChange={(value) => { update({ window: value }) }} />
      </div>}
      {dangerOnly && <p className="text-xs text-crit">{t('system.mcpInvocations.danger.hint')}</p>}
    </div>
  )
}
