// 页眉主题切换：亮 / 暗 / 跟随系统，localStorage 持久。
// 由 <html> 的 .dark class 驱动（见 src/state/theme.ts 与 packages/ui/src/styles.css）。
import { useTranslation } from 'react-i18next'
import { Check, Monitor, Moon, Sun } from 'lucide-react'

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@beacon/ui'

import { setTheme, useThemePreference, type ThemePreference } from '../state/theme'

const OPTIONS: { value: ThemePreference; labelKey: string; icon: typeof Sun }[] = [
  { value: 'light', labelKey: 'common.header.themeLight', icon: Sun },
  { value: 'dark', labelKey: 'common.header.themeDark', icon: Moon },
  { value: 'system', labelKey: 'common.header.themeSystem', icon: Monitor },
]

export default function ThemeMenu() {
  const { t } = useTranslation()
  const preference = useThemePreference()

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('common.header.theme')}
          data-slot="theme-menu-trigger"
        >
          {/* 触发器图标跟随当前偏好：显式选亮/暗时给确定答案，跟随系统时用显示器图标 */}
          {preference === 'dark' ? (
            <Moon className="size-4" />
          ) : preference === 'light' ? (
            <Sun className="size-4" />
          ) : (
            <Monitor className="size-4" />
          )}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" sideOffset={6} className="min-w-[9rem]">
        {OPTIONS.map((opt) => {
          const Icon = opt.icon
          return (
            <DropdownMenuItem
              key={opt.value}
              onSelect={() => {
                setTheme(opt.value)
              }}
              className="gap-2"
            >
              <Icon className="size-3.5 text-ink-3" aria-hidden />
              <span className="flex-1">{t(opt.labelKey)}</span>
              {preference === opt.value ? <Check className="size-3.5 text-brand" aria-hidden /> : null}
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
