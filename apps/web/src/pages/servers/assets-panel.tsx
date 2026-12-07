// 服务器资产主列表（页面主体）：KPI 卡带（图标 + 文字：总数 / 在线 / 待确认 / 未分配 / 健康异常 /
// 遗留无身份）+ 吸顶筛选/操作条（keyword + 类型 + 分配状态 + 待确认入口 + 批量操作）+ 高密度分页表。
// 列表区自身滚动，筛选条 sticky 吸顶不被推走。
// 点某行看健康详情走右侧抽屉（onViewHealth 回调），绝不内联展开把下面内容顶走。

import type { ReactNode } from 'react'
import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import {
  Activity,
  Ban,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  CircleHelp,
  DoorOpen,
  Gauge,
  Inbox,
  Link2Off,
  MapPinOff,
  MoreHorizontal,
  Network,
  PowerOff,
  Search,
  Server,
  ShieldAlert,
  ShieldOff,
  Tag,
  X,
} from 'lucide-react'

import {
  Badge,
  Button,
  Checkbox,
  DestructiveConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Input,
  KpiCard,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
  TableSkeleton,
  cn,
  levelText,
  type DataTableColumn,
  type KpiTone,
} from '@beacon/ui'
import PageDataTable from '../../features/shared/page-data-table'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { HealthItem, MetricsSeriesPoint, ServerItem } from '@beacon/contracts'
import {
  ApiClientError,
  type ApprovalTicket,
  type ServerQuery,
  disableIdentity,
  fetchIdentities,
  fetchServers,
  setDefaultEntry,
  setDraining,
  unbindIdentity,
} from '../../api/cluster'
import { fetchAllHealthList, fetchMetricsSeries } from '../../api/metrics'
import LifecycleApprovalControl from '../../features/lifecycle/approval-control'
import {
  fetchPagedItemsByEnvScope,
  resolveRequestNamespaceScope,
  useEnvNamespaceScope,
  useEnvScopePending,
} from '../../features/env/use-env-scope'
import PageSkeleton from '../../features/shared/page-skeleton'
import { notifyError, notifySuccess } from '../../lib/notify'
import { LEVEL_META, badgeOf } from './health-level'
import ReasonDialog from './reason-dialog'
import TagDialog from './tag-dialog'

const PAGE_SIZE = 15

// 身份归属判定的最小入参：ServerItem 与 HealthItem 都含这两项，故同一判定函数两处复用。
interface IdentifiableServer {
  namespaceId: number
  serverId: string
}

// 单张 KPI 卡的数据（纯展示，取数与派生在组件内完成）。
interface KpiCardItem {
  key: string
  label: string
  value: string | number
  icon: ReactNode
  tone: KpiTone
}

