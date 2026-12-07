// 服务分析页（/service-analysis）：左右分栏——左侧吸顶服务器选择列（可搜索多选，固定不随右侧滚），
// 右侧主区分「指标时序 / 数据对比 / 调度决策 / 健康快照」板块（吸顶切换常驻）。指标时序 / 数据对比 /
// 健康快照选服即时出图；调度决策自带时间窗与筛选、不依赖左侧选服。支持 ?view= 定位板块
//（dashboard 调度概览下钻入口）。选中服务器经 localStorage 持久化，刷新恢复。
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { GitCompareArrows, History, MousePointerClick, TrendingUp, Workflow } from 'lucide-react'

import { cn } from '@beacon/ui'

import {
  setServiceAnalysisSelected,
  useServiceAnalysisSelected,
} from '../state/service-analysis-selection'
import PageTitle from '../shell/page-title'
import { fetchHealthList } from '../api/metrics'
import ComparePanel from './service-analysis/compare-panel'
import DecisionsPanel from './service-analysis/decisions-panel'
import ServerPicker from './service-analysis/server-picker'
import SeriesPanel from './service-analysis/series-panel'
import SnapshotsPanel from './service-analysis/snapshots-panel'

type MetricKey = 'cpu' | 'tps' | 'mem' | 'online'
// 右侧区板块：指标时序 / 数据对比 / 调度决策 / 健康快照
const PANEL_TABS = ['series', 'compare', 'decisions', 'snapshots'] as const
type PanelTab = (typeof PANEL_TABS)[number]

// 校验 URL ?view= 参数是否为合法板块名
function isPanelTab(value: string | null): value is PanelTab {
  return value !== null && (PANEL_TABS as readonly string[]).includes(value)
}

