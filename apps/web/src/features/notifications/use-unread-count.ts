// 未读通知计数订阅（PR-C 核心数据源）：SSE 实时推送优先，断流 / 不可用回退 20s 轮询。
// 与变更单事件流同构（fetch + ReadableStream 手工读帧）；
// 变更帧极瘦（只含 unreadCount）——收到即写缓存更新角标，并失效列表查询让打开中的界面跟随。
//
// PR-D（浏览器推送）对接说明：本 hook 是未读数的唯一真源；增量推送应改消费列表查询
// ['notifications','list'] 的数据（本 hook 会代为失效），不要在别处重复订阅 SSE。
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'

import { fetchUnreadNotificationCount, subscribeNotificationEvents } from '../../api/notifications'

/** 断流回退轮询间隔（ms）：角标是低频信号，20s 与全局指标条同节奏 */
export const NOTIFICATION_COUNT_FALLBACK_POLL_MS = 20_000

/** 未读计数查询键（SSE 帧到达时直接写缓存更新） */
export const NOTIFICATION_UNREAD_COUNT_KEY = ['notifications', 'unread-count'] as const

export interface UnreadNotificationCountState {
  /** 未读数；请求失败或尚未返回时为 null（角标按 0 处理，不误报） */
  count: number | null
  /** true = SSE 实时推送中；false = 已回退 20s 轮询 */
  live: boolean
  isError: boolean
}

export function useUnreadNotificationCount(): UnreadNotificationCountState {
  const queryClient = useQueryClient()
  const [live, setLive] = useState(false)

  const query = useQuery({
    queryKey: NOTIFICATION_UNREAD_COUNT_KEY,
    queryFn: fetchUnreadNotificationCount,
    // SSE 在线期间不轮询；断流（live=false）即按 20s 回退
    refetchInterval: live ? false : NOTIFICATION_COUNT_FALLBACK_POLL_MS,
    staleTime: 10_000,
    retry: 1,
  })

  useEffect(() => {
    return subscribeNotificationEvents({
      onOpen: () => {
        setLive(true)
      },
      onEvent: (event) => {
        // 帧内计数直接写缓存：角标即时更新，省一次 unread-count 往返
        queryClient.setQueryData(NOTIFICATION_UNREAD_COUNT_KEY, { count: event.unreadCount })
        // 列表另算（含条目本体）：失效让已打开的铃铛 / 通知页重取
        void queryClient.invalidateQueries({ queryKey: ['notifications', 'list'] })
      },
      // 失败或流结束都按断流处理：回退轮询
      onClose: () => {
        setLive(false)
      },
    })
  }, [queryClient])

  return {
    count: query.data?.count ?? null,
    live,
    isError: query.isError,
  }
}
