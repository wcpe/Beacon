// 调度决策下钻（/service-analysis 板块）：时间窗必选（默认近 1h）+ serverId / 结果过滤 + 服务端分页列表，
// 点行在右侧非模态详情面板看决策上下文与逐台排除原因（可解释「为什么没选某台」）。不依赖左侧选服。

import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { Workflow } from 'lucide-react'

import { Badge, Checkbox, TableSkeleton, type DataTableColumn } from '@beacon/ui'
import PageDataTable from '../../features/shared/page-data-table'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { SchedDecisionItem } from '@beacon/contracts'

import { fetchSchedDecisions } from '../../api/metrics'
import { useEnvScopePending, useObservationScopeQuery } from '../../features/env/use-env-scope'
import FilterSelect from '../../features/observability/filter-select'
import Pager from '../../features/observability/pager'
import CursorPager from '../../features/observability/cursor-pager'
import { useCursorStack } from '../../features/observability/use-cursor-stack'
import ListCard from '../../features/shared/list-card'
import MasterDetail from '../../features/shared/master-detail'
import DecisionDetail from './decision-detail'
import WindowSelect, { WINDOW_MS, type WindowKey } from '../../features/observability/window-select'
import ServerFilterSelect from '../../features/shared/server-filter-select'

const PAGE_SIZE = 15
// 结果过滤候选（「全部」由 FilterSelect 自动前置）
const RESULTS = ['success', 'failed'] as const

