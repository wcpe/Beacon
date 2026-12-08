// 玩家流 / 连接流卡（对齐 B 版）：最近 1 小时连接时间桶——在线连接 / 新建连接自绘 SVG 面积 + 折线，
// 底部当前玩家 / 当前连接 / 小时峰值。只画聚合数字，不涉及玩家名单。数据源 connections/stats。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ChartLine } from 'lucide-react'

import { CardActionLink, CardGridSkeleton, SectionHeader } from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'

import { fetchConnStats } from '../../api/connections'
import { useObservationScopeQuery } from '../../features/env/use-env-scope'
import { ApiClientError } from '../../api/http'

const WINDOW_MS = 3_600_000
// 时间基准取整粒度（5 分钟）：查询窗与 queryKey 随之稳定，演示模式下与 mock 数据基准（同取整）自然对齐
const BASE_ALIGN_MS = 300_000
// SVG 画布尺寸（viewBox），随卡片宽度自适应。
const VW = 560
const VH = 200

// 把数值序列映射为 SVG 折线点串（x 均分、y 按序列域归一到 [pad, VH-pad]）。
function toPoints(values: number[], max: number): { x: number; y: number }[] {
  if (values.length === 0) {
    return []
  }
  const pad = 12
  const span = VH - pad * 2
  const denom = max <= 0 ? 1 : max
  const step = values.length === 1 ? 0 : VW / (values.length - 1)
  return values.map((v, i) => ({
    x: i * step,
    y: VH - pad - (Math.max(0, v) / denom) * span,
  }))
}

function polyline(points: { x: number; y: number }[]): string {
  return points.map((p) => `${String(p.x)},${String(p.y)}`).join(' ')
}

/** 横轴时刻标签：取第 i 个桶的起始时间，格式化为 HH:mm；越界返回空串。 */
function axisTime(buckets: { startAt: string }[], index: number): string {
  if (buckets.length === 0) return ''
  const clamped = Math.max(0, Math.min(index, buckets.length - 1))
  return new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit' }).format(
    new Date(buckets[clamped].startAt),
  )
}

// 端点未提供判定（防御保留）：连接流端点已随连接消息查询域交付；对未含该端点的旧版
// 控制面，请求回落 SPA 返回 HTML（被请求层判为 mock_not_ready）或 404，归一为
//「数据暂未开放」中性占位，不展示误导性错误文案；其余错误仍如实经 AsyncSection 展示（ADR-0057 不静默）。
function isEndpointNotReady(error: unknown): boolean {
  return error instanceof ApiClientError && (error.code === 'mock_not_ready' || error.status === 404)
}

