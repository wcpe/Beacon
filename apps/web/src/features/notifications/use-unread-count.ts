// 未读通知计数订阅（PR-C 核心数据源）：SSE 实时推送优先，断流 / 不可用回退 20s 轮询。
// 与变更单事件流同构（fetch + ReadableStream 手工读帧）；
// 变更帧极瘦（只含 unreadCount）——收到即写缓存更新角标，并失效列表查询让打开中的界面跟随。
//
// PR-D（浏览器推送）对接说明：本 hook 是未读数的唯一真源；增量推送应改消费列表查询
// ['notifications','list'] 的数据（本 hook 会代为失效），不要在别处重复订阅 SSE。
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'

import { fetchUnreadNotificationCount, subscribeNotificationEvents } from '../../api/notifications'
import { isUnauthorized, retryQueryOnce } from '../../lib/query-retry'

/** 断流回退轮询间隔（ms）：角标是低频信号，20s 与全局指标条同节奏 */
export const NOTIFICATION_COUNT_FALLBACK_POLL_MS = 20_000

/** 未读计数查询键（SSE 帧到达时直接写缓存更新） */
export const NOTIFICATION_UNREAD_COUNT_KEY = ['notifications', 'unread-count'] as const

export interface UnreadNotificationCountState {
  /** 未读数；请求失败或尚未返回时为 null（角标按 0 处理，不误报） */
  count: number | null
  /** 是否正在实时推送；普通断流回退 20 秒轮询，401 不回退。 */
  live: boolean
  isError: boolean
}

export function useUnreadNotificationCount(): UnreadNotificationCountState {
  const queryClient = useQueryClient()
  const [stream, setStream] = useState<'polling' | 'live' | 'unauthorized'>('polling')

  const query = useQuery({
    queryKey: NOTIFICATION_UNREAD_COUNT_KEY,
    queryFn: fetchUnreadNotificationCount,
    refetchInterval: stream === 'polling' ? NOTIFICATION_COUNT_FALLBACK_POLL_MS : false,
    staleTime: 10_000,
    retry: retryQueryOnce,
  })

  useEffect(() => {
    return subscribeNotificationEvents({
      onOpen: () => {
        setStream('live')
      },
      onEvent: (event) => {
        // 帧内计数直接写缓存：角标即时更新，省一次 unread-count 往返
        queryClient.setQueryData(NOTIFICATION_UNREAD_COUNT_KEY, { count: event.unreadCount })
        // 列表另算（含条目本体）：失效让已打开的铃铛 / 通知页重取
        void queryClient.invalidateQueries({ queryKey: ['notifications', 'list'] })
      },
      // 401 不是临时断流，不用同一会话继续轮询。
      onClose: (error) => {
        setStream(isUnauthorized(error) ? 'unauthorized' : 'polling')
      },
    })
  }, [queryClient])

  return {
    count: query.data?.count ?? null,
    live: stream === 'live',
    isError: query.isError,
  }
}
