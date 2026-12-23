// 页眉控制面资源快照：独立于全局运维指标条，以低频轮询避免额外请求风暴。
import { useQuery } from '@tanstack/react-query'

import { fetchSystemStatus } from '../api/system'
import { retryQueryOnce } from '../lib/query-retry'

/** 控制面资源指标轮询间隔（ms）。 */
export const CONTROL_PLANE_RESOURCES_REFETCH_MS = 8_000

/**
 * 控制面状态查询键。
 *
 * 导出供功能门禁（use-feature-gates）复用同一份缓存，也供测试预置桩数据——
 * 预置时用同一个键，测试里就不必为「Shell 渲染需要 system/status」再造一套网络桩。
 */
export const CONTROL_PLANE_RESOURCES_QUERY_KEY = ['shell', 'control-plane-resources'] as const

export function useControlPlaneResources() {
  const query = useQuery({
    queryKey: CONTROL_PLANE_RESOURCES_QUERY_KEY,
    queryFn: fetchSystemStatus,
    refetchInterval: CONTROL_PLANE_RESOURCES_REFETCH_MS,
    retry: retryQueryOnce,
  })

  // React Query 在轮询失败时保留上次成功的数据；首个请求失败则由展示组件显示占位符。
  return { data: query.data ?? null, isFetching: query.isFetching }
}
