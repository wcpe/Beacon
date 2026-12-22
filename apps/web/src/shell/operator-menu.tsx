// 页眉用户菜单（FR-179 + FR-187）：头像触发下拉，展示名/角色与登出。
// 登出 = POST /admin/v1/auth/logout（记审计）+ 清本地令牌 → 跳登录；令牌无状态，
// 即便登出审计失败也照常清本地令牌，但不重复处理已失效或已更换的登录态。
import { useTranslation } from 'react-i18next'
import { useMutation } from '@tanstack/react-query'
import { ChevronDown, LogOut } from 'lucide-react'
import { useNavigate } from 'react-router-dom'

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@beacon/ui'

import { logout } from '../api/auth'
import { clearAuth, currentAuth, useAuth } from '../state/auth'

function avatarGlyph(name: string): string {
  const trimmed = name.trim()
  if (trimmed === '') {
    return '运'
  }
  return trimmed.slice(0, 1).toUpperCase()
}

export default function OperatorMenu() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { operator } = useAuth()
  const displayName = operator === '' ? 'admin' : operator

  const logoutMut = useMutation({
    mutationFn: async () => {
      const session = currentAuth()
      try {
        await logout()
      } finally {
        // 本次或其他请求的 401 可能已跳登录，甚至已经完成了下一次登录。
        if (currentAuth() === session) {
          clearAuth()
          void navigate('/login', { replace: true })
        }
      }
    },
  })

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-8 w-8 gap-0 px-0 sm:w-auto sm:gap-1.5 sm:px-1.5"
          aria-label={t('common.header.accountMenu')}
        >
          <span className="grid size-7 place-items-center rounded-full bg-gradient-to-br from-[oklch(0.62_0.19_282)] to-[oklch(0.62_0.2_305)] text-[11px] font-bold text-white">
            {avatarGlyph(displayName)}
          </span>
          <span className="hidden max-w-[7rem] truncate text-[13px] text-ink-2 xl:inline">
            {displayName}
          </span>
          <ChevronDown className="hidden size-3.5 text-ink-4 sm:inline" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-44">
        <DropdownMenuLabel className="font-normal">
          <div className="text-sm font-semibold text-ink-1">{displayName}</div>
          <div className="text-[11px] text-ink-4">{t('common.superAdmin')}</div>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          disabled={logoutMut.isPending}
          onSelect={() => {
            logoutMut.mutate()
          }}
        >
          <LogOut className="size-4" />
          {t('auth.logout.action')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
