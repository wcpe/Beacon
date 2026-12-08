// KPI 趋势浮层：把「一张静态数字卡」变成可下钻的趋势卡。
//
// ## 为什么用 HoverCard 而不是 Tooltip
//
// 浮层里要放 sparkline + 若干行数值明细（当前/均值/峰值），Tooltip 的
// `inline-flex w-fit max-w-xs` 与深色底是为一行短提示设计的，塞图表会挤成一团、
// 深底也压不住多条曲线。这里用 Radix HoverCard：白色卡片、可设宽度、可富文本，
// 且天然支持「移入内容区不关闭」——用户能把鼠标移进去看细节。
//
// ## 为什么触发区是整个卡片
//
// 用户的心智是「指着这张卡看这张卡」，不是找某个小图标。触发区 = 卡片本体，
// 因此浮层用 `asChild` 包住整张卡，不额外加可点元素（点击由外层 Link 负责）。
//
// ## 数据来源
//
// sparkline 用 metrics/series 的真实时序（step=5m，近 1h）。没有数据时浮层
// **不显示空图**，改为一句话说明「窗口内无采样」，避免把「没采到」画成「全是 0」——
// 后者看起来像真实下跌，是这类图表最常见的误导。

import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { HoverCard } from 'radix-ui'

import { cn } from '../../lib/utils'

export interface KpiTrendPoint {
  /** 时间戳（毫秒） */
  tsMs: number
  /** 该点的主指标值 */
  value: number
}

export interface KpiTrendSummaryRow {
  label: string
  value: string
}

export interface KpiTrendProps {
  /** 趋势主标题（如「最近 1 小时 TPS」） */
  title: string
  /** 时序点（按时间升序）；空数组时展示 noDataText */
  points: KpiTrendPoint[]
  /** 浮层里的量化明细（当前 / 均值 / 峰值等），由调用方算好传入 */
  rows: KpiTrendSummaryRow[]
  /** 无数据时的说明 */
  noDataText: string
  /** 曲线颜色（CSS 变量或色值） */
  color?: string
  /** 数值格式化（用于浮层顶部的当前值） */
  formatValue?: (v: number) => string
  /** 单位后缀（如 % / TPS） */
  unit?: string
  /**
   * 下钻目标。给了就把整张卡渲染成 `<Link>`，同时它也是 HoverCard 的触发元素。
   *
   * ## 为什么由本组件渲染 Link，而不是让调用方在外面包一层
   *
   * Radix 的 `Trigger asChild` 会把 ref 与事件处理器合并到**直接子元素**上。
   * 若调用方写成 `<Link><KpiTrendCard>…`，Trigger 的 asChild 拿到的子元素是
   * 组件（非 DOM），合并后事件落不到真正的 `<a>` 上——实测表现就是浮层永不出现，
   * 且元素上没有 `data-state`。把 Link 放进组件内部、直接作为 Trigger 的子元素，
   * 是唯一能同时满足「整卡可点」与「悬浮出浮层」的结构。
   */
  to?: string
  /** 无障碍标签（下钻时建议给出，说明这张卡点了去哪） */
  ariaLabel?: string
  /**
   * 由某个时间点生成下钻链接。给了之后，浮层里的每个数据点都变成一个可点区域：
   * 悬停显示该点的时间与数值，点击跳到「带该时间点筛选」的目标页。
   *
   * 为什么要调用方给：不同指标的落点页接受的时间参数形状不同（连接明细认相对窗口
   * `window=1h`，服务分析认 `from`/`to` 绝对时间戳），组件不该猜。
   */
  pointHref?: (point: KpiTrendPoint) => string
  /** 时间点的展示格式（浮层内 hover 时显示），缺省用本地 HH:mm */
  formatTime?: (tsMs: number) => string
  /** 浮层底部提示文案（仅在有 pointHref 时展示）；缺省给一句通用说明 */
  hintText?: string
  /**
   * 外层容器附加类名。
   *
   * 供调用方在网格里做跨列（如 `2xl:col-span-3`）——卡片宽度需求不同：
   * 只有一个数字的卡与需要横向空间的环形图不该被强行等宽。
   * 必须落在**最外层**（同时也是 HoverCard.Trigger 的那个元素）才能参与父网格布局。
   */
  className?: string
  children: ReactNode
}

