import { ApiClientError } from '../api/cluster'

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiClientError && error.status === 401
}

// 重新发起相同请求无法恢复登录态。其他错误保留浏览器默认三次、低频查询一次的重试上限。
function retryUnlessUnauthorized(limit: number) {
  return (failureCount: number, error: unknown) => failureCount < limit && !isUnauthorized(error)
}

export const retryQuery = retryUnlessUnauthorized(3)
export const retryQueryOnce = retryUnlessUnauthorized(1)
