// 首页左侧「集群健康」面板：大号分布环 + 分级计数 + 问题服务器 Top N（可滚动、可点）。
//
// ## 为什么把它从 KPI 带里拆出来
//
// 之前分布环是八张等宽卡之一，只有 167px 宽：环被压到 52px、图例 79px，
// 中心总数与分级文字都看不清。而「集群整体健不健康、哪几台在拖后腿」是值班
// 第一眼要看的东西，值得独占一列——所以给它左侧大位，其余数字卡退到右侧小格。
//
// ## 为什么列表按分数升序取前 N
//
// 运维关心的是「哪几台最差」，不是「哪几台最好」。按 score 升序取前 N，
// 等于把需要处置的服务器直接推到眼前；点条目直达该服健康详情。
//
// ## 为什么是固定高度 + 内部滚动
//
// 常显示 5 条、可滚到 10 条：面板高度因此恒定，右侧小卡网格不会被它拖着变高。
// 不设高度上限时，服务器一多面板就会无限长，把下方图表挤到屏幕外。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Activity, ChevronRight } from 'lucide-react'
import { HoverCard } from 'radix-ui'

import { cn, levelSolid } from '@beacon/ui'

import { fetchAllHealthList } from '../../api/metrics'
import { useObservationScopeQuery } from '../../features/env/use-env-scope'
import type { HealthItem } from '@beacon/contracts'

/**
 * 业务健康等级 → UI 视觉等级。
 *
 * 两者是不同的枚举：业务侧是 healthy/degraded/unhealthy（契约字段），
 * UI 侧是 ok/warn/danger/muted（`levelSolid` 用的色阶）。直接传会编译不过，
 * 也不能硬转——名称不同，语义上是「业务态 → 配色」的映射关系。
 */
function toneOf(level: HealthItem['level']): 'ok' | 'warn' | 'danger' {
  if (level === 'unhealthy') return 'danger'
  if (level === 'degraded') return 'warn'
  return 'ok'
}

// 常显示的问题服务器条数（前 5 条，其余滚动查看）
const VISIBLE_ROWS = 5
// 最多拉取的条数上限（够滚动展示即可，不做全量）
const MAX_ROWS = 10

// 环尺寸：左侧大位有约 340px 宽，环取 132px 才能在视觉上压住整个面板
const RING = 132
// 环直径 / 周长基准（与 viewBox 42 对应）
const R = 15.9
const STROKE = 6

/** 大号分布环：三段圆弧 + 中心总数。 */
function BigRing({ healthy, degraded, unhealthy }: { healthy: number; degraded: number; unhealthy: number }) {
  const { t } = useTranslation()
  const total = healthy + degraded + unhealthy
  const segs =
    total === 0
      ? []
      : [
          { color: 'var(--ok)', pct: (healthy / total) * 100 },
          { color: 'var(--warn)', pct: (degraded / total) * 100 },
          { color: 'var(--crit)', pct: (unhealthy / total) * 100 },
        ]
  let offset = 25 // 从 12 点方向起画
  return (
    <svg
      width={RING}
      height={RING}
      viewBox="0 0 42 42"
      className="shrink-0"
      role="img"
      aria-label={t('dashboard.kpi.distributionAria')}
    >
      <circle cx="21" cy="21" r={R} fill="none" stroke="var(--muted)" strokeWidth={STROKE} />
      {segs.map((s, i) => {
        const dash = `${String(s.pct)} ${String(100 - s.pct)}`
        const el = (
          <circle
            key={i}
            cx="21"
            cy="21"
            r={R}
            fill="none"
            stroke={s.color}
            strokeWidth={STROKE}
            strokeDasharray={dash}
            strokeDashoffset={String(offset)}
            strokeLinecap="round"
          />
        )
        offset -= s.pct
        return el
      })}
      <text x="21" y="20" textAnchor="middle" fontSize="9" fontWeight="700" fill="var(--ink-1)">
        {total}
      </text>
      <text x="21" y="26" textAnchor="middle" fontSize="3.6" fill="var(--ink-4)">
        {t('dashboard.healthPanel.totalInstances')}
      </text>
    </svg>
  )
}

