// 通知中心全量页（/notifications）：审批闭环事件的操作员收件箱。
// 不进侧边导航（铃铛是唯一入口）；状态/类型过滤 + 分页 + 全部已读。
// 行交互（PR-E 改版）：点击行就地展开/收起详情（未读行同时标记已读，不再跳走），
// 跳转只走两个显式入口——行尾直达图标按钮与展开区内「前往审批」按钮。
// 后端只存结构化快照，标题与类型文案按 type 在前端本地化渲染（见 features/notifications/present）。
import { useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { ArrowUpRight, Bell, CheckCheck, Inbox } from 'lucide-react'

import {
  Badge,
  Button,
  Collapsible,
  CollapsibleChevron,
  CollapsibleContent,
  CollapsibleTrigger,
  PageHeader,
  TableSkeleton,
} from '@beacon/ui'
import type { NotificationItem, NotificationReadFilter, NotificationType } from '@beacon/contracts'

import { fetchNotifications, markAllNotificationsRead, markNotificationRead } from '../api/notifications'
import FilterSelect from '../features/observability/filter-select'
import ListCard from '../features/shared/list-card'
import PageAsyncSection from '../features/shared/page-async-section'
import Pager from '../features/observability/pager'
import NotificationDetailPanel from '../features/notifications/notification-detail-panel'
import {
  formatNotificationTimeAgo,
  isUnread,
  notificationDeepLink,
  notificationIcon,
  notificationLevelBadgeVariant,
  notificationLevelIconClass,
  notificationTitle,
} from '../features/notifications/present'
import { notifyError, notifySuccess } from '../lib/notify'
import { retryQueryOnce } from '../lib/query-retry'

const PAGE_SIZE = 15

const NOTIFICATION_TYPES: readonly NotificationType[] = [
  'approval.requested',
  'approval.decided',
  'approval.finished',
  'approval.expired',
]

const READ_STATUSES: readonly Exclude<NotificationReadFilter, 'all'>[] = ['unread', 'read']

export default function NotificationsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const [status, setStatus] = useState<NotificationReadFilter>('all')
  const [type, setType] = useState<NotificationType | 'all'>('all')
  const [page, setPage] = useState(1)
  // 每行独立的展开状态（行 id 集合）；翻页/过滤切换后行重挂载，残留 id 无副作用
  const [expandedIds, setExpandedIds] = useState<ReadonlySet<number>>(new Set())

  const query = useQuery({
    queryKey: ['notifications', 'list', 'page', status, type, page],
    queryFn: () => fetchNotifications({ status, type, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
    retry: retryQueryOnce,
  })

  const rows = useMemo(() => query.data?.items ?? [], [query.data])
  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const invalidateNotifications = async () => {
    await queryClient.invalidateQueries({ queryKey: ['notifications'] })
  }

  // 标记已读只刷新通知数据，不触发导航。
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

  // 行点击 = 就地展开/收起（未读行同时标记已读）；跳转只发生在显式入口上，行点击绝不跳走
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

  // 行尾直达图标按钮 / 展开区内「前往审批」按钮：直接深链跳转
  const jumpToRef = (target: string) => {
    void navigate(target)
  }

  // 空态文案按过滤状态区分（未读过滤下没有行 ≠ 没有通知）
  const emptyText =
    status === 'unread'
      ? t('notifications.emptyUnread')
      : status === 'read'
        ? t('notifications.emptyRead')
        : t('notifications.empty')

  const toolbar = (
    <div className="grid gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="mr-1 flex items-center gap-2 text-[13px] font-semibold text-ink-1">
          <span className="grid size-[26px] place-items-center rounded-lg bg-brand-50 text-brand">
            <Inbox className="size-[15px]" />
          </span>
          {t('notifications.listTitle')}
        </span>
        {total > 0 && <span className="text-xs text-ink-3">{t('notifications.total', { total })}</span>}
        <div className="ml-auto">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="gap-1.5"
            disabled={readAllMutation.isPending}
            data-slot="notifications-page-read-all"
            onClick={() => {
              readAllMutation.mutate()
            }}
          >
            <CheckCheck className="size-3.5" />
            {t('notifications.actions.markAllRead')}
          </Button>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <FilterSelect
          label={t('notifications.filterStatus')}
          value={status}
          options={READ_STATUSES.map((value) => ({ value, label: t(`notifications.status.${value}`) }))}
          onChange={(value) => {
            setStatus(value as NotificationReadFilter)
            setPage(1)
          }}
        />
        <FilterSelect
          label={t('notifications.filterType')}
          value={type}
          options={NOTIFICATION_TYPES.map((value) => ({ value, label: t(`notifications.types.${value}`) }))}
          onChange={(value) => {
            setType(value as NotificationType | 'all')
            setPage(1)
          }}
        />
      </div>
    </div>
  )

  return (
    <section className="grid gap-4">
      <PageHeader
        icon={<Bell />}
        title={t('notifications.title')}
        description={t('notifications.pageDesc')}
      />
      <ListCard
        toolbar={toolbar}
        footer={
          total > PAGE_SIZE ? (
            <Pager
              page={page}
              pageCount={pageCount}
              total={total}
              onPageChange={(next) => {
                setPage(next)
              }}
            />
          ) : undefined
        }
      >
        <PageAsyncSection
          isLoading={query.isPending}
          isError={query.isError}
          error={query.error}
          skeleton={<TableSkeleton columns={4} rows={8} />}
        >
          {rows.length === 0 ? (
            <p className="py-10 text-center text-sm text-ink-4" data-slot="notifications-page-empty">
              {emptyText}
            </p>
          ) : (
            <div className="grid divide-y divide-border/60" data-slot="notifications-page-list">
              {rows.map((item) => {
                const Icon = notificationIcon(item.type)
                const unread = isUnread(item)
                const expanded = expandedIds.has(item.id)
                const jumpTarget = notificationDeepLink(item)
                const detailId = `notification-detail-${String(item.id)}`
                return (
                  <Collapsible
                    key={item.id}
                    open={expanded}
                    onOpenChange={(next) => {
                      // 开合的唯一入口是 toggleNotification（含未读→已读副作用）
                      if (next !== expanded) toggleNotification(item)
                    }}
                    className={`gap-0 ${unread ? 'bg-brand-50/40' : ''}`}
                  >
                    <div className="flex items-start">
                      {/* 行头按钮：点击就地展开/收起（HTML 不允许按钮嵌套，故跳转图标按钮是它的兄弟节点）。
                          asChild 让 radix 接管 aria-expanded / data-state，结构与 data-slot 仍归本页。 */}
                      <CollapsibleTrigger asChild>
                        <button
                          type="button"
                          className="flex w-full min-w-0 cursor-pointer items-start gap-3 px-2 py-3 text-left transition-colors hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                          data-slot="notification-page-row"
                          data-unread={unread ? 'true' : 'false'}
                        >
                        <Icon
                          className={`mt-0.5 size-4 shrink-0 ${notificationLevelIconClass(item.level)}`}
                          aria-hidden
                        />
                        <span className="min-w-0 flex-1">
                          <span className="flex flex-wrap items-center gap-2">
                            <span className={`text-[13px] ${unread ? 'font-semibold text-ink-1' : 'font-medium text-ink-2'}`}>
                              {notificationTitle(item, t)}
                            </span>
                            <Badge variant={notificationLevelBadgeVariant(item.level)} className="text-[10px]">
                              {t(`notifications.level.${item.level}`)}
                            </Badge>
                            {unread ? (
                              <span
                                className="size-1.5 shrink-0 rounded-full bg-brand"
                                data-slot="notification-unread-dot"
                                aria-label={t('notifications.unreadMark')}
                              />
                            ) : null}
                          </span>
                          <span className="mt-1 line-clamp-2 block text-[13px] text-ink-2" title={item.summary}>
                            {item.summary}
                          </span>
                          {item.reason !== null && item.reason !== '' ? (
                            <span className="mt-0.5 line-clamp-2 block text-[12px] text-ink-3" title={item.reason}>
                              {item.reason}
                            </span>
                          ) : null}
                          <span className="mt-1 flex items-center gap-2 text-[11px] text-ink-4">
                            <span title={item.createdAt}>{formatNotificationTimeAgo(t, item.createdAt)}</span>
                            {item.refId !== null ? <span className="font-mono">{item.refId}</span> : null}
                          </span>
                        </span>
                        <CollapsibleChevron className="mt-1 size-3.5" />
                      </button>
                      </CollapsibleTrigger>
                      {/* 行尾直达跳转图标按钮：一键深链不经过展开；stopPropagation 保证不触发行头展开/已读 */}
                      {jumpTarget !== null ? (
                        <button
                          type="button"
                          className="mt-2.5 mr-1.5 grid size-7 shrink-0 cursor-pointer place-items-center rounded-md text-ink-4 transition-colors hover:bg-accent hover:text-brand focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30"
                          data-slot="notification-jump"
                          title={t('notifications.actions.goRef')}
                          aria-label={t('notifications.actions.goRef')}
                          onClick={(event) => {
                            event.stopPropagation()
                            jumpToRef(jumpTarget)
                          }}
                        >
                          <ArrowUpRight className="size-3.5" aria-hidden />
                        </button>
                      ) : null}
                    </div>
                    {/* 行内展开详情：高度过渡由折叠原语统一提供
                        （tw-animate-css animate-collapsible-down/up，reduced-motion 关闭高度动画）。 */}
                    <CollapsibleContent>
                      <div id={detailId}>
                        <NotificationDetailPanel item={item} onJump={jumpToRef} />
                      </div>
                    </CollapsibleContent>
                  </Collapsible>
                )
              })}
            </div>
          )}
        </PageAsyncSection>
      </ListCard>
    </section>
  )
}