const VW = 240
const VH = 56
const PAD = 4

/** 把点列映射成 SVG 折线 path；横轴按真实时间间隔缩放，缺采样不会被拉成等间隔。 */
function buildPath(points: KpiTrendPoint[]): string {
  if (points.length < 2) return ''
  const values = points.map((p) => p.value)
  const min = Math.min(...values)
  const max = Math.max(...values)
  const span = max - min
  const yOf = (v: number) =>
    span === 0 ? VH / 2 : VH - PAD - ((v - min) / span) * (VH - PAD * 2)
  return points
    .map((p, i) => `${i === 0 ? 'M' : 'L'}${xOfTs(p.tsMs, points).toFixed(2)},${yOf(p.value).toFixed(2)}`)
    .join(' ')
}

/** 时间戳横坐标（与 buildPath 同一映射）；单点居中。 */
function xOfTs(tsMs: number, points: KpiTrendPoint[]): number {
  const first = points[0]?.tsMs ?? tsMs
  const last = points[points.length - 1]?.tsMs ?? tsMs
  const span = last - first
  return span <= 0 ? VW / 2 : ((tsMs - first) / span) * VW
}

/** 点在纵轴上的位置（与 buildPath 同一映射）。 */
function yOfValue(value: number, points: KpiTrendPoint[]): number {
  const values = points.map((p) => p.value)
  const min = Math.min(...values)
  const max = Math.max(...values)
  const span = max - min
  return span === 0 ? VH / 2 : VH - PAD - ((value - min) / span) * (VH - PAD * 2)
}

