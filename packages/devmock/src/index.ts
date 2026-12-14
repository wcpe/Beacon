// @beacon/devmock 入口（FR-159 全域 mock 数据层）：
// 聚合各域 handlers 供浏览器（msw/browser worker）与 Node 测试端（msw/node setupServer）共用；
// 四态场景（empty/normal/huge/error）由 scenario.ts 提供，数据仓按场景惰性构建、切换即重置（store.ts）。

import { http, HttpResponse, type HttpHandler } from 'msw'
import { identityHandlers } from './domains/identity'
import { namespaceHandlers } from './domains/namespace'
import { zoneAuthorityHandlers } from './domains/zone-authority'
import { lobbyClusterHandlers } from './domains/lobby-cluster'
import { metricsHealthHandlers } from './domains/metrics-health'
import { connectionsMessagesHandlers } from './domains/connections-messages'
import { archiveHandlers } from './domains/archive'
import { configCenterHandlers } from './domains/config-center'
import { fileAssetsHandlers } from './domains/file-assets'
import { deliveryHandlers } from './domains/delivery'
import { approvalHandlers } from './domains/approval'
import { notificationHandlers } from './domains/notification'
import { systemHandlers } from './domains/system'
// 演示版本常量：测试与页面断言引用它，避免版本号变更时断言漂移。
export { DEMO_VERSION, DEMO_NEXT_VERSION } from './domains/system'
import { observabilityHandlers } from './domains/observability'
import { envHandlers } from './domains/env'
import { mcpHandlers } from './domains/mcp'
import { agentSettingsHandlers } from './domains/agent-settings'
import { fallbackHandlers } from './http'

export {
  MOCK_SCENARIOS,
  MOCK_DATA_VOLUMES,
  MOCK_LATENCIES,
  getMockScenario,
  setMockScenario,
  subscribeMockScenario,
  getMockDataVolume,
  getMockDataVolumeCount,
  setMockDataVolume,
  subscribeMockDataVolume,
  getMockLatency,
  getMockLatencyMilliseconds,
  setMockLatency,
  subscribeMockLatency,
} from './scenario'
export type { MockScenario, MockDataVolume, MockLatency } from './scenario'
export { resetMockData } from './store'
export { MOCK_TRACE_ID, errorBody } from './http'
export { BASE_MS } from './support'

// 对外响应契约类型真源已迁至 @beacon/contracts（FR-155 前置）；此处整包 re-export，旧引用不破。
export * from '@beacon/contracts'

// 各域 mock 内部值 / 状态类型（handlers、mock 私有 Row / State）按域再导出，供测试与场景切换复用
export * from './data/cluster'
export * from './domains/identity'
export * from './domains/namespace'
export * from './domains/zone-authority'
export * from './domains/lobby-cluster'
export * from './domains/metrics-health'
export * from './domains/connections-messages'
export * from './domains/archive'
export * from './domains/config-center'
export * from './domains/config-engine'
export * from './domains/config-schema'
export * from './domains/file-assets'
export * from './domains/delivery'
export * from './domains/approval'
export * from './domains/notification'
export * from './domains/system'
export * from './domains/observability'
export * from './domains/env'
export * from './domains/mcp'
export * from './domains/agent-settings'

export interface ControlPlaneStatusFixture {
  phase: string
  release: string
  web: string
}

export const controlPlaneStatusFixture: ControlPlaneStatusFixture = {
  phase: '0.21.x',
  release: 'P1',
  web: 'apps/web',
}

export const controlPlaneStatusPath = '/admin/v1/control-plane/status'

export const controlPlaneHandlers: HttpHandler[] = [
  http.get(controlPlaneStatusPath, () => HttpResponse.json(controlPlaneStatusFixture)),
]

/** 按域分组的 handlers（页面 agent 可按需取用） */
export const domainHandlers = {
  controlPlane: controlPlaneHandlers,
  identity: identityHandlers,
  namespace: namespaceHandlers,
  zoneAuthority: zoneAuthorityHandlers,
  lobbyCluster: lobbyClusterHandlers,
  metricsHealth: metricsHealthHandlers,
  connectionsMessages: connectionsMessagesHandlers,
  archive: archiveHandlers,
  configCenter: configCenterHandlers,
  fileAssets: fileAssetsHandlers,
  delivery: deliveryHandlers,
  approval: approvalHandlers,
  notification: notificationHandlers,
  system: systemHandlers,
  observability: observabilityHandlers,
  env: envHandlers,
  mcp: mcpHandlers,
  agentSettings: agentSettingsHandlers,
} satisfies Record<string, HttpHandler[]>

/** 全量 handlers：浏览器 worker 与 Node setupServer 共用。
    fallbackHandlers 兜底置于末尾——真实 handler 优先命中，未匹配的 /admin|/beacon 才回 JSON 404。 */
export const allHandlers: HttpHandler[] = [...Object.values(domainHandlers).flat(), ...fallbackHandlers]

let controlPlaneWorkerStart: Promise<void> | undefined

/** 浏览器端启动 mock（注册全量 handlers；Node 端为空操作，测试请用 msw/node setupServer） */
export function startControlPlaneMocking(): Promise<void> {
  if (!('window' in globalThis)) {
    return Promise.resolve()
  }

  if (controlPlaneWorkerStart) {
    return controlPlaneWorkerStart
  }

  controlPlaneWorkerStart = import('msw/browser').then(async ({ setupWorker }) => {
    await setupWorker(...allHandlers).start({
      onUnhandledRequest: 'bypass',
      serviceWorker: {
        url: '/mockServiceWorker.js',
      },
    })
  })

  return controlPlaneWorkerStart
}
