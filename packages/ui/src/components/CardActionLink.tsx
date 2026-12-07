// 卡片右上角的「下钻」链接：统一形状，避免各卡片各写一套。
//
// ## 为什么需要它
//
// 首页六张卡片的 actions 槽原本各自手写 `<Link className="...">`：
// 字号有 11.5px / text-xs / 默认三种，箭头有时有有时无，hover 只有下划线。
// 同一屏里出现四种「跳转」外观，用户无法把「这里可以点」当成一个稳定信号。
//
// ## 形状取舍
//
// 用「胶囊按钮 + 箭头右移」而不是纯文字下划线：
// - 下划线只在 hover 时出现，静止态看不出可点；
// - 胶囊有明确的边界，与不可点的 meta 文案（灰字）在视觉上分层；
// - 箭头在 hover 时右移 2px，给出方向暗示（要往下钻），不抢主体数据。
//
// 尺寸刻意做小（text-[11.5px] / 高 24px）：它是卡片标题行的附属动作，
// 不该比标题或数据更抢眼。
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowUpRight } from 'lucide-react'

import { cn } from '../lib/utils'

export interface CardActionLinkProps {
  /** 目标路由（可带 query，如 `/connections?window=1h`） */
  to: string
  children: ReactNode
  className?: string
}

export default function CardActionLink({ to, children, className }: CardActionLinkProps) {
  return (
    <Link
      to={to}
      className={cn(
        'group/link inline-flex h-6 items-center gap-1 rounded-full border border-border',
        'bg-card px-2 text-[11.5px] font-medium text-ink-2',
        'transition-colors duration-150',
        'hover:border-brand-200 hover:bg-brand-50 hover:text-brand-700',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
        className,
      )}
    >
      {children}
      <ArrowUpRight
        className="size-3 shrink-0 transition-transform duration-150 group-hover/link:-translate-y-px group-hover/link:translate-x-px"
        aria-hidden
      />
    </Link>
  )
}