export default function ServiceAnalysisPage() {
  const { t } = useTranslation()
  const [searchParams] = useSearchParams()
  // 从持久化恢复上次选中；toggle/clear 同步写回 localStorage
  const persistedIds = useServiceAnalysisSelected()
  const selected = useMemo(() => new Set(persistedIds), [persistedIds])
  // 首次进入且没有任何持久化选中时，默认选中第一台在线服务器。
  //
  // 为什么要有这个默认：本页四大板块都依赖「选了服才有内容」，未选时整片都是
  // 「请选择服务器」的提示——用户进来只看到空壳，还得自己去找选择器。
  // 默认落一台最常用的（在线、可调度优先），让页面一进来就有真实数据，
  // 又不至于把用户的上次选择覆盖掉（仅在持久化为空时生效）。
  //
  // ## 只在首次挂载兜底一次
  //
  // 若把「持久化为空就填充」写成持续生效的副作用，用户点「清空选择」后会立刻
  // 被重新填上一台——清空这个动作等于失效。所以用 ref 记住「本次挂载是否已经
  // 兜过底」，只做一次。
  const bootstrappedRef = useRef(false)
  const bootstrapServers = useQuery({
    queryKey: ['service-analysis', 'bootstrap-server'],
    queryFn: () => fetchHealthList({ pageSize: 50 }),
    // 已有持久化选中就不必再拉
    enabled: persistedIds.length === 0 && !bootstrappedRef.current,
    staleTime: 60_000,
  })
  useEffect(() => {
    if (bootstrappedRef.current) return
    if (persistedIds.length > 0) {
      bootstrappedRef.current = true
      return
    }
    const items = bootstrapServers.data?.items ?? []
    if (items.length === 0) return
    // 优先在线且可调度的，次选任意一台：默认值要「大概率有意义」，但仍保证必定落一个
    // items 已判非空，故 pick 必有一个值：三段回退最终落在 items[0]
    const pick =
      items.find((i) => i.schedulable) ??
      items.find((i) => i.level !== 'unhealthy') ??
      items[0]
    bootstrappedRef.current = true
    setServiceAnalysisSelected([pick.serverId])
  }, [persistedIds, bootstrapServers.data])

  const [metric, setMetric] = useState<MetricKey>('cpu')
  const [step, setStep] = useState(60)
  // 精确时间点（KPI 趋势点下钻）：有值时以该时刻为中心开窗，见 SeriesPanel.anchorMs
  const initialAnchorMs = (() => {
    const raw = searchParams.get('at')
    if (raw === null || raw.trim() === '') return undefined
    const asNumber = Number(raw)
    const ms = Number.isFinite(asNumber) ? asNumber : Date.parse(raw)
    return Number.isFinite(ms) && ms > 0 ? ms : undefined
  })()
  // 初始板块可由 ?view= 指定（如 dashboard 调度概览下钻到调度决策）
  const [tab, setTab] = useState<PanelTab>(() => {
    const view = searchParams.get('view')
    return isPanelTab(view) ? view : 'series'
  })

  // 选服集合由 ServerPicker 按服务端分页维护；这里不能拿首批页面剪掉后续已选项。
  const toggle = (serverId: string) => {
    const next = new Set(selected)
    if (next.has(serverId)) {
      next.delete(serverId)
    } else {
      next.add(serverId)
    }
    setServiceAnalysisSelected(next)
  }

  const clearSelected = () => {
    setServiceAnalysisSelected([])
  }

  // 选中项即业务集合；当前页未加载时仍必须继续驱动分析与对比。
  const serverIds = persistedIds

  return (
    <section className="grid gap-4">
      {/* 页面级 h1（sr-only）：本页无可见大标题，只补语义，不参与布局 */}
      <PageTitle titleKey="nav.serviceAnalysis" />
      {/* 左侧选择列（固定宽度吸顶）+ 右侧主区（占剩余宽度） */}
      <div className="grid gap-4 lg:grid-cols-[17rem_minmax(0,1fr)] xl:grid-cols-[19rem_minmax(0,1fr)]">
        <ServerPicker selected={selected} onToggle={toggle} onClear={clearSelected} />
        <div className="min-w-0">
          <div className="grid gap-3">
            {/* 板块切换（吸顶常驻）：调度决策不依赖选服，未选服也可直达 */}
            <div className="sticky top-0 z-20 -mx-1 flex flex-wrap gap-1 bg-surface-2/95 px-1 py-1 backdrop-blur supports-backdrop-filter:bg-surface-2/80">
              <PanelTabButton
                active={tab === 'series'}
                onClick={() => {
                  setTab('series')
                }}
                icon={<TrendingUp className="size-4" />}
                label={t('observability.serviceAnalysis.tabSeries')}
              />
              <PanelTabButton
                active={tab === 'compare'}
                onClick={() => {
                  setTab('compare')
                }}
                icon={<GitCompareArrows className="size-4" />}
                label={t('observability.serviceAnalysis.tabCompare')}
              />
              <PanelTabButton
                active={tab === 'decisions'}
                onClick={() => {
                  setTab('decisions')
                }}
                icon={<Workflow className="size-4" />}
                label={t('observability.serviceAnalysis.tabDecisions')}
              />
              <PanelTabButton
                active={tab === 'snapshots'}
                onClick={() => {
                  setTab('snapshots')
                }}
                icon={<History className="size-4" />}
                label={t('observability.serviceAnalysis.tabSnapshots')}
              />
            </div>
            {tab === 'series' &&
              (serverIds.length === 0 ? (
                <PickHint text={t('observability.serviceAnalysis.pickHint')} />
              ) : (
                <SeriesPanel
                  serverIds={serverIds}
                  metric={metric}
                  onMetricChange={setMetric}
                  step={step}
                  onStepChange={setStep}
                  anchorMs={initialAnchorMs}
                />
              ))}
            {tab === 'compare' &&
              (serverIds.length === 0 ? (
                <PickHint text={t('observability.serviceAnalysis.pickHint')} />
              ) : (
                <ComparePanel serverIds={serverIds} />
              ))}
            {tab === 'decisions' && <DecisionsPanel />}
            {tab === 'snapshots' &&
              (serverIds.length === 0 ? (
                <PickHint text={t('observability.serviceAnalysis.pickHintSnapshots')} />
              ) : (
                <SnapshotsPanel serverIds={serverIds} />
              ))}
          </div>
        </div>
      </div>
    </section>
  )
}

// 未选服引导（虚线空态框）：依赖选服的板块在选服前的占位
function PickHint({ text }: { text: string }) {
  return (
    <div className="flex items-center gap-2.5 rounded-xl border border-dashed border-border bg-card/60 px-4 py-16 text-sm text-ink-3">
      <MousePointerClick className="size-4 shrink-0 text-ink-4" />
      {text}
    </div>
  )
}

// 板块切换按钮（指标时序 / 数据对比 / 调度决策 / 健康快照）：激活态品牌底色高亮，role=tab 便于测试与无障碍定位。
function PanelTabButton({
  active,
  onClick,
  icon,
  label,
}: {
  active: boolean
  onClick: () => void
  icon: ReactNode
  label: string
}) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-[13px] font-medium transition-colors',
        active ? 'bg-brand text-white shadow-sm' : 'text-ink-3 hover:bg-brand-50/60 hover:text-brand-700',
      )}
    >
      {icon}
      {label}
    </button>
  )
}
