// 调度概览卡（对齐 B 版）：大号成功率 + 决策总数 / 成功落位 / 失败重试 KV + 失败原因 Top 分布条。
// 下钻到 /service-analysis、/alert-events。数据源 sched-decisions/summary（最近 1h 窗口）。

import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Workflow } from 'lucide-react'

import { CardActionLink, CardGridSkeleton, SectionHeader } from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'

import { fetchSchedSummary } from '../../api/metrics'
import { useObservationScopeQuery } from '../../features/env/use-env-scope'
import DistBars from './dist-bars'

export default function SchedOverview() {
  const { t } = useTranslation()
  const scopeQuery = useObservationScopeQuery()
  const query = useQuery({
    queryKey: ['dashboard', 'sched-summary', '1h', scopeQuery],
    queryFn: () => fetchSchedSummary('1h', scopeQuery),
  })
  const data = query.data

  // 失败原因条：以最大计数为满宽基准。
  const failTop = data?.failReasonTop.slice(0, 3) ?? []
  const successCount = data ? data.successCount : 0
  const failCount = data ? data.total - data.successCount : 0

  // 两个下钻链接，href 与文案不变
  const analysisLink = (
    <CardActionLink to="/service-analysis">{t('dashboard.sched.viewAnalysis')}</CardActionLink>
  )
  const alertsLink = (
    <CardActionLink to="/alert-events?status=open">{t('dashboard.sched.viewAlerts')}</CardActionLink>
  )

  // 标题行：复用 @beacon/ui SectionHeader，时间窗进 count 槽、两个下钻链接进 actions 槽
  const header = (
    <SectionHeader
      icon={<Workflow className="size-4" />}
      title={t('dashboard.sched.title')}
      count={t('dashboard.sched.window1h')}
      actions={
        <>
          {analysisLink}
          {alertsLink}
        </>
      }
    />
  )

  return (
    <section className="grid grid-rows-[auto_1fr] gap-3 rounded-xl border border-border bg-card p-3.5 shadow-card">
      {header}
      <PageAsyncSection
        isLoading={query.isLoading}
        isError={query.isError}
        error={query.error}
        skeleton={<CardGridSkeleton count={3} />}
      >
        {!data || data.total === 0 ? (
          <div className="grid gap-1.5">
            <p className="text-sm text-ink-3">{t('dashboard.sched.empty')}</p>
            <p className="text-[11.5px] leading-relaxed text-ink-4">{t('dashboard.sched.emptyHint')}</p>
            {/* 空态也给入口：这页本来就能直接看决策列表，不该因为本窗无决策就断掉去路 */}
            <Link
              to="/service-analysis?view=decisions"
              className="w-fit text-[11.5px] text-brand-600 hover:underline"
            >
              {t('dashboard.sched.emptyCta')}
            </Link>
          </div>
        ) : (
          <div className="grid gap-2.5">
            {/* 大号成功率 + KV */}
            <div className="flex items-center gap-5">
              {/* 成功率可点：点它去看「为什么失败」比看数字本身有用 */}
              <Link
                to="/service-analysis?view=decisions"
                className="flex flex-col rounded-md px-1 hover:bg-surface-2"
              >
                <div className="text-2xl leading-none font-bold tracking-[-1px] text-ink-1 tnum">
                  {data.successRatePercent}%
                </div>
                <div className="mt-1.5 text-[11.5px] text-ink-3">{t('dashboard.sched.successRate')}</div>
              </Link>
              <div className="h-9 w-px bg-border" />
              <div className="flex flex-1 flex-col gap-1">
                <KvRow label={t('dashboard.sched.total')} value={data.total} total={data.total} href="/service-analysis?view=decisions" />
                <KvRow
                  label={t('dashboard.sched.landed')}
                  value={successCount}
                  tone="ok"
                  total={data.total}
                  href="/service-analysis?view=decisions&result=success"
                />
                <KvRow
                  label={t('dashboard.sched.retried')}
                  value={failCount}
                  tone="warn"
                  total={data.total}
                  href="/service-analysis?view=decisions&result=failed"
                />
              </div>
            </div>
            {/* 失败原因 Top */}
            {failTop.length > 0 && (
              <div className="grid gap-2.5">
                <div className="text-[10.5px] font-semibold tracking-[0.5px] text-ink-4 uppercase">
                  {t('dashboard.sched.failTop')}
                </div>
                <DistBars
                  items={failTop.map((reason) => ({
                    key: reason.reason,
                    label: reason.reason,
                    count: reason.count,
                    barClass: 'bg-gradient-to-r from-warn to-crit',
                    hint: reason.reason,
                    href: `/service-analysis?view=decisions&result=failed&reason=${encodeURIComponent(reason.reason)}`,
                  }))}
                />
              </div>
            )}
          </div>
        )}
      </PageAsyncSection>
    </section>
  )
}

// 键值行：弱色标签 + 右对齐加粗数值（可选语义色）。
//
// 三行都可悬浮看占比、可点击带筛选下钻：单看「失败 260」不知道严重程度，
// 「占 260/264」才是判断依据；而点进去看具体哪几条失败才谈得上处置。
function KvRow({
  label,
  value,
  tone,
  total,
  href,
}: {
  label: string
  value: number
  tone?: 'ok' | 'warn'
  /** 分母（用于 tooltip 里的占比）；缺省不显示百分比 */
  total?: number
  /** 下钻目标（带筛选参数） */
  href?: string
}) {
  const toneClass = tone === 'ok' ? 'text-ok' : tone === 'warn' ? 'text-warn' : 'text-ink-1'
  const pct = total !== undefined && total > 0 ? Math.round((value / total) * 100) : null
  const body = (
    <>
      <span className="text-ink-3">{label}</span>
      <span className={`ml-auto font-bold tnum ${toneClass}`}>{value.toLocaleString()}</span>
    </>
  )
  const cls = 'flex items-center gap-2 rounded-md px-1 text-[12px]'
  if (href === undefined) {
    return <div className={cls}>{body}</div>
  }
  return (
    <Link
      to={href}
      className={`${cls} hover:bg-surface-2`}
      title={pct === null ? label : `${label}：${String(value)} / ${String(total)}（${String(pct)}%）`}
    >
      {body}
    </Link>
  )
}
