// 顶部 KPI 卡行（对齐 B 版 row-kpi）：可调度服务器 / 代理·子服在线 / 在线玩家 / 平均 TPS
// + 健康等级分布环。数据源 metrics/summary（与健康总览同 queryKey，React Query 去重复用）。
//
// ## 悬浮看近期走势
//
// 每张卡在 hover 时浮出近 1 小时的 sparkline 与量化明细，数据源 metrics/series
// （step=5m）。首页因此不增加任何常驻面积，却能在需要时看到「这个数字刚才怎么走的」。
//
// ## 整卡可下钻
//
// 每张卡都是链接，去向自带筛选语义（TPS/CPU → 服务分析，玩家/连接 → 连接明细，
// 待审批 → 审批中心）。链接由 KpiTrendCard 内部渲染，见该组件对 Trigger asChild 的说明。
//
// ## 网格布局
//
// 十二张卡按统一最小宽度自适应换行；卡片共用同一高度体系，避免不同卡高撑出空隙。
//
// 旧写法 `repeat(7,1fr)_1.4fr` 把分布环固定在 1.4fr：七张卡各约 159px、分布环
// 223px，同一行出现两种宽度节奏，右端显空；且分布环自身 p-4 + 86px 环把整行
// 撑到 154px，而 KPI 卡只有 100px，于是七张卡下方各空出 54px——那排空隙就是这么来的。
// 现在两者共用同一高度体系（min-h-96 + px-3 py-2.5），环收到 56px。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Boxes, CircleAlert, ClipboardCheck, Cpu, Gauge, GitBranch, MemoryStick, Network, Server, TriangleAlert, Users } from 'lucide-react'
import type { TFunction } from 'i18next'

import {
  CardGridSkeleton,
  KpiCard,
  KpiTrendCard,
  cn,
  levelSolid,
  type HealthLevel,
  type KpiTrendPoint,
} from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'

import { fetchAllApprovals } from '../../api/approvals'
import HealthPanel from './health-panel'
import { fetchAllHealthList, fetchMetricsSeriesForServers, fetchMetricsSummary, fetchSchedSummary } from '../../api/metrics'
import { fetchAllAlertEvents } from '../../api/observability'
import { useObservationScopeQuery } from '../../features/env/use-env-scope'
import { compositeKeyOf } from '../../features/shared/composite-server-key'

// 趋势时间窗与步长：1 小时 / 5 分钟 → 12 个点，够看出形状又不至于挤成噪点
const TREND_WINDOW_MS = 3_600_000
const TREND_STEP_SEC = 300

/** 多服时序按时间点聚合为单条曲线；缺采样的点跳过而不补 0（补 0 会画出假的跌落）。 */
function aggregateTrend(
  series: { serverId: string; points: { tsMs: number; cpuPctAvg: number; tpsAvg: number; onlineAvg: number; memUsedMbAvg: number }[] }[],
  pick: (p: { cpuPctAvg: number; tpsAvg: number; onlineAvg: number; memUsedMbAvg: number }) => number,
  reduce: 'avg' | 'sum',
): KpiTrendPoint[] {
  const byTs = new Map<number, number[]>()
  for (const s of series) {
    for (const p of s.points) {
      const v = pick(p)
      const arr = byTs.get(p.tsMs)
      if (arr === undefined) byTs.set(p.tsMs, [v])
      else arr.push(v)
    }
  }
  return [...byTs.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([tsMs, values]) => {
      const sum = values.reduce((x, y) => x + y, 0)
      return { tsMs, value: reduce === 'sum' ? sum : sum / values.length }
    })
}

/** 取当前 / 均值 / 峰值，供浮层明细行使用。 */
function summarize(points: KpiTrendPoint[]): { current: number; avg: number; peak: number } | null {
  if (points.length === 0) return null
  const values = points.map((p) => p.value)
  const sum = values.reduce((a, b) => a + b, 0)
  return {
    current: values[values.length - 1] ?? 0,
    avg: sum / values.length,
    peak: Math.max(...values),
  }
}

