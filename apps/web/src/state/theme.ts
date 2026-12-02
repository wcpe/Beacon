// 主题切换状态：light / dark / system，localStorage 持久；缺键默认 system（跟随操作系统）。
//
// 设计要点：
// 1. 真实主题由 `resolveTheme` 解析 system → 具体 light/dark，再写到 <html> 的 class 上。
//    CSS 侧（packages/ui/src/styles.css）用 `.dark` 选择器与 `@custom-variant dark` 消费它。
// 2. 首帧闪白：apps/web/index.html 里有一段内联脚本在 React 挂载前就把 class 打上，
//    避免「页面已渲染成亮色、随后才切暗色」的闪烁。该脚本与 readFromStorage 必须保持同一键名与判定逻辑。
// 3. system 模式下监听 prefers-color-scheme 变化，跟随系统切换实时生效。
import { useSyncExternalStore } from 'react'

const THEME_KEY = 'beacon.theme'
export type ThemePreference = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

const listeners = new Set<() => void>()
let preference: ThemePreference = readFromStorage()

/** 空清理函数：用于「无需清理」的分支，避免内联空箭头触发 no-empty-function。 */
function noop(): void {
  // 无需清理
}

function readFromStorage(): ThemePreference {
  try {
    const raw = localStorage.getItem(THEME_KEY)
    if (raw === 'light' || raw === 'dark' || raw === 'system') {
      return raw
    }
  } catch {
    // 隐私模式等忽略
  }
  return 'system'
}

function systemPrefersDark(): boolean {
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  } catch {
    return false
  }
}

/** 把偏好解析为实际主题：system 时跟随操作系统。 */
export function resolveTheme(pref: ThemePreference): ResolvedTheme {
  if (pref === 'system') {
    return systemPrefersDark() ? 'dark' : 'light'
  }
  return pref
}

/** 把解析后的主题写到 <html> 上（CSS 的 .dark 令牌与 color-scheme 都依赖它）。 */
function applyToDocument(resolved: ResolvedTheme): void {
  if (typeof document === 'undefined') {
    return
  }
  const root = document.documentElement
  root.classList.toggle('dark', resolved === 'dark')
  // 给浏览器 UI（地址栏着色等）与原生控件提示当前配色；与 CSS 里的 color-scheme 声明互为备份。
  root.style.colorScheme = resolved
}

function notify(): void {
  for (const listener of listeners) {
    listener()
  }
}

export function setTheme(pref: ThemePreference): void {
  try {
    localStorage.setItem(THEME_KEY, pref)
  } catch {
    // 写入失败仅影响持久化
  }
  preference = pref
  applyToDocument(resolveTheme(pref))
  notify()
}

export function currentTheme(): ThemePreference {
  return preference
}

function subscribe(callback: () => void): () => void {
  listeners.add(callback)
  return () => {
    listeners.delete(callback)
  }
}

function getSnapshot(): ThemePreference {
  return preference
}

/** 订阅用户偏好（light / dark / system），用于切换按钮的选中态。 */
export function useThemePreference(): ThemePreference {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}

/** 订阅解析后的实际主题，用于需要知道「当前到底是亮还是暗」的组件。 */
export function useResolvedTheme(): ResolvedTheme {
  return resolveTheme(useThemePreference())
}

/**
 * 在应用启动时调用一次：把当前偏好应用到文档，并在 system 模式下跟随系统变化。
 * 返回清理函数，供 React 严格模式下重复挂载时解除监听。
 */
export function initTheme(): () => void {
  applyToDocument(resolveTheme(preference))

  let media: MediaQueryList
  try {
    media = window.matchMedia('(prefers-color-scheme: dark)')
  } catch {
    // 环境不支持 matchMedia：已应用当前偏好，只是无法跟随系统变化，故无需清理。
    return noop
  }
  const onChange = (): void => {
    // 只有 system 模式跟随系统；显式选 light/dark 时忽略系统变化。
    if (preference === 'system') {
      applyToDocument(resolveTheme(preference))
      notify()
    }
  }
  media.addEventListener('change', onChange)
  return () => {
    media.removeEventListener('change', onChange)
  }
}
