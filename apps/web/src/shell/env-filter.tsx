import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Check, ChevronDown, Layers, Network, TriangleAlert } from 'lucide-react'
import type { EnvItem, EnvNamespaceRef } from '@beacon/contracts'
import { Badge, Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuRadioGroup, DropdownMenuTrigger, Input } from '@beacon/ui'

import { fetchEnvList } from '../api/system'
import { OPTION_PAGE_SIZE, resourceName, Retry } from '../features/env/resource-directory'
import { useEnvOptionsQuery, useNamespaceOptionsQuery } from '../features/env/use-env-scope'
import {
  ALL_OBSERVATION_ENV, ALL_OBSERVATION_NAMESPACE, deriveObservationScope, selectObservationEnv,
  selectObservationNamespace, setObservationScope, useObservationScopeSelection,
} from '../features/env/observation-scope'

/** 候选筛选与当前观测范围分别查询；换页时不重置当前范围，失效时只能显式重选。 */
export default function EnvFilter() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const selection = useObservationScopeSelection()
  const query = useEnvOptionsQuery()
  const namespaceQuery = useNamespaceOptionsQuery()
  const envs = query.isError ? [] : query.data?.items ?? []
  const availableNamespaces = namespaceQuery.isError ? [] : namespaceQuery.data?.items ?? []
  const scope = deriveObservationScope(selection, envs, availableNamespaces.map((namespace) => namespace.id))
  const selectedEnv = envs.find((env) => env.id === scope.envId)
  const mappedNamespaces = scope.kind === 'env' ? selectedEnv?.namespaces ?? [] : envs.flatMap((env) => env.namespaces)
  const namespaceById = new Map(availableNamespaces.map((namespace) => [namespace.id, namespace]))
  // 全部环境显示独立 namespace 目录，避免 env 尚未建立映射时页眉没有可选项。
  // 具体环境仍以该环境的映射为准，目录数据只用来补全展示名与生命周期字段。
  const namespaces = scope.kind === 'all'
    ? Array.from(new Map([...mappedNamespaces, ...availableNamespaces].map((namespace) => [namespace.id, namespace])).values())
    : mappedNamespaces.map((namespace) => namespaceById.get(namespace.id) ?? namespace)
  const selectedNamespace = namespaces.find((namespace) => namespace.id === scope.namespaceId)
  const invalid = scope.kind === 'invalid'
  const update = (next: Parameters<typeof setObservationScope>[0]) => {
    setObservationScope(next)
    void queryClient.invalidateQueries()
  }
  const envGroup = (
    <ScopeOptions kind="env" items={envs} selectedId={scope.envId} active={!invalid}
      allLabel={t('common.envFilter.all')} emptyLabel={t('common.envFilter.noEnvironments')}
      onSelect={(id) => { update(selectObservationEnv(selection, id)) }} />
  )
  const nsGroup = (
    <>
      <ScopeOptions kind="namespace" items={namespaces} selectedId={scope.namespaceId} active={!invalid}
        allLabel={t(scope.kind === 'env' ? 'common.envFilter.envAllNamespaces' : 'common.envFilter.allNamespaces')}
        loading={selection.kind === 'all' && namespaceQuery.isLoading}
        error={selection.kind === 'all' ? namespaceQuery.error : undefined}
        retry={() => { void namespaceQuery.refetch() }}
        emptyLabel={t('common.envFilter.noNamespaces')}
        onSelect={(id) => { if (!invalid) update(selectObservationNamespace(selection, id)) }} />
      {scope.empty && !invalid && <p className="px-2 py-2 text-xs text-ink-4">{t('common.envFilter.emptyNote')}</p>}
    </>
  )
  // 全部范围不依赖目录即可确定；只有具体目标在等待映射时才显示解析中。
  const resolving = (query.isLoading || namespaceQuery.isLoading) && invalid
  const nsValue = resolving ? t('system.resources.loading') : invalid ? t('common.envFilter.invalidPick') : selectedNamespace ? resourceName(selectedNamespace) : t(scope.kind === 'env' ? 'common.envFilter.envAllNamespaces' : 'common.envFilter.allNamespaces')
  return (
    <div data-slot="observation-scope-filter" className="flex min-w-0 items-center gap-1.5">
      <div className="hidden min-w-0 items-center gap-1.5 sm:flex">
        <ScopeMenu triggerClassName="max-w-[7rem] sm:max-w-[12rem]" label={t('common.envFilter.envLabel')}
          icon={<Layers className="size-3.5 text-ink-4" aria-hidden />}
          value={resolving ? t('system.resources.loading') : invalid ? t('common.envFilter.invalid') : selectedEnv?.displayName ?? selectedEnv?.name ?? t('common.envFilter.all')}
          badge={t(invalid ? 'common.envFilter.needReselect' : scope.kind === 'env' ? 'common.envFilter.badgeEnv' : 'common.envFilter.badgeAll')}
          invalid={invalid}>{envGroup}</ScopeMenu>
        <div data-slot="observation-scope-namespace" className="hidden sm:flex">
          <ScopeMenu label={t('common.envFilter.nsLabel')} icon={<Network className="size-3.5 text-ink-4" aria-hidden />}
            value={nsValue} badge={t(invalid ? 'common.envFilter.stopped' : scope.empty ? 'common.envFilter.emptyMapping' : 'common.envFilter.scopeBadge')}
            invalid={invalid} disabled={invalid}>{nsGroup}</ScopeMenu>
        </div>
      </div>
      <div className="sm:hidden">
        <ScopeMenu triggerClassName="max-w-[7rem]" label={t('common.envFilter.scopeLabel')} icon={<Network className="size-3.5 text-ink-4" aria-hidden />}
          value={nsValue} badge={t(invalid ? 'common.envFilter.needReselect' : 'common.envFilter.scopeBadge')} invalid={invalid}>
          <p className="px-2 py-1.5 text-xs text-ink-4">{t('common.envFilter.environmentGroup')}</p>
          <DropdownMenuRadioGroup aria-label={t('common.envFilter.environmentGroup')}>{envGroup}</DropdownMenuRadioGroup>
          {!invalid && <>
            <p className="mt-1 border-t border-border px-2 py-1.5 text-xs text-ink-4">{t('common.envFilter.namespaceGroup')}</p>
            <DropdownMenuRadioGroup aria-label={t('common.envFilter.namespaceGroup')}>{nsGroup}</DropdownMenuRadioGroup>
          </>}
        </ScopeMenu>
      </div>
      {invalid && !query.isLoading && <TriangleAlert className="size-4 shrink-0 text-warning" aria-label={t('common.envFilter.invalidRangeAria')} />}
    </div>
  )
}

