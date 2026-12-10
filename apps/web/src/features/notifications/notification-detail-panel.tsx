// 通知行行内展开详情区：/notifications 全量页与铃铛迷你中心通知 Tab 共用。
// 内容 = summary 全文（列表行截断的在这里看全）+ reason + 状态描述句（按 type 渲染）
// + meta（类型/级别/相对时间/refType+refId）+「前往审批」跳转按钮；compact 变体给铃铛用（密度收紧）。
// 展开区本身不导航：跳转只发生在「前往审批」按钮或行尾直达图标按钮上。
import { useTranslation } from 'react-i18next'
import { ArrowUpRight } from 'lucide-react'

import { Button } from '@beacon/ui'
import type { NotificationItem } from '@beacon/contracts'

import { formatNotificationTimeAgo, notificationDeepLink, notificationRefTypeLabel, notificationStatusDesc } from './present'

interface NotificationDetailPanelProps {
  item: NotificationItem
  /** 跳转回调（页面直接 navigate；铃铛需先关菜单再 navigate），由调用方持有 navigate/菜单状态 */
  onJump: (target: string) => void
  /** 铃铛紧凑变体：字号/间距收紧，meta 合并为一行 */
  compact?: boolean
}

export default function NotificationDetailPanel({ item, onJump, compact = false }: NotificationDetailPanelProps) {
  const { t } = useTranslation()
  const target = notificationDeepLink(item)
  const statusDesc = notificationStatusDesc(item, t)
  const refTypeLabel = notificationRefTypeLabel(item, t)

  return (
    <div
      className={[
        // 视觉层级：品牌色左边线 + 降底背景 + 缩进，与行头形成父子从属关系（参照审批卡片分区风格）
        'border-l-2 border-brand/40 bg-surface-2/70',
        compact ? 'mx-1 my-1 rounded-r-md px-2.5 py-2' : 'mx-2 mb-2 rounded-r-lg px-4 py-3',
      ].join(' ')}
      data-slot="notification-detail"
      data-compact={compact ? 'true' : 'false'}
    >
      <div className={`grid ${compact ? 'gap-1.5' : 'gap-2'}`}>
        {/* summary 全文：列表行 line-clamp 截断的内容在这里完整可读 */}
        <p className={`whitespace-pre-wrap break-words text-ink-1 ${compact ? 'text-[12px]' : 'text-[13px]'}`}>
          {item.summary}
        </p>
        {item.reason !== null && item.reason !== '' ? (
          <p className={`whitespace-pre-wrap break-words text-ink-3 ${compact ? 'text-[11px]' : 'text-[12px]'}`}>
            {item.reason}
          </p>
        ) : null}
        {statusDesc !== '' ? (
          <p className={`text-ink-3 ${compact ? 'text-[11px]' : 'text-[12px]'}`}>{statusDesc}</p>
        ) : null}
        <dl
          className={`flex flex-wrap items-center gap-x-3 gap-y-1 text-ink-4 ${compact ? 'text-[10px]' : 'text-[11px]'}`}
        >
          <div className="inline-flex items-center gap-1">
            <dt>{t('notifications.detail.type')}</dt>
            <dd className="text-ink-2">{t(`notifications.types.${item.type}`, { defaultValue: item.type })}</dd>
          </div>
          <div className="inline-flex items-center gap-1">
            <dt>{t('notifications.detail.level')}</dt>
            <dd className="text-ink-2">{t(`notifications.level.${item.level}`)}</dd>
          </div>
          <div className="inline-flex items-center gap-1">
            <dt>{t('notifications.detail.time')}</dt>
            <dd className="text-ink-2" title={item.createdAt}>
              {formatNotificationTimeAgo(t, item.createdAt)}
              {!compact ? ` · ${item.createdAt}` : ''}
            </dd>
          </div>
          {item.refType !== null && item.refType !== '' ? (
            <div className="inline-flex items-center gap-1">
              <dt>{t('notifications.detail.ref')}</dt>
              <dd className="text-ink-2">
                {refTypeLabel}
                {item.refId !== null && item.refId !== '' ? (
                  <span className="font-mono"> · {item.refId}</span>
                ) : null}
              </dd>
            </div>
          ) : null}
        </dl>
        <div className={`flex items-center gap-2 ${compact ? 'pt-0.5' : 'pt-1'}`}>
          {target !== null ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className={`gap-1.5 ${compact ? 'h-7 px-2 text-[11px]' : ''}`}
              data-slot="notification-go-ref"
              onClick={() => {
                onJump(target)
              }}
            >
              {t('notifications.actions.goRef')}
              <ArrowUpRight className="size-3" aria-hidden />
            </Button>
          ) : (
            <span className={`text-ink-4 ${compact ? 'text-[10px]' : 'text-[11px]'}`} data-slot="notification-no-ref">
              {t('notifications.detail.noRef')}
            </span>
          )}
        </div>
      </div>
    </div>
  )
}
