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
import { fetchAllHealthList } from '../api/metrics'
import { useObservationScopeQuery } from '../features/env/use-env-scope'
import { compositeKeyOf } from '../features/shared/composite-server-key'
import ComparePanel from './service-analysis/compare-panel'
import DecisionsPanel from './service-analysis/decisions-panel'
import ServerPicker from './service-analysis/server-picker'
import SeriesPanel from './service-analysis/series-panel'
import SnapshotsPanel from './service-analysis/snapshots-panel'

type MetricKey = 'cpu' | 'tps' | 'mem' | 'online'
const METRIC_KEYS: readonly MetricKey[] = ['cpu', 'tps', 'mem', 'online']

function parseMetricKey(value: string | null): MetricKey | null {
  return METRIC_KEYS.includes(value as MetricKey) ? (value as MetricKey) : null
}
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
  const urlMetric = parseMetricKey(searchParams.get('metric'))
  const [metric, setMetric] = useState<MetricKey>(urlMetric ?? 'cpu')
  useEffect(() => {
    if (urlMetric !== null) {
      setMetric(urlMetric)
    }
  }, [urlMetric])
  // 深链 ?serverIds=a,b 是**本次导航的临时选服**（首页 KPI 下钻），绝不写入持久化存储——
  // 否则点开一次集群趋势就会把用户平时保存的对比选服整组冲掉。
  // 用户在此基础上手动增删时，toggle/clear 会把临时集合作物显式选择持久化（见下方注释）。
  const urlServerIds = searchParams.get('serverIds')
  const deepLinkIds = useMemo(() => {
    if (urlServerIds === null) return null
    return urlServerIds.split(',').map((id) => id.trim()).filter((id) => id !== '')
  }, [urlServerIds])
  const bootstrappedRef = useRef(false)

  // 首次进入且没有任何持久化选中时，默认选中第一台在线子服；
  // 只在本次挂载兜底一次，用户手动清空后不得立即回填。
  // 必须拉全量健康列表再挑：列表按 namespace+serverId 排序分页，首批 50 台可能全是
  // 失联服（lost 视图 score=0、不可调度但仍占位），此时线上子服排在后面也必须被选中。
  const scopeQuery = useObservationScopeQuery()
  const bootstrapServers = useQuery({
    queryKey: ['service-analysis', 'bootstrap-server', scopeQuery],
    queryFn: () => fetchAllHealthList(scopeQuery),
    enabled: persistedIds.length === 0 && deepLinkIds === null && !bootstrappedRef.current,
    staleTime: 60_000,
  })
  useEffect(() => {
    if (bootstrappedRef.current || deepLinkIds !== null) return
    if (persistedIds.length > 0) {
      bootstrappedRef.current = true
      return
    }
    const items = bootstrapServers.data ?? []
    if (items.length === 0) return
    // 与左侧选服器的「正常候选」同口径：在线子服优先（schedulable 隐含非失联），
    // 其后依次放宽到非失莲子服、任意可调度、任意非 unhealthy；全失联时不选（首台占位没有分析价值）。
    const pick =
      items.find((i) => i.kind === 'backend' && i.schedulable) ??
      items.find((i) => i.kind === 'backend' && i.level === 'healthy') ??
      items.find((i) => i.kind === 'backend' && i.level !== 'unhealthy') ??
      items.find((i) => i.schedulable) ??
      items.find((i) => i.level !== 'unhealthy')
    bootstrappedRef.current = true
    if (pick !== undefined) {
      // 复合键持久化（FR-287）：跨 namespace 同名服下兜底首选项也必须精确到本 namespace
      setServiceAnalysisSelected([compositeKeyOf(pick.namespaceId, pick.serverId)])
    }
  }, [persistedIds, bootstrapServers.data, deepLinkIds])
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

  // 用户显式增删 / 清空后接管选服：深链临时集合只作初始基底，
  // 否则深链态下勾选和清空永远被 URL 顶掉、操作毫无效果。
  const [userTouched, setUserTouched] = useState(false)
  // 生效选服：未被用户接管前深链临时集合优先；无深链时用持久化集合。
  const effectivePersisted = userTouched ? persistedIds : (deepLinkIds ?? persistedIds)
  const selected = useMemo(() => new Set(effectivePersisted), [effectivePersisted])

  // 选服集合由 ServerPicker 按服务端分页维护；这里不能拿首批页面剪掉后续已选项。
  // 深链态下用户手动增删 = 显式选择行为，以当前生效集合为基底持久化（此后即使离开深链也保留）。
  const toggle = (serverId: string) => {
    const next = new Set(selected)
    if (next.has(serverId)) {
      next.delete(serverId)
    } else {
      next.add(serverId)
    }
    setUserTouched(true)
    setServiceAnalysisSelected(next)
  }

  const clearSelected = () => {
    setUserTouched(true)
    setServiceAnalysisSelected([])
  }

  // 选中项即业务集合；当前页未加载时仍必须继续驱动分析与对比。
  const serverIds = effectivePersisted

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
