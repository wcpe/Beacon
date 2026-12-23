import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import type { UseQueryResult } from '@tanstack/react-query'
import { Copy, ExternalLink, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import { Button, Skeleton } from '@beacon/ui'
import { ApiClientError } from '../../api/mcp'

// 详情和筛选共用同一个地址。合并更新只改自己持有的键，不删除其他入口带来的参数。
export function useMcpParams() {
  const [params, setParams] = useSearchParams()
  function change(patch: Record<string, string | undefined>) {
    const next = new URLSearchParams(params)
    for (const [key, value] of Object.entries(patch)) {
      if (value) next.set(key, value)
      else next.delete(key)
    }
    if (next.toString() !== params.toString()) setParams(next, { replace: true })
  }
  return { params, change }
}

export function McpDocs() {
  const { t } = useTranslation()
  return (
    <Button asChild variant="outline" size="sm">
      <a href="https://beacon.wcpe.top/docs/wiki/approval-lifecycle-and-mcp#4-mcp-自动化" target="_blank" rel="noreferrer">
        {t('delivery.help.docButton')}<ExternalLink aria-hidden />
      </a>
    </Button>
  )
}

interface QueryProps<T> {
  query: UseQueryResult<T>
  children: (data: T) => ReactNode
  skeleton?: ReactNode
}

export function McpQuery<T>({ query, children, skeleton }: QueryProps<T>) {
  const { t } = useTranslation()
  if (query.isPending) return <div aria-busy="true">{skeleton ?? <Skeleton className="h-24 w-full" />}</div>
  if (query.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center justify-center gap-2 py-4 text-sm text-crit">
        <span className="break-all">{query.error instanceof ApiClientError ? query.error.message : t('observability.common.loadFailed')}</span>
        <Button variant="outline" size="sm" disabled={query.isFetching} onClick={() => { void query.refetch() }}>
          <RefreshCw />{t('observability.common.retry')}
        </Button>
      </div>
    )
  }
  return <div aria-busy={query.isFetching}>{children(query.data)}</div>
}

interface Metric { label: string; value: number | string | undefined; color?: string; icon: ReactNode }
export function Metrics({ items }: { items: Metric[] }) {
  return (
    <dl className="grid min-w-0 grid-cols-2 gap-2 sm:grid-cols-4">
      {items.map(({ label, value, color = 'text-ink-1', icon }) => (
        <div key={label} className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 rounded-xl border border-border bg-card px-3 py-2.5">
          <dt className="text-[11px] font-medium text-ink-3">{label}</dt>
          <dd className={`row-start-2 mt-0.5 text-lg leading-tight font-semibold tabular-nums ${color}`}>{value ?? '—'}</dd>
          <dd className={`col-start-2 row-span-2 row-start-1 opacity-70 [&_svg]:size-4 ${color}`} aria-hidden>{icon}</dd>
        </div>
      ))}
    </dl>
  )
}

export function CopyValue({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation()
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      toast.success(t('system.mcpClients.copied'))
    } catch {
      toast.error(t('system.mcpClients.copyFailed'))
    }
  }
  return (
    <span className="inline-flex min-w-0 items-start gap-1.5">
      <code className="min-w-0 text-xs break-all select-all">{value}</code>
      <Button size="icon-xs" variant="ghost" className="-mt-1 shrink-0" aria-label={t('system.mcpClients.copyLabel', { label })} onClick={() => { void copy() }}>
        <Copy />
      </Button>
    </span>
  )
}
