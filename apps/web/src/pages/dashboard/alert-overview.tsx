// 告警概览卡（对齐 B 版）：图标标题 + 未处理数 + 危急/警告/提示计数药丸 + 最新告警列表
// （左侧等级图标框 + 服务器名 + 摘要）。下钻到 /alert-events。数据源 alert-events 列表。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { HoverCard } from 'radix-ui'
import { CircleAlert, Info, TriangleAlert } from 'lucide-react'

import { Badge, CardActionLink, CardGridSkeleton, SectionHeader, cn } from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { AlertEventItem } from '@beacon/contracts'

import { fetchAllAlertEvents } from '../../api/observability'
import DistBars from './dist-bars'
import { useObservationScopeQuery } from '../../features/env/use-env-scope'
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
  // 观测范围由服务端解析：总数与类型分布都基于筛选命中的全部 open 告警，
  // 不再用首页样本或页内过滤冒充全量。
  const scopeQuery = useObservationScopeQuery()
  const query = useQuery({
    queryKey: ['dashboard', 'alerts', scopeQuery],
    queryFn: () => fetchAllAlertEvents({ ...scopeQuery, status: 'open' }),
  })
  const openItems = useMemo(
    () => [...(query.data ?? [])].sort((left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt)),
    [query.data],
  )
  // 等级统计以「生效等级」为准：人工升降级（severityOverride）后与告警事件页口径一致。
  const effectiveLevel = (i: AlertEventItem) => i.severityOverride ?? i.level
  const criticalOpen = openItems.filter((i) => effectiveLevel(i) === 'critical').length
  const warningOpen = openItems.filter((i) => effectiveLevel(i) === 'warning').length
  const infoOpen = openItems.filter((i) => effectiveLevel(i) !== 'critical' && effectiveLevel(i) !== 'warning').length
  // 只列 4 条（配下方限高自区滚），一屏放得下更多区段
  const latest: AlertEventItem[] = openItems.slice(0, 4)

  /**
   * 按告警类型统计未处理数量。
   *
   * 为什么补这张分布图：等级药丸只回答「有几条危急」，回答不了「哪一类问题在反复发生」——
   * 而后者才决定该去修健康探测、还是去修发布链路。类型是有限枚举（4 种），
   * 固定按契约顺序列出、含 0 值，避免「今天没有某类」被读成「这类不存在」。
   */
  const typeDist = useMemo(() => {
    const order: AlertEventItem['type'][] = ['health-transition', 'identity-conflict', 'publish-fail', 'backend-unreachable']
    return order.map((type) => ({
      type,
      count: openItems.filter((i) => i.type === type).length,
    }))
  }, [openItems])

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
            {/* 类型分布条：哪一类告警在反复发生，比单纯的总数更有指向性。
                用 DistBars 而非手写条列——它自带悬停 tooltip（绝对数 + 占比），
                条长只表示相对大小，读者无从判断占比。 */}
            <DistBars
              items={typeDist.map((d) => ({
                key: d.type,
                label: t(`observability.alertEvents.type.${d.type}`),
                count: d.count,
                barClass: 'bg-brand',
                hint: t(`observability.alertEvents.type.${d.type}`),
              }))}
              emptyText={t('dashboard.alerts.empty')}
            />
            <ul className="flex max-h-[9.5rem] min-w-0 flex-col overflow-y-auto">
              {latest.map((item) => {
                const meta = sevMeta(item.severityOverride ?? item.level)
                const Icon = meta.icon
                // 行既可点（带 serverId 下钻）又可悬浮看详情。
                // Radix 的 Trigger asChild 要合并到**直接** DOM 子元素上，
                // 故这里必须先渲染出 <Link>，而不是把 Link 放在组件外边包一层。
                const row = (
                  <Link
                    to={item.serverId === '' ? '/alert-events?status=open' : `/alert-events?serverId=${encodeURIComponent(item.serverId)}&namespace=${encodeURIComponent(item.namespace)}&status=open`}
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
                )
                return (
                  <li key={item.id} className="border-b border-border last:border-b-0">
                    <HoverCard.Root openDelay={160} closeDelay={60}>
                      <HoverCard.Trigger asChild>{row}</HoverCard.Trigger>
                      <HoverCard.Portal>
                        <HoverCard.Content
                          side="right"
                          align="start"
                          sideOffset={8}
                          collisionPadding={12}
                          className="z-50 w-[17rem] rounded-xl border border-border bg-card p-3 shadow-pop data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95"
                        >
                          <div className="flex items-center gap-1.5">
                            <span className={cn('size-2 shrink-0 rounded-full', meta.box)} aria-hidden />
                            <span className="truncate text-[12.5px] font-semibold text-ink-1">{item.serverId}</span>
                            <span className="ml-auto text-[11px] text-ink-3">{t(`observability.alertEvents.level.${item.level}`)}</span>
                          </div>
                          <p className="mt-1.5 text-[11.5px] leading-relaxed text-ink-2">{alertSubtitle(item, t)}</p>
                          {item.message !== '' && (
                            <p className="mt-1 line-clamp-3 text-[11px] leading-relaxed text-ink-4" title={item.message}>
                              {item.message}
                            </p>
                          )}
                          <dl className="mt-2 grid gap-1 border-t border-border pt-2 text-[11px]">
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.alerts.tipType')}</dt>
                              <dd className="font-medium text-ink-2">{t(`observability.alertEvents.type.${item.type}`)}</dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.alerts.tipTime')}</dt>
                              <dd className="font-medium text-ink-2 tnum">
                                {new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' }).format(new Date(item.createdAt))}
                              </dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.alerts.tipStatus')}</dt>
                              <dd className="font-medium text-ink-2">{t(`observability.alertEvents.status.${item.status}`)}</dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.alerts.tipNamespace')}</dt>
                              <dd className="truncate font-medium text-ink-2">{item.namespace}</dd>
                            </div>
                          </dl>
                          <p className="mt-2 text-[10.5px] text-ink-4">{t('dashboard.alerts.tipClick')}</p>
                        </HoverCard.Content>
                      </HoverCard.Portal>
                    </HoverCard.Root>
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