/** 浮层明细三行：最新 / 均值 / 峰值。 */
function trendRows(
  t: TFunction,
  points: KpiTrendPoint[],
  unit: string,
): { label: string; value: string }[] {
  const s = summarize(points)
  if (s === null) return []
  const fmt = (v: number) => `${v.toFixed(1)}${unit}`
  return [
    { label: t('dashboard.kpi.trendCurrent'), value: fmt(s.current) },
    { label: t('dashboard.kpi.trendAvg'), value: fmt(s.avg) },
    { label: t('dashboard.kpi.trendPeak'), value: fmt(s.peak) },
  ]
}

// 细进度条（KPI 底部可视化槽）：按等级上色。
function MiniBar({ pct, level }: { pct: number; level: HealthLevel }) {
  return (
    <div className="h-1.5 overflow-hidden rounded-full bg-muted">
      <div
        className={cn('h-full rounded-full', levelSolid(level))}
        style={{ width: `${String(Math.max(0, Math.min(100, pct)))}%` }}
      />
    </div>
  )
}


/** 全局待审批卡：独立于环境健康空态渲染——审批中心不继承页眉观测筛选（docs/UX.md），
 *  空环境也不能把管理员待办入口藏起来。KpiStrip 与健康空态共用同一组件。 */
export function PendingApprovalsCard() {
  const { t } = useTranslation()
  const approvals = useQuery({
    queryKey: ['dashboard', 'pending-approvals'],
    // 拉齐全部待审批：总数与浮层的风险构成必须同口径。
    queryFn: () => fetchAllApprovals({ status: 'pending' }),
  })
  const pendingApprovals = approvals.data?.length ?? 0
  const approvalRisk = useMemo(() => {
    const items = approvals.data ?? []
    return {
      critical: items.filter((i) => i.riskLevel === 'critical').length,
      warning: items.filter((i) => i.riskLevel === 'high').length,
      other: items.filter((i) => i.riskLevel !== 'critical' && i.riskLevel !== 'high').length,
    }
  }, [approvals.data])

  return (
    <PageAsyncSection
      isLoading={approvals.isLoading}
      isError={approvals.isError}
      error={approvals.error}
      skeleton={<CardGridSkeleton count={1} />}
    >
      <KpiTrendCard
        to="/approvals"
        ariaLabel={t('dashboard.kpi.pendingApprovalsAria', { count: pendingApprovals })}
        title={t('dashboard.kpi.pendingApprovalsTipTitle')}
        points={[]}
        rows={[
          { label: t('dashboard.alerts.critical'), value: String(approvalRisk.critical) },
          { label: t('dashboard.alerts.warning'), value: String(approvalRisk.warning) },
          { label: t('dashboard.alerts.info'), value: String(approvalRisk.other) },
        ]}
        noDataText={
          pendingApprovals > 0
            ? t('dashboard.kpi.pendingApprovalsTipHint')
            : t('dashboard.kpi.pendingApprovalsClear')
        }
        color="var(--crit)"
        hintText={t('dashboard.kpi.pendingApprovalsTipClick')}
        pointHref={() => '/approvals'}
      >
        <KpiCard
          label={t('dashboard.kpi.pendingApprovals')}
          value={pendingApprovals}
          icon={<ClipboardCheck className="size-4" />}
          tone={pendingApprovals > 0 ? 'crit' : 'off'}
          meta={
            pendingApprovals > 0
              ? t('dashboard.kpi.pendingApprovalsAction')
              : t('dashboard.kpi.pendingApprovalsClear')
          }
        />
      </KpiTrendCard>
    </PageAsyncSection>
  )
}