export default function FlowOverview() {
  const { t } = useTranslation()
  // 挂载时刻按 5 分钟取整一次作为窗口终点（本地计算，不依赖 mock 包的时间基准）
  const baseMs = useMemo(() => Math.floor(Date.now() / BASE_ALIGN_MS) * BASE_ALIGN_MS, [])
  const to = useMemo(() => new Date(baseMs).toISOString(), [baseMs])
  const from = useMemo(() => new Date(baseMs - WINDOW_MS).toISOString(), [baseMs])

  const scopeQuery = useObservationScopeQuery()
  const query = useQuery({
    queryKey: ['dashboard', 'conn-stats', from, to, scopeQuery],
    queryFn: () => fetchConnStats({ from, to, bucket: '5m', ...scopeQuery }),
  })
  const buckets = useMemo(() => query.data?.buckets ?? [], [query.data])
  // 缺端点降级：端点未提供不算错误，改走中性占位分支
  const endpointPending = query.isError && isEndpointNotReady(query.error)

  const onlineSeries = buckets.map((b) => b.estimatedOpen)
  const opensSeries = buckets.map((b) => b.opens)
  const peakOnline = onlineSeries.length === 0 ? 0 : Math.max(...onlineSeries)
  const totalOpens = opensSeries.reduce((sum, v) => sum + v, 0)
  const currentOnline = onlineSeries.length === 0 ? 0 : onlineSeries[onlineSeries.length - 1]
  const currentOpens = opensSeries.length === 0 ? 0 : opensSeries[opensSeries.length - 1]

  const isEmpty = buckets.length === 0 || (totalOpens === 0 && peakOnline === 0)

  // 窗口内最后一次连接活动距今多久：空态下这是「数据链路是否还活着」的唯一可判断依据。
  // 只看 opens/closes 的桶，不把 estimatedOpen（会话存量）算作「活动」——
  // 存量在长时间无人进出时恒为 0，拿它判断会与「无活动」混为一谈。
  const lastActivityMs = useMemo(() => {
    for (let i = buckets.length - 1; i >= 0; i -= 1) {
      const b = buckets[i]
      if (b.opens > 0 || b.closes > 0) return new Date(b.startAt).getTime()
    }
    return null
  }, [buckets])

  // 两条折线共用同一 y 域（取两序列最大值），保证可比。
  const yMax = Math.max(peakOnline, totalOpens === 0 ? 0 : Math.max(...opensSeries), 1)
  const onlinePts = toPoints(onlineSeries, yMax)
  const opensPts = toPoints(opensSeries, yMax)
  const areaPath =
    onlinePts.length === 0
      ? ''
      : `M${polyline(onlinePts).replace(/ /g, ' L')} L${String(VW)},${String(VH)} L0,${String(VH)} Z`

  // 标题行：复用 @beacon/ui SectionHeader，时间窗进 count 槽；「明细」下钻到连接明细页（带 1h 时间窗，
  // 落位即同一观测窗）放在 actions 槽，由该槽负责右对齐，故不重复加 ml-auto。
  const header = (
    <SectionHeader
      icon={<ChartLine className="size-4" />}
      title={t('dashboard.flow.title')}
      count={t('dashboard.flow.window1h')}
      actions={
        <CardActionLink to="/connections?window=1h">{t('dashboard.flow.detail')}</CardActionLink>
      }
    />
  )

  return (
    <section className="grid grid-rows-[auto_1fr] gap-3 rounded-xl border border-border bg-card p-3.5 shadow-card">
      {header}
      <PageAsyncSection
        isLoading={query.isLoading}
        isError={query.isError && !endpointPending}
        error={query.error}
        skeleton={<CardGridSkeleton count={3} />}
      >
        {endpointPending ? (
          <p className="text-sm text-ink-3">{t('dashboard.flow.pending')}</p>
        ) : isEmpty ? (
          <div className="grid gap-1">
            <p className="text-sm text-ink-3">{t('dashboard.flow.empty')}</p>
            {/* 空态要能自证「不是统计坏了」：给出窗口内最后活动时间。
                没有这行时，用户只能看到一片 0，无法区分「确实没玩家进出」与「采集/查询链路断了」。 */}
            <p className="text-[11.5px] text-ink-4">
              {lastActivityMs === null
                ? t('dashboard.flow.emptyNoActivity')
                : t('dashboard.flow.emptyLastActivity', {
                    time: new Intl.DateTimeFormat('zh-CN', {
                      hour: '2-digit',
                      minute: '2-digit',
                    }).format(new Date(lastActivityMs)),
                  })}
            </p>
          </div>
        ) : (
          <div className="grid gap-3">
            {/* 图例 */}
            <div className="flex gap-4">
              <span className="flex items-center gap-1.5 text-[11.5px] text-ink-3">
                <span className="h-[3px] w-3.5 rounded-full bg-brand" />
                {t('dashboard.flow.estimatedOpen')}
              </span>
              <span className="flex items-center gap-1.5 text-[11.5px] text-ink-3">
                <span className="h-[3px] w-3.5 rounded-full bg-off" />
                {t('dashboard.flow.opens')}
              </span>
            </div>
            {/* 图表带纵轴刻度：没有刻度时「曲线在 0 到 2 之间」与「0 到 200 之间」看起来一样。
                与服务分析页的自绘风格保持一致（左侧刻度 + 底部时间轴）。 */}
            <div className="flex gap-1.5">
              <div className="flex shrink-0 flex-col justify-between text-[9px] leading-none text-ink-4 tnum">
                <span>{yMax}</span>
                <span>{Math.round(yMax / 2)}</span>
                <span>0</span>
              </div>
              <div className="relative min-w-0 flex-1">
            {/* 自绘 SVG 面积 + 双折线 */}
            <svg
              viewBox={`0 0 ${String(VW)} ${String(VH)}`}
              preserveAspectRatio="none"
              className="h-32 w-full"
              role="img"
              aria-label={t('dashboard.flow.title')}
            >
              <defs>
                <linearGradient id="flowPlayerFill" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--brand)" stopOpacity="0.22" />
                  <stop offset="100%" stopColor="var(--brand)" stopOpacity="0" />
                </linearGradient>
              </defs>
              {/* 网格线 */}
              <g stroke="var(--border)" strokeWidth="1">
                {[0.25, 0.5, 0.75].map((r) => (
                  <line key={r} x1="0" y1={VH * r} x2={VW} y2={VH * r} />
                ))}
              </g>
              {areaPath !== '' && <path d={areaPath} fill="url(#flowPlayerFill)" />}
              <polyline
                fill="none"
                stroke="var(--brand)"
                strokeWidth="2.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                points={polyline(onlinePts)}
              />
              <polyline
                fill="none"
                stroke="var(--off)"
                strokeWidth="2"
                strokeDasharray="4 4"
                strokeLinecap="round"
                strokeLinejoin="round"
                points={polyline(opensPts)}
              />
            </svg>
                {/* 逐桶热区：悬停给出该时刻的在线/新建并可点击下钻。
                    热区边界取相邻采样点的中点（与折线 x 坐标同源：首点 x=0、末点 x=VW），
                    首尾延伸到图边——若按桶数均分图宽，靠近采样点点击时会错选相邻桶。
                    下钻按桶自身边界[from,to)查询「该时段新建」的会话：明细接口按会话建立时间过滤，
                    窗口前建立仍在线的会话不属于该口径，提示中如实标明「新建」。 */}
                <div className="absolute inset-0">
                  {buckets.map((b, i) => {
                    const n = buckets.length
                    const xOf = (index: number) => (n === 1 ? VW / 2 : (index * VW) / (n - 1))
                    const left = n === 1 ? 0 : i === 0 ? 0 : ((xOf(i - 1) + xOf(i)) / 2 / VW) * 100
                    const right = n === 1 ? 100 : i === n - 1 ? 100 : ((xOf(i) + xOf(i + 1)) / 2 / VW) * 100
                    const startMs = Date.parse(b.startAt)
                    const endMs = i + 1 < n ? Date.parse(buckets[i + 1].startAt) : startMs + 300_000
                    const label = `${axisTime([b], 0)} · 在线 ${String(b.estimatedOpen)} · 新建 ${String(b.opens)} · ${t('dashboard.flow.bucketDrillHint')}`
                    return (
                      <Link
                        key={b.startAt}
                        to={`/connections?from=${String(startMs)}&to=${String(endMs)}`}
                        title={label}
                        aria-label={label}
                        className="absolute top-0 block h-full hover:bg-brand-50/40"
                        style={{ left: `${String(left)}%`, width: `${String(right - left)}%` }}
                      />
                    )
                  })}
                </div>
                {/* 横轴：窗口首 / 中 / 尾三个时刻 */}
                <div className="mt-1 flex justify-between text-[9px] leading-none text-ink-4 tnum">
                  <span>{axisTime(buckets, 0)}</span>
                  <span>{axisTime(buckets, Math.floor((buckets.length - 1) / 2))}</span>
                  <span>{axisTime(buckets, Math.max(0, buckets.length - 1))}</span>
                </div>
              </div>
            </div>
            {/* 底部摘要 */}
            {/* 三个摘要数字都可下钻：点进去即按同一时间窗查连接明细 */}
            <div className="flex gap-3.5 border-t border-border pt-3">
              <Link to="/connections?window=1h" className="min-w-0 flex-1 rounded-md hover:bg-surface-2">
                <SummaryCell label={t('dashboard.flow.currentPlayers')} value={currentOnline} />
              </Link>
              <Link to="/connections?window=1h" className="min-w-0 flex-1 rounded-md hover:bg-surface-2">
                <SummaryCell label={t('dashboard.flow.currentOpens')} value={currentOpens} />
              </Link>
              <Link to="/connections?window=1h" className="min-w-0 flex-1 rounded-md hover:bg-surface-2">
                <SummaryCell label={t('dashboard.flow.peakOnline')} value={peakOnline} />
              </Link>
            </div>
          </div>
        )}
      </PageAsyncSection>
    </section>
  )
}

// 底部摘要单元：弱色标签 + 大数值。
function SummaryCell({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex-1">
      <div className="text-[11px] text-ink-4">{label}</div>
      <div className="text-lg font-bold text-ink-1 tnum">{value}</div>
    </div>
  )
}
