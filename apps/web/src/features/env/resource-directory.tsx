import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExternalLink, X } from 'lucide-react'

import type { EnvItem, NamespaceItem } from '@beacon/contracts'
import { Button, Combobox, TableSkeleton, type ComboboxOption } from '@beacon/ui'
import { fetchEnvList, fetchNamespaceList } from '../../api/system'
import Pager from '../observability/pager'

export const OPTION_PAGE_SIZE = 12

type Resource = Pick<NamespaceItem, 'id' | 'name' | 'code' | 'displayName'>

export function resourceName(item: Resource): string {
  const code = (item.code ?? item.name) || `#${String(item.id)}`
  return item.displayName && item.displayName !== code ? `${item.displayName} · ${code}` : code
}

export function ResourceDocs({ topic }: { topic: 'envs' | 'namespaces' | 'agent' }) {
  const { t } = useTranslation()
  const paths = { envs: 'observability-and-operations', namespaces: 'quick-start#3-创建-namespace-与接入-token', agent: 'bukkit-agent-full-config' }
  return (
    <Button asChild variant="outline" size="sm">
      <a href={`https://beacon.wcpe.top/docs/wiki/${paths[topic]}`} target="_blank" rel="noreferrer">
        {t('delivery.help.docButton')}<ExternalLink aria-hidden />
      </a>
    </Button>
  )
}

// 新链接按主键精确回查；兼容旧链接中的业务编码，只接受精确匹配，不能误选搜索结果的第一项。
async function lookup<T extends Resource>(
  ref: string,
  fetchPage: (params: { id?: number; keyword?: string; page: number; pageSize: number }) => Promise<{ items: T[]; total: number }>,
): Promise<T | null> {
  if (/^\d+$/.test(ref)) {
    const id = Number(ref)
    if (!Number.isSafeInteger(id) || id <= 0) return null
    const { items } = await fetchPage({ id, page: 1, pageSize: 1 })
    return items.find((row) => row.id === id) ?? null
  }
  if (ref.trim() === '') return null
  for (let page = 1; ; page++) {
    const { items, total } = await fetchPage({ keyword: ref, page, pageSize: OPTION_PAGE_SIZE })
    const match = items.find((row) => (row.code ?? row.name) === ref)
    if (match) return match
    if (items.length === 0 || page * OPTION_PAGE_SIZE >= total) return null
  }
}

export function useNamespaceRef(ref: string | null) {
  return useQuery({
    queryKey: ['namespaces', 'detail', ref],
    queryFn: () => lookup<NamespaceItem>(ref ?? '', (query) => fetchNamespaceList({ ...query, lifecycleStatus: 'all' })),
    enabled: ref !== null,
  })
}

export function useEnvRef(ref: string | null) {
  return useQuery({
    queryKey: ['envs', 'detail', ref],
    queryFn: () => lookup<EnvItem>(ref ?? '', fetchEnvList),
    enabled: ref !== null,
  })
}

export function isActiveNamespace(item: NamespaceItem): boolean {
  return (item.lifecycle ?? 'active') === 'active' && item.effectiveActive !== false
}

export function Retry({ error, retry }: { error: unknown; retry: () => void }) {
  const { t } = useTranslation()
  return (
    <div role="alert" className="flex min-w-0 flex-wrap items-center gap-2 py-2 text-xs text-destructive">
      <span className="min-w-0 break-words">{error instanceof Error ? error.message : t('system.resources.unavailable')}</span>
      <Button size="sm" variant="outline" onClick={retry}>{t('system.resources.retry')}</Button>
    </div>
  )
}