export default function DecisionsPanel() {
  const { t } = useTranslation()
  const [searchParams] = useSearchParams()
  // FR-213：调度决策直接携带页眉观测范围，由服务端解析并分页，避免多 namespace 客户端合并失真。
  const scopeQuery = useObservationScopeQuery()
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const [windowKey, setWindowKey] = useState<WindowKey>('1h')
  const [keyword, setKeyword] = useState('')
  const urlResult = searchParams.get('result')
  const initialResult = urlResult === 'success' || urlResult === 'failed' ? urlResult : 'all'
  const [result, setResult] = useState(initialResult)
  useEffect(() => {
    setResult(initialResult)
  }, [initialResult])
  // 失败原因下钻（调度概览失败原因 Top）：URL ?reason= 预置并随导航更新，
  // 服务端分页前过滤——只过滤当前页会让后续页的匹配记录永远不可见。
  const urlReason = searchParams.get('reason') ?? ''
  const [reason, setReason] = useState(urlReason)
  useEffect(() => {
    setReason(urlReason)
    setPage(1)
  }, [urlReason])
  const [page, setPage] = useState(1)
  // 冷查询（含归档）开关：开启后跨热 / 冷并表、分页改 keyset 游标（FR-152）
  const [cold, setCold] = useState(false)
  const cursor = useCursorStack()
  // 当前查看详情的 traceId（null 表示右侧详情列收起）
  const [selected, setSelected] = useState<string | null>(null)

  // 切换过滤 / 时间窗 / 冷查询开关时回到首页（热重置页码、冷重置游标栈）
  const resetPaging = () => {
    setPage(1)
    cursor.reset()
  }

  const query = useQuery({
    queryKey: [
      'service-analysis',
      'sched-decisions',
      windowKey,
      keyword,
      result,
      reason,
      cold,
      cold ? cursor.cursor : String(page),
      scopeQuery,
    ],
    queryFn: () => {
      // 时间范围必填：按预设时间窗自「现在」往前推（毫秒时间戳，对齐后端 from/to 必填约束）
      const to = Date.now()
      const from = to - WINDOW_MS[windowKey]
      const serverId = keyword.trim() === '' ? undefined : keyword.trim()
      const resultFilter = result === 'all' ? undefined : result
      if (cold) {
        return fetchSchedDecisions({
          from,
          to,
          ...scopeQuery,
          serverId,
          result: resultFilter,
          reason: reason === '' ? undefined : reason,
          includeArchived: true,
          cursor: cursor.cursor,
          pageSize: PAGE_SIZE,
        })
      }
      return fetchSchedDecisions({
        from,
        to,
        ...scopeQuery,
        serverId,
        result: resultFilter,
        reason: reason === '' ? undefined : reason,
        page,
        pageSize: PAGE_SIZE,
      })
    },
    placeholderData: keepPreviousData,
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })

  const decisionRows = useMemo(() => query.data?.items ?? [], [query.data])

  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const nextCursor = query.data?.nextCursor ?? null
  const dash = t('observability.serviceAnalysis.dash')

  const columns = useMemo<DataTableColumn<SchedDecisionItem>[]>(
    () => [
      {
        header: t('observability.serviceAnalysis.decisions.columns.time'),
        cell: (row) => (
          <span className="tabular-nums text-xs text-ink-3">{new Date(row.tsMs).toLocaleString()}</span>
        ),
      },
      {
        header: t('observability.serviceAnalysis.decisions.columns.traceId'),
        cell: (row) => (
          <span className="block max-w-36 truncate font-mono text-xs text-ink-2" title={row.traceId}>
            {row.traceId}
          </span>
        ),
      },
      {
        header: t('observability.serviceAnalysis.decisions.columns.result'),
        cell: (row) => (
          <Badge variant={row.failReason === null ? 'ok' : 'crit'}>
            {row.failReason === null
              ? t('observability.serviceAnalysis.decisions.result.success')
              : t('observability.serviceAnalysis.decisions.result.failed')}
          </Badge>
        ),
      },
      {
        header: t('observability.serviceAnalysis.decisions.columns.chosen'),
        cell: (row) => <span className="font-mono text-xs text-ink-2">{row.chosenServerId ?? dash}</span>,
      },
      {
        header: t('observability.serviceAnalysis.decisions.columns.reason'),
        cell: (row) => (
          <span className="text-xs text-ink-3">
            {row.failReason ??
              (row.excludedCount > 0
                ? t('observability.serviceAnalysis.decisions.excludedSummary', { count: row.excludedCount })
                : dash)}
          </span>
        ),
      },
    ],
    [t, dash],
  )

  const toolbar = (
    <div className="grid gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="mr-1 flex items-center gap-2 text-[13px] font-semibold text-ink-1">
          <span className="grid size-[26px] place-items-center rounded-lg bg-brand-50 text-brand">
            <Workflow className="size-[15px]" />
          </span>
          {t('observability.serviceAnalysis.decisions.title')}
        </span>
        <span className="text-xs text-ink-4">{t('observability.serviceAnalysis.decisions.mission')}</span>
        {total > 0 && <span className="text-xs text-ink-3">{t('observability.common.total', { count: total })}</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <WindowSelect
          value={windowKey}
          keys={['1h', '6h', '24h', '7d']}
          onChange={(key) => {
            setWindowKey(key)
            resetPaging()
          }}
        />
        {/* 服务器筛选走下拉 + 关键字：手输完整 serverId 容易拼错 */}
        <ServerFilterSelect
          value={keyword}
          onChange={(value) => {
            setKeyword(value)
            resetPaging()
          }}
          label={t('observability.serviceAnalysis.decisions.filterServer')}
          className="w-56"
        />
        <FilterSelect
          label={t('observability.serviceAnalysis.decisions.filterResult')}
          value={result}
          options={RESULTS.map((v) => ({
            value: v,
            label: t(`observability.serviceAnalysis.decisions.result.${v}`),
          }))}
          onChange={(value) => {
            setResult(value)
            // reason 只对失败决策有意义：用户切到「成功 / 全部」是显式改变查询意图，
            // 若保留深链带入的失败原因，两个互斥条件叠加只会得到永远为空的列表。
            if (value !== 'failed') {
              setReason('')
            }
            resetPaging()
          }}
        />
        <label className="flex cursor-pointer items-center gap-2 text-sm text-ink-2" title={t('observability.common.includeArchivedHint')}>
          <Checkbox
            checked={cold}
            onCheckedChange={(v) => {
              setCold(v === true)
              resetPaging()
            }}
            aria-label={t('observability.common.includeArchived')}
          />
          {t('observability.common.includeArchived')}
        </label>
      </div>
    </div>
  )

  return (
    <MasterDetail
      master={
        <ListCard
          toolbar={toolbar}
          footer={
            cold
              ? nextCursor !== null || cursor.canPrev
                ? (
                    <CursorPager
                      pageIndex={cursor.pageIndex}
                      canPrev={cursor.canPrev}
                      canNext={nextCursor !== null}
                      onPrev={cursor.goPrev}
                      onNext={() => {
                        if (nextCursor !== null) {
                          cursor.goNext(nextCursor)
                        }
                      }}
                    />
                  )
                : undefined
              : total > PAGE_SIZE
                ? <Pager page={page} pageCount={pageCount} total={total} onPageChange={setPage} />
                : undefined
          }
        >
          <PageAsyncSection
            isLoading={query.isPending}
            isError={query.isError}
            error={query.error}
            skeleton={<TableSkeleton columns={columns.length} rows={8} />}
          >
            <PageDataTable
              columns={columns}
              rows={decisionRows}
              rowKey={(row) => row.traceId}
              emptyText={t('observability.serviceAnalysis.decisions.empty')}
              density="compact"
              onRowClick={(row) => {
                setSelected(row.traceId)
              }}
              rowClassName={(row) => (row.traceId === selected ? 'bg-brand-50/60' : undefined)}
            />
          </PageAsyncSection>
        </ListCard>
      }
      detail={selected === null ? null : <DecisionDetail traceId={selected} />}
      detailTitle={t('observability.serviceAnalysis.decisions.detailTitle')}
      closeLabel={t('observability.common.close')}
      onClose={() => {
        setSelected(null)
      }}
    />
  )
}
