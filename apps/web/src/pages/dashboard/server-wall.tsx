// 服务器状态墙（对齐 B 版）：从 /admin/v2/health 列表取逐服健康——类型图标 + 归属标签 +
// 状态药丸（在线/降级/危急/离线）+ 行内健康分 mini-bar。只看不改，下钻到 /servers。
// 数据源 metrics/health（真实字段：serverId / kind / zoneName / score / level）。

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { HoverCard } from 'radix-ui'
import { Network, Server } from 'lucide-react'

import {
  Badge,
  CardActionLink,
  SectionHeader,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TableSkeleton,
  cn,
  levelSolid,
  type HealthLevel,
} from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { HealthItem } from '@beacon/contracts'

import { fetchHealthList } from '../../api/metrics'
import DistBars from './dist-bars'
import { fetchPagedItemsByEnvScope, useEnvNamespaceScope, useEnvScopePending } from '../../features/env/use-env-scope'

// 展示上限：状态墙只列前若干台，全量在 /servers。
// 多命名空间分别受限请求后合并，保证不依赖客户端后过滤。
const WALL_LIMIT = 12

// 健康等级（mock 的 healthy/degraded/unhealthy）→ 设计语言等级 + 药丸变体 + 文案键。
// 分数条宽度（px）。表头刻度与行内条共用，保证上下对齐。
const SCORE_BAR_W = '3.5rem'

const LEVEL_META: Record<
  HealthItem['level'],
  { level: HealthLevel; variant: 'ok' | 'warn' | 'crit'; labelKey: string }
> = {
  healthy: { level: 'ok', variant: 'ok', labelKey: 'dashboard.wall.online' },
  degraded: { level: 'warn', variant: 'warn', labelKey: 'dashboard.wall.degraded' },
  unhealthy: { level: 'danger', variant: 'crit', labelKey: 'dashboard.wall.critical' },
}

