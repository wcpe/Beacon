// 指标时序 + 多服对比：所选服务器的指标时序（sparkline）与最新 / 均值 / 峰值。
// 指标（CPU / TPS / 内存 / 在线人数）与步长可切换；仅聚合数字，不涉及玩家名单。

import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity, ArrowUpRight, Gauge, MemoryStick, TrendingUp, Users } from 'lucide-react'

import {
  Card,
  CardContent,
  Checkbox,
  IconStat,
  MiniSparkline,
  SectionHeader,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  TableSkeleton,
} from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import { keyMatchesRoster } from '../../features/shared/composite-server-key'
import type { MetricsSeriesPoint } from '@beacon/contracts'

import { fetchMetricsSeriesForServers } from '../../api/metrics'
import { fetchServers } from '../../api/cluster'
import { fetchAllPagedItems } from '../../api/http'
import FilterSelect from '../../features/observability/filter-select'
import WindowSelect, { WINDOW_MS, type WindowKey } from '../../features/observability/window-select'
import { useEnvNamespaceScope, useEnvScopePending, useObservationScopeQuery } from '../../features/env/use-env-scope'

// 可选指标 → MetricsSeriesPoint 字段与展示
const METRICS = ['cpu', 'tps', 'mem', 'online'] as const
type MetricKey = (typeof METRICS)[number]

// 指标 → 卡片图标（lucide），用于时序卡右上角。
const METRIC_ICON: Record<MetricKey, typeof Gauge> = {
  cpu: Gauge,
  tps: Activity,
  mem: MemoryStick,
  online: Users,
}

interface SeriesPanelProps {
  // 已选 serverId（顺序稳定）
  serverIds: string[]
  metric: MetricKey
  onMetricChange: (metric: MetricKey) => void
  step: number
  onStepChange: (step: number) => void
  /**
   * 精确时间点（毫秒）。来自首页趋势卡的「点某个时间点下钻」。
   * 有值时以该时刻为中心开窗，而不是「从现在往前推」。
   */
  anchorMs?: number
}

// 取某指标在某点上的值
function valueOf(point: MetricsSeriesPoint, metric: MetricKey): number {
  switch (metric) {
    case 'cpu':
      return point.cpuPctAvg
    case 'tps':
      return point.tpsAvg
    case 'mem':
      return point.memUsedMbAvg
    case 'online':
      return point.onlineAvg
  }
}

