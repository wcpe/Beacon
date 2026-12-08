// 告警事件页（/alert-events）：主从布局——KPI + 主列（吸顶过滤 + 自区滚列表 + 分页），右侧非模态详情面板。
// 详情面板内完成标记已读 / 标记处理写闭环，状态即时更新；与 /audits、/servers 互跳（FR-157）。
// 列表支持多选 open 行，工具栏批量标记已读 / 批量标记处理（顺序 POST 单条 handle API）；
// 工具条另提供跨页「一键已读」「一键处理」两个并列主操作（FR-229）。
import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { Check, CheckCheck, TriangleAlert } from 'lucide-react'

import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  TableSkeleton,
  Textarea,
  type DataTableColumn,
} from '@beacon/ui'
import PageDataTable from '../features/shared/page-data-table'
import PageAsyncSection from '../features/shared/page-async-section'
import type { AlertEventItem } from '@beacon/contracts'

import { ApiClientError } from '../api/http'
import { fetchAlertEvents, handleAlertEvent, handleAlertEventsBatch, overrideAlertLevel } from '../api/observability'
import { notifySuccess } from '../lib/notify'
import { useObservationScopeQuery, useEnvScopePending } from '../features/env/use-env-scope'
import {
  alertSubtitle,
  healthStatusLabel,
  parseHealthTransition,
} from '../features/observability/alert-transition'
import FilterSelect from '../features/observability/filter-select'
import ListCard from '../features/shared/list-card'
import MasterDetail from '../features/shared/master-detail'
import PageTitle from '../shell/page-title'
import Pager from '../features/observability/pager'
import AlertDetailPanel, { type HandleIntent } from './alert-events/alert-detail-panel'
import AlertKpi from './alert-events/alert-kpi'

const PAGE_SIZE = 15
const LEVELS = ['info', 'warning', 'critical'] as const
const TYPES = ['health-transition', 'publish-fail', 'backend-unreachable'] as const
const STATUSES = ['open', 'acknowledged', 'resolved'] as const

// 告警级别 → 状态药丸语义 variant：严重危急、警告注意、提示次要。
function levelBadgeVariant(level: AlertEventItem['level']): 'crit' | 'warn' | 'off' {
  if (level === 'critical') {
    return 'crit'
  }
  if (level === 'warning') {
    return 'warn'
  }
  return 'off'
}

// 处理状态 → 状态药丸语义 variant：待处理危急、已处理正常、已读次要。
function statusBadgeVariant(status: AlertEventItem['status']): 'crit' | 'ok' | 'off' {
  if (status === 'open') {
    return 'crit'
  }
  if (status === 'resolved') {
    return 'ok'
  }
  return 'off'
}

// 健康流转解析与标签：见 features/observability/alert-transition

