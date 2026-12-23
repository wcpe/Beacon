// 全局「登录态」（FR-179）：管理台所有 /admin/* 请求都需登录令牌（对齐 Legacy web/src/state/auth.ts）。
// 令牌与操作者身份存 localStorage 持久（关页不失效，刷新自动恢复登录态）；
// 操作者身份由登录响应派生，仅用于页眉展示，写操作 operator 后端以认证身份为准。
//
// 同时承载「令牌失效（401）全局回调」注册：请求层遇 401 时清令牌并通知，由应用层
// 注册跳登录（避免 api 反向依赖 router）。放这里让所有登录态相关逻辑单一内聚。

import { useSyncExternalStore } from 'react'

// localStorage 键名
const TOKEN_KEY = 'beacon.token'
const OPERATOR_KEY = 'beacon.operator'

// 订阅者集合：登录态变化时通知所有使用方重渲染
const listeners = new Set<() => void>()

// 当前登录态快照（避免 useSyncExternalStore 每次返回新对象引发无限重渲染）
let snapshot: AuthState = readFromStorage()

// 令牌失效（401）全局回调；由应用层注册（如跳登录页），避免请求层反向依赖 router。
let unauthorizedHandler: (() => void) | null = null

// 登录态：令牌 + 操作者；未登录时 token 为空串
export type PrincipalType = 'human' | 'api_key' | 'mcp' | 'system'

export interface AuthState {
  token: string
  operator: string
}

// 从 localStorage 读取登录态（不可用时回退空态）
function readFromStorage(): AuthState {
  try {
    return {
      token: localStorage.getItem(TOKEN_KEY) ?? '',
      operator: localStorage.getItem(OPERATOR_KEY) ?? '',
    }
  } catch {
    return { token: '', operator: '' }
  }
}

// 写入 localStorage 并刷新快照、广播变化
function persist(state: AuthState): void {
  try {
    localStorage.setItem(TOKEN_KEY, state.token)
    localStorage.setItem(OPERATOR_KEY, state.operator)
  } catch {
    // 隐私模式等场景写入失败，忽略（仅影响持久化，不影响本次会话使用）
  }
  snapshot = state
  for (const listener of listeners) {
    listener()
  }
}

function subscribe(callback: () => void): () => void {
  listeners.add(callback)
  return () => {
    listeners.delete(callback)
  }
}

// 每次登录和登出都会替换快照；请求持有快照即可区分前后两次登录，即使令牌值恰好相同。
export function currentAuth(): AuthState {
  return snapshot
}

// 登录成功：保存令牌与操作者身份
export function setAuth(token: string, operator: string): void {
  persist({ token, operator })
}

// 登出 / 令牌失效：清空登录态
export function clearAuth(): void {
  persist({ token: '', operator: '' })
}

// 取当前令牌（供请求层注入 Authorization 头；非 React 上下文可直接调用）
export function currentToken(): string {
  return snapshot.token
}

// 是否已登录（供路由守卫判定）
export function isAuthenticated(): boolean {
  return snapshot.token !== ''
}

// 当前主体类型：登录响应暂只有 operator，先按稳定前缀识别机器主体，其他均视为 human。
export function principalTypeOf(operator: string): PrincipalType {
  const normalized = operator.trim().toLowerCase()
  if (normalized.startsWith('api-key:') || normalized.startsWith('api_key:')) return 'api_key'
  if (normalized.startsWith('mcp:')) return 'mcp'
  if (normalized.startsWith('system:')) return 'system'
  return 'human'
}

// 注册 401 处理器：当前登录态失效时触发，处理器负责跳登录。
export function setOnUnauthorized(handler: () => void): void {
  unauthorizedHandler = handler
}

// 只失效这次请求携带的当前会话。首次清理同步替换快照，其余并发响应不再通知。
export function invalidateSession(session: AuthState): void {
  if (session.token === '' || session !== snapshot) return
  clearAuth()
  unauthorizedHandler?.()
}

// useAuth 返回当前登录态，登录态变化时组件重渲染。
export function useAuth(): AuthState {
  return useSyncExternalStore(subscribe, currentAuth, currentAuth)
}
