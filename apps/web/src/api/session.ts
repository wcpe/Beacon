import { currentAuth, invalidateSession } from '../state/auth'

export const LOGIN_PATH = '/admin/v1/auth/login'

// 普通请求、下载和事件流共用登录态处理；响应体与报错由各自的调用方处理，不重放请求。
export async function fetchAdmin(
  path: string,
  init: Omit<RequestInit, 'headers'> & { headers?: Record<string, string> },
): Promise<Response> {
  // 登录端点校验的是表单凭据，失败不代表已有会话失效。
  const session = path === LOGIN_PATH ? null : currentAuth()
  const headers = { ...init.headers }
  if (session?.token) headers.Authorization = `Bearer ${session.token}`
  const response = await fetch(path, { ...init, headers: Object.keys(headers).length === 0 ? undefined : headers })
  if (response.status === 401 && session !== null) invalidateSession(session)
  return response
}
