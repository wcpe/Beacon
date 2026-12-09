// 服务器选择（左侧吸顶列）：可搜索多选在线子服，紧凑列表，固定不随右侧滚动。
// 数据源复用集群域 fetchServers（只读，不改 cluster.ts）。选服即时驱动右侧指标与对比。

import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Check, Search, Server, ServerOff } from 'lucide-react'

import {
  Button,
  CardGridSkeleton,
  Input,
  cn,
} from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { ServerItem } from '@beacon/contracts'

import { fetchServers } from '../../api/cluster'
import { fetchPagedItemsByEnvScope, useEnvNamespaceScope, useEnvScopePending } from '../../features/env/use-env-scope'
import { compositeKeyOf, parseServerKeyLiteral } from '../../features/shared/composite-server-key'

interface ServerPickerProps {
  // 已选 serverId 集合
  selected: Set<string>
  onToggle: (serverId: string) => void
  onClear: () => void
}

export default function ServerPicker({ selected, onToggle, onClear }: ServerPickerProps) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  // FR-178：选服列表跟随顶栏 env
  const envScope = useEnvNamespaceScope()
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const pageSize = 80

  // 关键词与页码都交给服务端，页面只渲染当前页，避免把 pageSize 当成完整集合。
  const query = useQuery({
    queryKey: ['service-analysis', 'servers', envScope, keyword, page],
    queryFn: () =>
      fetchPagedItemsByEnvScope(
        envScope,
        (namespaceId, pageRequest) =>
          fetchServers({
            kind: 'backend',
            namespaceId,
            keyword: keyword.trim() || undefined,
            page: pageRequest?.page,
            pageSize: pageRequest?.pageSize ?? pageSize,
          }),
        { page, pageSize, compare: (left, right) => left.namespaceId - right.namespaceId || left.serverId.localeCompare(right.serverId) },
      ),
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })

  const online = useMemo<ServerItem[]>(
    () => (query.data?.items ?? []).filter((server) => server.online),
    [query.data],
  )
  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / pageSize))

  // 已选但当前列表不存在的幽灵项（历史 localStorage / 已下线 / 换 ns 后残留）。
  // 复合键精确匹配 (ns, serverId)；旧版裸键按 serverId 合流匹配（FR-287 兼容语义）——
  // 裸键命中在线服时不算幽灵，继续以裸语义生效。
  const onlineKeys = useMemo(() => new Set(online.map((s) => compositeKeyOf(s.namespaceId, s.serverId))), [online])
  const onlineIds = useMemo(() => new Set(online.map((s) => s.serverId)), [online])
  const ghostSelected = useMemo(
    () =>
      [...selected].filter((id) => {
        const key = parseServerKeyLiteral(id)
        return key.pinned ? !onlineKeys.has(id) : !onlineIds.has(key.serverId)
      }),
    [selected, onlineKeys, onlineIds],
  )

  // 服务端已按关键词筛选；当前页最多 80 条，DOM 数量与业务集合解耦。
  const servers = online

  return (
    <div className="lg:sticky lg:top-0 grid max-h-[calc(100vh-9rem)] grid-rows-[auto_auto_minmax(0,1fr)] overflow-hidden rounded-xl border border-border bg-card shadow-card">
      {/* 标题 + 已选计数 / 清空（吸顶不滚） */}
      <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
        <span className="grid size-[26px] place-items-center rounded-lg bg-brand-50 text-brand">
          <Server className="size-[15px]" />
        </span>
        <span className="min-w-0 flex-1 truncate text-[13px] font-semibold text-ink-1">
          {t('observability.serviceAnalysis.pickServers')}
        </span>
        {selected.size > 0 && (
          <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={onClear}>
            {t('observability.serviceAnalysis.clear')}
          </Button>
        )}
      </div>

      {/* 搜索框 + 计数（吸顶不滚） */}
      <div className="grid gap-1.5 border-b border-border px-3 py-2.5">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-ink-4" />
          <Input
            aria-label={t('observability.serviceAnalysis.searchServers')}
            placeholder={t('observability.serviceAnalysis.searchServers')}
            value={keyword}
            onChange={(e) => {
              setKeyword(e.target.value)
              setPage(1)
            }}
            className="h-8 w-full pl-8 text-xs"
          />
        </div>
        <div className="flex items-center justify-between text-[11px] text-ink-4">
          <span>{t('observability.serviceAnalysis.onlineCount', { count: online.length })}</span>
          {selected.size > 0 && (
            <span className="text-brand-600">
              {t('observability.serviceAnalysis.selectedCount', { count: selected.size })}
            </span>
          )}
        </div>
      </div>

      {/* 可选服务器列表（自身滚动） */}
      <div className="overflow-y-auto p-2">
        <PageAsyncSection
          isLoading={query.isPending}
          isError={query.isError}
          error={query.error}
          skeleton={<CardGridSkeleton count={4} />}
        >
          {/* 幽灵选中：历史持久化 / 已下线 / 不在当前 env，必须可见并可点掉 */}
          {ghostSelected.length > 0 && (
            <div className="mb-2 grid gap-1 rounded-lg border border-warn-bd bg-warn-bg/40 p-2">
              <p className="px-0.5 text-[11px] font-medium text-warn">
                {t('observability.serviceAnalysis.ghostSelected', { count: ghostSelected.length })}
              </p>
              {ghostSelected.map((id) => (
                <button
                  key={`ghost-${id}`}
                  type="button"
                  aria-label={t('observability.serviceAnalysis.removeGhost', { id })}
                  onClick={() => {
                    onToggle(id)
                  }}
                  className="flex items-center gap-2 rounded-md border border-warn-bd/60 bg-card px-2.5 py-1.5 text-left hover:bg-warn-bg/50"
                >
                  <ServerOff className="size-3.5 shrink-0 text-warn" />
                  <span className="min-w-0 flex-1 truncate font-mono text-xs text-ink-2">{id}</span>
                  <span className="text-[10px] text-ink-4">{t('observability.serviceAnalysis.ghostHint')}</span>
                </button>
              ))}
              <Button
                size="sm"
                variant="ghost"
                className="h-7 justify-start px-1 text-xs text-warn"
                onClick={() => {
                  for (const id of ghostSelected) {
                    onToggle(id)
                  }
                }}
              >
                {t('observability.serviceAnalysis.clearGhosts')}
              </Button>
            </div>
          )}
          {online.length === 0 ? (
            <div className="flex items-center gap-2 px-2 py-6 text-xs text-ink-3">
              <ServerOff className="size-4 shrink-0 text-ink-4" />
              {t('observability.serviceAnalysis.empty')}
            </div>
          ) : servers.length === 0 ? (
            <p className="px-2 py-6 text-xs text-ink-3">{t('observability.serviceAnalysis.searchEmpty')}</p>
          ) : (
            <div className="grid gap-1">
              {servers.map((s) => {
                // 跨 namespace 同名服并列时 key 必须带 namespace，否则后者覆盖前者渲染。
                const rowKey = compositeKeyOf(s.namespaceId, s.serverId)
                // 勾选态：复合键精确命中，或旧版裸键按 serverId 命中（兼容持久化）。
                const checked = selected.has(rowKey) || selected.has(s.serverId)
                return (
                  <button
                    key={rowKey}
                    type="button"
                    role="checkbox"
                    aria-checked={checked}
                    aria-label={`${s.serverId} ns${String(s.namespaceId)}`}
                    onClick={() => {
                      // 旧版裸键存档的取消路径（FR-287 审查回归）：裸键勾选态的行再点时应移除裸键，
                      // 否则裸键永远钉在持久化里、首次点击反而加重复合键双重查询。
                      onToggle(selected.has(s.serverId) && !selected.has(rowKey) ? s.serverId : rowKey)
                    }}
                    className={cn(
                      'flex items-center gap-2 rounded-lg border px-2.5 py-2 text-left transition-colors',
                      checked
                        ? 'border-brand-300 bg-brand-50/60 ring-1 ring-brand-200'
                        : 'border-transparent hover:border-brand-200 hover:bg-brand-50/30',
                    )}
                  >
                    <span
                      className={cn(
                        'grid size-4 shrink-0 place-items-center rounded border transition-colors',
                        checked ? 'border-brand bg-brand text-white' : 'border-border bg-card text-transparent',
                      )}
                    >
                      <Check className="size-3" strokeWidth={3} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-1 truncate font-mono text-xs font-medium text-ink-1">
                        {s.serverId}
                        {/* 跨 namespace 同名服并列时只能靠 namespace 徽标区分（FR-287 真机验收回归） */}
                        <span className="shrink-0 rounded bg-surface-3 px-1 text-[10px] font-normal text-ink-3">
                          ns{s.namespaceId}
                        </span>
                      </span>
                      <span className="block truncate text-[11px] text-ink-4">{s.zoneName ?? '—'}</span>
                    </span>
                  </button>
                )
              })}
              {pageCount > 1 && (
                <div className="flex items-center justify-between gap-2 px-1 pt-1 text-[11px] text-ink-4">
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2 text-xs"
                    disabled={page <= 1 || query.isFetching}
                    onClick={() => {
                      setPage((current) => Math.max(1, current - 1))
                    }}
                  >
                    {t('observability.common.prevPage')}
                  </Button>
                  <span>{t('observability.common.pageInfo', { page, pages: pageCount, total })}</span>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2 text-xs"
                    disabled={page >= pageCount || query.isFetching}
                    onClick={() => {
                      setPage((current) => Math.min(pageCount, current + 1))
                    }}
                  >
                    {t('observability.common.nextPage')}
                  </Button>
                </div>
              )}
            </div>
          )}
        </PageAsyncSection>
      </div>
    </div>
  )
}
