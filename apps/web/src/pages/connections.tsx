// 连接明细页（/connections，FR-181）：连接会话明细查询与追溯。
// 查询防护：精确 connId 直查；热查询可仅时间窗（全局近期）；冷查询仍须 serverId / 玩家 UUID。
// 进页默认 committed 近 24h 全局查询。游标分页（热 / 冷原生 CursorPage）；「包含归档」冷查询（FR-152）。
// 行点击右侧非模态详情面板（行数据自足，无需二次请求）。
import { useEffect, useMemo, useRef, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { Cable, Search } from 'lucide-react'

import {
  Badge,
  Button,
  Checkbox,
  Input,
  TableSkeleton,
  type DataTableColumn,
} from '@beacon/ui'
import PageDataTable from '../features/shared/page-data-table'
import PageAsyncSection from '../features/shared/page-async-section'
import type { ConnectionItem } from '@beacon/contracts'

import { fetchConnections, type ConnectionsQuery } from '../api/connections'
import FilterSelect from '../features/observability/filter-select'
import QueryField from '../features/observability/query-field'
import CursorPager from '../features/observability/cursor-pager'
import { useCursorStack } from '../features/observability/use-cursor-stack'
import { useEnvNamespaceScope, useEnvScopePending, useObservationScopeQuery } from '../features/env/use-env-scope'
import WindowSelect, { WINDOW_MS, type WindowKey } from '../features/observability/window-select'
import ServerFilterSelect from '../features/shared/server-filter-select'
import ListCard from '../features/shared/list-card'
import MasterDetail from '../features/shared/master-detail'
import PageTitle from '../shell/page-title'

const PAGE_SIZE = 20
const STATUSES = ['open', 'closed'] as const
const CLOSE_KINDS = ['quit', 'kick', 'timeout', 'proxy_shutdown', 'error'] as const
// 进页默认时间窗（见 windowFromUrl 注释）
const DEFAULT_WINDOW: WindowKey = '24h'

// 已提交的查询条件（点「查询」才提交，避免防护条件半填时打请求）
interface Committed {
  connId?: string
  serverId?: string
  serverNamespaceId?: number
  playerUuid?: string
  status?: string
  closeKind?: string
  windowKey: WindowKey
  cold: boolean
  /**
   * 精确时间点（毫秒）。来自 `/dashboard` KPI 趋势浮层的「点某个时间点下钻」。
   *
   * 有值时时间范围以该时刻为中心开窗（前后各半个 windowKey），而不是「从现在往前推」——
   * 用户点的是历史某一刻，用相对窗口会落到完全不相干的区间。
   */
  atMs?: number
  /** 精确窗口（桶级下钻）：有值时优先于 windowKey/atMs 的推算窗口。 */
  rangeMs?: { fromMs: number; toMs: number }
}

// URL ?window= 解析：仅接受 WindowSelect 的合法 key，非法 / 缺省回落默认窗（不因脏参数改变默认口径）。
// 默认窗取 24h：本页按「窗口内新开会话」过滤，真实流量稀疏时 1h 窗几乎恒空（真机报「页面没数据」的根因）。
function windowFromUrl(raw: string | null): WindowKey {
  return raw !== null && raw in WINDOW_MS ? (raw as WindowKey) : DEFAULT_WINDOW
}

/**
 * URL ?at= 解析：接受毫秒时间戳或 RFC3339，非法值一律忽略（回落相对窗口）。
 * 违规输入不报错也不改变窗口：深链参数是辅助手段，不该因为参数脏就让页面不可用。
 */
/** URL ?from=&to= 精确窗口（毫秒或 RFC3339）：玩家流桶级下钻按桶自身边界查询，不再以桶首为中心外推一小时。 */
function rangeMsFromUrl(rawFrom: string | null, rawTo: string | null): { fromMs: number; toMs: number } | undefined {
  const parse = (raw: string | null): number | undefined => {
    if (raw === null || raw.trim() === '') return undefined
    const asNumber = Number(raw)
    const ms = Number.isFinite(asNumber) ? asNumber : Date.parse(raw)
    return Number.isFinite(ms) && ms > 0 ? ms : undefined
  }
  const fromMs = parse(rawFrom)
  const toMs = parse(rawTo)
  if (fromMs === undefined || toMs === undefined || fromMs >= toMs) return undefined
  return { fromMs, toMs }
}

function atMsFromUrl(raw: string | null): number | undefined {
  if (raw === null || raw.trim() === '') return undefined
  const asNumber = Number(raw)
  const ms = Number.isFinite(asNumber) ? asNumber : Date.parse(raw)
  return Number.isFinite(ms) && ms > 0 ? ms : undefined
}

export default function ConnectionsPage() {
  const { t } = useTranslation()
  // URL 深链（?serverId=&window=）：供 /dashboard 玩家流 / 连接流卡的「明细」跳转带参进入，
  // 落位即按该服 + 该时间窗查询（与 audits / commands 的 URL 初始化口径一致）。
  const [searchParams] = useSearchParams()
  const initialServerId = searchParams.get('serverId') ?? ''
  const initialWindowKey = windowFromUrl(searchParams.get('window'))
  // 精确时间点（KPI 趋势浮层点某一点下钻）：有值时以该时刻为中心开窗
  const initialAtMs = atMsFromUrl(searchParams.get('at'))
  const initialRangeMs = rangeMsFromUrl(searchParams.get('from'), searchParams.get('to'))
  const [connId, setConnId] = useState('')
  const [serverId, setServerId] = useState(initialServerId)
  // 点选下拉候选时带回的 namespaceId：跨 namespace 同名服只有复合身份才不会混查（FR 审查）。
  const [serverNamespaceId, setServerNamespaceId] = useState<number | null>(null)
  const [playerUuid, setPlayerUuid] = useState('')
  const [status, setStatus] = useState('all')
  const [closeKind, setCloseKind] = useState('all')
  const [windowKey, setWindowKey] = useState<WindowKey>(initialWindowKey)
  // 用户显式操作过时间窗选择器后，下钻精确时段接管即解除——
  // 否则选择器在深链态显示「近 24 小时」却查历史桶，重选同一档还逃不出来（审查回归）。
  const [windowTouched, setWindowTouched] = useState(false)
  const [cold, setCold] = useState(false)
  // 进页默认近 24h 全局热查询（无需 selector）；带 URL selector 时直接按该服收窄
  const [committed, setCommitted] = useState<Committed>(() => ({
    serverId: initialServerId.trim() === '' ? undefined : initialServerId,
    windowKey: initialWindowKey,
    cold: false,
    ...(initialAtMs === undefined ? {} : { atMs: initialAtMs }),
    ...(initialRangeMs === undefined ? {} : { rangeMs: initialRangeMs }),
  }))
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const cursor = useCursorStack()
  // 观测范围（FR-213）：与首页玩家流同口径——图表按范围统计，下钻明细也必须按同一范围过滤，
  // 否则选生产环境后明细仍混入测试环境的连接。范围变化时重置游标（分页上下文失效）。
  const scopeQuery = useObservationScopeQuery()
  const envPending = useEnvScopePending()
  const envScope = useEnvNamespaceScope()
  // envScope 是派生数组、引用逐渲染变化；用 ref 读最新值，effect 只随真正的范围切换触发。
  const envScopeRef = useRef(envScope)
  envScopeRef.current = envScope
  const scopeKey = JSON.stringify(scopeQuery)
  useEffect(() => {
    // cursor.reset 是 useCallback 稳定引用，只需随 scopeKey 变化重置。
    cursor.reset()
    // 范围收窄且所选服的 namespace 已出新范围时，复合身份才失效；
    // 扩大范围或所选服仍在新范围内时保留——否则又会退回裸 serverId 混进同名服（审查回归）。
    setServerNamespaceId((current) => {
      const scope = envScopeRef.current
      if (current === null || scope === null) {
        return current
      }
      return scope.includes(current) ? current : null
    })
  }, [scopeKey, cursor.reset])

  // 查询防护：精确 connId 始终可查；热查询有时间窗即可；冷查询仍须 serverId / playerUuid
  const exactMode = connId.trim() !== ''
  const hasSelector = serverId.trim() !== '' || playerUuid.trim() !== ''
  const canSearch = exactMode || !cold || hasSelector

  const submit = () => {
    cursor.reset()
    setSelectedId(null)
    setCommitted({
      connId: connId.trim() || undefined,
      serverId: serverId.trim() || undefined,
      serverNamespaceId: serverNamespaceId ?? undefined,
      playerUuid: playerUuid.trim() || undefined,
      status: status === 'all' ? undefined : status,
      closeKind: closeKind === 'all' ? undefined : closeKind,
      windowKey,
      cold,
      // 桶级下钻的精确时段在补充筛选后继续保留（它就是下钻上下文）；
      // 用户显式改时间窗后才回落到窗口语义——否则窗口选择器在深链态下变成摆设。
      ...(committed.rangeMs !== undefined && !windowTouched ? { rangeMs: committed.rangeMs } : {}),
    })
  }

  const query = useQuery({
    queryKey: ['connections', 'list', committed, cursor.cursor, scopeQuery],
    queryFn: () => {
      const c = committed
      const q: ConnectionsQuery = {
        connId: c.connId,
        serverId: c.serverId,
        playerUuid: c.playerUuid,
        status: c.status,
        closeKind: c.closeKind,
        ...scopeQuery,
        ...(c.serverNamespaceId === undefined ? {} : { serverNamespaceId: c.serverNamespaceId }),
        cursor: cursor.cursor === '' ? undefined : cursor.cursor,
        limit: PAGE_SIZE,
        includeArchived: c.cold ? true : undefined,
      }
      // 精确 connId 直查免时间范围；条件查询按预设窗口自「现在」往前推
      if (c.connId === undefined) {
        const span = WINDOW_MS[c.windowKey]
        if (c.rangeMs !== undefined) {
          // 桶级下钻：严格按桶边界查询「该时段新建」的会话，不外推。
          q.from = new Date(c.rangeMs.fromMs).toISOString()
          q.to = new Date(c.rangeMs.toMs).toISOString()
        } else if (c.atMs !== undefined) {
          // 深链指定了历史时刻：以它为中心开窗，前后各半个窗口。
          // 不从「现在」往前推——用户点的是那一刻，用相对窗口会落到不相干区间。
          q.from = new Date(c.atMs - span / 2).toISOString()
          q.to = new Date(c.atMs + span / 2).toISOString()
        } else {
          const to = Date.now()
          q.from = new Date(to - span).toISOString()
          q.to = new Date(to).toISOString()
        }
      }
      return fetchConnections(q)
    },
    placeholderData: keepPreviousData,
    enabled: !envPending,
  })

  const rows = query.data?.items ?? []
  const nextCursor = query.data?.nextCursor ?? null
  const selected = rows.find((r) => r.connId === selectedId) ?? null
  const dash = t('observability.connections.dash')

  // 详情为固定层抽屉，主表宽度恒定，列集不再随选中态裁剪
  const columns = useMemo<DataTableColumn<ConnectionItem>[]>(
    () => [
      {
        header: t('observability.connections.columns.openedAt'),
        cell: (row) => (
          <span className="tabular-nums text-xs text-ink-3">{new Date(row.openedAt).toLocaleString()}</span>
        ),
      },
      {
        header: t('observability.connections.columns.player'),
        cell: (row) => <span className="font-mono text-xs text-ink-1">{row.playerName}</span>,
      },
      {
        header: t('observability.connections.columns.proxy'),
        cell: (row) => <span className="font-mono text-xs text-ink-2">{row.proxyServerId}</span>,
      },
      {
        header: t('observability.connections.columns.backendPath'),
        cell: (row) => (
          <span className="font-mono text-xs text-ink-2">
            {row.firstBackendServerId ?? dash}
            {row.backendSwitchCount > 0 && ` → ${row.lastBackendServerId ?? dash}`}
          </span>
        ),
      },
      {
        header: t('observability.connections.columns.duration'),
        cell: (row) => (
          <span className="tabular-nums text-xs text-ink-3">
            {row.durationMs === null
              ? dash
              : t('observability.connections.durationSec', { count: Math.round(row.durationMs / 1000) })}
          </span>
        ),
      },
      {
        header: t('observability.connections.columns.status'),
        cell: (row) => (
          <Badge variant={row.status === 'open' ? 'ok' : 'off'}>
            {t(`observability.connections.status.${row.status}`)}
          </Badge>
        ),
      },
      {
        header: t('observability.connections.columns.closeKind'),
        cell: (row) =>
          row.closeKind === null ? (
            <span className="text-xs text-ink-4">{dash}</span>
          ) : (
            <Badge variant={row.closeKind === 'error' || row.closeKind === 'timeout' ? 'crit' : 'off'}>
              {t(`observability.connections.closeKind.${row.closeKind}`)}
            </Badge>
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
            <Cable className="size-[15px]" />
          </span>
          {t('observability.connections.listTitle')}
        </span>
        <span className="text-xs text-ink-4">{t('observability.connections.guardHint')}</span>
      </div>
      <div className="flex flex-wrap items-end gap-2">
        <QueryField label={t('observability.connections.filterConnId')}>
          <Input
            aria-label={t('observability.connections.filterConnId')}
            placeholder={t('observability.connections.filterConnId')}
            value={connId}
            onChange={(e) => {
              setConnId(e.target.value)
            }}
            className="w-60 font-mono"
          />
        </QueryField>
        <QueryField label={t('observability.connections.filterServer')}>
          {/* 下拉 + 关键字搜索取代手输：用户不必记住完整 serverId，
              输错一个字符也不会变成「静默空结果」。 */}
          <ServerFilterSelect
            value={serverId}
            onChange={setServerId}
            onPickComposite={(sel) => {
              setServerNamespaceId(sel.namespaceId)
            }}
            label={t('observability.connections.filterServer')}
            className="w-52"
            disabled={exactMode}
          />
        </QueryField>
        <QueryField label={t('observability.connections.filterPlayer')}>
          <Input
            aria-label={t('observability.connections.filterPlayer')}
            placeholder={t('observability.connections.filterPlayer')}
            value={playerUuid}
            onChange={(e) => {
              setPlayerUuid(e.target.value)
            }}
            className="w-60 font-mono"
            disabled={exactMode}
          />
        </QueryField>
        <QueryField label={t('observability.connections.filterStatus')}>
          <FilterSelect
            label={t('observability.connections.filterStatus')}
            value={status}
            options={STATUSES.map((v) => ({ value: v, label: t(`observability.connections.status.${v}`) }))}
            onChange={setStatus}
          />
        </QueryField>
        <QueryField label={t('observability.connections.filterCloseKind')}>
          <FilterSelect
            label={t('observability.connections.filterCloseKind')}
            value={closeKind}
            options={CLOSE_KINDS.map((v) => ({ value: v, label: t(`observability.connections.closeKind.${v}`) }))}
            onChange={setCloseKind}
          />
        </QueryField>
        <QueryField label={t('observability.connections.filterWindow')}>
          <WindowSelect
            value={committed.rangeMs !== undefined && !windowTouched ? 'pinned' : windowKey}
            keys={['1h', '6h', '24h', '7d']}
            onChange={(key) => {
              setWindowKey(key)
              setWindowTouched(true)
            }}
          />
        </QueryField>
        <label
          className="flex h-9 cursor-pointer items-center gap-2 text-sm text-ink-2"
          title={t('observability.common.includeArchivedHint')}
        >
          <Checkbox
            checked={cold}
            onCheckedChange={(v) => {
              setCold(v === true)
            }}
            aria-label={t('observability.common.includeArchived')}
          />
          {t('observability.common.includeArchived')}
        </label>
        {/* 禁用态用 outline 变体拉开与可点态的视觉差（灰边框空心 vs 品牌实心） */}
        <Button size="sm" variant={canSearch ? 'default' : 'outline'} disabled={!canSearch} onClick={submit}>
          <Search className="size-3.5" />
          {t('observability.connections.search')}
        </Button>
      </div>
    </div>
  )

  return (
    <section className="grid gap-4">
      {/* 页面级 h1（sr-only）：本页无可见大标题，只补语义，不参与布局 */}
      <PageTitle titleKey="nav.connections" />
      <MasterDetail
        master={
          <ListCard
            toolbar={toolbar}
            footer={
              nextCursor !== null || cursor.canPrev ? (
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
                  cold={committed.cold}
                />
              ) : undefined
            }
          >
            <PageAsyncSection
              isLoading={query.isLoading}
              isError={query.isError}
              error={query.error}
              skeleton={<TableSkeleton columns={columns.length} rows={8} />}
            >
              <PageDataTable
                columns={columns}
                rows={rows}
                rowKey={(row) => row.connId}
                emptyText={t('observability.connections.listEmpty')}
                density="compact"
                onRowClick={(row) => {
                  setSelectedId(row.connId)
                }}
                rowClassName={(row) => (row.connId === selectedId ? 'bg-brand-50/60' : undefined)}
              />
            </PageAsyncSection>
          </ListCard>
        }
        detail={selected === null ? null : <ConnDetailPanel row={selected} />}
        detailTitle={t('observability.connections.detailTitle')}
        closeLabel={t('observability.common.close')}
        onClose={() => {
          setSelectedId(null)
        }}
      />
    </section>
  )
}

// 连接详情面板：行数据自足直显（无需二次请求）。
function ConnDetailPanel({ row }: { row: ConnectionItem }) {
  const { t } = useTranslation()
  const dash = t('observability.connections.dash')
  const fields: [string, string][] = [
    ['connId', row.connId],
    ['player', row.playerName],
    ['playerUuid', row.playerUuid],
    ['clientIp', row.clientIp],
    ['protocolVersion', String(row.protocolVersion)],
    ['proxy', row.proxyServerId],
    ['firstBackend', row.firstBackendServerId ?? dash],
    ['lastBackend', row.lastBackendServerId ?? dash],
    ['backendSwitches', String(row.backendSwitchCount)],
    ['openedAt', new Date(row.openedAt).toLocaleString()],
    ['closedAt', row.closedAt === null ? dash : new Date(row.closedAt).toLocaleString()],
    [
      'duration',
      row.durationMs === null
        ? dash
        : t('observability.connections.durationSec', { count: Math.round(row.durationMs / 1000) }),
    ],
    ['closeKind', row.closeKind === null ? dash : t(`observability.connections.closeKind.${row.closeKind}`)],
    ['closeReason', row.closeReason ?? dash],
  ]
  return (
    <div className="grid gap-2.5 text-sm">
      <div className="flex items-center gap-2">
        <Badge variant={row.status === 'open' ? 'ok' : 'off'}>
          {t(`observability.connections.status.${row.status}`)}
        </Badge>
        <span className="truncate font-mono text-xs text-ink-3">{row.connId}</span>
      </div>
      <dl className="grid gap-1.5">
        {fields.map(([key, value]) => (
          <div key={key} className="flex items-baseline justify-between gap-3">
            <dt className="shrink-0 text-xs text-ink-4">{t(`observability.connections.fields.${key}`)}</dt>
            <dd className="truncate text-right font-mono text-xs text-ink-1" title={value}>
              {value}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  )
}