// F1：操作「?」说明——小问号按钮 + 悬停 / 聚焦弹出解释（自带 Provider，不依赖全局挂载）。
function HelpTip({ text }: { text: string }) {
  return (
    <TooltipProvider delayDuration={100}>
      <Tooltip>
        <TooltipTrigger asChild>
          <button
            type="button"
            aria-label={text}
            className="grid size-4 shrink-0 place-items-center rounded-full text-ink-4 transition-colors hover:text-ink-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
          >
            <CircleHelp className="size-3.5" aria-hidden />
          </button>
        </TooltipTrigger>
        <TooltipContent className="max-w-[260px] text-[11.5px] leading-relaxed">{text}</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}

// 行动作意图（defaultEntry 走无原因确认框：v2 端点仅收 value，操作人经审计记录）
type RowAction =
  | { kind: 'disable'; row: ServerItem }
  | { kind: 'unbind'; row: ServerItem }
  | { kind: 'draining'; row: ServerItem; next: boolean }
  | { kind: 'defaultEntry'; row: ServerItem; next: boolean }

type ServerHealthLevelFilter = NonNullable<ServerQuery['healthLevel']> | 'all'

function parseHealthLevelFilter(value: string): ServerHealthLevelFilter {
  return value === 'healthy' || value === 'degraded' || value === 'unhealthy' ? value : 'all'
}

interface AssetsPanelProps {
  namespaceId?: number
  // 查看健康详情（父级用右侧抽屉承载）
  onViewHealth: (serverId: string, namespaceId: number) => void
  // 打开注册待确认抽屉
  onOpenPending: () => void
  // 待确认数（吸顶入口徽标）；null = 观测范围仍在解析，计数未知，不渲染徽标
  pendingCount: number | null
  // URL / 互跳预填搜索（如 ?keyword=lobby）
  initialKeyword?: string
  /**
   * URL 深链预置健康等级过滤（如首页「不健康实例」卡下钻 ?level=unhealthy）。
   *
   * 健康等级来自运行态健康视图（内存），不是 servers 表里的列；
   * 服务端按同一内存视图在资产分页前过滤，保证翻页不漏项且不受 URL 长度限制。
   */
  initialLevel?: string
}

export default function AssetsPanel(props: AssetsPanelProps) {
  return (
    <PageAsyncSection isLoading={false}>
      <AssetsPanelContent {...props} />
    </PageAsyncSection>
  )
}

function AssetsPanelContent({
  namespaceId,
  onViewHealth,
  onOpenPending,
  pendingCount,
  initialKeyword = '',
  initialLevel = 'all',
}: AssetsPanelProps) {
  const [searchParams, setSearchParams] = useSearchParams()
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // FR-178：顶栏 env 作用域与页内命名空间合成受限请求范围。
  const envScope = useEnvNamespaceScope()
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const requestScope = resolveRequestNamespaceScope(namespaceId, envScope)

  const [keyword, setKeyword] = useState(initialKeyword)
  const [kind, setKind] = useState<string>('all')
  const [assigned, setAssigned] = useState<string>('all')
  const [page, setPage] = useState(1)
  // 健康等级过滤（all / healthy / degraded / unhealthy）：深链可预置
  const [healthLevel, setHealthLevel] = useState<ServerHealthLevelFilter>(parseHealthLevelFilter(initialLevel))
  // 同页二次深链（例如已在 /servers 再点首页下钻）也要接收最新 keyword / level；
  // useState 初值只在首次挂载生效，不能靠它响应 searchParams 变化。
  useEffect(() => {
    setKeyword(initialKeyword)
    setPage(1)
  }, [initialKeyword])
  useEffect(() => {
    setHealthLevel(parseHealthLevelFilter(initialLevel))
    setPage(1)
  }, [initialLevel])
  // FR-227：标签交集筛选（空格 / 逗号分隔 key:value），与列表 API 的重复 tag 参数对齐。
  const [tagFilter, setTagFilter] = useState('')
  // 标签编辑弹窗目标 server（null 关闭）
  const [tagServer, setTagServer] = useState<ServerItem | null>(null)
  const tagFilterList = useMemo(
    () =>
      tagFilter
        .split(/[\s,]+/)
        .map((part) => part.trim())
        .filter((part) => part.includes(':') && !part.startsWith(':')),
    [tagFilter],
  )
  // 身份维：all | active（有可迁绑定）| residual（无活跃身份的遗留行）
  const [identityFilter, setIdentityFilter] = useState<string>('all')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [action, setAction] = useState<RowAction | null>(null)
  const [errorText, setErrorText] = useState<string | null>(null)
  const [approvalTicket, setApprovalTicket] = useState<ApprovalTicket | null>(null)

  // 健康视图列表：serverId → 健康分/等级/可调度/不可调度原因，供列表行直显基础健康信息（一眼可见，不必点开详情）。
  // 每个命名空间最多一次健康请求，避免逐行查详情的 N+1。
  const healthQuery = useQuery({
    queryKey: ['health', 'list', requestScope],
    queryFn: () =>
      fetchPagedItemsByEnvScope(requestScope, (namespaceId) =>
        fetchAllHealthList({ namespaceId }).then((items) => ({ items, total: items.length })),
      ),
  })
  const healthByServer = useMemo(() => {
    const map = new Map<string, HealthItem>()
    for (const item of healthQuery.data?.items ?? []) {
      map.set(`${String(item.namespaceId)}:${item.serverId}`, item)
    }
    return map
  }, [healthQuery.data])

  const query = useQuery({
    queryKey: ['servers', 'assets', requestScope, keyword, kind, assigned, tagFilterList, healthLevel, page],
    queryFn: () =>
      fetchPagedItemsByEnvScope(
        requestScope,
        (namespaceId, pageRequest) =>
          fetchServers({
            namespaceId,
            keyword: keyword.trim() === '' ? undefined : keyword.trim(),
            kind: kind === 'all' ? undefined : kind,
            assigned: assigned === 'all' ? undefined : assigned === 'yes',
            healthLevel: healthLevel === 'all' ? undefined : healthLevel,
            tags: tagFilterList.length === 0 ? undefined : tagFilterList,
            page: pageRequest?.page ?? page,
            pageSize: pageRequest?.pageSize ?? PAGE_SIZE,
          }),
        {
          page,
          pageSize: PAGE_SIZE,
          compare: (left, right) => left.namespaceId - right.namespaceId || left.serverId.localeCompare(right.serverId),
        },
      ),
    placeholderData: keepPreviousData,
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })

  // 身份端点按 identityId 定位，server 列表只给 serverId，故拉一份身份表建 serverId→identityId 映射。
  const identitiesQuery = useQuery({
    queryKey: ['identities', 'by-server', requestScope],
    queryFn: () =>
      fetchPagedItemsByEnvScope(requestScope, (namespaceId) =>
        fetchIdentities({ namespaceId, pageSize: 1000 }),
      ),
  })
  // 同一 serverId 可能有多条历史身份（unbound/rejected/active）；解绑/禁用只对可迁状态生效，
  // 优先 active → disabled → conflict，避免命中已 unbound 的旧行导致 409 illegal_state。
  // 注意：仅有 unbound/rejected 历史时仍可能返回旧行——调用方可迁操作前必须再看 status。
  // 身份归属判定只需 (namespaceId, serverId) 两项；入参用该最小结构类型，使健康视图项（HealthItem，
  // 同含这两项）也能复用同一口径计算 scope 级「遗留无身份」，避免两处判定逻辑漂移。
  const identityMatchesOf = (row: IdentifiableServer) =>
    identitiesQuery.data?.items.filter(
      (item) => item.serverId === row.serverId && item.namespaceId === row.namespaceId,
    ) ?? []
  const actionableIdentityOf = (row: IdentifiableServer) => {
    const matches = identityMatchesOf(row)
    return (
      matches.find((item) => item.status === 'active') ??
      matches.find((item) => item.status === 'disabled') ??
      matches.find((item) => item.status === 'conflict') ??
      null
    )
  }
  const identityIdOf = (row: ServerItem): string | null => actionableIdentityOf(row)?.identityId ?? null
  // 展示用：可操作身份优先，否则取任意历史行 status（如 unbound/rejected），无则 none
  const identityStatusOf = (row: ServerItem): string => {
    const actionable = actionableIdentityOf(row)
    if (actionable !== null) {
      return actionable.status
    }
    return identityMatchesOf(row)[0]?.status ?? 'none'
  }
  // 解绑/禁用仅 active|disabled|conflict 可迁；已解绑/已拒绝/无身份时隐藏按钮，避免 409 假死
  const canTransitionIdentity = (row: IdentifiableServer): boolean => actionableIdentityOf(row) !== null

  // 身份维仍只作用于当前页；健康等级已在服务器查询分页前下推，不再做页内过滤。
  const rows = useMemo(() => {
    const items = query.data?.items ?? []
    if (identityFilter === 'all') {
      return items
    }
    return items.filter((row) => {
      const residual = !canTransitionIdentity(row)
      return identityFilter === 'residual' ? residual : !residual
    })
  }, [query.data, identityFilter, identitiesQuery.data])

  // 当前页各服的最新指标点（TPS / CPU / 在线人数）：一次请求带上整页 serverId，避免逐行 N+1。
  const pageServerIds = useMemo(() => rows.map((row) => row.serverId).join(','), [rows])
  const seriesQuery = useQuery({
    queryKey: ['servers', 'latest-metrics', pageServerIds],
    queryFn: () => fetchMetricsSeries({ serverId: pageServerIds, step: 60 }),
    enabled: pageServerIds !== '',
  })
  const latestMetricsByServer = useMemo(() => {
    const map = new Map<string, MetricsSeriesPoint>()
    for (const series of seriesQuery.data?.series ?? []) {
      const last = series.points.at(-1)
      if (last) {
        map.set(series.serverId, last)
      }
    }
    return map
  }, [seriesQuery.data])

  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['servers'] })

  const disableMutation = useMutation({
    mutationFn: ({ row, reason }: { row: ServerItem; reason: string }) => {
      const identityId = identityIdOf(row)
      if (identityId === null) {
        return Promise.reject(new ApiClientError(404, 'identity_not_found', '未找到该服务器的绑定身份'))
      }
      return disableIdentity(identityId, reason)
    },
    onSuccess: async () => {
      await invalidate()
      setAction(null)
      setErrorText(null)
      notifySuccess(t('cluster.servers.actions.disable'))
    },
    onError: (error) => {
      const text = messageOf(error)
      setErrorText(text)
      notifyError(text)
    },
  })
  const unbindMutation = useMutation({
    mutationFn: ({ row, reason }: { row: ServerItem; reason: string }) => {
      const identityId = identityIdOf(row)
      if (identityId === null) {
        return Promise.reject(new ApiClientError(404, 'identity_not_found', '未找到该服务器的绑定身份'))
      }
      return unbindIdentity(identityId, reason)
    },
    onSuccess: async () => {
      await invalidate()
      await queryClient.invalidateQueries({ queryKey: ['identities'] })
      await queryClient.invalidateQueries({ queryKey: ['zone-tree'] })
      setAction(null)
      setErrorText(null)
      notifySuccess(t('cluster.servers.actions.unbind'))
    },
    onError: (error) => {
      const text = messageOf(error)
      setErrorText(text)
      notifyError(text)
    },
  })
  const drainingMutation = useMutation({
    mutationFn: ({ row, reason, next }: { row: ServerItem; reason: string; next: boolean }) =>
      setDraining(row.serverId, next, reason),
    onSuccess: async (result, vars) => {
      await invalidate()
      setAction(null)
      setErrorText(null)
      setApprovalTicket('approvalRequestId' in result ? result : null)
      notifySuccess(
        vars.next
          ? t('cluster.servers.actions.startDraining')
          : t('cluster.servers.actions.stopDraining'),
      )
    },
    onError: (error) => {
      const text = messageOf(error)
      setErrorText(text)
      notifyError(text)
    },
  })
  // 默认入口 toggle（FR-48/ADR-0067）：v2 端点按行数字 id 定位、仅收 value；同区后设顶替先前。
  const defaultEntryMutation = useMutation({
    mutationFn: ({ row, next }: { row: ServerItem; next: boolean }) => setDefaultEntry(row.id, next),
    onSuccess: async (_data, vars) => {
      await invalidate()
      setAction(null)
      setErrorText(null)
      notifySuccess(
        vars.next
          ? t('cluster.servers.actions.setDefaultEntry')
          : t('cluster.servers.actions.clearDefaultEntry'),
      )
    },
    onError: (error) => {
      const text = messageOf(error)
      setErrorText(text)
      notifyError(text)
    },
  })

  const toggleRow = (serverId: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(serverId)) {
        next.delete(serverId)
      } else {
        next.add(serverId)
      }
      return next
    })
  }

  const columns = useMemo<DataTableColumn<ServerItem>[]>(
    () => [
      {
        header: '',
        headClassName: 'w-8',
        cell: (row) => (
          <Checkbox
            checked={selected.has(row.serverId)}
            onCheckedChange={() => {
              toggleRow(row.serverId)
            }}
            aria-label={t('common.selectRow', { id: row.serverId })}
            // 行整体点击已用于打开详情，勾选框自己吞掉事件避免误触发详情
            onClick={(e) => {
              e.stopPropagation()
            }}
          />
        ),
      },
      {
        header: t('cluster.servers.columns.serverId'),
        cell: (row) => {
          const isProxy = row.kind === 'proxy'
          const residual = !canTransitionIdentity(row)
          return (
            <span
              className={cn(
                'flex flex-wrap items-start gap-2 font-semibold',
                residual ? 'text-ink-4' : 'text-ink-1',
              )}
            >
              <span
                className={cn(
                  'grid size-5 place-items-center rounded-md',
                  residual
                    ? 'bg-muted text-ink-4'
                    : isProxy
                      ? 'bg-brand-100 text-brand-600'
                      : 'bg-brand-50 text-brand',
                )}
                aria-hidden
              >
                {isProxy ? <Network className="size-3" /> : <Server className="size-3" />}
              </span>
              <span className="grid min-w-0 gap-0.5">
                <span>{row.displayName ?? row.serverId}</span>
                <code className="font-mono text-[11px] font-normal text-ink-4">{row.serverId}</code>
              </span>
              {residual && (
                <Badge variant="off" title={t('cluster.servers.assets.residualHint')}>
                  {t('cluster.servers.assets.residualBadge')}
                </Badge>
              )}
              {residual && (
                <Badge variant="secondary" title={t('cluster.servers.actions.unbindUnavailableHint')}>
                  {t(`cluster.servers.identityStatus.${identityStatusOf(row)}`)}
                </Badge>
              )}
              {row.zoneId !== null && row.isDefaultEntry && (
                <Badge variant="brand">{t('cluster.zones.tree.defaultEntry')}</Badge>
              )}
              {row.draining && <Badge variant="warn">{t('cluster.zones.tree.draining')}</Badge>}
              {/* FR-227：标签 chip（key=value），过多则折叠为 +N */}
              {(row.tags ?? []).slice(0, 3).map((tag) => (
                <Badge key={tag.key} variant="outline" className="font-mono">
                  {tag.key}={tag.value}
                </Badge>
              ))}
              {(row.tags ?? []).length > 3 && (
                <Badge variant="outline">+{(row.tags ?? []).length - 3}</Badge>
              )}
            </span>
          )
        },
      },
      {
        header: t('cluster.servers.columns.kind'),
        cell: (row) => (
          <Badge variant={row.kind === 'proxy' ? 'brand' : 'secondary'} className="gap-1">
            {row.kind === 'proxy' ? <Network className="size-3" /> : <Server className="size-3" />}
            {t(`cluster.servers.kind.${row.kind}`)}
          </Badge>
        ),
      },
      {
        header: t('cluster.servers.columns.zone'),
        cell: (row) =>
          row.lobbyClusterId !== null ? (
            <Badge variant="secondary">{t('cluster.servers.assets.lobbyMember')}</Badge>
          ) : row.assigned ? (
            <span className="rounded-md border border-border-strong bg-surface-2 px-1.5 py-0.5 text-[11px] text-ink-3">
              {row.kind === 'backend'
                ? `${row.regionName ?? '-'} / ${row.zoneName ?? '-'}`
                : (row.bcClusterName ?? '-')}
            </span>
          ) : (
            <Badge variant="off">{t('cluster.servers.assets.assignedNo')}</Badge>
          ),
      },
      {
        header: t('cluster.servers.columns.health'),
        cell: (row) => {
          const health = healthByServer.get(`${String(row.namespaceId)}:${row.serverId}`)
          const level = health ? (LEVEL_META[health.level] ?? 'warn') : 'warn'
          // 不可调度原因：不叠第三颗药丸，改弱文案 + title 全量原因
          const reasonLabels =
            health && health.reasons.length > 0
              ? health.reasons.map((r) =>
                  t(`cluster.servers.schedReason.${r}`, { defaultValue: r }),
                )
              : []
          const reasonSummary =
            reasonLabels.length > 0
              ? reasonLabels[0] +
                (reasonLabels.length > 1 ? ` +${String(reasonLabels.length - 1)}` : '')
              : null
          return (
            <div className="flex min-w-0 flex-col gap-0.5">
              {/* 主信号 ≤2：在线态 + 健康分/等级 */}
              <div className="flex flex-wrap items-center gap-1.5">
                {row.online ? (
                  <Badge variant="ok" className="gap-1.5">
                    <span className="size-1.5 rounded-full bg-current" />
                    {t('cluster.servers.summary.online')}
                  </Badge>
                ) : (
                  <Badge variant="crit" className="gap-1.5">
                    <span className="size-1.5 rounded-full bg-current" />
                    {t('cluster.servers.health.lost')}
                  </Badge>
                )}
                {health && (
                  <span className="flex items-center gap-1">
                    <span className={cn('text-[12px] font-semibold tnum', levelText(level))}>
                      {health.score}
                    </span>
                    <Badge variant={badgeOf(level)} className="gap-1">
                      {t(`cluster.servers.health.level_${health.level}`)}
                    </Badge>
                  </span>
                )}
              </div>
              {health && !health.schedulable && (
                <span
                  className="max-w-[14rem] truncate text-[11px] text-ink-4"
                  title={
                    reasonLabels.length > 0
                      ? reasonLabels.join('、')
                      : t('cluster.servers.health.notSchedulable')
                  }
                >
                  {t('cluster.servers.health.notSchedulable')}
                  {reasonSummary != null ? ` · ${reasonSummary}` : ''}
                </span>
              )}
            </div>
          )
        },
      },
      {
        header: t('cluster.servers.columns.metrics'),
        cell: (row) => {
          const point = latestMetricsByServer.get(row.serverId)
          // 失联或指标未就绪时给占位，不展示误导性的旧数值
          if (!row.online || !point) {
            return <span className="text-ink-4">—</span>
          }
          return (
            <span className="tnum flex items-center gap-2.5 text-[12px] whitespace-nowrap">
              {/* TPS 只对子服有意义，代理不显示 */}
              {row.kind === 'backend' && (
                <span className="text-ink-4">
                  {t('cluster.servers.metrics.tps')}{' '}
                  <span className="font-semibold text-ink-2">{point.tpsAvg}</span>
                </span>
              )}
              <span className="text-ink-4">
                {t('cluster.servers.metrics.cpu')}{' '}
                <span className="font-semibold text-ink-2">{point.cpuPctAvg}%</span>
              </span>
              <span className="font-semibold text-ink-2">
                {t('cluster.servers.metrics.players', { count: point.onlineAvg })}
              </span>
            </span>
          )
        },
      },
      {
        header: (
          <span className="inline-flex items-center justify-end gap-1">
            {t('cluster.servers.columns.actions')}
            <HelpTip text={t('cluster.servers.actions.helpHint')} />
          </span>
        ),
        headClassName: 'text-right',
        className: 'text-right',
        cell: (row) => {
          const canOps = canTransitionIdentity(row)
          const isBackendAssigned = row.kind === 'backend' && row.zoneId !== null
          return (
            <div className="flex flex-wrap items-center justify-end gap-1" onClick={(e) => { e.stopPropagation() }}>
              <Button size="sm" variant="ghost" className="gap-1" onClick={() => { onViewHealth(row.serverId, row.namespaceId) }}>
                <Activity className="size-3.5" />
                {t('cluster.servers.actions.viewHealth')}
              </Button>
              <LifecycleApprovalControl subject="server" id={row.id} stableID={row.serverId} lifecycle={row.lifecycle} />
              <Button
                size="sm"
                variant="ghost"
                className="gap-1"
                aria-label={t('cluster.servers.tags.title')}
                onClick={() => { setTagServer(row) }}
              >
                <Tag className="size-3.5" />
              </Button>
              {/* 次要运维收进菜单：默认入口 / 排空 / 禁用 / 解绑，避免操作列刷屏 */}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="px-2"
                    aria-label={t('cluster.servers.actions.moreActions')}
                    title={t('cluster.servers.actions.moreActions')}
                  >
                    <MoreHorizontal className="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-[10.5rem]">
                  {isBackendAssigned && (
                    <>
                      <DropdownMenuItem
                        className="gap-2"
                        onSelect={() => {
                          setErrorText(null)
                          setAction({ kind: 'defaultEntry', row, next: !row.isDefaultEntry })
                        }}
                      >
                        <DoorOpen className="size-3.5 text-ink-4" aria-hidden />
                        {row.isDefaultEntry
                          ? t('cluster.servers.actions.clearDefaultEntry')
                          : t('cluster.servers.actions.setDefaultEntry')}
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="gap-2"
                        onSelect={() => {
                          setErrorText(null)
                          setAction({ kind: 'draining', row, next: !row.draining })
                        }}
                      >
                        <ShieldAlert className="size-3.5 text-ink-4" aria-hidden />
                        {row.draining
                          ? t('cluster.servers.actions.stopDraining')
                          : t('cluster.servers.actions.startDraining')}
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                    </>
                  )}
                  {canOps ? (
                    <>
                      <DropdownMenuItem
                        className="gap-2"
                        onSelect={() => {
                          setErrorText(null)
                          setAction({ kind: 'disable', row })
                        }}
                      >
                        <Ban className="size-3.5 text-ink-4" aria-hidden />
                        {t('cluster.servers.actions.disable')}
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="gap-2 text-crit focus:text-crit"
                        onSelect={() => {
                          setErrorText(null)
                          setAction({ kind: 'unbind', row })
                        }}
                      >
                        <Link2Off className="size-3.5" aria-hidden />
                        {t('cluster.servers.actions.unbind')}
                      </DropdownMenuItem>
                    </>
                  ) : (
                    <DropdownMenuItem disabled title={t('cluster.servers.actions.unbindUnavailableHint')}>
                      {t(`cluster.servers.identityStatus.${identityStatusOf(row)}`)}
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          )
        },
      },
    ],
    [t, selected, onViewHealth, healthByServer, latestMetricsByServer, identitiesQuery.data],
  )

  const active = action?.row ?? null
  const dialogConfig = action && action.kind !== 'defaultEntry' ? dialogConfigOf(action, t) : null

  // KPI 卡（紧凑网格，图标在左 + 文字 + 数值）：总数 / 在线 / 离线 / 待确认 / 未分配 /
  // 健康异常 / 不健康 / 遗留无身份。口径：服务器总数取服务器表当前观测范围的 total；
  // 其余按健康视图（覆盖全部 server，见 health_compute 的 ListAll）+ 身份表在同一范围内派生，故各卡同域可比。
  // 数据未就绪一律以「—」占位（不把未取到读成 0）；计数为 0 时用弱色调，不抢视线。
  const kpiCards = useMemo(() => {
    const healthItems = healthQuery.data?.items ?? null
    const countWhere = (pred: (h: HealthItem) => boolean): number | null =>
      healthItems?.filter(pred).length ?? null
    // 在线口径与列表行一致：健康视图 reasons 不含 lost（见后端 serverOnline / healthview.ReasonLost）
    const onlineCount = countWhere((h) => !h.reasons.includes('lost'))
    const offlineCount = countWhere((h) => h.reasons.includes('lost'))
    const unassignedCount = countWhere((h) => h.reasons.includes('unassigned'))
    const unhealthyCount = countWhere((h) => h.level === 'unhealthy')
    const degradedCount = countWhere((h) => h.level === 'degraded')
    // 遗留无身份：该 (namespace, serverId) 上无可迁身份（与列表行 canTransitionIdentity 同判定）
    const residualCount = countWhere((h) => !canTransitionIdentity(h))

    // 计数 → 色调：正数按语义上色，0 用弱色；未知（null）单独用 off
    const toneOf = (n: number | null, positive: KpiTone, zero: KpiTone): KpiTone =>
      n === null ? 'off' : n > 0 ? positive : zero

    return [
      {
        key: 'total',
        label: t('cluster.servers.summary.total'),
        value: total,
        icon: <Server className="size-4" />,
        tone: 'brand',
      },
      {
        key: 'online',
        label: t('cluster.servers.summary.online'),
        value: onlineCount ?? '—',
        icon: <CircleCheck className="size-4" />,
        tone: onlineCount === null ? 'off' : 'ok',
      },
      {
        key: 'offline',
        label: t('cluster.servers.summary.offline'),
        value: offlineCount ?? '—',
        icon: <PowerOff className="size-4" />,
        tone: toneOf(offlineCount, 'crit', 'off'),
      },
      {
        key: 'pending',
        label: t('cluster.servers.summary.pending'),
        // 未知（范围解析中）以「—」占位，避免把未解析读成 0
        value: pendingCount ?? '—',
        icon: <Inbox className="size-4" />,
        tone: toneOf(pendingCount, 'warn', 'off'),
      },
      {
        key: 'unassigned',
        label: t('cluster.servers.summary.unassigned'),
        value: unassignedCount ?? '—',
        icon: <MapPinOff className="size-4" />,
        tone: toneOf(unassignedCount, 'warn', 'off'),
      },
      {
        key: 'degraded',
        label: t('cluster.servers.summary.degraded'),
        value: degradedCount ?? '—',
        icon: <Gauge className="size-4" />,
        tone: toneOf(degradedCount, 'warn', 'off'),
      },
      {
        key: 'unhealthy',
        label: t('cluster.servers.summary.unhealthy'),
        value: unhealthyCount ?? '—',
        icon: <CircleAlert className="size-4" />,
        tone: toneOf(unhealthyCount, 'crit', 'ok'),
      },
      {
        key: 'residual',
        label: t('cluster.servers.summary.residual'),
        value: residualCount ?? '—',
        icon: <ShieldOff className="size-4" />,
        tone: toneOf(residualCount, 'warn', 'off'),
      },
    ] satisfies KpiCardItem[]
  }, [t, total, pendingCount, healthQuery.data, identitiesQuery.data])

  return (
    <section className="grid gap-3.5">
      {/* KPI 卡带：紧凑网格，图标在左 + 文字 + 数值 */}
      <div className="grid gap-2.5 sm:grid-cols-2 md:grid-cols-4 xl:grid-cols-8">
        {kpiCards.map((c) => (
          <KpiCard
            key={c.key}
            label={c.label}
            value={c.value}
            icon={c.icon}
            tone={c.tone}
          />
        ))}
      </div>

      <div className="grid gap-0 rounded-xl border border-border bg-card shadow-card">
        {/* 吸顶筛选/操作条：keyword + 类型 + 分配状态 + 待确认入口。列表滚动时保持可见。 */}
        <div className="sticky top-0 z-10 flex flex-wrap items-center gap-2 rounded-t-xl border-b border-border bg-card/95 px-4 py-3 backdrop-blur supports-backdrop-filter:bg-card/80">
          <span className="mr-1 flex items-center gap-2 text-[13px] font-semibold text-ink-1">
            <span className="grid size-[26px] place-items-center rounded-lg bg-brand-50 text-brand">
              <Server className="size-[15px]" />
            </span>
            {t('cluster.servers.assets.title')}
          </span>
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-ink-4" />
            <Input
              aria-label={t('cluster.servers.assets.keyword')}
              placeholder={t('cluster.servers.assets.keyword')}
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value)
                setPage(1)
              }}
              className="w-48 pl-8"
            />
          </div>
          {/* FR-227：标签交集筛选（key:value，空格分隔多个） */}
          <Input
            aria-label={t('cluster.servers.tags.filterLabel')}
            placeholder={t('cluster.servers.tags.filterPlaceholder')}
            value={tagFilter}
            onChange={(e) => {
              setTagFilter(e.target.value)
              setPage(1)
            }}
            className="w-56"
          />
          <Select
            value={kind}
            onValueChange={(value) => {
              setKind(value)
              setPage(1)
            }}
          >
            <SelectTrigger className="w-28" aria-label={t('cluster.servers.assets.filterKind')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('cluster.servers.assets.filterKind')}</SelectItem>
              <SelectItem value="proxy">{t('cluster.servers.kind.proxy')}</SelectItem>
              <SelectItem value="backend">{t('cluster.servers.kind.backend')}</SelectItem>
            </SelectContent>
          </Select>
          <Select
            value={assigned}
            onValueChange={(value) => {
              setAssigned(value)
              setPage(1)
            }}
          >
            <SelectTrigger className="w-28" aria-label={t('cluster.servers.assets.filterAssigned')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('cluster.servers.assets.filterAssigned')}</SelectItem>
              <SelectItem value="yes">{t('cluster.servers.assets.assignedYes')}</SelectItem>
              <SelectItem value="no">{t('cluster.servers.assets.assignedNo')}</SelectItem>
            </SelectContent>
          </Select>
          {/* 健康等级筛选：首页「不健康实例」卡通过 ?level=unhealthy 深链预置到这里，
              同时也让用户在本页自行收窄。过滤由服务端在分页前按健康内存视图执行。 */}
          <Select
            value={healthLevel}
            onValueChange={(value) => {
              setHealthLevel(parseHealthLevelFilter(value))
              setPage(1)
            }}
          >
            <SelectTrigger className="w-28" aria-label={t('cluster.servers.assets.filterHealth')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('cluster.servers.assets.filterHealth')}</SelectItem>
              <SelectItem value="healthy">{t('dashboard.kpi.levelHealthy')}</SelectItem>
              <SelectItem value="degraded">{t('dashboard.kpi.levelDegraded')}</SelectItem>
              <SelectItem value="unhealthy">{t('dashboard.kpi.levelUnhealthy')}</SelectItem>
            </SelectContent>
          </Select>
          <Select
            value={identityFilter}
            onValueChange={(value) => {
              setIdentityFilter(value)
              setPage(1)
            }}
          >
            <SelectTrigger className="w-36" aria-label={t('cluster.servers.assets.filterIdentity')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('cluster.servers.assets.filterIdentityAll')}</SelectItem>
              <SelectItem value="active">{t('cluster.servers.assets.filterIdentityActive')}</SelectItem>
              <SelectItem value="residual">{t('cluster.servers.assets.filterIdentityResidual')}</SelectItem>
            </SelectContent>
          </Select>

          {/* 健康等级激活筛选 chip：深链（?level=unhealthy）落页后必须一眼可见当前收窄口径，
              且提供 × 一键清除回全量——此前只能意识到要去下拉里改回「全部」，深链用户根本想不到。 */}
          {healthLevel !== 'all' && (
            <Badge variant="warn" className="gap-1">
              {t('cluster.servers.assets.filterHealth')}: {t(`dashboard.kpi.level${healthLevel.charAt(0).toUpperCase()}${healthLevel.slice(1)}`)}
              <button
                type="button"
                className="ml-1 rounded-sm text-ink-3 hover:text-ink-1"
                aria-label={t('observability.common.filterReset')}
                onClick={() => {
                  setHealthLevel('all')
                  // 同步摘掉 URL 里的 level：否则刷新或复制链接后深链又把过滤加回来。
                  if (searchParams.get('level') !== null) {
                    const next = new URLSearchParams(searchParams)
                    next.delete('level')
                    setSearchParams(next, { replace: true })
                  }
                  setPage(1)
                }}
              >
                ×
              </button>
            </Badge>
          )}

          {/* 待确认入口：收敛到吸顶条，点开在抽屉里处理，不占主列表版面 */}
          <Button variant="outline" size="sm" className="ml-auto gap-1.5" onClick={onOpenPending}>
            <Inbox className="size-3.5" />
            {t('cluster.servers.pending.title')}
            {pendingCount !== null && pendingCount > 0 && (
              <Badge variant="warn" className="tnum">
                {pendingCount}
              </Badge>
            )}
          </Button>
        </div>

        {approvalTicket && (
          <div className="mx-4 mt-3 grid gap-1 rounded-md border border-brand-100 bg-brand-50 px-3 py-2 text-sm text-ink-2" role="status">
            <span>排空审批申请已创建，等待审批中心执行。</span>
            <Link className="w-fit text-brand hover:underline" to={`/approvals/${encodeURIComponent(approvalTicket.approvalRequestId)}`}>查看统一审批</Link>
          </div>
        )}

        {/* 批量选择集操作条：紧随筛选条，选择集非空才出现 */}
        {selected.size > 0 && (
          <div className="flex items-center gap-3 border-b border-brand-100 bg-brand-50 px-4 py-2 text-[12.5px] text-brand-600">
            <span className="font-medium">{t('cluster.servers.selection.selected', { count: selected.size })}</span>
            <Button
              size="sm"
              variant="outline"
              className="ml-auto gap-1"
              onClick={() => {
                setSelected(new Set())
              }}
            >
              <X className="size-3" />
              {t('cluster.servers.selection.clear')}
            </Button>
          </div>
        )}

        {/* 列表区：自身滚动（max-height），页面整体高度可控，1000+ 台亦不无限增高 */}
        <div className="max-h-[calc(100vh-20rem)] overflow-y-auto px-4 pt-2 pb-1">
          <PageAsyncSection
            isLoading={
              (query.isPending || (healthLevel !== 'all' && healthQuery.isPending)) &&
              !(healthLevel !== 'all' && healthQuery.isError)
            }
            isError={query.isError || (healthLevel !== 'all' && healthQuery.isError)}
            error={query.error ?? healthQuery.error}
            skeleton={
              <PageSkeleton>
                <TableSkeleton columns={columns.length} rows={8} />
              </PageSkeleton>
            }
          >
            <PageDataTable
              columns={columns}
              rows={rows}
              rowKey={(row) => String(row.id)}
              emptyText={t('cluster.servers.assets.empty')}
              density="compact"
              onRowClick={(row) => {
                onViewHealth(row.serverId, row.namespaceId)
              }}
              // 遗留行（无活跃身份）整行淡化，与正常在线资产一眼区分
              rowClassName={(row) => (!canTransitionIdentity(row) ? 'opacity-60' : undefined)}
            />
          </PageAsyncSection>
        </div>

        {/* 服务端分页控件（吸底于卡片） */}
        {total > PAGE_SIZE && (
          <div className="flex items-center justify-end gap-2 border-t border-border px-4 py-2 text-[12px] text-ink-3">
            <span className="tnum">
              {t('cluster.servers.pager.pageInfo', { page, pages: pageCount, total })}
            </span>
            <Button
              size="sm"
              variant="outline"
              className="gap-0.5"
              disabled={page <= 1}
              onClick={() => {
                setPage((p) => Math.max(1, p - 1))
              }}
            >
              <ChevronLeft className="size-3" />
              {t('cluster.servers.pager.prev')}
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="gap-0.5"
              disabled={page >= pageCount}
              onClick={() => {
                setPage((p) => Math.min(pageCount, p + 1))
              }}
            >
              {t('cluster.servers.pager.next')}
              <ChevronRight className="size-3" />
            </Button>
          </div>
        )}
      </div>

      {/* 行内写操作确认弹窗（原因必填）；defaultEntry 端点不收原因，走下方无原因确认框 */}
      {dialogConfig && action && action.kind !== 'defaultEntry' && active && (
        <ReasonDialog
          open
          onOpenChange={(open) => {
            if (!open) {
              setAction(null)
            }
          }}
          title={dialogConfig.title}
          description={dialogConfig.description}
          confirmLabel={dialogConfig.confirmLabel}
          impacts={[`serverId ${active.serverId}`]}
          pending={disableMutation.isPending || unbindMutation.isPending || drainingMutation.isPending}
          errorText={errorText}
          onConfirm={(reason) => {
            const current = action
            if (current.kind === 'disable') {
              disableMutation.mutate({ row: current.row, reason })
            } else if (current.kind === 'unbind') {
              unbindMutation.mutate({ row: current.row, reason })
            } else {
              drainingMutation.mutate({ row: current.row, reason, next: current.next })
            }
          }}
        />
      )}

      {/* 默认入口 toggle 确认：失败走 errorText + toast，不拼进 description */}
      {action?.kind === 'defaultEntry' && active && (
        <DestructiveConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) {
              setAction(null)
              setErrorText(null)
            }
          }}
          title={
            action.next
              ? t('cluster.servers.confirm.setDefaultEntryTitle')
              : t('cluster.servers.confirm.clearDefaultEntryTitle')
          }
          description={`serverId ${active.serverId} · ${
            action.next
              ? t('cluster.servers.confirm.setDefaultEntryDesc')
              : t('cluster.servers.confirm.clearDefaultEntryDesc')
          }`}
          confirmLabel={
            action.next
              ? t('cluster.servers.actions.setDefaultEntry')
              : t('cluster.servers.actions.clearDefaultEntry')
          }
          cancelLabel={t('cluster.servers.confirm.cancel')}
          pending={defaultEntryMutation.isPending}
          errorText={errorText}
          onConfirm={() => {
            // 异步结果：成功关窗；失败留 errorText，不关窗
            defaultEntryMutation.mutate({ row: action.row, next: action.next })
            return false
          }}
        />
      )}

      {/* FR-227：标签编辑弹窗 */}
      <TagDialog
        server={tagServer}
        onOpenChange={(open) => {
          if (!open) {
            setTagServer(null)
          }
        }}
        onSaved={() => {
          void queryClient.invalidateQueries({ queryKey: ['servers'] })
        }}
      />
    </section>
  )
}

function messageOf(error: unknown): string {
  return error instanceof ApiClientError ? error.message : String(error)
}

function dialogConfigOf(
  action: RowAction,
  t: (key: string) => string,
): { title: string; description: string; confirmLabel: string } {
  if (action.kind === 'disable') {
    return {
      title: t('cluster.servers.confirm.disableTitle'),
      description: t('cluster.servers.confirm.disableDesc'),
      confirmLabel: t('cluster.servers.actions.disable'),
    }
  }
  if (action.kind === 'unbind') {
    return {
      title: t('cluster.servers.confirm.unbindTitle'),
      description: t('cluster.servers.confirm.unbindDesc'),
      confirmLabel: t('cluster.servers.actions.unbind'),
    }
  }
  return {
    title: t('cluster.servers.confirm.drainingTitle'),
    description: t('cluster.servers.confirm.drainingDesc'),
    confirmLabel: action.next
      ? t('cluster.servers.actions.startDraining')
      : t('cluster.servers.actions.stopDraining'),
  }
}
