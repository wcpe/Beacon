// 页眉通知中心（PR-C 改版）：双 Tab 迷你中心——
// 「通知」Tab 来自通知中心 API（审批闭环事件，未读优先）：行点击就地展开/收起（未读同时标记已读，
// 不再跳走），跳转只走行尾直达图标按钮或展开区内「前往审批」按钮（跳转时关闭菜单）；
// 「告警」Tab 保留原 alert-events 未处理告警预览与行内一键已读 / 一键处理。
// 角标 = 未读通知数 + open 告警数合计（>99 显 99+）；未读数走 SSE 优先 + 20s 轮询回退。
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowUpRight, Bell, Check, CheckCheck, ChevronDown, CircleAlert, Info, TriangleAlert } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'

import {
  Badge,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@beacon/ui'
import type { AlertEventItem, NotificationItem } from '@beacon/contracts'

import { markAllNotificationsRead, markNotificationRead, fetchNotifications } from '../api/notifications'
import { handleAlertEvent, fetchAlertEvents } from '../api/observability'
import { alertSubtitle } from '../features/observability/alert-transition'
import NotificationDetailPanel from '../features/notifications/notification-detail-panel'
import {
  formatNotificationTimeAgo,
  isUnread,
  notificationDeepLink,
  notificationIcon,
  notificationLevelIconClass,
  notificationTitle,
} from '../features/notifications/present'
import { PushMenuRow } from '../features/notifications/push-settings'
import { useUnreadNotificationCount } from '../features/notifications/use-unread-count'
import { notifyError, notifySuccess } from '../lib/notify'
import { heightExpandVariants, heightExpandVariantsReduced, reducedFade, springSnappy } from '../features/shared/motion-presets'
import { useGlobalOpsMetrics } from './use-global-ops-metrics'

const PREVIEW_LIMIT = 5
// 预览抓取量：未读优先是前端排序，抓一页（20 条）足以覆盖迷你中心的 5 条窗口
const PREVIEW_FETCH_SIZE = 20

function alertLevelIcon(level: AlertEventItem['level']) {
  if (level === 'critical') {
    return CircleAlert
  }
  if (level === 'warning') {
    return TriangleAlert
  }
  return Info
}

/** 未读优先 + 同组内按创建时间倒序（服务端列表恒按时间倒序，这里只做未读前置重排） */
function unreadFirst(items: NotificationItem[]): NotificationItem[] {
  return [...items].sort((left, right) => {
    const leftUnread = isUnread(left) ? 0 : 1
    const rightUnread = isUnread(right) ? 0 : 1
    if (leftUnread !== rightUnread) {
      return leftUnread - rightUnread
    }
    return Date.parse(right.createdAt) - Date.parse(left.createdAt)
  })
}

export default function NotificationsMenu() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const reduceMotion = useReducedMotion()
  const { metrics } = useGlobalOpsMetrics()
  const openAlertCount = metrics.openAlerts
  const { count: unreadNotificationCount } = useUnreadNotificationCount()
  const [open, setOpen] = useState(false)
  const [busyId, setBusyId] = useState<number | null>(null)
  // 每行独立的展开状态（行 id 集合）；菜单关闭再打开保留展开态（组件不卸载），不影响正确性
  const [expandedIds, setExpandedIds] = useState<ReadonlySet<number>>(new Set())

  // 通知列表：仅在菜单打开时拉取（角标由 unread-count 钩子常驻负责）
  const notificationsQuery = useQuery({
    queryKey: ['notifications', 'list', 'menu-preview'],
    queryFn: () => fetchNotifications({ page: 1, pageSize: PREVIEW_FETCH_SIZE }),
    enabled: open,
    staleTime: 10_000,
    retry: 1,
  })

  const notificationItems = useMemo(() => {
    const items = notificationsQuery.data?.items ?? []
    return unreadFirst(items).slice(0, PREVIEW_LIMIT)
  }, [notificationsQuery.data])

  // 告警预览：原 FR-195 行为完整保留（open 行截取 + 行内一键处理）
  const alertsQuery = useQuery({
    queryKey: ['shell', 'notifications', 'open-alerts'],
    queryFn: () => fetchAlertEvents({ page: 1, size: 20 }),
    enabled: open,
    staleTime: 15_000,
    retry: 1,
  })

  const openAlertItems = useMemo(() => {
    const items = alertsQuery.data?.items ?? []
    return items.filter((i) => i.status === 'open').slice(0, PREVIEW_LIMIT)
  }, [alertsQuery.data])

  // 角标合计：未读通知 + open 告警；两个数据源都失败（null）时不显示角标
  const badgeTotal = useMemo(() => {
    if (unreadNotificationCount === null && openAlertCount === null) {
      return null
    }
    return (unreadNotificationCount ?? 0) + (openAlertCount ?? 0)
  }, [unreadNotificationCount, openAlertCount])
  const badgeText =
    badgeTotal === null || badgeTotal <= 0 ? null : badgeTotal > 99 ? '99+' : String(badgeTotal)

  const invalidateNotifications = async () => {
    await queryClient.invalidateQueries({ queryKey: ['notifications'] })
  }

  const invalidateAlerts = async () => {
    await queryClient.invalidateQueries({ queryKey: ['shell', 'notifications'] })
    await queryClient.invalidateQueries({ queryKey: ['alert-events'] })
    // 角标 openAlerts 来自 shell metrics 聚合
    await queryClient.invalidateQueries({ queryKey: ['shell', 'metrics'] })
  }

  // 行点击：先标记已读（幂等，失败不阻断跳转），再按 refType 深链
  const readMutation = useMutation({
    mutationFn: (id: number) => markNotificationRead(id),
    onSuccess: async () => {
      await invalidateNotifications()
    },
  })

  const readAllMutation = useMutation({
    mutationFn: () => markAllNotificationsRead(),
    onSuccess: async (data) => {
      await invalidateNotifications()
      notifySuccess(
        data.affected > 0
          ? t('notifications.readAllDone', { count: data.affected })
          : t('notifications.readAllNoop'),
      )
    },
    onError: (error) => {
      notifyError(error instanceof Error ? error.message : String(error))
    },
  })

  // 行点击 = 就地展开/收起（未读行同时标记已读），菜单保持打开、绝不跳走
  const toggleNotification = (item: NotificationItem) => {
    if (isUnread(item)) {
      readMutation.mutate(item.id)
    }
    setExpandedIds((prev) => {
      const next = new Set(prev)
      if (next.has(item.id)) {
        next.delete(item.id)
      } else {
        next.add(item.id)
      }
      return next
    })
  }

  // 跳转（行尾直达图标按钮 / 展开区「前往审批」按钮共用）：先关菜单再深链
  const jumpToRef = (target: string) => {
    setOpen(false)
    void navigate(target)
  }

  const handleOneAlert = useMutation({
    mutationFn: ({ id, status }: { id: number; status: 'acknowledged' | 'resolved' }) =>
      handleAlertEvent(id, {
        status,
        // 页眉一键：resolved 用固定短备注，避免下拉内再开输入
        note: status === 'resolved' ? t('common.header.quickResolveNote') : undefined,
      }),
    onMutate: ({ id }) => {
      setBusyId(id)
    },
    onSuccess: async (_data, vars) => {
      await invalidateAlerts()
      notifySuccess(
        vars.status === 'resolved'
          ? t('observability.alertEvents.actions.resolve')
          : t('observability.alertEvents.actions.acknowledge'),
      )
    },
    onError: (error) => {
      notifyError(error instanceof Error ? error.message : String(error))
    },
    onSettled: () => {
      setBusyId(null)
    },
  })

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('common.header.notifications')}
          className="relative"
          data-slot="notifications-trigger"
        >
          <Bell className="size-4" />
          {badgeText !== null ? (
            <span
              className="absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-crit px-1 text-[10px] font-bold text-white"
              data-slot="notifications-badge"
            >
              {badgeText}
            </span>
          ) : null}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" sideOffset={6} className="w-[23rem] p-0" data-slot="notifications-menu">
        <Tabs defaultValue="notifications" className="gap-0">
          <div className="border-b border-border/60 px-3 pt-2">
            <TabsList variant="line" className="w-full">
              <TabsTrigger value="notifications" className="flex-1 gap-1.5" data-slot="notifications-tab">
                {t('notifications.tabs.notifications')}
                {unreadNotificationCount !== null && unreadNotificationCount > 0 ? (
                  <Badge variant="crit" className="tnum" data-slot="notifications-tab-count">
                    {unreadNotificationCount > 99 ? '99+' : unreadNotificationCount}
                  </Badge>
                ) : null}
              </TabsTrigger>
              <TabsTrigger value="alerts" className="flex-1 gap-1.5" data-slot="alerts-tab">
                {t('notifications.tabs.alerts')}
                {openAlertCount !== null && openAlertCount > 0 ? (
                  <Badge variant="warn" className="tnum" data-slot="alerts-tab-count">
                    {openAlertCount > 99 ? '99+' : openAlertCount}
                  </Badge>
                ) : null}
              </TabsTrigger>
            </TabsList>
          </div>

          {/* 通知 Tab：审批闭环事件，未读优先，行点击已读 + 深链 */}
          <TabsContent value="notifications" className="pt-0">
            {notificationsQuery.isError ? (
              <p className="px-3 py-4 text-sm text-crit">{t('notifications.loadError')}</p>
            ) : notificationsQuery.isLoading ? (
              <p className="px-3 py-4 text-sm text-ink-4">{t('notifications.loading')}</p>
            ) : notificationItems.length === 0 ? (
              <p className="px-3 py-4 text-sm text-ink-4" data-slot="notifications-empty">
                {t('notifications.empty')}
              </p>
            ) : (
              <div className="max-h-80 overflow-y-auto py-1">
                {notificationItems.map((item) => {
                  const Icon = notificationIcon(item.type)
                  const unread = isUnread(item)
                  const expanded = expandedIds.has(item.id)
                  const jumpTarget = notificationDeepLink(item)
                  const detailId = `notification-menu-detail-${String(item.id)}`
                  return (
                    <div key={item.id} className="border-b border-border/60 last:border-b-0">
                      <div className="flex items-start">
                        {/* 行头按钮：点击就地展开/收起（HTML 不允许按钮嵌套，跳转图标按钮是它的兄弟节点） */}
                        <button
                          type="button"
                          className="flex w-full min-w-0 cursor-pointer items-start gap-2 px-3 py-2 text-left hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                          data-slot="notification-row"
                          data-unread={unread ? 'true' : 'false'}
                          aria-expanded={expanded}
                          aria-controls={detailId}
                          onClick={() => {
                            toggleNotification(item)
                          }}
                        >
                          <Icon
                            className={`mt-0.5 size-3.5 shrink-0 ${notificationLevelIconClass(item.level)}`}
                            aria-hidden
                          />
                          <span className="min-w-0 flex-1">
                            <span className="flex items-center gap-1.5">
                              <span
                                className={`truncate text-[13px] ${unread ? 'font-semibold text-ink-1' : 'font-medium text-ink-2'}`}
                              >
                                {notificationTitle(item, t)}
                              </span>
                              {unread ? (
                                <span
                                  className="size-1.5 shrink-0 rounded-full bg-brand"
                                  data-slot="notification-unread-dot"
                                  aria-label={t('notifications.unreadMark')}
                                />
                              ) : null}
                            </span>
                            <span
                              className={`mt-0.5 line-clamp-2 block text-[11px] ${unread ? 'text-ink-2' : 'text-ink-3'}`}
                              title={item.summary}
                            >
                              {item.summary}
                            </span>
                            <span className="mt-0.5 block text-[10px] text-ink-4" title={item.createdAt}>
                              {formatNotificationTimeAgo(t, item.createdAt)}
                            </span>
                          </span>
                          <ChevronDown
                            className={`mt-1 size-3 shrink-0 text-ink-4 transition-transform duration-200 ${expanded ? 'rotate-0' : '-rotate-90'}`}
                            aria-hidden
                          />
                        </button>
                        {/* 行尾直达跳转图标按钮：一键深链（关菜单并跳转）不经过展开；stopPropagation 不触发展开/已读 */}
                        {jumpTarget !== null ? (
                          <button
                            type="button"
                            className="mt-1.5 mr-1.5 grid size-6 shrink-0 cursor-pointer place-items-center rounded-md text-ink-4 transition-colors hover:bg-accent hover:text-brand focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                            data-slot="notification-jump"
                            title={t('notifications.actions.goRef')}
                            aria-label={t('notifications.actions.goRef')}
                            onClick={(event) => {
                              event.stopPropagation()
                              jumpToRef(jumpTarget)
                            }}
                          >
                            <ArrowUpRight className="size-3" aria-hidden />
                          </button>
                        ) : null}
                      </div>
                      {/* 行内展开详情（紧凑变体）：与全量页同款弹簧高度动画，
                          AnimatePresence 托管 exit；reduced-motion 短淡入无高度动画。 */}
                      <AnimatePresence initial={false}>
                        {expanded ? (
                          <motion.div
                            variants={reduceMotion ? heightExpandVariantsReduced : heightExpandVariants}
                            initial="initial"
                            animate="animate"
                            exit="exit"
                            transition={reduceMotion ? reducedFade : springSnappy}
                          >
                            <div id={detailId}>
                              <NotificationDetailPanel item={item} compact onJump={jumpToRef} />
                            </div>
                          </motion.div>
                        ) : null}
                      </AnimatePresence>
                    </div>
                  )
                })}
              </div>
            )}
            <div className="flex items-center justify-between gap-1 border-t border-border/60 p-1.5">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 gap-1 px-2 text-[12px]"
                disabled={readAllMutation.isPending || (unreadNotificationCount ?? 0) === 0}
                data-slot="notifications-read-all"
                onClick={() => {
                  readAllMutation.mutate()
                }}
              >
                <CheckCheck className="size-3" />
                {t('notifications.actions.markAllRead')}
              </Button>
              <DropdownMenuItem asChild className="cursor-pointer justify-center text-brand">
                <Link to="/notifications" data-slot="notifications-view-all">
                  {t('notifications.actions.viewAll')}
                </Link>
              </DropdownMenuItem>
            </div>
          </TabsContent>

          {/* 告警 Tab：原 alert-events 预览与行内一键处理完整保留 */}
          <TabsContent value="alerts" className="pt-0">
            {alertsQuery.isError ? (
              <p className="px-3 py-4 text-sm text-crit">{t('common.header.notificationsError')}</p>
            ) : alertsQuery.isLoading ? (
              <p className="px-3 py-4 text-sm text-ink-4">{t('common.header.notificationsLoading')}</p>
            ) : openAlertItems.length === 0 ? (
              <p className="px-3 py-4 text-sm text-ink-4">{t('common.header.notificationsEmpty')}</p>
            ) : (
              <div className="max-h-80 overflow-y-auto py-1">
                {openAlertItems.map((item) => {
                  const Icon = alertLevelIcon(item.level)
                  const subtitle = alertSubtitle(item, t)
                  const busy = busyId === item.id
                  return (
                    <div
                      key={item.id}
                      className="flex items-start gap-2 border-b border-border/60 px-3 py-2 last:border-b-0"
                      data-slot="alert-row"
                    >
                      <Icon
                        className={
                          item.level === 'critical'
                            ? 'mt-0.5 size-3.5 shrink-0 text-crit'
                            : item.level === 'warning'
                              ? 'mt-0.5 size-3.5 shrink-0 text-warn'
                              : 'mt-0.5 size-3.5 shrink-0 text-brand'
                        }
                        aria-hidden
                      />
                      <Link
                        to="/alert-events"
                        className="min-w-0 flex-1 outline-none hover:opacity-90"
                        onClick={(e) => {
                          // 点正文进详情页；按钮区 stopPropagation
                          e.stopPropagation()
                        }}
                      >
                        <span className="block truncate text-[13px] font-medium text-ink-1">
                          {item.serverId || t(`observability.alertEvents.type.${item.type}`, { defaultValue: item.type })}
                        </span>
                        {/* 状态流转 i18n，不再直接甩英文 degraded → lost */}
                        <span className="mt-0.5 flex flex-wrap items-center gap-1 text-[11px] text-ink-3">
                          <Badge variant={item.level === 'critical' ? 'crit' : item.level === 'warning' ? 'warn' : 'off'} className="text-[10px]">
                            {t(`observability.alertEvents.level.${item.level}`)}
                          </Badge>
                          <span className="truncate" title={subtitle}>
                            {subtitle}
                          </span>
                        </span>
                      </Link>
                      <div
                        className="flex shrink-0 flex-col gap-1"
                        onClick={(e) => {
                          e.preventDefault()
                          e.stopPropagation()
                        }}
                        onKeyDown={(e) => {
                          e.stopPropagation()
                        }}
                      >
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 px-2 text-[11px]"
                          disabled={busy || handleOneAlert.isPending}
                          title={t('observability.alertEvents.actions.acknowledge')}
                          onClick={() => {
                            handleOneAlert.mutate({ id: item.id, status: 'acknowledged' })
                          }}
                        >
                          <Check className="size-3" />
                          {t('common.header.quickAck')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          className="h-7 gap-1 px-2 text-[11px]"
                          disabled={busy || handleOneAlert.isPending}
                          title={t('observability.alertEvents.actions.resolve')}
                          onClick={() => {
                            handleOneAlert.mutate({ id: item.id, status: 'resolved' })
                          }}
                        >
                          <CheckCheck className="size-3" />
                          {t('common.header.quickResolve')}
                        </Button>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
            <div className="border-t border-border/60 p-1.5">
              <DropdownMenuItem asChild className="cursor-pointer justify-center text-brand">
                <Link to="/alert-events">{t('common.header.viewAllAlerts')}</Link>
              </DropdownMenuItem>
            </div>
          </TabsContent>
        </Tabs>

        {/* 浏览器推送设置行（PR-D）：与告警/通知两个 Tab 都相关，放在整个菜单底部（Tab 之外） */}
        <PushMenuRow />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
