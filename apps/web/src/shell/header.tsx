// 单层页眉（FR-187/188/189 + FR-193～196）：
// 左侧 = 控制面状态点（内含 CPU/内存弹层）+ 环境/命名空间选择器（审批页改为静态「全局审批」标记）；
// 右侧 = 搜索/语言/通知/刷新 + 账户入口。
// 不放面包屑：页面身份由各内容页的 PageHeader 大标题承担（见 docs/UX.md §4）。
// 页眉保持透明、不铺底色也不加分隔线：内容滚动容器起点正好在页眉下沿（不会从页眉背后穿过），
// 加底色或 backdrop-blur 没有实际收益，且会与 y=8 起浮的侧栏卡片形成错位。
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'
import { Menu, Search, X } from 'lucide-react'

import { Button } from '@beacon/ui'

import { isDemoMode } from '../demo-mode'
import { useBrowserNotifications } from '../features/notifications/use-browser-notifications'
import { useShellStore } from '../store'
import CommandPalette from './command-palette'
import EnvFilter from './env-filter'
import GlobalApprovalScope from './global-approval-scope'
import LanguageMenu from './language-menu'
import ThemeMenu from './theme-menu'
import MetricsStrip from './metrics-strip'
import ControlPlaneResources from './control-plane-resources'
import NotificationsMenu from './notifications-menu'
import OperatorMenu from './operator-menu'
import PageRefreshButton from './page-refresh-button'

/** 段 2 右侧工具：搜索 / 语言 / 通知 / 刷新（FR-193～196） */
function HeaderUtilities({
  onOpenSearch,
  onRefreshingChange,
}: {
  onOpenSearch: () => void
  onRefreshingChange: (isRefreshing: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        className="shrink-0"
        aria-label={t('common.header.search')}
        title={`${t('common.header.search')} (Ctrl+K)`}
        data-slot="header-search"
        onClick={onOpenSearch}
      >
        <Search className="size-4" />
      </Button>
      {/* 主题是硬功能入口，任何视口都必须可达——手机竖屏同样需要切换亮/暗。
          语言沿用既有的 sm 起显示；刷新只在 lg 起显示，小屏可下拉整页刷新。 */}
      <div className="shrink-0">
        <ThemeMenu />
      </div>
      <div data-slot="header-language-compact" className="hidden shrink-0 sm:inline-flex">
        <LanguageMenu />
      </div>
      <div className="shrink-0">
        <NotificationsMenu />
      </div>
      <div data-slot="header-refresh-compact" className="hidden shrink-0 lg:inline-flex">
        <PageRefreshButton onRefreshingChange={onRefreshingChange} />
      </div>
    </>
  )
}

export default function Header() {
  const { t } = useTranslation()
  const location = useLocation()
  // 审批是全局闸门：/approvals 及其详情子路由不继承观测范围，
  // 用静态范围标记替代可交互的环境 / 命名空间选择器。
  const isApprovals =
    location.pathname === '/approvals' || location.pathname.startsWith('/approvals/')
  const demo = isDemoMode()
  const mobileNavOpen = useShellStore((state) => state.mobileNavOpen)
  const toggleMobileNav = useShellStore((state) => state.toggleMobileNav)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [isRefreshing, setIsRefreshing] = useState(false)

  // 浏览器推送引擎（PR-D）：shell 层挂载一次；API 不可用的环境内部静默跳过
  useBrowserNotifications()

  // 全局 Ctrl/Cmd+K 唤起命令面板（FR-193）
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && (e.key === 'k' || e.key === 'K')) {
        e.preventDefault()
        setPaletteOpen(true)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [])

  return (
    <div data-slot="app-header" className="shrink-0">
      {/* 单层页眉：控制面状态点（内含运维指标弹层）+ 环境/命名空间 + 右侧工具。
          原「指标条 + 工具行」两层已合并，省下 36px 垂直空间。 */}
      <header className="flex h-12 items-center gap-0.5 bg-transparent px-3 sm:gap-1.5 sm:px-4 md:gap-1 lg:gap-1 lg:px-4 xl:gap-2 xl:px-[22px]">
        {/* 小屏汉堡：打开/关闭抽屉侧栏（FR-189） */}
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          className="md:hidden"
          aria-label={mobileNavOpen ? t('common.sidebar.closeMobile') : t('common.sidebar.openMobile')}
          aria-expanded={mobileNavOpen}
          onClick={toggleMobileNav}
        >
          {mobileNavOpen ? <X className="size-4" /> : <Menu className="size-4" />}
        </Button>
        {/* 控制面状态点：也是运维指标的入口（点开看 Agent 在线 / 待确认 / 告警 / 变更单） */}
        <MetricsStrip isRefreshing={isRefreshing} />
        <span aria-hidden className="h-4 w-px shrink-0 bg-border" />
        {/* 环境 / 命名空间选择器固定在左侧；审批页例外，用静态「全局审批」范围标记 */}
        {isApprovals ? <GlobalApprovalScope /> : <EnvFilter />}
        <ControlPlaneResources isRefreshing={isRefreshing} />
        {/* 弹性 spacer 吃掉剩余宽度；右侧工具区按内容实际宽度占位（flex-none）。
            这是窄屏不重叠的关键：工具区若允许缩到比按钮组更窄，justify-end 会让超出的
            按钮向左溢出，盖住左侧范围控件的下拉箭头（点箭头变成点搜索）。EnvFilter 自身
            min-w-0 + 文本 truncate，负责吸收窄屏收缩。 */}
        <div className="min-w-0 flex-1" aria-hidden />
        <div className="flex flex-none items-center justify-end gap-1">
          <HeaderUtilities
            onOpenSearch={() => {
              setPaletteOpen(true)
            }}
            onRefreshingChange={setIsRefreshing}
          />
          {!demo && (
            <div className="shrink-0">
              <OperatorMenu />
            </div>
          )}
        </div>
      </header>
      <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
    </div>
  )
}
