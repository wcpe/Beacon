// 页眉通知中心（PR-C 改版）：双 Tab 迷你中心——
// 「通知」Tab 来自通知中心 API（审批闭环事件，未读优先，行点击已读 + 深链）；
// 「告警」Tab 保留原 alert-events 未处理告警预览与行内一键已读 / 一键处理。
// 角标 = 未读通知数 + open 告警数合计（>99 显 99+）；未读数走 SSE 优先 + 20s 轮询回退。
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { Bell, Check, CheckCheck, CircleAlert, Info, TriangleAlert } from 'lucide-react'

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
  const { metrics } = useGlobalOpsMetrics()
  const openAlertCount = metrics.openAlerts
  const { count: unreadNotificationCount } = useUnreadNotificationCount()
  const [open, setOpen] = useState(false)
  const [busyId, setBusyId] = useState<number | null>(null)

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

  const openNotification = (item: NotificationItem) => {
    if (isUnread(item)) {
      readMutation.mutate(item.id)
    }
    setOpen(false)
    const target = notificationDeepLink(item)
    if (target !== null) {
      void navigate(target)
    }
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
                  return (
                    <button
                      key={item.id}
                      type="button"
                      className="flex w-full cursor-pointer items-start gap-2 border-b border-border/60 px-3 py-2 text-left last:border-b-0 hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                      data-slot="notification-row"
                      data-unread={unread ? 'true' : 'false'}
                      onClick={() => {
                        openNotification(item)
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
                    </button>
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