export default function KpiTrend({
  title,
  points,
  rows,
  noDataText,
  color = 'var(--brand)',
  formatValue,
  unit,
  to,
  ariaLabel,
  pointHref,
  formatTime,
  hintText,
  className,
  children,
}: KpiTrendProps) {
  const path = buildPath(points)
  const last = points.length > 0 ? points[points.length - 1] : undefined

  // 纵轴标度：取点列的最小/最大值。全等值时上下各留 1，避免画成一条贴边的直线。
  const values = points.map((p) => p.value)
  const rawMin = values.length > 0 ? Math.min(...values) : 0
  const rawMax = values.length > 0 ? Math.max(...values) : 0
  const yMin = rawMax === rawMin ? rawMax - 1 : rawMin
  const yMax = rawMax === rawMin ? rawMax + 1 : rawMax

  // 刻度短格式：k 级别压缩，其余保留一位小数（整数则不带小数点）
  const fmtShort = (v: number): string => {
    if (Math.abs(v) >= 1000) return `${(v / 1000).toFixed(1)}k`
    return Number.isInteger(v) ? String(v) : v.toFixed(1)
  }
  // 当前悬停的时间点索引；-1 表示没有悬停（显示「最新」而不是某个历史点）
  const [hoverIndex, setHoverIndex] = useState(-1)
  const hoverPoint = hoverIndex >= 0 ? points[hoverIndex] : undefined

  const fmt = (v: number) => (formatValue ? formatValue(v) : v.toFixed(1))
  const fmtTime =
    formatTime ??
    ((tsMs: number) =>
      new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit' }).format(new Date(tsMs)))

  // 触发元素：有 to 时是 <a>（可点 + 可悬浮），否则退化为普通 div（仅悬浮）。
  // 两种形态都必须是**单个** DOM 子元素，asChild 才合并得下去。
  // className 必须在这里合并（而非外层再包一层），否则包出来的 div 会成为
  // 网格的直接子项、把作为 Trigger 的 <a> 挤成非直系子节点，悬浮事件再次失效。
  const trigger =
    to !== undefined ? (
      <Link
        to={to}
        aria-label={ariaLabel}
        className={cn(
          'block rounded-lg outline-none transition-opacity hover:opacity-95 focus-visible:ring-2 focus-visible:ring-ring/40',
          className,
        )}
      >
        {children}
      </Link>
    ) : (
      <div className={cn('rounded-lg', className)}>{children}</div>
    )

  return (
    <HoverCard.Root openDelay={180} closeDelay={80}>
      <HoverCard.Trigger asChild>{trigger}</HoverCard.Trigger>
      <HoverCard.Portal>
        <HoverCard.Content
          sideOffset={8}
          collisionPadding={12}
          // 浮层本身不再整体是链接：内部有按时间点的独立链接，嵌套 <a> 非法
          className={cn(
            'z-50 w-[268px] rounded-xl border border-border bg-card p-3 shadow-pop',
            'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95',
            'data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95',
          )}
        >
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-[11.5px] font-medium text-ink-3">{title}</span>
            {/* 标题右侧随悬停切换：悬停某个时间点时显示该点的时间与数值，
                未悬停时显示最新值。这样「看某一点的详细数据」不需要额外弹层。 */}
            {hoverPoint !== undefined ? (
              <span className="text-[13px] font-bold text-ink-1 tnum">
                {fmtTime(hoverPoint.tsMs)}
                <span className="ml-1.5 text-[11px] font-medium text-ink-3">
                  {fmt(hoverPoint.value)}
                  {unit !== undefined && unit}
                </span>
              </span>
            ) : last !== undefined ? (
              <span className="text-[13px] font-bold text-ink-1 tnum">
                {fmt(last.value)}
                {unit !== undefined && <span className="ml-0.5 text-[10.5px] font-medium text-ink-4">{unit}</span>}
              </span>
            ) : null}
          </div>

          {points.length === 0 ? (
            // 无时序点时：说明文字 + 明细行。
            //
            // 之前这里只渲染 noDataText，把 rows 一并跳过了——于是「没有曲线」的卡
            // （如待审批：给的是按风险拆分的构成，而不是时间序列）浮层里空无一物，
            // 只剩一句「没有采样点」，看起来像坏掉。曲线可以没有，明细不该丢。
            <div className="mt-2 grid gap-2">
              <p className="text-[11px] leading-relaxed text-ink-4">{noDataText}</p>
              {rows.length > 0 && (
                <dl className="grid gap-1 border-t border-border pt-2">
                  {rows.map((r) => (
                    <div className="flex items-baseline justify-between gap-3" key={r.label}>
                      <dt className="text-[11px] text-ink-4">{r.label}</dt>
                      <dd className="text-[11px] font-semibold text-ink-2 tnum">{r.value}</dd>
                    </div>
                  ))}
                </dl>
              )}
            </div>
          ) : (
            <>
              <div className="mt-2 flex gap-1.5">
                {/*
                  纵轴：min / mid / max 三点标度。
                  没有它，「曲线在 12 到 13 之间抖」和「在 0 到 20 之间抖」看起来一模一样——
                  而后者才是真问题。刻度值取整处理，避免出现 12.37 这类读不出意义的数字。
                */}
                <div className="flex shrink-0 flex-col justify-between text-[9px] leading-none text-ink-4 tnum">
                  {[yMax, (yMax + yMin) / 2, yMin].map((v, i) => (
                    <span key={i}>{fmtShort(v)}</span>
                  ))}
                </div>

                <div className="relative min-w-0 flex-1">
                  <svg
                    viewBox={`0 0 ${String(VW)} ${String(VH)}`}
                    className="w-full"
                    height={VH}
                    role="img"
                    aria-label={title}
                  >
                    {/* 网格：上/中/下三条水平参考线，与左侧刻度对齐 */}
                    {[0, 0.5, 1].map((r) => (
                      <line
                        key={r}
                        x1={0}
                        x2={VW}
                        y1={PAD + r * (VH - PAD * 2)}
                        y2={PAD + r * (VH - PAD * 2)}
                        stroke="var(--border)"
                        strokeWidth={0.5}
                        strokeOpacity={0.6}
                      />
                    ))}
                    {/* 面积填充：只作视觉衬托，透明度压到很低，避免小图里过重 */}
                    {path !== '' && (
                      <>
                        <path
                          d={`${path} L${String(VW)},${String(VH)} L0,${String(VH)} Z`}
                          fill={color}
                          fillOpacity={0.12}
                        />
                        <path d={path} fill="none" stroke={color} strokeWidth={1.75} strokeLinejoin="round" />
                      </>
                    )}
                    {/* 点标记让单点采样可见；多点时也只作轻量落点，不喧宾夺主。 */}
                    {points.map((p) => (
                      <circle
                        key={p.tsMs}
                        cx={xOfTs(p.tsMs, points)}
                        cy={yOfValue(p.value, points)}
                        r={1.6}
                        fill={color}
                      />
                    ))}
                    {/* 悬停指示竖线：让「我正在看哪个点」有明确落点 */}
                    {hoverIndex >= 0 && (
                      <line
                        x1={xOfTs(points[hoverIndex]?.tsMs ?? 0, points)}
                        x2={xOfTs(points[hoverIndex]?.tsMs ?? 0, points)}
                        y1={0}
                        y2={VH}
                        stroke="var(--border)"
                        strokeWidth={1}
                        strokeDasharray="2 2"
                      />
                    )}
                  </svg>

                  {/* 触摸/点击热区：每个数据点按时间边界一个透明区域。有下钻目标时用 <a>；
                      无目标时只是 hover 指示层，不能渲染成看似可点的 button。 */}
                  <div className="absolute inset-0">
                  {points.map((p, i) => {
                    const label = `${fmtTime(p.tsMs)} · ${fmt(p.value)}${unit ?? ''}`
                    const x = xOfTs(p.tsMs, points)
                    const prevX = i === 0 ? undefined : xOfTs(points[i - 1]?.tsMs ?? p.tsMs, points)
                    const nextX = i === points.length - 1 ? undefined : xOfTs(points[i + 1]?.tsMs ?? p.tsMs, points)
                    const left = prevX === undefined ? 0 : (prevX + x) / 2
                    const right = nextX === undefined ? VW : (x + nextX) / 2
                    const hotzoneStyle = { left: `${String((left / VW) * 100)}%`, width: `${String(((right - left) / VW) * 100)}%` }
                    const cls =
                      'absolute top-0 block h-full cursor-pointer hover:bg-brand-50/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring'
                    return pointHref !== undefined ? (
                      <Link
                        key={p.tsMs}
                        to={pointHref(p)}
                        title={label}
                        aria-label={label}
                        className={cls}
                        style={hotzoneStyle}
                        onMouseEnter={() => {
                          setHoverIndex(i)
                        }}
                        onMouseLeave={() => {
                          setHoverIndex(-1)
                        }}
                        onFocus={() => {
                          setHoverIndex(i)
                        }}
                        onBlur={() => {
                          setHoverIndex(-1)
                        }}
                      />
                    ) : (
                      <span
                        key={p.tsMs}
                        title={label}
                        aria-hidden="true"
                        className={cls}
                        style={hotzoneStyle}
                        onMouseEnter={() => {
                          setHoverIndex(i)
                        }}
                        onMouseLeave={() => {
                          setHoverIndex(-1)
                        }}
                      />
                    )
                  })}
                  </div>
                </div>
              </div>

              {/* 横轴：首 / 中 / 尾三个时间点。没有它无法判断「这段抖动是刚发生的还是半小时前」。
                  与图形同宽（左刻度已占位，故此处用同样的 flex-1 容器对齐）。 */}
              <div className="mt-0.5 flex gap-1.5">
                <span className="shrink-0" style={{ width: '1.6rem' }} aria-hidden />
                <div className="flex min-w-0 flex-1 justify-between text-[9px] leading-none text-ink-4 tnum">
                  <span>{fmtTime(points[0]?.tsMs ?? 0)}</span>
                  <span>{fmtTime(points[Math.floor((points.length - 1) / 2)]?.tsMs ?? 0)}</span>
                  <span>{fmtTime(points[points.length - 1]?.tsMs ?? 0)}</span>
                </div>
              </div>

              <dl className="mt-2 grid gap-1 border-t border-border pt-2">
                {rows.map((r) => (
                  <div className="flex items-baseline justify-between gap-3" key={r.label}>
                    <dt className="text-[11px] text-ink-4">{r.label}</dt>
                    <dd className="text-[11px] font-semibold text-ink-2 tnum">{r.value}</dd>
                  </div>
                ))}
              </dl>

              {/* 提示可点：没有 pointHref 时不该让用户以为点了会有反应 */}
              {pointHref !== undefined && (
                <p className="mt-2 text-[10.5px] leading-snug text-ink-4">
                  {hintText ?? '悬停查看某一时刻，点击可带该时间点下钻'}
                </p>
              )}
            </>
          )}
        </HoverCard.Content>
      </HoverCard.Portal>
    </HoverCard.Root>
  )
}
