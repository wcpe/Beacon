// 全站路由与导航信息架构配置（真源：docs/UX.md §2）：
// 全站路由与导航信息架构配置（真源：docs/UX.md §2）：
// 顶层运维总览与全局审批 + 集群 / 可观测 / 交付 / 接入与自动化 / 系统五大域，共 27 页。
// 后续页面 agent 只改 src/pages/ 下自己的页面文件与 src/i18n/ 下所属域资源文件，勿改本文件结构。
import type { ComponentType } from 'react'
import {
  Activity,
  Archive,
  BellRing,
  Bot,
  Boxes,
  Cable,
  ChartLine,
  ClipboardCheck,
  Copy,
  FileSliders,
  FolderArchive,
  GitPullRequestArrow,
  Globe,
  HeartPulse,
  History,
  KeyRound,
  Layers,
  DoorOpen,
  LayoutDashboard,
  MessagesSquare,
  Plug,
  RefreshCw,
  ScrollText,
  Server,
  Settings,
  SquareTerminal,
  Workflow,
  type LucideIcon,
} from 'lucide-react'

import ConflictNavBadge from './shell/conflict-nav-badge'
import AlertEventsPage from './pages/alert-events'
import AgentSettingsPage from './pages/agent-settings'
import ApprovalNavBadge from './shell/approval-nav-badge'
import ApprovalsPage from './pages/approvals'
import ApiKeysPage from './pages/api-keys'
import McpClientsPage from './pages/mcp-clients'
import McpInvocationsPage from './pages/mcp-invocations'
import AssetsPage from './pages/assets'
import AuditsPage from './pages/audits'
import ChangesPage from './pages/changes'
import ChangesHistoryPage from './pages/changes-history'
import CommandsPage from './pages/commands'
import ConfigHistoryPage from './pages/config-history'
import ConnectionsPage from './pages/connections'
import MessagesPage from './pages/messages'
import ConfigsPage from './pages/configs'
import DashboardPage from './pages/dashboard'
import IdentityConflictsPage from './pages/identity-conflicts'
import LobbyClustersPage from './pages/lobby-clusters'
import EnvsPage from './pages/envs'
import NamespacesPage from './pages/namespaces'
import ServersPage from './pages/servers'
import ServiceAnalysisPage from './pages/service-analysis'
import SettingsPage from './pages/settings'
import SystemPage from './pages/system'
import SystemVersionPage from './pages/system-version'
import TopologyPage from './pages/topology'
import ZonesPage from './pages/zones'

export interface NavPage {
  // 路由路径（与 UX.md §2 一致）
  path: string
  // 页面标题的 i18n 键（nav 域，侧栏与页面骨架共用）
  titleKey: string
  // 侧栏图标
  icon: LucideIcon
  // 页面组件
  Component: ComponentType
  // 可选：侧栏项右侧徽标组件（如身份冲突红点计数，FR-177）；无则不渲染
  Badge?: ComponentType
  // 可选：本页属于「配置下发能力」域（FR-284）。为 true 时页面入口随
  // features.config-delivery.enabled 开关收敛：关闭时侧栏不渲染、路由不注册、
  // 命令面板不列出（见 use-feature-gates.ts 与 app-shell.tsx）。
  //   - 配置中心 /configs
  //   - 文件资产 /assets
  //   - 变更单 /changes 与 /changes/history
  // 刻意**不含** /approvals（审批是全局闸门，配置能力关闭后仍需处理其它域的历史审批）
  // 与 /servers、/topology 等六项核心能力页面。
  configDelivery?: true
  // 可选：本页是「关闭态只读历史视图」（FR-285，spec §9.3）。
  //
  // 只有配置能力关闭、且 features.config-delivery.read-only-gateway=true 时才出现；
  // 能力开启时它**反而是隐藏的**（那时 /configs 等页面更好用）。
  // 与 configDelivery 互斥：一个是「完整能力下的写页面」，一个是「关闭态下的读页面」。
  readOnlyHistory?: true
}

export interface NavGroup {
  // 大域分组标题的 i18n 键（nav.groups 域）
  titleKey: string
  // 组内页面（顺序即侧栏展示顺序）
  pages: NavPage[]
}

// 运维总览（不属于任何大域）
export const DASHBOARD_PAGE: NavPage = {
  path: '/dashboard',
  titleKey: 'nav.dashboard',
  icon: LayoutDashboard,
  Component: DashboardPage,
}

// 全局审批：顶层导航项（不属任何大域），侧栏带全局 pending 红点。
// 审批是跨域闸门，配置下发能力关闭后仍需处理拓扑 / 身份等域的历史审批，故不受门禁收敛。
export const APPROVALS_PAGE: NavPage = {
  path: '/approvals',
  titleKey: 'nav.approvals',
  icon: ClipboardCheck,
  Component: ApprovalsPage,
  Badge: ApprovalNavBadge,
}

