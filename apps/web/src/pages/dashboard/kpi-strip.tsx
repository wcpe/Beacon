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
// 八张卡（7 个 KPI + 1 个健康分布环）刚好八格，因此用 8 列网格时每张各占 1 列
// 即可完美填满，不需要任何 col-span。断点 1 / 2 / 4 / 8 列都能整除 8，不留空格。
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

import { fetchApprovals } from '../../api/approvals'
import HealthPanel from './health-panel'
import { fetchHealthList, fetchMetricsSeries, fetchMetricsSummary, fetchSchedSummary } from '../../api/metrics'
import { fetchAlertEvents } from '../../api/observability'

// 趋势时间窗与步长：1 小时 / 5 分钟 → 12 个点，够看出形状又不至于挤成噪点
const TREND_WINDOW_MS = 3_600_000
const TREND_STEP_SEC = 300
// 参与聚合的服务器上限：KPI 只需整体形状，抽样足够；上限避免 URL 过长
const TREND_MAX_SERVERS = 12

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


export default function KpiStrip() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['dashboard', 'metrics-summary'], queryFn: fetchMetricsSummary })
  // 待审批数：首页原本完全没有这一项，而它恰恰是「管理员打开首页要知道的第一件事」——
  // 有待办却看不到入口，只能靠侧栏小红点或主动进审批页才发现。
  // pageSize=1 只取 total，不拉列表体。
  const approvals = useQuery({
    queryKey: ['dashboard', 'pending-approvals'],
    // 拉一页（50 条）而不是只取 total：浮层要按风险等级拆分待办构成，
    // 只有总数答不了「这 9 条里几条是高风险」。50 条足够覆盖运维日常积压，
    // 超出时以 total 为准、拆分标注「至少」口径。
    queryFn: () => fetchApprovals({ status: 'pending', pageSize: 50 }),
  })
  const data = query.data
  const pendingApprovals = approvals.data?.total ?? 0
  // 按风险等级拆分：用于待审批卡浮层的构成明细
  const approvalRisk = useMemo(() => {
    const items = approvals.data?.items ?? []
    return {
      critical: items.filter((i) => i.riskLevel === 'critical').length,
      warning: items.filter((i) => i.riskLevel === 'high').length,
      other: items.filter((i) => i.riskLevel !== 'critical' && i.riskLevel !== 'high').length,
    }
  }, [approvals.data])

  // 趋势取数：先取服务器名单（health 列表自带 level，不必二次请求），再拉这些服的时序。
  const healthList = useQuery({
    queryKey: ['dashboard', 'kpi-server-ids'],
    queryFn: () => fetchHealthList({ pageSize: TREND_MAX_SERVERS }),
    staleTime: 60_000,
  })
  const serverIds = useMemo(
    () => (healthList.data?.items ?? []).slice(0, TREND_MAX_SERVERS).map((s) => s.serverId).filter(Boolean),
    [healthList.data],
  )

  const trendQuery = useQuery({
    queryKey: ['dashboard', 'kpi-trend', serverIds],
    queryFn: () => {
      const to = new Date()
      const from = new Date(to.getTime() - TREND_WINDOW_MS)
      return fetchMetricsSeries({
        serverId: serverIds.join(','),
        step: TREND_STEP_SEC,
        from: from.toISOString(),
        to: to.toISOString(),
      })
    },
    enabled: serverIds.length > 0,
    staleTime: 60_000,
  })

  // 三条曲线：TPS / CPU 取多服平均，在线人数取多服求和，内存取多服平均
  const trend = useMemo(() => {
    const series = trendQuery.data?.series ?? []
    return {
      tps: aggregateTrend(series, (p) => p.tpsAvg, 'avg'),
      cpu: aggregateTrend(series, (p) => p.cpuPctAvg, 'avg'),
      online: aggregateTrend(series, (p) => p.onlineAvg, 'sum'),
      mem: aggregateTrend(series, (p) => p.memUsedMbAvg, 'avg'),
    }
  }, [trendQuery.data])

  // 调度摘要（近 1h）：成功率与决策总数。与 sched-overview 同 queryKey，React Query 去重。
  const sched = useQuery({
    queryKey: ['dashboard', 'sched-summary', '1h'],
    queryFn: () => fetchSchedSummary('1h'),
    staleTime: 60_000,
  })

  // 未处理告警数：与告警概览同源口径（只在 open 状态里数）。
  const alerts = useQuery({
    queryKey: ['dashboard', 'alerts-count'],
    queryFn: () => fetchAlertEvents({ page: 1, size: 200 }),
    staleTime: 60_000,
  })
  const openAlerts = useMemo(
    () => (alerts.data?.items ?? []).filter((a) => a.status === 'open'),
    [alerts.data],
  )

  // 平均内存的当前值：取内存趋势的最后一个点；无采样时回落 0
  const avgMemMb = useMemo(() => {
    const last = trend.mem.at(-1)
    return last === undefined ? 0 : last.value
  }, [trend.mem])

  const noTrend = t('dashboard.kpi.trendNoData')

  return (
    <PageAsyncSection
      isLoading={query.isLoading}
      isError={query.isError}
      error={query.error}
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

          {/* 2. 不健康实例 → /servers（该页暂无按等级筛选，故只跳列表） */}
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
            title={t('dashboard.kpi.trendOnlineTitle')}
            points={trend.online}
            rows={trendRows(t, trend.online, t('dashboard.kpi.units'))}
            noDataText={noTrend}
            color="var(--ok)"
            formatValue={(v) => v.toFixed(0)}
            unit={t('dashboard.kpi.units')}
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
            to="/service-analysis"
            ariaLabel={t('dashboard.kpi.avgTps')}
            title={t('dashboard.kpi.trendTpsTitle')}
            points={trend.tps}
            rows={trendRows(t, trend.tps, '')}
            noDataText={noTrend}
            color="var(--brand)"
            formatValue={(v) => v.toFixed(1)}
            unit="TPS"
            pointHref={(p) => `/service-analysis?at=${String(p.tsMs)}`}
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
            to="/service-analysis"
            ariaLabel={t('dashboard.kpi.avgCpu')}
            title={t('dashboard.kpi.trendCpuTitle')}
            points={trend.cpu}
            rows={trendRows(t, trend.cpu, '%')}
            noDataText={noTrend}
            color="var(--warn)"
            formatValue={(v) => v.toFixed(1)}
            unit="%"
            pointHref={(p) => `/service-analysis?at=${String(p.tsMs)}`}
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
            title={t('dashboard.kpi.trendTpsTitle')}
            points={trend.tps}
            rows={trendRows(t, trend.tps, '')}
            noDataText={noTrend}
            color="var(--brand)"
            formatValue={(v) => v.toFixed(1)}
            unit="TPS"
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
            to="/alert-events"
            ariaLabel={t('dashboard.kpi.openAlerts')}
            title={t('dashboard.kpi.openAlertsTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.alerts.critical'), value: String(openAlerts.filter((a) => a.level === 'critical').length) },
              { label: t('dashboard.alerts.warning'), value: String(openAlerts.filter((a) => a.level === 'warning').length) },
              { label: t('dashboard.alerts.info'), value: String(openAlerts.filter((a) => a.level !== 'critical' && a.level !== 'warning').length) },
            ]}
            noDataText={t('dashboard.kpi.openAlertsTipHint')}
            color="var(--warn)"
            hintText={t('dashboard.kpi.openAlertsTipClick')}
            pointHref={() => '/alert-events'}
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
              value={`${String(sched.data?.successRatePercent ?? 0)}%`}
              icon={<GitBranch className="size-4" />}
              tone={(sched.data?.successRatePercent ?? 100) >= 90 ? 'ok' : (sched.data?.successRatePercent ?? 0) >= 70 ? 'warn' : 'crit'}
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
            to="/service-analysis"
            ariaLabel={t('dashboard.kpi.avgMem')}
            title={t('dashboard.kpi.trendMemTitle')}
            points={trend.mem}
            rows={trendRows(t, trend.mem, ' MB')}
            noDataText={noTrend}
            color="var(--brand)"
            formatValue={(v) => v.toFixed(0)}
            unit="MB"
            pointHref={(p) => `/service-analysis?at=${String(p.tsMs)}`}
          >
            <KpiCard
              label={t('dashboard.kpi.avgMem')}
              value={avgMemMb.toFixed(0)}
              unit=" MB"
              icon={<MemoryStick className="size-4" />}
              tone="brand"
              meta={t('dashboard.kpi.avgMemHint')}
            />
          </KpiTrendCard>

          {/* 12. 命名空间数 → /system/lifecycle */}
          <KpiTrendCard
            to="/system/lifecycle"
            ariaLabel={t('dashboard.kpi.namespaces')}
            title={t('dashboard.kpi.namespacesTipTitle')}
            points={[]}
            rows={[
              { label: t('dashboard.kpi.totalServers'), value: String(data.byKind.proxy.total + data.byKind.backend.total) },
            ]}
            noDataText={t('dashboard.kpi.namespacesTipHint')}
            color="var(--brand)"
            hintText={t('dashboard.kpi.namespacesTipClick')}
            pointHref={() => '/system/lifecycle'}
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