/** 分级计数单行：色点 + 名称 + 数量 + 占比。 */
function LevelRow({
  color,
  name,
  value,
  total,
  level,
}: {
  color: string
  name: string
  value: number
  total: number
  /** 对应的业务健康等级：点击时带 ?level= 收窄服务器列表 */
  level: 'healthy' | 'degraded' | 'unhealthy'
}) {
  const { t } = useTranslation()
  const pct = total === 0 ? 0 : Math.round((value / total) * 100)
  // 分级行可点：点「不健康 2」直接看那 2 台是谁，而不是先跳列表再自己筛。
  // 计数为 0 时仍保留链接（列表会是空的），但降低不透明度表示无内容。
  return (
    <Link
      to={`/servers?level=${level}`}
      className={cn(
        'flex items-center gap-2 rounded-md px-1 py-0.5 text-[12px] hover:bg-surface-2',
        value === 0 && 'opacity-60',
      )}
      aria-label={`${name} ${String(value)} ${t('dashboard.healthPanel.viewAll')}`}
    >
      <span className="size-2.5 shrink-0 rounded-[3px]" style={{ background: color }} aria-hidden />
      <span className="text-ink-2">{name}</span>
      <span className="ml-auto font-bold text-ink-1 tnum">{value}</span>
      <span className="w-9 shrink-0 text-right text-[11px] text-ink-4 tnum">{pct}%</span>
    </Link>
  )
}