// 顶层页面（无分组标题）：侧栏与命令面板都按此顺序排在五大域之前。
// 顺序即展示顺序：运维总览在前，全局审批紧随其后。
export const TOP_LEVEL_PAGES: NavPage[] = [DASHBOARD_PAGE, APPROVALS_PAGE]

// 五大域分组（集群 / 可观测 / 交付 / 接入与自动化 / 系统）
export const NAV_GROUPS: NavGroup[] = [
  {
    titleKey: 'nav.groups.cluster',
    pages: [
      { path: '/servers', titleKey: 'nav.servers', icon: Server, Component: ServersPage },
      {
        path: '/identity-conflicts',
        titleKey: 'nav.identityConflicts',
        icon: Copy,
        Component: IdentityConflictsPage,
        Badge: ConflictNavBadge,
      },
      { path: '/zones', titleKey: 'nav.zones', icon: Boxes, Component: ZonesPage },
      { path: '/lobby-clusters', titleKey: 'nav.lobbyClusters', icon: DoorOpen, Component: LobbyClustersPage },
      { path: '/topology', titleKey: 'nav.topology', icon: Workflow, Component: TopologyPage },
      { path: '/envs', titleKey: 'nav.envs', icon: Layers, Component: EnvsPage },
      { path: '/namespaces', titleKey: 'nav.namespaces', icon: Globe, Component: NamespacesPage },
    ],
  },
  {
    titleKey: 'nav.groups.observability',
    pages: [
      {
        path: '/service-analysis',
        titleKey: 'nav.serviceAnalysis',
        icon: ChartLine,
        Component: ServiceAnalysisPage,
      },
      { path: '/connections', titleKey: 'nav.connections', icon: Cable, Component: ConnectionsPage },
      { path: '/messages', titleKey: 'nav.messages', icon: MessagesSquare, Component: MessagesPage },
      { path: '/commands', titleKey: 'nav.commands', icon: SquareTerminal, Component: CommandsPage },
      { path: '/audits', titleKey: 'nav.audits', icon: ScrollText, Component: AuditsPage },
      { path: '/alert-events', titleKey: 'nav.alertEvents', icon: BellRing, Component: AlertEventsPage },
    ],
  },
  {
    titleKey: 'nav.groups.delivery',
    pages: [
      // 以下三页（+ 交付历史子页）属配置下发能力（FR-284），关闭时整组从侧栏与路由消失。
      {
        path: '/assets',
        titleKey: 'nav.assets',
        icon: FolderArchive,
        Component: AssetsPage,
        configDelivery: true,
      },
      {
        path: '/configs',
        titleKey: 'nav.configs',
        icon: FileSliders,
        Component: ConfigsPage,
        configDelivery: true,
      },
      {
        path: '/changes',
        titleKey: 'nav.changes',
        icon: GitPullRequestArrow,
        Component: ChangesPage,
        configDelivery: true,
      },
      {
        path: '/changes/history',
        titleKey: 'nav.changesHistory',
        icon: History,
        Component: ChangesHistoryPage,
        configDelivery: true,
      },
      // 关闭态只读历史（FR-285，spec §9.3）：只在「配置能力关闭 + read-only-gateway 开启」时出现。
      // 能力开启时它反而隐藏——那时上面几页已覆盖同样的信息且功能更全。
      {
        path: '/config-history',
        titleKey: 'nav.configHistory',
        icon: Archive,
        Component: ConfigHistoryPage,
        readOnlyHistory: true,
      },
    ],
  },
  {
    titleKey: 'nav.groups.accessAutomation',
    pages: [
      // Agent 接入与配置排在自动化组首位，便于从接入入口继续处理 MCP 流程。
      {
        path: '/agent-settings',
        titleKey: 'nav.agentSettings',
        icon: Bot,
        Component: AgentSettingsPage,
      },
      { path: '/mcp-clients', titleKey: 'nav.mcpClients', icon: Plug, Component: McpClientsPage },
      {
        path: '/mcp-invocations',
        titleKey: 'nav.mcpInvocations',
        icon: Activity,
        Component: McpInvocationsPage,
      },
    ],
  },
  {
    titleKey: 'nav.groups.system',
    pages: [
      { path: '/settings', titleKey: 'nav.settings', icon: Settings, Component: SettingsPage },
      { path: '/system', titleKey: 'nav.system', icon: HeartPulse, Component: SystemPage },
      {
        path: '/system/version',
        titleKey: 'nav.systemVersion',
        icon: RefreshCw,
        Component: SystemVersionPage,
      },
      { path: '/api-keys', titleKey: 'nav.apiKeys', icon: KeyRound, Component: ApiKeysPage },
    ],
  },
]

// 全部页面的扁平列表（路由注册 / 标题解析用）：顶层页 + 四大域全部页，各页只出现一次（避免重复注册路由）
export const ALL_PAGES: NavPage[] = [...TOP_LEVEL_PAGES, ...NAV_GROUPS.flatMap((group) => group.pages)]