export default function ServerWall() {
  const { t } = useTranslation()
  // FR-178：状态墙跟随顶栏 env
  const envScope = useEnvNamespaceScope()
  // 观测范围仍在解析（env 选项未就绪）时显示骨架，不把「范围待解析」误报成空态。
  const envPending = useEnvScopePending()
  const query = useQuery({
    queryKey: ['dashboard', 'health-list', envScope],
    queryFn: () =>
      fetchPagedItemsByEnvScope(
        envScope,
        (namespaceId, pageRequest) => fetchHealthList({ namespaceId, pageSize: pageRequest?.pageSize ?? WALL_LIMIT }),
        {
          page: 1,
          pageSize: WALL_LIMIT,
          compare: (left, right) =>
            left.namespaceId - right.namespaceId || left.serverId.localeCompare(right.serverId),
        },
      ),
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态（骨架由此承接）
    enabled: !envPending,
  })
  const items = useMemo(() => (query.data?.items ?? []).slice(0, WALL_LIMIT), [query.data])
  // 可调度台数用于表头提示。
  //
  // 用 schedulable 而不是 online：HealthItem 契约里没有 online 字段
  // （只有 serverId/kind/zoneName/score/level/schedulable/reasons/sampledAtMs），
  // 而「几台可调度」正是这张墙要回答的问题，也与状态列的分级口径一致。
  const schedulableCount = useMemo(() => items.filter((i) => i.schedulable).length, [items])
  // 按健康等级聚合：整体几台健康/降级/危急，逐行数字看不出来
  const levelDist = useMemo(() => {
    // 按**业务等级**遍历（healthy/degraded/unhealthy），不是视觉色阶：
    // LEVEL_META 只登记这三种，按 ok/warn/danger/muted 遍历会让第四个值
    // 匹配不到元数据、退回默认标签，于是出现两行「在线」。
    const order: HealthItem['level'][] = ['healthy', 'degraded', 'unhealthy']
    return order.map((lv) => ({
      level: LEVEL_META[lv].level,
      labelKey: LEVEL_META[lv].labelKey,
      count: items.filter((i) => i.level === lv).length,
    }))
  }, [items])

  // 列表主体
  const body = (
    <PageAsyncSection
      isLoading={query.isPending}
      isError={query.isError}
      error={query.error}
      skeleton={<TableSkeleton columns={4} rows={6} />}
    >
      {items.length === 0 ? (
        <p className="text-sm text-ink-3">{t('dashboard.wall.empty')}</p>
      ) : (
        <>
        {/* 等级分布图：表格本身只逐行给分数，看不出「整体几台健康、几台危急」。
            这里按等级聚合，配合 DistBars 的悬停 tooltip（绝对数 + 占比）。 */}
        <DistBars
          items={levelDist.map((d) => ({
            key: d.level,
            label: t(d.labelKey),
            count: d.count,
            barClass: levelSolid(d.level),
            hint: t(d.labelKey),
          }))}
          emptyText={t('dashboard.wall.empty')}
        />
        <Table className="tnum">
          <TableHeader>
            <TableRow>
              <TableHead className="h-7">
                <span className="flex items-baseline gap-2">
                  {t('dashboard.wall.server')}
                  {/* 计数进表头：表头原本只有四个短列名，右侧大片留白；
                      把「共几台 / 在线几台」放进最后一列的位置感更自然，
                      也让「服务器」这个最宽的列不再空荡。 */}
                  <span className="text-[11px] font-normal text-ink-4">
                    {t('dashboard.wall.headCount', { total: items.length })}
                  </span>
                </span>
              </TableHead>
              <TableHead className="h-7">{t('dashboard.wall.zone')}</TableHead>
              <TableHead className="h-7">
                <span className="flex items-baseline gap-2">
                  {t('dashboard.wall.status')}
                  <span className="text-[11px] font-normal text-ink-4">
                    {t('dashboard.wall.headSchedulable', { schedulable: schedulableCount, total: items.length })}
                  </span>
                </span>
              </TableHead>
              {/*
                健康分表头带刻度轴（横轴 0–100）。
                行的分数条只有长度、没有参照，看不出「97 算好还是差」。

                刻度与标签**同一行**：先前做成「标签在上、刻度在下」两行，
                表头被撑到 36px，比数据行还显重。压回单行后与其余列表头等高，
                刻度仍与条严格同起点（实测偏移 0）。
              */}
              <TableHead className="h-7">
                <span className="flex items-center gap-2">
                  <span>{t('dashboard.wall.score')}</span>
                  <span
                    className="flex justify-between text-[9px] leading-none font-normal text-ink-4"
                    style={{ width: SCORE_BAR_W }}
                    aria-hidden
                  >
                    <span>0</span>
                    <span>50</span>
                    <span>100</span>
                  </span>
                </span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item) => {
              const meta = LEVEL_META[item.level]
              const isProxy = item.kind === 'proxy'
              return (
                <TableRow key={item.serverId}>
                  <TableCell>
                    {/* 服务器名即下钻入口：整行套 Link 会破坏表格语义（tr 内嵌 a 不可访问），
                        故把链接放在最左的名称上，键盘与右键新标签页都能正常工作。
                        带上 keyword 让 /servers 落位即按该服收窄。 */}
                    <HoverCard.Root openDelay={160} closeDelay={60}>
                      <HoverCard.Trigger asChild>
                        <Link
                          to={`/servers?keyword=${encodeURIComponent(item.serverId)}`}
                          className="group flex items-center gap-2 font-semibold text-ink-1 hover:text-brand-700"
                        >
                          <span
                            className={cn(
                              'grid size-5 place-items-center rounded-md',
                              isProxy ? 'bg-brand-100 text-brand-600' : 'bg-brand-50 text-brand',
                            )}
                            aria-hidden
                          >
                            {isProxy ? (
                              <Network className="size-3" />
                            ) : (
                              <Server className="size-3" />
                            )}
                          </span>
                          <span className="truncate group-hover:underline">{item.serverId}</span>
                        </Link>
                      </HoverCard.Trigger>
                      <HoverCard.Portal>
                        <HoverCard.Content
                          side="right"
                          align="start"
                          sideOffset={8}
                          collisionPadding={12}
                          className="z-50 w-[16rem] rounded-xl border border-border bg-card p-3 shadow-pop data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95"
                        >
                          <div className="flex items-center gap-1.5">
                            <span className={cn('size-2 shrink-0 rounded-full', levelSolid(meta.level))} aria-hidden />
                            <span className="truncate text-[12.5px] font-semibold text-ink-1">{item.serverId}</span>
                            <span className="ml-auto text-[12px] font-bold text-ink-1 tnum">{item.score}</span>
                          </div>
                          <dl className="mt-2 grid gap-1 border-t border-border pt-2 text-[11px]">
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.wall.tipStatus')}</dt>
                              <dd className="font-medium text-ink-2">{t(meta.labelKey)}</dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.wall.tipKind')}</dt>
                              <dd className="font-medium text-ink-2">
                                {isProxy ? t('dashboard.wall.tipProxy') : t('dashboard.wall.tipBackend')}
                              </dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.wall.zone')}</dt>
                              <dd className="truncate font-medium text-ink-2">
                                {item.zoneName ?? t('dashboard.wall.unassigned')}
                              </dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.wall.tipSchedulable')}</dt>
                              <dd className="font-medium text-ink-2">
                                {item.schedulable ? t('dashboard.wall.tipYes') : t('dashboard.wall.tipNo')}
                              </dd>
                            </div>
                            <div className="flex items-baseline justify-between gap-2">
                              <dt className="text-ink-4">{t('dashboard.wall.tipSampledAt')}</dt>
                              <dd className="font-medium text-ink-2 tnum">
                                {new Intl.DateTimeFormat('zh-CN', {
                                  hour: '2-digit',
                                  minute: '2-digit',
                                  second: '2-digit',
                                }).format(new Date(item.sampledAtMs))}
                              </dd>
                            </div>
                          </dl>
                          {item.reasons.length > 0 && (
                            <div className="mt-2 border-t border-border pt-2">
                              <div className="text-[11px] text-ink-4">{t('dashboard.wall.tipReasons')}</div>
                              <ul className="mt-1 grid gap-0.5">
                                {item.reasons.slice(0, 4).map((r) => (
                                  <li className="truncate text-[11px] text-ink-2" key={r} title={r}>
                                    · {r}
                                  </li>
                                ))}
                              </ul>
                            </div>
                          )}
                          <p className="mt-2 text-[10.5px] text-ink-4">{t('dashboard.wall.tipClick')}</p>
                        </HoverCard.Content>
                      </HoverCard.Portal>
                    </HoverCard.Root>
                  </TableCell>
                  <TableCell>
                    {item.zoneName ? (
                      <span className="rounded-md border border-border-strong bg-surface-2 px-1.5 py-0.5 text-[11px] text-ink-3">
                        {item.zoneName}
                      </span>
                    ) : (
                      <Badge variant="off">{t('dashboard.wall.unassigned')}</Badge>
                    )}
                  </TableCell>
                  <TableCell>
                    {/* title 作原生悬浮提示：给出采样时刻，避免「这个状态是刚采的还是旧的」无从判断 */}
                    <Badge
                      variant={meta.variant}
                      className="gap-1.5"
                      title={t('dashboard.wall.sampledAt', {
                        time: new Intl.DateTimeFormat('zh-CN', {
                          hour: '2-digit',
                          minute: '2-digit',
                          second: '2-digit',
                        }).format(new Date(item.sampledAtMs)),
                      })}
                    >
                      <span className="size-1.5 rounded-full bg-current" />
                      {t(meta.labelKey)}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <span className="h-1.5 overflow-hidden rounded-full bg-muted" style={{ width: SCORE_BAR_W }}>
                        <span
                          className={cn('block h-full rounded-full', levelSolid(meta.level))}
                          style={{ width: `${String(Math.max(0, Math.min(100, item.score)))}%` }}
                        />
                      </span>
                      <span className="w-9 text-right text-ink-2">{item.score}</span>
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
        </>
      )}
    </PageAsyncSection>
  )

  // 下钻链接：href 与文案不变
  const viewAllLink = (
    <CardActionLink to="/servers">{t('dashboard.wall.viewAll')}</CardActionLink>
  )

  // 标题行：复用 @beacon/ui SectionHeader（FR-107 已抽出的统一区段头），下钻链接进 actions 槽
  const header = (
    <SectionHeader icon={<Server className="size-4" />} title={t('dashboard.wall.title')} actions={viewAllLink} />
  )

  return (
    <section className="grid gap-3 rounded-xl border border-border bg-card p-3.5 shadow-card">
      {header}
      {/* 列表区固定高度自区滚，12 行不再撑高整页 */}
      <div className="max-h-[11rem] overflow-y-auto">{body}</div>
    </section>
  )
}