/** 问题服务器单行：分数条 + 名称 + 等级点，整行可点进入健康详情。 */
function ServerRow({ item, worst }: { item: HealthItem; worst: number }) {
  const { t } = useTranslation()
  // 分数条宽度按「相对最差者」放大：集群整体健康时（全是 95+），
  // 按绝对值画会全满、看不出差异；相对刻度能保留区分度。
  const tone = toneOf(item.level)

  const levelLabel =
    item.level === 'unhealthy'
      ? t('dashboard.kpi.levelUnhealthy')
      : item.level === 'degraded'
        ? t('dashboard.kpi.levelDegraded')
        : t('dashboard.kpi.levelHealthy')

  const sampled = new Intl.DateTimeFormat('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(new Date(item.sampledAtMs))

  const row = (
    <Link
      to={`/servers?health=${encodeURIComponent(item.serverId)}&healthNamespaceId=${String(item.namespaceId)}`}
      className="group flex items-center gap-2 rounded-md px-1.5 py-1 hover:bg-surface-2"
      aria-label={`${item.serverId} ${String(item.score)}`}
    >
      <span className={cn('size-2 shrink-0 rounded-full', levelSolid(tone))} aria-hidden />
      <span className="min-w-0 flex-1 truncate text-[11.5px] text-ink-2 group-hover:text-ink-1">
        {item.serverId}
      </span>
      <span className="h-1 w-10 shrink-0 overflow-hidden rounded-full bg-muted">
        <span
          className={cn('block h-full rounded-full', levelSolid(tone))}
          style={{ width: `${String(Math.max(4, Math.min(100, (item.score / Math.max(1, worst)) * 100)))}%` }}
        />
      </span>
      <span className="w-7 shrink-0 text-right text-[11px] font-semibold text-ink-2 tnum">
        {item.score}
      </span>
      <ChevronRight className="size-3 shrink-0 text-ink-4 opacity-0 transition-opacity group-hover:opacity-100" />
    </Link>
  )

  // 悬浮详情：一行只有「名字 + 分数」，看不出为什么掉分。
  // 把等级、所属小区、扣分原因与采样时刻摊开，用户不必先跳走再回来判断。
  return (
    <HoverCard.Root openDelay={160} closeDelay={60}>
      <HoverCard.Trigger asChild>{row}</HoverCard.Trigger>
      <HoverCard.Portal>
        <HoverCard.Content
          side="right"
          align="start"
          sideOffset={8}
          collisionPadding={12}
          className="z-50 w-[15rem] rounded-xl border border-border bg-card p-3 shadow-pop data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95"
        >
          <div className="flex items-center gap-1.5">
            <span className={cn('size-2 shrink-0 rounded-full', levelSolid(tone))} aria-hidden />
            <span className="truncate text-[12.5px] font-semibold text-ink-1">{item.serverId}</span>
            <span className="ml-auto text-[12px] font-bold text-ink-1 tnum">{item.score}</span>
          </div>
          <dl className="mt-2 grid gap-1 border-t border-border pt-2 text-[11px]">
            <div className="flex items-baseline justify-between gap-2">
              <dt className="text-ink-4">{t('dashboard.healthPanel.tipLevel')}</dt>
              <dd className="font-medium text-ink-2">{levelLabel}</dd>
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <dt className="text-ink-4">{t('dashboard.healthPanel.tipZone')}</dt>
              <dd className="truncate font-medium text-ink-2">{item.zoneName ?? t('dashboard.healthPanel.tipUnassigned')}</dd>
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <dt className="text-ink-4">{t('dashboard.healthPanel.tipSchedulable')}</dt>
              <dd className="font-medium text-ink-2">
                {item.schedulable ? t('dashboard.healthPanel.tipYes') : t('dashboard.healthPanel.tipNo')}
              </dd>
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <dt className="text-ink-4">{t('dashboard.healthPanel.tipSampledAt')}</dt>
              <dd className="font-medium text-ink-2 tnum">{sampled}</dd>
            </div>
          </dl>
          {item.reasons.length > 0 && (
            <div className="mt-2 border-t border-border pt-2">
              <div className="text-[11px] text-ink-4">{t('dashboard.healthPanel.tipReasons')}</div>
              <ul className="mt-1 grid gap-0.5">
                {item.reasons.slice(0, 4).map((r) => (
                  <li className="truncate text-[11px] text-ink-2" key={r} title={r}>
                    · {r}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <p className="mt-2 text-[10.5px] text-ink-4">{t('dashboard.healthPanel.tipClick')}</p>
        </HoverCard.Content>
      </HoverCard.Portal>
    </HoverCard.Root>
  )
}

export default function HealthPanel({
  healthy,
  degraded,
  unhealthy,
}: {
  healthy: number
  degraded: number
  unhealthy: number
}) {
  const { t } = useTranslation()
  const total = healthy + degraded + unhealthy

  // 拉齐当前观测范围的全部健康数据后按分数升序取最差若干台；
  // 与 KPI 趋势共用同一查询缓存，不额外放大请求量。
  const scopeQuery = useObservationScopeQuery()
  const query = useQuery({
    queryKey: ['dashboard', 'kpi-health-all', scopeQuery],
    queryFn: () => fetchAllHealthList(scopeQuery),
    staleTime: 30_000,
  })

  const worst = useMemo(() => {
    const items = query.data ?? []
    return [...items].sort((a, b) => a.score - b.score).slice(0, MAX_ROWS)
  }, [query.data])

  const worstScore = worst.length > 0 ? worst[0]?.score ?? 1 : 1

  return (
    <section className="grid gap-3 rounded-xl border border-border bg-card p-3.5 shadow-card">
      <div className="flex items-center gap-2">
        <span className="grid size-5 shrink-0 place-items-center rounded-md bg-brand-50 text-brand" aria-hidden>
          <Activity className="size-4" />
        </span>
        <span className="truncate text-[12px] font-medium text-ink-3">
          {t('dashboard.healthPanel.title')}
        </span>
      </div>

      {/* 环 + 分级计数并排：左侧给形状，右侧给精确数字 */}
      <div className="flex items-center gap-4">
        <BigRing healthy={healthy} degraded={degraded} unhealthy={unhealthy} />
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <LevelRow color="var(--ok)" name={t('dashboard.kpi.levelHealthy')} value={healthy} total={total} level="healthy" />
          <LevelRow color="var(--warn)" name={t('dashboard.kpi.levelDegraded')} value={degraded} total={total} level="degraded" />
          <LevelRow color="var(--crit)" name={t('dashboard.kpi.levelUnhealthy')} value={unhealthy} total={total} level="unhealthy" />
        </div>
      </div>

      {/* 问题服务器 Top N：常显示 5 条，超出滚动 */}
      <div className="grid gap-1 border-t border-border pt-2">
        <div className="flex items-center justify-between px-1.5">
          <span className="text-[11px] font-medium text-ink-3">
            {t('dashboard.healthPanel.worstTitle')}
          </span>
          <Link
            to="/servers"
            className="text-[11px] text-brand-600 hover:underline"
          >
            {t('dashboard.healthPanel.viewAll')}
          </Link>
        </div>
        {query.isPending ? (
          <p className="px-1.5 py-2 text-[11px] text-ink-4">{t('dashboard.healthPanel.loading')}</p>
        ) : query.isError ? (
          <p className="px-1.5 py-2 text-[11px] text-crit">{t('dashboard.healthPanel.loadFailed')}</p>
        ) : worst.length === 0 ? (
          <p className="px-1.5 py-2 text-[11px] text-ink-4">{t('dashboard.healthPanel.empty')}</p>
        ) : (
          // 固定高度（5 行）+ 内部滚动：面板高度恒定，右侧小卡网格不被拖高
          <div
            className="grid gap-0.5 overflow-y-auto"
            style={{ maxHeight: `${String(VISIBLE_ROWS * 26)}px` }}
          >
            {worst.map((item) => (
              <ServerRow key={`${String(item.namespaceId)}:${item.serverId}`} item={item} worst={worstScore} />
            ))}
          </div>
        )}
      </div>
    </section>
  )
}