// 环境候选按服务端分页，namespace 候选来自独立目录并保留分页体验。
function ScopeOptions({ kind, items, selectedId, active, allLabel, onSelect, loading = false, error, retry, emptyLabel }: {
  kind: 'env' | 'namespace'; items: EnvNamespaceRef[]; selectedId: number; active: boolean; allLabel: string; onSelect: (id: number) => void
  loading?: boolean; error?: unknown; retry?: () => void; emptyLabel?: string
}) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const params = { keyword: keyword.trim(), page, pageSize: OPTION_PAGE_SIZE }
  const envQuery = useQuery({ queryKey: ['envs', 'candidates', params, false], queryFn: () => fetchEnvList(params), enabled: kind === 'env' })
  const matches = items.filter((row) => resourceName(row).toLowerCase().includes(params.keyword.toLowerCase()))
  const localPage = matches.slice((page - 1) * OPTION_PAGE_SIZE, page * OPTION_PAGE_SIZE)
  const rows = kind === 'env' ? envQuery.data?.items ?? localPage : localPage
  const total = kind === 'env' ? envQuery.data?.total ?? matches.length : matches.length
  const selected = matches.find((row) => row.id === selectedId)
  const options = selected && !rows.some((row) => row.id === selectedId) ? [selected, ...rows] : rows
  const candidateLoading = loading || (kind === 'env' && envQuery.isLoading)
  const candidateError = error ?? (kind === 'env' ? envQuery.error : undefined)
  const candidateEmptyLabel = emptyLabel ?? t(kind === 'env' ? 'common.envFilter.noEnvironments' : 'common.envFilter.noNamespaces')
  return (
    <>
      <Input className="mb-1 h-8" value={keyword} aria-label={t(kind === 'env' ? 'system.envs.keyword' : 'system.resources.memberSearch')}
        placeholder={t(kind === 'env' ? 'system.envs.keyword' : 'system.resources.memberSearch')}
        onChange={(event) => { setKeyword(event.target.value); setPage(1) }}
        onKeyDown={(event) => { if (!['Escape', 'ArrowDown', 'ArrowUp'].includes(event.key)) event.stopPropagation() }} />
      <ScopeItem active={active && selectedId === 0} label={allLabel}
        onSelect={() => { onSelect(kind === 'env' ? ALL_OBSERVATION_ENV : ALL_OBSERVATION_NAMESPACE) }} />
      {candidateLoading ? <p role="status" className="px-2 py-2 text-xs text-ink-4">{t('common.envFilter.loading')}</p>
        : candidateError && (retry || kind === 'env') ? <Retry error={candidateError} retry={retry ?? (() => { void envQuery.refetch() })} />
        : envQuery.isError && kind === 'env' ? <Retry error={envQuery.error} retry={() => { void envQuery.refetch() }} />
        : options.length === 0 ? <p role="status" className="px-2 py-2 text-xs text-ink-4">{keyword ? t('common.envFilter.noMatches') : candidateEmptyLabel}</p>
        : options.map((row) => (
        <ScopeItem key={row.id} active={active && row.id === selectedId} label={resourceName(row)}
          meta={kind === 'env' ? t('common.envFilter.nsCount', { count: (row as EnvItem).namespaces.length }) : `#${String(row.id)}`}
          onSelect={() => { onSelect(row.id) }} />
      ))}
      {total > OPTION_PAGE_SIZE && <div className="flex items-center justify-between gap-1 px-1 pt-1 text-xs text-ink-3">
        <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => { setPage(page - 1) }}>{t('system.common.prev')}</Button>
        <span>{page} / {Math.ceil(total / OPTION_PAGE_SIZE)}</span>
        <Button size="sm" variant="ghost" disabled={page * OPTION_PAGE_SIZE >= total} onClick={() => { setPage(page + 1) }}>{t('system.common.next')}</Button>
      </div>}
    </>
  )
}

