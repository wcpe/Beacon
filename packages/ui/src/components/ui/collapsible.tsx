'use client'

// 折叠原语：把「标题 + 可收起的明细」这套交互收口成一个组件。
//
// 为什么要有它：此前各页面各自手写 `aria-expanded` + ChevronDown 旋转 + 条件渲染，
// 结果是 5 处样式各写各的（有的带 hover、有的没有，有的 3px 字号有的 3.5px），
// 展开也没有高度过渡；另外还有 2 处直接用原生 <details>/<summary>，箭头样式与
// 键盘行为又跟前面的不一致。折叠是审批详情 / 证据区 / 时间线主力交互，口径必须唯一。
//
// 结构约定（与 radix 的 Collapsible 同构，便于无障碍属性自动正确）：
//   <Collapsible>
//     <CollapsibleTrigger>……标题文案……</CollapsibleTrigger>
//     <CollapsibleContent>……明细……</CollapsibleContent>
//   </Collapsible>
// 标题行内的常见零件（标题文案 / 计数 / 说明小字）也可以直接走 `CollapsibleTrigger`
// 的 `count` / `hint` 具名槽，省掉调用方手写三四个 span 与其间距。
import * as React from 'react'
import { Collapsible as CollapsiblePrimitive } from 'radix-ui'
import { ChevronDown } from 'lucide-react'

import { cn } from '../../lib/utils'

/** 折叠容器：控制开合与无障碍状态（data-state / aria-expanded 由 radix 维护）。 */
function Collapsible({ className, ...props }: React.ComponentProps<typeof CollapsiblePrimitive.Root>) {
  return <CollapsiblePrimitive.Root data-slot="collapsible" className={cn('grid gap-2', className)} {...props} />
}

interface CollapsibleTriggerProps extends Omit<React.ComponentProps<typeof CollapsiblePrimitive.Trigger>, 'children'> {
  /** 标题文案（主行） */
  children?: React.ReactNode
  /** 标题右侧的计数（等宽数字，如 「(3)」）；不传不渲染 */
  count?: React.ReactNode
  /** 标题右侧的说明小字（弱色，如「可批量拒绝清理」）；不传不渲染 */
  hint?: React.ReactNode
  /** 标题用的是区段级小标题字号（大写小字）还是普通正文级；默认 'section' */
  level?: 'section' | 'plain'
  /** 是否仅占内容宽度（默认顺排，可传 w-full 让整行可点） */
  block?: boolean
  /**
   * 把标题文字包进 heading 语义：需要读屏用 heading 导航定位该区段时传（如时间线）。
   * 标题元素在按钮内部（与 radix Accordion 的 Header + Trigger 同构），
   * 这样「标题」与「可点开合」两个语义同时成立。
   */
  heading?: boolean
  /**
   * 把开合语义套到调用方自己的元素上（radix 的 asChild / Slot 机制）。
   *
   * 适用场景：触发器不是「箭头 + 文字」的简单行，而是带图标、徽标、摘要多行的
   * 复杂结构（通知列表的整行），或需要与兄弟按钮并列排布的行。
   * asChild 为 true 时不渲染内置箭头与标题包装——箭头与布局由调用方自己给，
   * 但 `aria-expanded` / `aria-controls` / `data-state` / 点击切换仍由 radix 接管，
   * 调用方不必再手写这些（这正是迁移的收益）。
   */
  asChild?: boolean
}

/**
 * 折叠触发器：整行是一个按钮（radix Trigger），左侧旋转箭头 + 标题 + 计数 + 说明。
 *
 * aria-label 可由调用方覆盖（标题文案不够独定时，如时间线只有「时间线」）；
 * 覆盖后读屏读 aria-label 而不再读内部文字，属于有意行为。
 */