export default function KpiStrip() {
  const { t } = useTranslation()
  const scopeQuery = useObservationScopeQuery()
  const query = useQuery({
    queryKey: ['dashboard', 'metrics-summary', scopeQuery],
    queryFn: () => fetchMetricsSummary(scopeQuery),
  })
  // 待审批数：首页原本完全没有这一项，而它恰恰是「管理员打开首页要知道的第一件事」——
  // 有待办却看不到入口，只能靠侧栏小红点或主动进审批页才发现。
  const data = query.data

  // 趋势取数：先取服务器名单（health 列表自带 level，不必二次请求），再拉这些服的时序。
  const healthList = useQuery({
    queryKey: ['dashboard', 'kpi-health-all', scopeQuery],
    queryFn: () => fetchAllHealthList(scopeQuery),
    staleTime: 60_000,
  })
  const healthItems = useMemo(() => healthList.data ?? [], [healthList.data])
  // metrics/series 目前只收裸 serverId（契约未带 namespaceId）；去重避免跨 namespace
  // 同名服把同一组返回序列重复计入平均。同名隔离需要后续契约升级，不在首页前端伪造精度。
  // 下钻选服用复合键（FR-287）：范围内跨 namespace 同名服不会让趋势点跳错目标
  const serverIds = useMemo(
    () => [...new Set(healthItems.map((s) => compositeKeyOf(s.namespaceId, s.serverId)))],
    [healthItems],
  )
  const backendServerIds = useMemo(
    () => [...new Set(healthItems.filter((s) => s.kind === 'backend').map((s) => compositeKeyOf(s.namespaceId, s.serverId)))],
    [healthItems],
  )
  const backendIds = useMemo(() => new Set(backendServerIds), [backendServerIds])
  const serviceAnalysisHref = (metric: 'cpu' | 'tps' | 'mem', ids: string[], atMs?: number): string => {
    const params = new URLSearchParams({ metric, serverIds: ids.join(',') })
    if (atMs !== undefined) params.set('at', String(atMs))
    return `/service-analysis?${params.toString()}`
  }

  const trendQuery = useQuery({
    queryKey: ['dashboard', 'kpi-trend', serverIds, scopeQuery],
    queryFn: () => {
      const to = new Date()
      const from = new Date(to.getTime() - TREND_WINDOW_MS)
      return fetchMetricsSeriesForServers(serverIds, {
        step: TREND_STEP_SEC,
        from: from.toISOString(),
        to: to.toISOString(),
        ...scopeQuery,
      })
    },
    enabled: serverIds.length > 0,
    staleTime: 60_000,
  })

  // TPS 与在线玩家只聚合后端服：代理没有 TPS，代理侧连接数也不能与后端玩家数相加。
  // CPU / 内存是机器资源指标，代理与后端都参与平均。
  const trend = useMemo(() => {
    const series = trendQuery.data?.series ?? []
    const backendSeries = series.filter((entry) => backendIds.has(entry.serverId))
    return {
      tps: aggregateTrend(backendSeries, (p) => p.tpsAvg, 'avg'),
      cpu: aggregateTrend(series, (p) => p.cpuPctAvg, 'avg'),
      online: aggregateTrend(backendSeries, (p) => p.onlineAvg, 'sum'),
      mem: aggregateTrend(series, (p) => p.memUsedMbAvg, 'avg'),
    }
  }, [trendQuery.data, backendIds])

  // 调度摘要（近 1h）：成功率与决策总数。与 sched-overview 同 queryKey，React Query 去重。
  const sched = useQuery({
    queryKey: ['dashboard', 'sched-summary', '1h', scopeQuery],
    queryFn: () => fetchSchedSummary('1h', scopeQuery),
    staleTime: 60_000,
  })

  // 未处理告警：与告警概览共用同一查询，服务端状态过滤并拉齐全部命中。
  const alerts = useQuery({
    queryKey: ['dashboard', 'alerts', scopeQuery],
    queryFn: () => fetchAllAlertEvents({ ...scopeQuery, status: 'open' }),
    staleTime: 60_000,
  })
  const openAlerts = useMemo(() => alerts.data ?? [], [alerts.data])

  // 平均内存的当前值：取内存趋势的最后一个点；无采样时回落 0
  const avgMemMb = useMemo(() => {
    const last = trend.mem.at(-1)
    return last === undefined ? 0 : last.value
  }, [trend.mem])

  const noTrend = t('dashboard.kpi.trendNoData')

  return (
    <PageAsyncSection
      isLoading={
        query.isLoading ||
        healthList.isLoading ||
        trendQuery.isLoading ||
        sched.isLoading ||
        alerts.isLoading
      }
      isError={
        query.isError ||
        healthList.isError ||
        trendQuery.isError ||
        sched.isError ||
        alerts.isError
      }
      error={query.error ?? healthList.error ?? trendQuery.error ?? sched.error ?? alerts.error}
      skeleton={<CardGridSkeleton count={5} />}
    >
      {data && (
        <div className="grid gap-3 xl:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
          {/* 左：集群健康面板（大环 + 分级 + 问题服务器 Top N） */}
          <HealthPanel
            healthy={data.levelDistribution.healthy}
            degraded={data.levelDistribution.degraded}
            unhealthy={data.levelDistribution.unhealthy}
          />
          {/*
            右：数字卡网格。
            12 张卡（4 列 × 3 行）是为了让右侧自然填满左栏高度：
            左栏含大环 + 分级 + 5 行服务器列表，实测约 315px；
            2 行时每行被拉到 152px（卡片内容只有约 100px，多出的就是「太空」），
            3 行时每行约 98px，正合卡片自然高度——既不拉伸也不留空隙。
            行高用 auto-rows-fr 而非固定值：卡片内容变化时仍均分，不会出现参差。
          */}
          <div className="grid auto-rows-fr grid-cols-1 gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
          {/* 排序按「发现问题 → 立即行动」的认知顺序，而不是按数据来源分组：
              待审批（唯一需要人做决定）→ 不健康（唯一需要立即处置）→ 玩家与在线 →
              TPS/CPU（健康与否的解释项）→ 可调度（容量结论）。 */}

          {/* 1. 待审批（管理员待办入口）：有积压时用 crit 色调抢注意力，归零时退回 off 弱化。
              走 KpiTrendCard 而非裸 Link，是为了和其它卡一样有悬浮浮层——
              浮层里给出「按风险等级拆分」的待办构成，点击进入审批中心处置。 */}
          <PendingApprovalsCard />

          {/* 2. 不健康实例 → /servers?level=unhealthy（服务端按健康视图在分页前过滤） */}
          <KpiTrendCard
            to="/servers?level=unhealthy"
            ariaLabel={t('dashboard.kpi.unhealthy')}
            title={t('dashboard.kpi.trendUnhealthyTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.levelHealthy'), value: String(data.levelDistribution.healthy) },
              { label: t('dashboard.kpi.levelDegraded'), value: String(data.levelDistribution.degraded) },
              { label: t('dashboard.kpi.levelUnhealthy'), value: String(data.levelDistribution.unhealthy) },
            ]}
            noDataText={t('dashboard.kpi.trendUnhealthyHint')}
            color="var(--crit)"
          >
            <KpiCard
              label={t('dashboard.kpi.unhealthy')}
              value={data.levelDistribution.unhealthy}
              unit={` / ${String(
                data.levelDistribution.healthy +
                  data.levelDistribution.degraded +
                  data.levelDistribution.unhealthy,
              )} ${t('dashboard.kpi.units')}`}
              icon={<CircleAlert className="size-4" />}
              tone={data.levelDistribution.unhealthy > 0 ? 'crit' : 'off'}
              meta={t('dashboard.kpi.unhealthyHint')}
            />
          </KpiTrendCard>

          {/* 3. 在线玩家 → /connections（整卡走相对窗口；浮层内点某个时间点走精确时刻） */}
          <KpiTrendCard
            to="/connections?window=1h"
            ariaLabel={t('dashboard.kpi.players')}
            title={t('dashboard.kpi.trendOnlineTitle')}
            points={trend.online}
            rows={trendRows(t, trend.online, t('dashboard.kpi.playersUnit'))}
            noDataText={noTrend}
            color="var(--ok)"
            formatValue={(v) => v.toFixed(0)}
            pointHref={(p) => `/connections?window=1h&at=${String(p.tsMs)}`}
          >
            <KpiCard
              label={t('dashboard.kpi.players')}
              value={data.playersOnline}
              icon={<Users className="size-4" />}
              tone="ok"
              meta={t('dashboard.kpi.playersHint')}
            />
          </KpiTrendCard>

          {/* 4. 代理 / 子服在线 → /servers */}
          <KpiTrendCard
            to="/servers"
            ariaLabel={t('dashboard.kpi.online')}
            title={t('dashboard.kpi.online')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.proxy'), value: `${String(data.byKind.proxy.online)}/${String(data.byKind.proxy.total)}` },
              { label: t('dashboard.kpi.backend'), value: `${String(data.byKind.backend.online)}/${String(data.byKind.backend.total)}` },
            ]}
            noDataText={t('dashboard.kpi.noServerOnlineSeries')}
            color="var(--ok)"
          >
            <KpiCard
              label={t('dashboard.kpi.online')}
              value={
                <>
                  {data.byKind.proxy.online}
                  <span className="text-[14px] font-semibold text-ink-4">
                    /{data.byKind.proxy.total}
                  </span>
                  <span className="px-1.5 font-normal text-ink-4">·</span>
                  {data.byKind.backend.online}
                  <span className="text-[14px] font-semibold text-ink-4">
                    /{data.byKind.backend.total}
                  </span>
                </>
              }
              icon={<Network className="size-4" />}
              tone="brand"
              meta={
                <>
                  {t('dashboard.kpi.proxy')} {data.byKind.proxy.online}/{data.byKind.proxy.total} ·{' '}
                  {t('dashboard.kpi.backend')} {data.byKind.backend.online}/{data.byKind.backend.total}
                </>
              }
            />
          </KpiTrendCard>

          {/* 5. 平均 TPS → /service-analysis */}
          <KpiTrendCard
            to={serviceAnalysisHref('tps', backendServerIds)}
            ariaLabel={t('dashboard.kpi.avgTps')}
            title={t('dashboard.kpi.trendTpsTitle')}
            points={trend.tps}
            rows={trendRows(t, trend.tps, '')}
            noDataText={noTrend}
            color="var(--brand)"
            formatValue={(v) => v.toFixed(1)}
            unit="TPS"
            pointHref={(p) => serviceAnalysisHref('tps', backendServerIds, p.tsMs)}
          >
            <KpiCard
              label={t('dashboard.kpi.avgTps')}
              value={data.avgTps.toFixed(1)}
              icon={<Gauge className="size-4" />}
              tone={data.avgTps >= 19.5 ? 'ok' : data.avgTps >= 18 ? 'warn' : 'crit'}
              visual={<MiniBar pct={(data.avgTps / 20) * 100} level={data.avgTps >= 18 ? 'ok' : 'warn'} />}
              meta={
                <>
                  {t('dashboard.kpi.target')} 20.0 · {t('dashboard.kpi.avgCpu')}{' '}
                  {data.avgCpuPct.toFixed(1)}%
                </>
              }
            />
          </KpiTrendCard>

          {/* 6. 平均 CPU → /service-analysis */}
          <KpiTrendCard
            to={serviceAnalysisHref('cpu', serverIds)}
            ariaLabel={t('dashboard.kpi.avgCpu')}
            title={t('dashboard.kpi.trendCpuTitle')}
            points={trend.cpu}
            rows={trendRows(t, trend.cpu, '%')}
            noDataText={noTrend}
            color="var(--warn)"
            formatValue={(v) => v.toFixed(1)}
            unit="%"
            pointHref={(p) => serviceAnalysisHref('cpu', serverIds, p.tsMs)}
          >
            <KpiCard
              label={t('dashboard.kpi.avgCpu')}
              value={`${data.avgCpuPct.toFixed(1)}%`}
              icon={<Cpu className="size-4" />}
              tone={data.avgCpuPct >= 85 ? 'crit' : data.avgCpuPct >= 70 ? 'warn' : 'ok'}
              visual={
                <MiniBar
                  pct={data.avgCpuPct}
                  level={data.avgCpuPct >= 85 ? 'danger' : data.avgCpuPct >= 70 ? 'warn' : 'ok'}
                />
              }
            />
          </KpiTrendCard>

          {/* 7. 可调度服务器 → /servers（容量结论收尾） */}
          <KpiTrendCard
            to="/servers"
            ariaLabel={t('dashboard.kpi.schedulable')}
            title={t('dashboard.kpi.schedulable')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.schedulable'), value: String(data.schedulable.yes) },
              { label: t('dashboard.kpi.unschedulable'), value: String(data.schedulable.no) },
            ]}
            noDataText={t('dashboard.kpi.noSchedulableSeries')}
            color="var(--brand)"
          >
            <KpiCard
              label={t('dashboard.kpi.schedulable')}
              value={data.schedulable.yes}
              unit={` / ${String(data.schedulable.yes + data.schedulable.no)} ${t('dashboard.kpi.units')}`}
              icon={<Server className="size-4" />}
              tone="brand"
              visual={
                <MiniBar
                  pct={
                    data.schedulable.yes + data.schedulable.no === 0
                      ? 0
                      : (data.schedulable.yes / (data.schedulable.yes + data.schedulable.no)) * 100
                  }
                  level="ok"
                />
              }
              meta={t('dashboard.kpi.schedulableHint')}
            />
          </KpiTrendCard>

          {/* 8. 待处理告警 → /alert-events */}
          <KpiTrendCard
            to="/alert-events?status=open"
            ariaLabel={t('dashboard.kpi.openAlerts')}
            title={t('dashboard.kpi.openAlertsTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.alerts.critical'), value: String(openAlerts.filter((a) => (a.severityOverride ?? a.level) === 'critical').length) },
              { label: t('dashboard.alerts.warning'), value: String(openAlerts.filter((a) => (a.severityOverride ?? a.level) === 'warning').length) },
              { label: t('dashboard.alerts.info'), value: String(openAlerts.filter((a) => {
                const level = a.severityOverride ?? a.level
                return level !== 'critical' && level !== 'warning'
              }).length) },
            ]}
            noDataText={t('dashboard.kpi.openAlertsTipHint')}
            color="var(--warn)"
            hintText={t('dashboard.kpi.openAlertsTipClick')}
            pointHref={() => '/alert-events?status=open'}
          >
            <KpiCard
              label={t('dashboard.kpi.openAlerts')}
              value={openAlerts.length}
              icon={<TriangleAlert className="size-4" />}
              tone={openAlerts.length > 0 ? 'warn' : 'off'}
              meta={t('dashboard.kpi.openAlertsHint')}
            />
          </KpiTrendCard>

          {/* 9. 调度成功率 → /service-analysis?view=decisions */}
          <KpiTrendCard
            to="/service-analysis?view=decisions"
            ariaLabel={t('dashboard.kpi.schedSuccess')}
            title={t('dashboard.kpi.schedSuccessTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.sched.total'), value: String(sched.data?.total ?? 0) },
              { label: t('dashboard.sched.success'), value: String(sched.data?.successCount ?? 0) },
              { label: t('dashboard.kpi.localFallback'), value: `${String(sched.data?.localFallbackPercent ?? 0)}%` },
            ]}
            noDataText={t('dashboard.kpi.schedSuccessTipHint')}
            color="var(--ok)"
            hintText={t('dashboard.kpi.schedSuccessTipClick')}
            pointHref={() => '/service-analysis?view=decisions'}
          >
            <KpiCard
              label={t('dashboard.kpi.schedSuccess')}
              value={sched.data && sched.data.total > 0 ? `${String(sched.data.successRatePercent)}%` : '—'}
              icon={<GitBranch className="size-4" />}
              tone={!sched.data || sched.data.total === 0 ? 'off' : sched.data.successRatePercent >= 90 ? 'ok' : sched.data.successRatePercent >= 70 ? 'warn' : 'crit'}
              meta={t('dashboard.kpi.schedSuccessHint')}
            />
          </KpiTrendCard>

          {/* 10. 决策总数（近 1h） → /service-analysis?view=decisions */}
          <KpiTrendCard
            to="/service-analysis?view=decisions"
            ariaLabel={t('dashboard.kpi.schedTotal')}
            title={t('dashboard.kpi.schedTotalTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.schedSuccess'), value: String(sched.data?.successCount ?? 0) },
              { label: t('dashboard.kpi.schedFail'), value: String((sched.data?.total ?? 0) - (sched.data?.successCount ?? 0)) },
            ]}
            noDataText={t('dashboard.kpi.schedTotalTipHint')}
            color="var(--brand)"
            hintText={t('dashboard.kpi.schedTotalTipClick')}
            pointHref={() => '/service-analysis?view=decisions'}
          >
            <KpiCard
              label={t('dashboard.kpi.schedTotal')}
              value={sched.data?.total ?? 0}
              icon={<GitBranch className="size-4" />}
              tone="brand"
              meta={t('dashboard.kpi.schedTotalHint')}
            />
          </KpiTrendCard>

          {/* 11. 平均内存 → /service-analysis */}
          <KpiTrendCard
            to={serviceAnalysisHref('mem', serverIds)}
            ariaLabel={t('dashboard.kpi.avgMem')}
            title={t('dashboard.kpi.trendMemTitle')}
            points={trend.mem}
            rows={trendRows(t, trend.mem, ' MB')}
            noDataText={noTrend}
            color="var(--brand)"
            formatValue={(v) => v.toFixed(0)}
            unit="MB"
            pointHref={(p) => serviceAnalysisHref('mem', serverIds, p.tsMs)}
          >
            <KpiCard
              label={t('dashboard.kpi.avgMem')}
              value={trend.mem.length === 0 ? '—' : avgMemMb.toFixed(0)}
              unit={trend.mem.length === 0 ? undefined : ' MB'}
              icon={<MemoryStick className="size-4" />}
              tone="brand"
              meta={t('dashboard.kpi.avgMemHint')}
            />
          </KpiTrendCard>

          {/* 12. 纳管实例 → /servers */}
          <KpiTrendCard
            to="/servers"
            ariaLabel={t('dashboard.kpi.namespaces')}
            title={t('dashboard.kpi.namespacesTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.totalServers'), value: String(data.byKind.proxy.total + data.byKind.backend.total) },
            ]}
            noDataText={t('dashboard.kpi.namespacesTipHint')}
            color="var(--brand)"
            hintText={t('dashboard.kpi.namespacesTipClick')}
            pointHref={() => '/servers'}
          >
            <KpiCard
              label={t('dashboard.kpi.namespaces')}
              value={data.levelDistribution.healthy + data.levelDistribution.degraded + data.levelDistribution.unhealthy}
              unit={t('dashboard.kpi.instancesUnit')}
              icon={<Boxes className="size-4" />}
              tone="brand"
              meta={t('dashboard.kpi.namespacesHint')}
            />
          </KpiTrendCard>
          </div>
        </div>
      )}
    </PageAsyncSection>
  )
}