function ScopeMenu({ label, icon, value, badge, invalid = false, disabled = false, triggerClassName = 'max-w-[12rem]', children }: { label: string; icon: ReactNode; value: string; badge: string; invalid?: boolean; disabled?: boolean; triggerClassName?: string; children: ReactNode }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" size="sm" aria-label={label} disabled={disabled} className={['h-8 min-w-0 gap-1.5 border-0 bg-transparent px-2 shadow-none hover:bg-muted', triggerClassName].join(' ')}>
          {icon}
          <span className="min-w-0 flex-1 truncate text-[13px] text-ink-1">{value}</span>
          <Badge variant={invalid ? 'destructive' : 'secondary'} className="hidden h-5 shrink-0 px-1.5 text-[10px] font-semibold sm:inline-flex lg:hidden xl:inline-flex">{badge}</Badge>
          <ChevronDown className="size-3.5 shrink-0 text-ink-4" aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" sideOffset={6} collisionPadding={12} className="max-h-[min(70vh,32rem)] min-w-[238px] max-w-[calc(100vw-1.5rem)] overflow-y-auto p-1.5" data-slot="observation-scope-menu">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ScopeItem({ active, label, meta, onSelect }: { active: boolean; label: string; meta?: string; onSelect: () => void }) {
  return (
    <DropdownMenuItem role="menuitemradio" aria-checked={active}
      className={active ? 'cursor-pointer gap-2 rounded-lg bg-brand-50 px-2 py-2 text-ink-1 focus:bg-brand-50' : 'cursor-pointer gap-2 rounded-lg px-2 py-2'}
      onSelect={onSelect}>
      <span className="min-w-0 flex-1 truncate text-[13px] font-medium">{label}</span>
      {meta ? <span className="shrink-0 text-[11px] text-ink-4">{meta}</span> : null}
      {active ? <Check className="size-3.5 shrink-0 text-brand" aria-hidden /> : null}
    </DropdownMenuItem>
  )
}