function CollapsibleTrigger({
  children,
  count,
  hint,
  level = 'section',
  block = false,
  heading = false,
  asChild = false,
  className,
  ...props
}: CollapsibleTriggerProps) {
  // asChild：把开合语义挂到调用方自己的元素上，不渲染内置箭头与标题包装。
  // children 必须原样透传——它是那个「调用方的元素」，漏传会渲染成空按钮。
  if (asChild) {
    return (
      <CollapsiblePrimitive.Trigger asChild data-slot="collapsible-trigger" {...props}>
        {children}
      </CollapsiblePrimitive.Trigger>
    )
  }
  return (
    <CollapsiblePrimitive.Trigger
      data-slot="collapsible-trigger"
      className={cn(
        'group/trigger flex min-h-6 cursor-pointer items-center gap-1.5 rounded-md text-left outline-none',
        'hover:text-ink-2 focus-visible:text-ink-2 focus-visible:ring-2 focus-visible:ring-ring/30',
        block && 'w-full',
        level === 'section'
          ? 'text-xs font-semibold uppercase tracking-wide text-ink-3'
          : 'text-xs text-ink-3',
        className,
      )}
      {...props}
    >
      <CollapsibleChevron />
      <span className="min-w-0" {...(heading ? { role: 'heading', 'aria-level': 3 } : {})}>
        {children}
      </span>
      {count !== undefined ? <span className="tnum shrink-0 font-normal normal-case tracking-normal text-ink-4">{count}</span> : null}
      {hint !== undefined ? <span className="shrink-0 font-normal normal-case tracking-normal text-ink-4">{hint}</span> : null}
    </CollapsiblePrimitive.Trigger>
  )
}

/**
 * 折叠箭头：随祖先 `data-slot="collapsible-trigger"` 的 `data-state` 旋转（收起 -90° / 展开 0°）。
 *
 * 内置在 `CollapsibleTrigger` 里；只有当调用方用 `asChild` 自绘触发器、又要用同一枚箭头时
 * 才需要单独引用它——否则各页面又会各自写一版旋转 class 与时长，口径重新分叉。
 */
function CollapsibleChevron({ className, ...props }: React.ComponentProps<typeof ChevronDown>) {
  return (
    <ChevronDown
      aria-hidden
      className={cn(
        'size-3.5 shrink-0 text-ink-4 transition-transform duration-200 ease-out -rotate-90',
        'group-data-[state=open]/trigger:rotate-0',
        className,
      )}
      {...props}
    />
  )
}

/**
 * 折叠内容：radix 的 Content 自带 data-state / hidden / 内容高度变量
 * （--radix-collapsible-content-height），配合 tw-animate-css 的
 * animate-collapsible-down / -up 即可在纯 CSS 层做高度过渡，无需 JS 测量。
 *
 * 动效口径：展开/收起走高度过渡（0.2s ease-out）；减少动态效果时降级为纯淡入
 * （css 里已给 [class*='animate-in'] 统一降级，这里再显式禁用高度动画以免生硬）。
 */
function CollapsibleContent({ className, ...props }: React.ComponentProps<typeof CollapsiblePrimitive.Content>) {
  return (
    <CollapsiblePrimitive.Content
      data-slot="collapsible-content"
      className={cn(
        'overflow-hidden data-open:animate-collapsible-down data-closed:animate-collapsible-up motion-reduce:animate-none',
        className,
      )}
      {...props}
    />
  )
}

/**
 * 区段标题（不可折叠的纯标题行）：详情面板 / 证据区反复用同一串
 * 「text-xs font-semibold uppercase tracking-wide text-ink-3」小标题样式，
 * 收成一个组件，改样式只改这里。
 */
function SectionLabel({ className, children, ...props }: React.ComponentProps<'h3'>) {
  return (
    <h3
      data-slot="section-label"
      className={cn('text-xs font-semibold uppercase tracking-wide text-ink-3', className)}
      {...props}
    >
      {children}
    </h3>
  )
}

export { Collapsible, CollapsibleTrigger, CollapsibleContent, CollapsibleChevron, SectionLabel }
