// 告警概览卡（对齐 B 版）：图标标题 + 未处理数 + 危急/警告/提示计数药丸 + 最新告警列表
// （左侧等级图标框 + 服务器名 + 摘要）。下钻到 /alert-events。数据源 alert-events 列表。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { CircleAlert, Info, TriangleAlert } from 'lucide-react'

import { Badge, CardActionLink, CardGridSkeleton, SectionHeader, cn } from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { AlertEventItem } from '@beacon/contracts'

import { fetchAlertEvents } from '../../api/observability'
import { fetchPagedItemsByEnvScope, useEnvNamespaceCodes, useEnvScopePending } from '../../features/env/use-env-scope'
import { alertSubtitle } from '../../features/observability/alert-transition'

// 告警等级 → 图标框样式 + 图标。
const SEV_META: Record<
  string,
  { box: string; icon: typeof CircleAlert }
> = {
  critical: { box: 'bg-crit-bg text-crit', icon: CircleAlert },
  warning: { box: 'bg-warn-bg text-warn', icon: TriangleAlert },
  info: { box: 'bg-brand-50 text-brand', icon: Info },
}

function sevMeta(level: string) {
  return SEV_META[level] ?? SEV_META.info
}

export default function AlertOverview() {
  const { t } = useTranslation()
  // FR-178：告警概览按每个 env 的命名空间受限请求。
  const envCodes = useEnvNamespaceCodes()
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const query = useQuery({
    queryKey: ['dashboard', 'alerts', envCodes],
    queryFn: () =>
      fetchPagedItemsByEnvScope(
        envCodes,
        (namespace, pageRequest) => fetchAlertEvents({ page: 1, size: pageRequest?.pageSize ?? 100, namespace }),
        { page: 1, pageSize: 100, compare: (left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt) },
      ),
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })
  const items = useMemo(() => query.data?.items ?? [], [query.data])

  const openItems = items.filter((i) => i.status === 'open')
  const criticalOpen = openItems.filter((i) => i.level === 'critical').length
  const warningOpen = openItems.filter((i) => i.level === 'warning').length
  const infoOpen = openItems.filter((i) => i.level !== 'critical' && i.level !== 'warning').length
  // 只列 4 条（配下方限高自区滚），一屏放得下更多区段
  const latest: AlertEventItem[] = openItems.slice(0, 4)

  /**
   * 按告警类型统计未处理数量。
   *
   * 为什么补这张分布图：等级药丸只回答「有几条危急」，回答不了「哪一类问题在反复发生」——
   * 而后者才决定该去修健康探测、还是去修发布链路。类型是有限枚举（3 种），
   * 固定按契约顺序列出、含 0 值，避免「今天没有某类」被读成「这类不存在」。
   */
  const typeDist = useMemo(() => {
    const order: AlertEventItem['type'][] = ['health-transition', 'publish-fail', 'backend-unreachable']
    return order.map((type) => ({
      type,
      count: openItems.filter((i) => i.type === type).length,
    }))
  }, [openItems])
  const typeMax = Math.max(1, ...typeDist.map((d) => d.count))

  // 等级计数药丸（仅在计数 > 0 时出现）
  const sevBadges = (
    <>
      {criticalOpen > 0 && <Badge variant="crit">{t('dashboard.alerts.critical')} {criticalOpen}</Badge>}
      {warningOpen > 0 && <Badge variant="warn">{t('dashboard.alerts.warning')} {warningOpen}</Badge>}
      {infoOpen > 0 && <Badge variant="brand">{t('dashboard.alerts.info')} {infoOpen}</Badge>}
    </>
  )

  // 下钻链接：href 与文案不变
  const viewAllLink = (
    <CardActionLink to="/alert-events">{t('dashboard.alerts.viewAll')}</CardActionLink>
  )

  // 标题行：复用 @beacon/ui SectionHeader；「查看告警事件」在此，列表内不再重复
  const header = (
    <SectionHeader
      icon={<TriangleAlert className="size-4" />}
      title={t('dashboard.alerts.title')}
      count={`${t('dashboard.alerts.open')} ${String(openItems.length)}`}
      actions={
        <>
          {sevBadges}
          {viewAllLink}
        </>
      }
    />
  )

  return (
    <section className="grid grid-cols-1 grid-rows-[auto_1fr] gap-3 rounded-xl border border-border bg-card p-3.5 shadow-card">
      {header}
      <PageAsyncSection
        isLoading={query.isPending}
        isError={query.isError}
        error={query.error}
        skeleton={<CardGridSkeleton count={2} />}
      >
        {openItems.length === 0 ? (
          <p className="text-sm text-ink-3">{t('dashboard.alerts.empty')}</p>
        ) : (
          <div className="grid min-w-0 gap-2">
            {/* 类型分布条：哪一类告警在反复发生，比单纯的总数更有指向性 */}
            <div className="grid gap-1">
              {typeDist.map((d) => (
                // 整行可点：点「哪一类」即带着该类型收窄告警列表。
                // 0 值行也保留链接（列表会是空的），但降低不透明度表示无内容可看。
                <Link
                  to={`/alert-events?type=${encodeURIComponent(d.type)}`}
                  className={cn(
                    'flex items-center gap-2 rounded-md px-1 py-0.5 hover:bg-surface-2',
                    d.count === 0 && 'opacity-60',
                  )}
                  key={d.type}
                >
                  <span className="w-[7.5rem] shrink-0 truncate text-[11px] text-ink-3">
                    {t(`observability.alertEvents.type.${d.type}`)}
                  </span>
                  <span className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
                    <span
                      className={cn(
                        'block h-full rounded-full',
                        d.count === 0 ? 'bg-off' : 'bg-brand',
                      )}
                      style={{
                        // 至少留 2% 可见宽度：0 与「有但极少」在视觉上要能区分
                        width: `${String(d.count === 0 ? 0 : Math.max(2, (d.count / typeMax) * 100))}%`,
                      }}
                    />
                  </span>
                  <span className="w-6 shrink-0 text-right text-[11px] font-semibold text-ink-2 tnum">
                    {d.count}
                  </span>
                </Link>
              ))}
            </div>
            <ul className="flex max-h-[9.5rem] min-w-0 flex-col overflow-y-auto">
              {latest.map((item) => {
                const meta = sevMeta(item.level)
                const Icon = meta.icon
                return (
                  <li key={item.id} className="border-b border-border last:border-b-0">
                    {/* 行内容包进 Link：点某条告警直达该服，并带上告警 id 便于定位 */}
                    <Link
                      to={`/alert-events?serverId=${encodeURIComponent(item.serverId)}`}
                      className="flex min-w-0 items-center gap-3 rounded-md py-2 hover:bg-surface-2"
                    >
                    <span className={cn('grid size-[26px] shrink-0 place-items-center rounded-lg', meta.box)}>
                      <Icon className="size-[15px]" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-[12.5px] text-ink-2">
                        <span className="font-semibold text-brand-600">{item.serverId}</span> ·{' '}
                        {alertSubtitle(item, t)}
                      </div>
                    </div>
                    </Link>
                  </li>
                )
              })}
            </ul>
          </div>
        )}
      </PageAsyncSection>
    </section>
  )
}
