// 系统域响应契约：控制面健康、版本与更新、密钥、运维设置。
// 沿用 docs/API.md Legacy /admin/v1 契约形状。

/** GET /admin/v1/system/status 响应（Legacy 形状） */
export interface SystemStatus {
  version: string
  startedAt: string
  uptimeSeconds: number
  db: { connected: boolean; error?: string }
  onlineInstances: number
  samplerEnabled: boolean
  runtime: { goroutines: number; heapAlloc: number; heapSys: number }
  cpuAvailable: boolean
  cpuPercent: number
  /**
   * 配置下发能力是否开启（FR-284，启动项）。前端据此收敛菜单与路由：
   * false（默认）时不渲染配置 / 资产 / 变更单入口，直接访问其 URL 也不注册路由。
   *
   * 可选是**刻意的加性演进**：老控制面 / 老 mock 不返回本字段时按 `undefined` 处理，
   * 前端一律按「关闭」对待（fail-closed）——宁可少显示入口，也不要在真关掉的实例上
   * 露出一个点进去就 404 的菜单。
   */
  configDeliveryEnabled?: boolean
  /**
   * 关闭态是否保留只读历史查询（FR-285，启动项）。仅当 `configDeliveryEnabled=false`
   * 且控制面的 `features.config-delivery.read-only-gateway=true`（默认）时为 true。
   *
   * 前端据此渲染「历史查看」入口：此时 GET 端点可用（查历史版本 / 变更单 / 资产索引），
   * 但所有写操作回 404。若为 false，连历史都不可达，行为与「从未实现过」一致。
   *
   * 同样是可选加性字段：未返回时按 false（不渲染只读入口，fail-closed）。
   */
  configDeliveryReadOnly?: boolean
  /**
   * 项目级开发模式启动项是否开启。用于管理台和其他只读展示；
   * 它是启动期快照，运行期不热改，也不授予额外权限。
   */
  developmentMode?: boolean
}

/** GET /admin/v1/system/observability 响应（Legacy 形状） */
export interface SystemObservability {
  dbPool: {
    maxOpenConnections: number
    openConnections: number
    inUse: number
    idle: number
    waitCount: number
    waitDurationMs: number
  }
  longpoll: { config: number; file: number; topology: number; command: number; total: number }
  registryByStatus: Record<string, number>
  registryTotal: number
  commandByStatus: Record<string, number>
}

/** GET /admin/v1/system/update-check 响应（Legacy 形状） */
export interface UpdateCheck {
  status: 'ok' | 'check-failed'
  failureReason?: string
  currentVersion: string
  channel: 'stable'
  hasUpdate: boolean
  isDevBuild: boolean
  latestVersion: string
  releaseNotes: string
  releaseUrl: string
  publishedAt: string
  checkedAt: string
  cacheExpiresAt: string
}

export type UpdatePhase = 'idle' | 'checking' | 'downloading' | 'verifying' | 'staging' | 'ready-restart' | 'failed'

/** GET /admin/v1/system/update 响应（更新进度内存态） */
export interface UpdateProgress {
  phase: UpdatePhase
  percent: number
  targetVersion: string
  error: string
  rollbackAvailable: boolean
}

/** API 密钥列表项（无明文 / 哈希） */
export interface ApiKeyItem {
  id: number
  name: string
  role: 'full' | 'readonly'
  keyPrefix: string
  status: 'active' | 'expired' | 'revoked'
  createdAt: string
  expiresAt: string | null
  lastUsedAt: string | null
}

/** 运维设置项 */
export interface SettingItem {
  key: string
  value: string
  valueType: 'int' | 'bool' | 'string'
  default: string
  desc: string
  isStartup: boolean
  /** 是否须填写原因并提交统一审批，由服务端设置白名单决定。 */
  dangerous: boolean
}
