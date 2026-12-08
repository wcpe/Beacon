// KPI 卡（KpiCard）：紧凑指标卡——左侧图标 + 标签同行，下方大数值（等宽）+ 可选趋势 / 副说明 /
// 底部可视化槽（细进度条或 sparkline）。图标位在标签左侧，便于一眼扫列、视觉更紧凑。
// 纯展示组件；数值与占比由父组件按真实字段算好传入，不含取数逻辑。
//
// ## 等高约束
//
// 同一行的卡片必须等高，否则「有可视化槽的卡」会比「只有一行副文案的卡」高出一截，
// 一屏里出现参差的底边。做法是给卡片定 min-h 并把内容区改为
// `grid-rows-[auto_auto_1fr_auto]`：可视化槽与副文案各自占固定行，缺失时由空占位撑住，
// 因此所有卡在任何组合下都是同一高度。
//
// 高度取值按「最多四行内容」反推：标签行 20 + 数值行 20 + 槽 6 + 副文案 14 + 三处间距与
// 内边距，取 96px。小于它时内容会溢出；大于它则浪费纵向空间。

import type { ReactNode } from 'react'
import { cn } from '../../lib/utils'
import JumpValue from '../JumpValue'

// 图标角标语义色调：品牌靛蓝（默认）/ 正常 / 注意 / 危急 / 次要，映射到浅底 + 同色图标。
export type KpiTone = 'brand' | 'ok' | 'warn' | 'crit' | 'off'

// 趋势方向：up 向好（绿）/ down 变差（红）/ flat 持平（弱色）。仅决定趋势文字颜色与语义，不判断"高低是否是好"。
export type KpiTrend = 'up' | 'down' | 'flat'

interface KpiCardProps {
  // 指标标签（弱色小字）
  label: string
  // 主数值（已格式化文案；数字部分建议纯数字，单位走 unit）
  value: ReactNode
  // 数值后缀 / 单位（小一号弱色，如「/ 19 台」）
  unit?: ReactNode
  // 标签左侧图标（lucide）
  icon: ReactNode
  // 图标角标色调（缺省 brand）
  tone?: KpiTone
  // 底部说明行（趋势 + 文案），可选
  meta?: ReactNode
  // 底部可视化槽（细进度条 / sparkline 等），可选；给了则渲染在 meta 上方
  visual?: ReactNode
  /**
   * 数值更新时是否跳动（默认开启）。
   * 传字符串主数值时按值变化自动播放；传 ReactNode 时无法比较前值，自动降级为不跳动。
   * 关掉它用于「数值本就不该强调变化」的场景（如静态说明性卡片）。
   */
  jump?: boolean
}

// 色调 → 图标角标类（浅底 + 同色图标）。
const TONE_CLASS: Record<KpiTone, string> = {
  brand: 'bg-brand-50 text-brand',
  ok: 'bg-ok-bg text-ok',
  warn: 'bg-warn-bg text-warn',
  crit: 'bg-crit-bg text-crit',
  off: 'bg-off-bg text-off',
}

export default function KpiCard({ label, value, unit, icon, tone = 'brand', meta, visual, jump = true }: KpiCardProps) {
  // 字符串与数字都能比较前值触发跳动（数字转字符串后比较）；ReactNode 无法判断是否变化，原样渲染。
  // 若不把 number 一并纳入，绝大多数 KPI 在数据刷新时不会有任何可见反馈。
  const valueNode =
    jump && (typeof value === 'string' || typeof value === 'number') ? (
      <JumpValue value={String(value)} />
    ) : (
      value
    )

  // 四行定高：标签 / 数值 / 可视化槽 / 副文案。后两行缺失时渲染等高占位，
  // 而不是条件渲染——条件渲染正是「有的卡高、有的卡矮」的直接原因。
  //
  // 卡片跨 3 格后（约 345×136），原 20px 数值在卡片里显得小、下方留白明显。
  // 数值提到 28px、标签 12px，让纵向空间被内容真正占住。
  return (
    <div
      className="grid grid-rows-[auto_auto_6px_auto] gap-1 rounded-lg border border-border bg-card px-3 py-2.5 shadow-card"
    >
      {/* 图标在左、标签紧随：整行可截断，避免长标签把卡片撑高 */}
      <div className="flex min-w-0 items-center gap-1.5">
        <span className={cn('grid size-5 shrink-0 place-items-center rounded-md', TONE_CLASS[tone])} aria-hidden>
          {icon}
        </span>
        <span className="truncate text-[12px] font-medium text-ink-3">{label}</span>
      </div>
      {/* 数值行吃掉剩余纵向空间并垂直居中，避免「数值在上、说明在下、中间空心」 */}
      <div className="flex min-w-0 items-center truncate text-[24px] leading-none font-bold tracking-[-0.5px] text-ink-1 tnum">
        {valueNode}
        {unit != null && <span className="text-[13px] font-medium tracking-normal text-ink-4">{unit}</span>}
      </div>
      {/* 可视化槽位：无内容也占满 6px，保证下一行起点一致 */}
      <div className="h-1.5">{visual}</div>
      {/* 副文案再压一级，避免与主数抢视线 */}
      <div className="flex items-center gap-1.5 truncate text-[10.5px] leading-snug text-ink-4">
        {meta ?? '\u00A0'}
      </div>
    </div>
  )
}