export default function SeriesPanel({
  serverIds,
  metric,
  onMetricChange,
  step,
  onStepChange,
  anchorMs,
}: SeriesPanelProps) {
  const { t } = useTranslation()
  // 时间窗（默认近 1h，与原服务端缺省一致）；冷查询回溯用 30d 档（热采样保留 14 天，更早走归档）
  const [windowKey, setWindowKey] = useState<WindowKey>('1h')
  // 冷查询（含归档）开关：开启后跨热 / 冷并表聚合（FR-152，无分页、响应形状不变）
  const [cold, setCold] = useState(false)

  const scopeQuery = useObservationScopeQuery()
  // 权威范围内集合求交：页眉收窄后，范围外选服不能继续驱动时序查询——
  // 服务端遇一台范围外服务器即整单拒绝，范围内服的曲线也会被连坐隐藏。
  // 交集只影响查询，不清除用户持久化的选服（那些服在其它范围下仍有效）。
  // 求交名册用资产列表（含归档 / 墓碑，lifecycleStatus=all）而非健康列表：
  // 健康列表只含在册服——服务器归档后保留期内的历史指标会被交集误杀。
  // 名册的用途只是「判断选服是否落在页眉范围内的某个 namespace」，不是在线状态。
  const envScope = useEnvNamespaceScope()
  const envPending = useEnvScopePending()
  const scopeRoster = useQuery({
    queryKey: ['service-analysis', 'series-roster', envScope],
    queryFn: async () => {
      const fetchAll = (namespaceId?: number) =>
        fetchAllPagedItems(200, (page, pageSize) =>
          fetchServers({ ...(namespaceId === undefined ? {} : { namespaceId }), lifecycleStatus: 'all', page, pageSize }),
        )
      if (envScope === null) {
        return fetchAll()
      }
      const pages = await Promise.all(envScope.map((ns) => fetchAll(ns)))
      return pages.flat()
    },
    enabled: !envPending,
    staleTime: 60_000,
  })
  // 名册求交按复合身份匹配（FR-287）：pinned 键要求 (namespaceId, serverId) 双命中，
  // 裸键维持 serverId 合流旧语义——同名跨 namespace 服的 pinned 选服不会被异 namespace 名册行误放。
  const rosterRows = useMemo(() => scopeRoster.data ?? [], [scopeRoster.data])
  const effectiveIds = useMemo(
    () => (scopeRoster.data === undefined ? serverIds : serverIds.filter((id) => keyMatchesRoster(id, rosterRows))),
    [serverIds, rosterRows, scopeRoster.data],
  )
  const effectiveJoined = effectiveIds.join(',')
  const query = useQuery({
    queryKey: ['service-analysis', 'series', effectiveJoined, step, windowKey, cold, anchorMs, scopeQuery],
    queryFn: () => {
      // 有 anchorMs（深链带 ?at=）时以该时刻为中心开窗，前后各半个窗口；
      // 否则按预设窗口自「现在」往前推。前者是「看历史某一刻」，
      // 用相对窗口会落到完全不相干的区间——首页趋势点下钻就属于前者。
      const span = WINDOW_MS[windowKey]
      const to = anchorMs ?? Date.now()
      return fetchMetricsSeriesForServers(effectiveIds, {
        step,
        from: new Date(anchorMs === undefined ? to - span : to - span / 2).toISOString(),
        to: new Date(anchorMs === undefined ? to : to + span / 2).toISOString(),
        includeArchived: cold ? true : undefined,
        ...scopeQuery,
      })
    },
    enabled: effectiveIds.length > 0,
  })

  const metricLabel: Record<MetricKey, string> = {
    cpu: t('observability.serviceAnalysis.metricCpu'),
    tps: t('observability.serviceAnalysis.metricTps'),
    mem: t('observability.serviceAnalysis.metricMem'),
    online: t('observability.serviceAnalysis.metricOnline'),
  }

  const series = useMemo(() => query.data?.series ?? [], [query.data])
  const MetricIcon = METRIC_ICON[metric]

  return (
    <section className="grid gap-3">
      {/* 指标 / 步长控制条吸顶常驻：对比入口始终可见，选服后无需下滚 */}
      <div className="sticky top-11 z-10 -mx-1 bg-surface-2/95 px-1 py-1 backdrop-blur supports-backdrop-filter:bg-surface-2/80">
        <SectionHeader
          icon={<TrendingUp className="size-4" />}
          title={t('observability.serviceAnalysis.seriesTitle')}
          count={serverIds.length > 1 ? t('observability.serviceAnalysis.selectedCount', { count: serverIds.length }) : undefined}
          actions={
            <>
              <label
                className="flex cursor-pointer items-center gap-2 text-sm text-ink-2"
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
              <WindowSelect value={windowKey} keys={['1h', '6h', '24h', '7d', '30d']} onChange={setWindowKey} />
              <FilterSelectMetric metric={metric} onChange={onMetricChange} metricLabel={metricLabel} />
              <FilterSelect
                label={t('observability.serviceAnalysis.step')}
                value={String(step)}
                options={[
                  { value: '60', label: t('observability.serviceAnalysis.step1m') },
                  { value: '300', label: t('observability.serviceAnalysis.step5m') },
                ]}
                onChange={(value) => {
                  onStepChange(Number.parseInt(value, 10))
                }}
              />
            </>
          }
        />
      </div>

      <PageAsyncSection
        isLoading={query.isLoading}
        isError={query.isError}
        error={query.error}
        skeleton={<TableSkeleton columns={2} rows={serverIds.length || 2} />}
      >
        {series.length === 0 ? (
          <p className="rounded-xl border border-dashed border-border bg-card/60 px-4 py-8 text-sm text-ink-3">
            {t('observability.serviceAnalysis.noSeries')}
          </p>
        ) : (
          <div className="grid gap-3 md:grid-cols-2">
            {series.map((s) => {
              const values = s.points.map((p) => valueOf(p, metric))
              const latest = values.at(-1) ?? 0
              const avg = values.length === 0 ? 0 : values.reduce((sum, v) => sum + v, 0) / values.length
              // 在线峰值用 onlineMax 更贴「峰值」；其它指标仍用序列 max
              const peak =
                values.length === 0
                  ? 0
                  : metric === 'online'
                    ? Math.max(...s.points.map((p) => p.onlineMax))
                    : Math.max(...values)
              const latestOnline = s.points.at(-1)?.onlineAvg ?? 0
              const peakOnline =
                s.points.length === 0 ? 0 : Math.max(...s.points.map((p) => p.onlineMax))
              return (
                <Card key={s.serverId}>
                  <CardContent className="grid gap-3">
                    <div className="flex items-center gap-2.5">
                      <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-brand-50 text-brand">
                        <MetricIcon className="size-[15px]" />
                      </span>
                      <span className="min-w-0 flex-1 truncate font-mono text-[13px] font-semibold text-ink-1">
                        {s.serverId}
                      </span>
                      <span className="text-[11px] font-medium text-ink-4">{metricLabel[metric]}</span>
                    </div>
                    <div className="rounded-lg bg-secondary/50 px-2 pt-2">
                      <MiniSparkline values={values} color="var(--brand)" height={48} />
                    </div>
                    <div className="flex flex-wrap gap-5 border-t border-border pt-3">
                      <IconStat
                        icon={<ArrowUpRight className="size-4" />}
                        label={t('observability.serviceAnalysis.latest')}
                        value={latest.toFixed(1)}
                      />
                      <IconStat
                        icon={<Activity className="size-4" />}
                        label={t('observability.serviceAnalysis.avg')}
                        value={avg.toFixed(1)}
                      />
                      <IconStat
                        icon={<TrendingUp className="size-4" />}
                        label={t('observability.serviceAnalysis.peak')}
                        value={peak.toFixed(1)}
                      />
                      {/* 主指标非在线时仍固定展示在线快照，便于运维一眼看到人数 */}
                      {metric !== 'online' && (
                        <IconStat
                          icon={<Users className="size-4" />}
                          label={t('observability.serviceAnalysis.metricOnline')}
                          value={String(Math.round(latestOnline))}
                          hint={t('observability.serviceAnalysis.onlinePeak', {
                            count: Math.round(peakOnline),
                          })}
                        />
                      )}
                    </div>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        )}
      </PageAsyncSection>
    </section>
  )
}

// 指标下拉（组件库 Select，label 走 i18n「指标」，便于测试定位）
function FilterSelectMetric({
  metric,
  onChange,
  metricLabel,
}: {
  metric: MetricKey
  onChange: (metric: MetricKey) => void
  metricLabel: Record<MetricKey, string>
}) {
  const { t } = useTranslation()
  return (
    <Select
      value={metric}
      onValueChange={(next) => {
        onChange(next as MetricKey)
      }}
    >
      <SelectTrigger className="h-9 w-32" aria-label={t('observability.serviceAnalysis.metric')}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {METRICS.map((m) => (
          <SelectItem key={m} value={m}>
            {metricLabel[m]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
