// 区块内联的迷你分布条：把「按维度分组的计数」画成带刻度的条列。
//
// ## 为什么单独抽一个组件
//
// 告警概览（按类型）、调度概览（按失败原因）、服务器状态墙（按等级）都要
// 表达同一件事——若干分组各自的计数与相对大小。三处各写一遍会让刻度、
// 对齐、tooltip 口径各不相同，而它们本该看起来是一种东西。
//
// ## 为什么不复用 KpiTrendCard
//
// KpiTrendCard 是「整张卡 + 悬浮浮层」的形态，用于 KPI 卡；这里是区块内部的
// 一行条列，需要的是就地 tooltip（悬停该条即出数值说明），而不是浮层。

import { useState } from 'react'
import { Link } from 'react-router-dom'

import { cn } from '@beacon/ui'

export interface DistBarItem {
  /** 稳定 key（同一条列在多次渲染间不变） */
  key: string
  /** 左侧标签 */
  label: string
  /** 计数 */
  count: number
  /** 条颜色类（如 bg-brand / bg-crit） */
  barClass?: string
  /** 悬停说明（tooltip 正文）；缺省用「label：count」 */
  hint?: string
  /** 可选下钻链接（如调度失败原因 → 决策列表按该原因过滤）；有值时整行渲染为链接 */
  href?: string
}

export interface DistBarsProps {
  items: DistBarItem[]
  /** 数值列宽（默认 w-7，两位数以内够用） */
  valueWidth?: string
  /** 空态文案（所有 count 都为 0 时显示在条列下方） */
  emptyText?: string
  className?: string
}

/** 分组分布条：每行 = 标签 + 条 + 计数，悬停出行内 tooltip。 */
export default function DistBars({ items, valueWidth = 'w-7', emptyText, className }: DistBarsProps) {
  // 悬停哪一条；用索引而非 key，避免同 key 重复时错乱
  const [hover, setHover] = useState<number | null>(null)

  const max = Math.max(1, ...items.map((i) => i.count))
  const total = items.reduce((s, i) => s + i.count, 0)

  return (
    <div className={cn('grid gap-1', className)}>
      {items.map((item, i) => {
        const ariaLabel = `${item.hint ?? `${item.label}：${String(item.count)}`}${total > 0 ? `，占 ${String(Math.round((item.count / total) * 100))}%` : ''}`
        const rowClass = cn(
          'relative flex items-center gap-2 rounded-md px-1 py-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/30',
          item.href !== undefined && 'hover:bg-surface-2',
        )
        const body = (
          <>
            <span className="w-[7.5rem] shrink-0 truncate text-[11px] text-ink-3">{item.label}</span>
            <span className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
              <span
                className={cn('block h-full rounded-full', item.barClass ?? 'bg-brand', item.count === 0 && 'bg-off')}
                style={{
                  // 至少留 2% 可见宽度：0 与「有但极少」在视觉上要能区分
                  width: `${String(item.count === 0 ? 0 : Math.max(2, (item.count / max) * 100))}%`,
                }}
              />
            </span>
            <span className={cn('shrink-0 text-right text-[11px] font-semibold text-ink-2 tnum', valueWidth)}>
              {item.count}
            </span>

            {/* 就地 tooltip：给出绝对数 + 占比。百分比是条长看不出来的信息——
                条长只表示相对大小，读者无从判断「这一条占整体的多少」。 */}
            {hover === i && (
              <span
                role="tooltip"
                className="pointer-events-none absolute -top-1 left-1/2 z-20 -translate-x-1/2 -translate-y-full whitespace-nowrap rounded-md bg-foreground px-2 py-1 text-[10.5px] leading-tight font-medium text-background shadow-pop"
              >
                {item.hint ?? `${item.label}：${String(item.count)}`}
                {total > 0 && (
                  <span className="ml-1 opacity-70">({Math.round((item.count / total) * 100)}%)</span>
                )}
              </span>
            )}
          </>
        )
        const handlers = {
          onMouseEnter: () => {
            setHover(i)
          },
          onMouseLeave: () => {
            setHover(null)
          },
          onFocus: () => {
            setHover(i)
          },
          onBlur: () => {
            setHover(null)
          },
        }
        // 有 href 时整行就是链接（键盘可达、可新标签打开）；无 href 保持原中性行。
        return item.href === undefined ? (
          <div key={item.key} className={rowClass} tabIndex={0} aria-label={ariaLabel} {...handlers}>
            {body}
          </div>
        ) : (
          <Link key={item.key} to={item.href} className={rowClass} aria-label={ariaLabel} {...handlers}>
            {body}
          </Link>
        )
      })}
      {total === 0 && emptyText !== undefined && (
        <p className="px-1 text-[11px] text-ink-4">{emptyText}</p>
      )}
    </div>
  )
}