export default function AlertEventsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // 列表与批量写共用页眉「观测范围」选择器（observation-scope 真源），保证所见即所改（FR-229 guard）。
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const scopeQuery = useObservationScopeQuery()

  const [searchParams, setSearchParams] = useSearchParams()
  const [level, setLevel] = useState('all')
  const [type, setType] = useState('all')
  const urlStatusRaw = searchParams.get('status')
  const urlStatus = STATUSES.includes(urlStatusRaw as (typeof STATUSES)[number]) ? urlStatusRaw : null
  const [status, setStatus] = useState(urlStatus ?? 'all')
  useEffect(() => {
    if (urlStatus !== null) {
      setStatus(urlStatus)
    }
  }, [urlStatus])
  const serverId = searchParams.get('serverId') ?? ''
  const namespace = searchParams.get('namespace') ?? ''
  const [page, setPage] = useState(1)
  useEffect(() => {
    setPage(1)
  }, [serverId, namespace])
  const [selectedId, setSelectedId] = useState<number | null>(null)
  // 批量勾选：仅 open 行 id
  const [checkedIds, setCheckedIds] = useState<Set<number>>(new Set())
  // 批量 resolved 时展开备注区
  const [batchResolveOpen, setBatchResolveOpen] = useState(false)
  const [batchNote, setBatchNote] = useState('')
  // 单条处理错误（详情面板内联）
  const [errorText, setErrorText] = useState<string | null>(null)
  // 批量进度 / 批量错误（工具栏内联，与详情错误分离）
  const [batchProgress, setBatchProgress] = useState<string | null>(null)
  const [batchErrorText, setBatchErrorText] = useState<string | null>(null)
  // FR-229：按当前筛选跨页批量（作用于全部命中 open 条目，而非仅当前页勾选）
  const [filterBatchOpen, setFilterBatchOpen] = useState(false)
  const [filterBatchNote, setFilterBatchNote] = useState('')
  const [filterBatchPending, setFilterBatchPending] = useState(false)
  const [filterBatchResult, setFilterBatchResult] = useState<string | null>(null)

  const query = useQuery({
    queryKey: ['alert-events', level, type, status, serverId, namespace, page, scopeQuery],
    queryFn: () =>
      fetchAlertEvents({
        level: level === 'all' ? undefined : level,
        type: type === 'all' ? undefined : type,
        status: status === 'all' ? undefined : status,
        serverId: serverId === '' ? undefined : serverId,
        namespace: namespace === '' ? undefined : namespace,
        ...scopeQuery,
        page,
        size: PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })

  const rows = useMemo(() => query.data?.items ?? [], [query.data])

  // 选中行从最新数据派生，写操作后状态即时反映到详情面板
  const selected = useMemo(
    () => rows.find((row) => row.id === selectedId) ?? null,
    [rows, selectedId],
  )

  // 当前页 open 行（批量勾选范围）
  const openRows = useMemo(() => rows.filter((row) => row.status === 'open'), [rows])
  const openIds = useMemo(() => openRows.map((row) => row.id), [openRows])
  const allOpenChecked = openIds.length > 0 && openIds.every((id) => checkedIds.has(id))
  const someOpenChecked = openIds.some((id) => checkedIds.has(id))

  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  // 切换筛选时清空勾选（level / type / status / page 任一变）
  const clearSelection = () => {
    setCheckedIds(new Set())
    setBatchResolveOpen(false)
    setBatchNote('')
    setBatchProgress(null)
    setBatchErrorText(null)
  }

  const toggleOne = (id: number, open: boolean) => {
    if (!open) {
      return
    }
    setCheckedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  const toggleAllOpen = () => {
    setCheckedIds((prev) => {
      if (openIds.length === 0) {
        return prev
      }
      // 已全选则清空当前页 open；否则并入当前页 open
      if (openIds.every((id) => prev.has(id))) {
        const next = new Set(prev)
        for (const id of openIds) {
          next.delete(id)
        }
        return next
      }
      const next = new Set(prev)
      for (const id of openIds) {
        next.add(id)
      }
      return next
    })
  }

  const mutation = useMutation({
    mutationFn: ({ id, intent, note }: { id: number; intent: HandleIntent; note: string }) =>
      handleAlertEvent(id, { status: intent, note: note === '' ? undefined : note }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['alert-events'] })
    },
    onError: (error) => {
      setErrorText(error instanceof ApiClientError ? error.message : String(error))
    },
  })

  // FR-231：人工升降告警级别
  const levelMutation = useMutation({
    mutationFn: ({ id, level }: { id: number; level: AlertEventItem['level'] }) => overrideAlertLevel(id, level),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['alert-events'] })
    },
    onError: (error) => {
      setErrorText(error instanceof ApiClientError ? error.message : String(error))
    },
  })

  // 批量：对选中 id 顺序 await 单条 handle；全部成功后 invalidate；部分失败展示 batchErrorText
  const runBatch = async (intent: HandleIntent, note: string) => {
    const ids = Array.from(checkedIds)
    if (ids.length === 0) {
      return
    }
    setBatchErrorText(null)
    setBatchProgress(t('observability.alertEvents.batchProgress', { done: 0, total: ids.length }))
    let ok = 0
    let fail = 0
    let lastError: string | null = null
    for (let i = 0; i < ids.length; i += 1) {
      const id = ids[i]
      try {
        await handleAlertEvent(id, { status: intent, note: note === '' ? undefined : note })
        ok += 1
      } catch (error) {
        fail += 1
        lastError = error instanceof ApiClientError ? error.message : String(error)
      }
      setBatchProgress(t('observability.alertEvents.batchProgress', { done: i + 1, total: ids.length }))
    }
    await queryClient.invalidateQueries({ queryKey: ['alert-events'] })
    setBatchProgress(null)
    setCheckedIds(new Set())
    setBatchResolveOpen(false)
    setBatchNote('')
    if (fail > 0) {
      setBatchErrorText(
        lastError
          ? `${t('observability.alertEvents.batchPartialFail', { ok, fail })}：${lastError}`
          : t('observability.alertEvents.batchPartialFail', { ok, fail }),
      )
    }
  }

  const batchPending = batchProgress !== null

  // FR-229：按当前筛选（level/type；观测范围由服务端解析）跨页批量处理全部命中 open 条目。
  const runFilterBatch = async (intent: Extract<HandleIntent, 'acknowledged' | 'resolved'>, note: string) => {
    setBatchErrorText(null)
    setFilterBatchResult(null)
    setFilterBatchPending(true)
    try {
      const res = await handleAlertEventsBatch({
        filter: {
          level: level === 'all' ? undefined : level,
          type: type === 'all' ? undefined : type,
          serverId: serverId === '' ? undefined : serverId,
          namespace: namespace === '' ? undefined : namespace,
        },
        status: intent,
        note: note === '' ? undefined : note,
      }, scopeQuery)
      await queryClient.invalidateQueries({ queryKey: ['alert-events'] })
      setFilterBatchResult(t('observability.alertEvents.filterBatchResult', { count: res.affected }))
      setFilterBatchOpen(false)
      setFilterBatchNote('')
      notifySuccess(t('observability.alertEvents.filterBatchResult', { count: res.affected }))
    } catch (error) {
      setBatchErrorText(error instanceof ApiClientError ? error.message : String(error))
    } finally {
      setFilterBatchPending(false)
    }
  }

  const columns = useMemo<DataTableColumn<AlertEventItem>[]>(
    () => [
      {
        header: (
          <Checkbox
            checked={allOpenChecked ? true : someOpenChecked ? 'indeterminate' : false}
            disabled={openIds.length === 0 || batchPending}
            onCheckedChange={() => {
              toggleAllOpen()
            }}
            aria-label={t('observability.alertEvents.batchSelected', { count: openIds.length })}
            onClick={(e) => {
              e.stopPropagation()
            }}
          />
        ),
        cell: (row) => {
          const isOpen = row.status === 'open'
          return (
            <span
              onClick={(e) => {
                e.stopPropagation()
              }}
              onKeyDown={(e) => {
                e.stopPropagation()
              }}
            >
              <Checkbox
                checked={checkedIds.has(row.id)}
                disabled={!isOpen || batchPending}
                onCheckedChange={() => {
                  toggleOne(row.id, isOpen)
                }}
                aria-label={String(row.id)}
              />
            </span>
          )
        },
      },
      {
        header: t('observability.alertEvents.columns.time'),
        cell: (row) => (
          <div className="grid gap-0.5 text-xs">
            <span className="tabular-nums text-ink-3">{new Date(row.createdAt).toLocaleString()}</span>
            {/* FR-232：收敛后展示最近一次触发时刻，便于分辨「反复发生」 */}
            {(row.occurrenceCount ?? 1) > 1 && row.lastAt != null && (
              <span className="tabular-nums text-ink-4">
                {t('observability.alertEvents.lastAt', { time: new Date(row.lastAt).toLocaleTimeString() })}
              </span>
            )}
          </div>
        ),
      },
      {
        header: t('observability.alertEvents.columns.level'),
        cell: (row) => {
          // FR-231：展示「生效级别」——人工改级（severityOverride）优先于自动分级，
          // 与后端按生效级别筛选保持一致；✎ 标记仍保留以示该行为人工调整。
          const effectiveLevel = row.severityOverride ?? row.level
          return (
            <span className="inline-flex items-center gap-1">
              <Badge variant={levelBadgeVariant(effectiveLevel)}>
                {t(`observability.alertEvents.level.${effectiveLevel}`)}
              </Badge>
              {/* FR-232：同键合并计数徽标（×N） */}
              {(row.occurrenceCount ?? 1) > 1 && (
                <Badge variant="secondary" className="tnum">
                  ×{row.occurrenceCount}
                </Badge>
              )}
              {/* FR-231：人工调整标记 */}
              {row.severityOverride != null && <Badge variant="outline">✎</Badge>}
            </span>
          )
        },
      },
      {
        header: t('observability.alertEvents.columns.type'),
        cell: (row) => <span className="text-ink-3">{t(`observability.alertEvents.type.${row.type}`)}</span>,
      },
      {
        header: t('observability.alertEvents.columns.serverId'),
        cell: (row) => <span className="font-mono text-xs text-ink-2">{row.serverId}</span>,
      },
      {
        header: t('observability.alertEvents.columns.transition'),
        cell: (row) => {
          const tr = parseHealthTransition(row)
          if (tr === null) {
            // 非健康流转类告警：用摘要截断，避免空列
            if (row.type !== 'health-transition') {
              return (
                <span className="line-clamp-1 max-w-[14rem] text-xs text-ink-3" title={row.message}>
                  {row.message || t('observability.alertEvents.transitionUnknown')}
                </span>
              )
            }
            return <span className="text-ink-4">{t('observability.alertEvents.transitionUnknown')}</span>
          }
          return (
            <span className="inline-flex flex-wrap items-center gap-1 text-xs">
              <Badge variant="off">{healthStatusLabel(t, tr.from)}</Badge>
              <span className="text-ink-4">→</span>
              <Badge variant={row.level === 'critical' ? 'crit' : 'warn'}>{healthStatusLabel(t, tr.to)}</Badge>
            </span>
          )
        },
      },
      {
        header: t('observability.alertEvents.columns.message'),
        cell: (row) => {
          // 健康流转摘要 i18n；其它类型保留后端原文
          const summary = row.type === 'health-transition' ? alertSubtitle(row, t) : row.message
          return (
            <span className="line-clamp-2 max-w-[18rem] text-ink-2" title={summary}>
              {summary || '—'}
            </span>
          )
        },
      },
      {
        header: t('observability.alertEvents.columns.status'),
        cell: (row) => (
          <Badge variant={statusBadgeVariant(row.status)}>{t(`observability.alertEvents.status.${row.status}`)}</Badge>
        ),
      },
    ],
    [t, checkedIds, allOpenChecked, someOpenChecked, openIds.length, batchPending],
  )

  const toolbar = (
    <div className="grid gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="mr-1 flex items-center gap-2 text-[13px] font-semibold text-ink-1">
          <span className="grid size-[26px] place-items-center rounded-lg bg-brand-50 text-brand">
            <TriangleAlert className="size-[15px]" />
          </span>
          {t('observability.alertEvents.listTitle')}
        </span>
        {total > 0 && <span className="text-xs text-ink-3">{t('observability.common.total', { count: total })}</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <FilterSelect
          label={t('observability.alertEvents.filterLevel')}
          value={level}
          options={LEVELS.map((v) => ({ value: v, label: t(`observability.alertEvents.level.${v}`) }))}
          onChange={(value) => {
            setLevel(value)
            setPage(1)
            clearSelection()
          }}
        />
        <FilterSelect
          label={t('observability.alertEvents.filterType')}
          value={type}
          options={TYPES.map((v) => ({ value: v, label: t(`observability.alertEvents.type.${v}`) }))}
          onChange={(value) => {
            setType(value)
            setPage(1)
            clearSelection()
          }}
        />
        <FilterSelect
          label={t('observability.alertEvents.filterStatus')}
          value={status}
          options={STATUSES.map((v) => ({ value: v, label: t(`observability.alertEvents.status.${v}`) }))}
          onChange={(value) => {
            setStatus(value)
            // 手动切换同步回 URL：深链与手动操作是同一份过滤真源，
            // 否则复制链接 / 刷新后回退到深链状态，与当前列表看到的不一致。
            const next = new URLSearchParams(searchParams)
            if (value === 'all') {
              next.delete('status')
            } else {
              next.set('status', value)
            }
            setSearchParams(next, { replace: true })
            setPage(1)
            clearSelection()
          }}
        />
        {serverId !== '' && (
          <Badge variant="secondary" className="gap-1">
            {t('observability.alertEvents.columns.serverId')}: <span className="font-mono">{serverId}</span>
            {namespace !== '' && <span className="text-ink-4">@ {namespace}</span>}
            <button
              type="button"
              className="ml-1 rounded-sm text-ink-3 hover:text-ink-1"
              aria-label={t('observability.common.filterReset')}
              onClick={() => {
                const next = new URLSearchParams(searchParams)
                next.delete('serverId')
                next.delete('namespace')
                setSearchParams(next)
                setPage(1)
                clearSelection()
              }}
            >
              ×
            </button>
          </Badge>
        )}
      </div>
      {/* FR-229：跨页一键操作条——「一键已读」「一键处理」并列显眼主操作，
          作用集＝当前筛选命中的全部 open 条目（跨页），由后端 HandleBatch 保证只影响 open 行 */}
      <div className="grid gap-2 rounded-lg border border-border bg-card px-2.5 py-2">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            variant="default"
            disabled={filterBatchPending || total === 0}
            title={t('observability.alertEvents.filterBatchAckHint')}
            onClick={() => {
              void runFilterBatch('acknowledged', '')
            }}
          >
            <Check className="size-3.5" />
            {t('observability.alertEvents.filterBatchAck')}
          </Button>
          {/* 一键处理：直接点开到原因填写弹窗（原因必填），不再藏在弹窗的提交按钮里 */}
          <Button
            size="sm"
            variant="outline"
            disabled={filterBatchPending || total === 0}
            title={t('observability.alertEvents.filterBatchHint')}
            onClick={() => {
              setFilterBatchOpen(true)
              setBatchErrorText(null)
            }}
          >
            <CheckCheck className="size-3.5" />
            {t('observability.alertEvents.filterBatchResolve')}
          </Button>
          {filterBatchResult !== null && <span className="text-xs text-ok">{filterBatchResult}</span>}
          {filterBatchPending && <span className="text-xs text-ink-3">{t('observability.alertEvents.batchProgress', { done: 0, total: 1 })}</span>}
          {/* 禁用态无法 hover 出 title，故把不可用原因直接写在旁边 */}
          {total === 0 && <span className="text-xs text-ink-4">{t('observability.alertEvents.filterBatchEmpty')}</span>}
        </div>
      </div>
      {/* 一键处理：按筛选批量「标记处理」需填原因，走模态填单，不在工具条内联撑开 */}
      <Dialog
        open={filterBatchOpen}
        onOpenChange={(open) => {
          setFilterBatchOpen(open)
          if (!open) setBatchErrorText(null)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('observability.alertEvents.filterBatchResolve')}</DialogTitle>
            <DialogDescription>{t('observability.alertEvents.filterBatchHint')}</DialogDescription>
          </DialogHeader>
          <Textarea
            value={filterBatchNote}
            placeholder={t('observability.alertEvents.batchNotePlaceholder')}
            onChange={(e) => {
              setFilterBatchNote(e.target.value)
            }}
            disabled={filterBatchPending}
          />
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => {
                setFilterBatchOpen(false)
              }}
            >
              {t('observability.alertEvents.cancel')}
            </Button>
            <Button
              disabled={filterBatchPending || filterBatchNote.trim() === ''}
              onClick={() => {
                void runFilterBatch('resolved', filterBatchNote.trim())
              }}
            >
              {t('observability.alertEvents.filterBatchResolve')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {/* 批量操作条：已选 N + 批量标记已读 / 批量标记处理 */}
      {checkedIds.size > 0 && (
        <div className="grid gap-2 rounded-lg border border-border bg-secondary/40 px-2.5 py-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-medium text-brand-600">
              {t('observability.alertEvents.batchSelected', { count: checkedIds.size })}
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={batchPending}
              onClick={() => {
                void runBatch('acknowledged', '')
              }}
            >
              {t('observability.alertEvents.batchAcknowledge')}
            </Button>
            <Button
              size="sm"
              disabled={batchPending}
              onClick={() => {
                setBatchResolveOpen((v) => !v)
                setBatchErrorText(null)
              }}
            >
              {t('observability.alertEvents.batchResolve')}
            </Button>
            {batchProgress !== null && <span className="text-xs text-ink-3">{batchProgress}</span>}
          </div>
        </div>
      )}
      {/* 勾选后批量「标记处理」：需填原因，走模态填单，不撑高批量操作条 */}
      <Dialog
        open={batchResolveOpen}
        onOpenChange={(open) => {
          setBatchResolveOpen(open)
          if (!open) {
            setBatchNote('')
            setBatchErrorText(null)
          }
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('observability.alertEvents.confirmResolve')}</DialogTitle>
            <DialogDescription>
              {t('observability.alertEvents.batchSelected', { count: checkedIds.size })}
            </DialogDescription>
          </DialogHeader>
          <Textarea
            value={batchNote}
            placeholder={t('observability.alertEvents.batchNotePlaceholder')}
            onChange={(e) => {
              setBatchNote(e.target.value)
            }}
            disabled={batchPending}
          />
          <DialogFooter>
            <Button
              variant="outline"
              disabled={batchPending}
              onClick={() => {
                setBatchResolveOpen(false)
                setBatchNote('')
              }}
            >
              {t('observability.alertEvents.cancel')}
            </Button>
            <Button
              disabled={batchPending || batchNote.trim() === ''}
              onClick={() => {
                void runBatch('resolved', batchNote.trim())
              }}
            >
              {t('observability.alertEvents.confirmResolve')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {batchErrorText !== null && <p className="text-sm text-destructive">{batchErrorText}</p>}
    </div>
  )

  const master = (
    <PageAsyncSection isLoading={false}>
      <div className="grid gap-3.5">
        <AlertKpi total={total} items={query.data?.items ?? []} />
        <ListCard
          toolbar={toolbar}
          footer={
            total > PAGE_SIZE ? (
              <Pager
                page={page}
                pageCount={pageCount}
                total={total}
                onPageChange={(next) => {
                  setPage(next)
                  clearSelection()
                }}
              />
            ) : undefined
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
              rows={rows}
              rowKey={(row) => String(row.id)}
              emptyText={t('observability.alertEvents.listEmpty')}
              density="compact"
              onRowClick={(row) => {
                setErrorText(null)
                setSelectedId(row.id)
              }}
              rowClassName={(row) => (row.id === selectedId ? 'bg-brand-50/60' : undefined)}
            />
          </PageAsyncSection>
        </ListCard>
      </div>
    </PageAsyncSection>
  )

  return (
    <section className="grid gap-4">
      {/* 页面级 h1（sr-only）：本页无可见大标题，只补语义，不参与布局 */}
      <PageTitle titleKey="nav.alertEvents" />
      <MasterDetail
        master={master}
        detail={
          selected ? (
            <AlertDetailPanel
              item={selected}
              pending={mutation.isPending}
              errorText={errorText}
              onHandle={(intent, note) => {
                setErrorText(null)
                mutation.mutate({ id: selected.id, intent, note })
              }}
              onOverrideLevel={(level) => {
                setErrorText(null)
                levelMutation.mutate({ id: selected.id, level })
              }}
              levelPending={levelMutation.isPending}
            />
          ) : null
        }
        detailTitle={t('observability.alertEvents.detailTitle')}
        closeLabel={t('observability.common.close')}
        onClose={() => {
          setSelectedId(null)
          setErrorText(null)
        }}
      />
    </section>
  )
}
