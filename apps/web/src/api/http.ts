// 可观测 / 连接 / 指标域数据获取共用请求封装：收敛委托到集群域的全站统一封装（cluster.ts），
// 使鉴权注入（Authorization: Bearer）与 401 处理四处一致（FR-179）。仅作再导出，不重复实现。
import type { Paged } from '@beacon/contracts'

export { ApiClientError, buildQuery, request } from './cluster'
export type { ColdListResult } from './cluster'

/** 拉齐分页接口当前筛选下的全部命中；调用方必须确认该场景确需全量而不是首页样本。 */
export async function fetchAllPagedItems<T>(
  pageSize: number,
  fetchPage: (page: number, pageSize: number) => Promise<Paged<T>>,
): Promise<T[]> {
  const first = await fetchPage(1, pageSize)
  const items = [...first.items]
  const pages = Math.ceil(first.total / pageSize)
  const rest = await Promise.all(
    Array.from({ length: Math.max(0, pages - 1) }, (_, index) => fetchPage(index + 2, pageSize)),
  )
  for (const next of rest) {
    items.push(...next.items)
  }
  return items
}