// 分页下拉只渲染一页，已选项独立回填。过滤或翻页不会触发 onChange，避免误写其他目标。
export function DirectoryPicker({
  label, value, onChange, options, current, total, page, onPage, keyword, onSearch,
  placeholder, disabled, loading, error, retry, clearable = false, emptyText, clearLabel,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  options: ComboboxOption[]
  current?: ComboboxOption
  total: number
  page: number
  onPage: (page: number) => void
  keyword: string
  onSearch: (value: string) => void
  placeholder: string
  disabled?: boolean
  loading: boolean
  error: unknown
  retry: () => void
  clearable?: boolean
  emptyText?: string
  clearLabel?: string
}) {
  const { t } = useTranslation()
  const includeCurrent = current && !options.some((opt) => opt.value === current.value)
  return (
    <div className="grid min-w-0 gap-1.5">
      <Combobox
        aria-label={label} value={value} options={includeCurrent ? [current, ...options] : options}
        onChange={(next) => { onChange(next); onSearch('') }} allowCustom={false}
        onSearchInput={onSearch} placeholder={placeholder} disabled={disabled}
        emptyText={loading ? t('system.resources.loading') : emptyText ?? t('system.resources.noMatches')}
        clearable={clearable} clearLabel={clearLabel ?? t('system.resources.clear')}
      />
      {error ? <Retry error={error} retry={retry} /> : null}
      {keyword && <Button size="sm" variant="ghost" className="h-6 w-fit max-w-full" onClick={() => { onSearch('') }}>
        <span className="truncate">{t('system.resources.clearSearch', { keyword })}</span><X aria-hidden />
      </Button>}
      {total > OPTION_PAGE_SIZE && (
        <Pager page={page} total={total} pageCount={Math.ceil(total / OPTION_PAGE_SIZE)} onPageChange={onPage} />
      )}
    </div>
  )
}

export function useDirectorySearch() {
  const [page, onPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  return { page, onPage, keyword, onSearch: (value: string) => { setKeyword(value); onPage(1) } }
}

export function ResourcePicker({ kind, label, value, onChange, placeholder, disabled, clearable, activeOnly = false }: {
  kind: 'namespaces' | 'envs'
  label: string
  value: string
  onChange: (value: string) => void
  placeholder: string
  disabled?: boolean
  clearable?: boolean
  activeOnly?: boolean
}) {
  const { t } = useTranslation()
  const search = useDirectorySearch()
  const params = { keyword: search.keyword.trim(), page: search.page, pageSize: OPTION_PAGE_SIZE }
  const query = useQuery({
    queryKey: [kind, 'candidates', params, activeOnly],
    queryFn: async () => kind === 'envs' ? fetchEnvList(params) : fetchNamespaceList({ ...params, lifecycleStatus: activeOnly ? 'active' : 'all' }),
    enabled: !disabled,
  })
  const asOption = (item: Resource) => ({ value: String(item.id), label: resourceName(item) })
  const options = (query.data?.items ?? []).filter((row) => !activeOnly || !('serverCount' in row) || isActiveNamespace(row)).map(asOption)
  const ref = value || null
  const ns = useNamespaceRef(kind === 'namespaces' ? ref : null)
  const env = useEnvRef(kind === 'envs' ? ref : null)
  const selected = kind === 'envs' ? env : ns
  return (
    <>
      <DirectoryPicker {...search} label={label} value={value} onChange={onChange} placeholder={placeholder}
        options={options} current={selected.data ? asOption(selected.data) : undefined}
        total={query.data?.total ?? 0} disabled={disabled} loading={query.isLoading} clearable={clearable}
        error={query.error ?? selected.error} retry={() => { void query.refetch(); if (ref) void selected.refetch() }} />
      {activeOnly && !search.keyword && query.isSuccess && query.data.total === 0 && <span className="text-xs text-ink-3">{t('system.agentSettings.scope.namespaceEmpty')}</span>}
    </>
  )
}

export function ResourceSplit({ master, title, hint, open, loading, error, onClose, retry, children }: {
  master: ReactNode
  title: string
  hint: string
  open: boolean
  loading: boolean
  error: unknown
  onClose: () => void
  retry: () => void
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <div className="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1.12fr)_minmax(350px,0.88fr)]">
      <div className="min-w-0">{master}</div>
      <aside aria-label={open ? title : hint} className="min-w-0 rounded-xl border border-border bg-card p-4 shadow-card lg:max-h-[calc(100vh-16rem)] lg:overflow-y-auto"
        onKeyDown={(event) => { if (event.key === 'Escape' && event.currentTarget.contains(event.target as Node)) onClose() }}>
        {!open ? <p className="grid min-h-56 place-content-center text-center text-sm text-ink-3">{hint}</p> : (
          <>
            <div className="mb-3 flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-ink-1">{title}</h2>
              <Button size="icon-xs" variant="ghost" aria-label={t('system.common.close')} onClick={onClose}><X /></Button>
            </div>
            {loading ? <TableSkeleton columns={2} rows={4} /> : error || !children ? <Retry error={error} retry={retry} /> : children}
          </>
        )}
      </aside>
    </div>
  )
}
