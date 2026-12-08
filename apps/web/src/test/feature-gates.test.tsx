// FR-284：配置下发功能总开关的前端收敛验证。
//
// 覆盖三个面（对应 spec §13「前端 IA 收敛」）：
//   1. 侧栏：关闭时配置 / 资产 / 变更单三页不渲染，审批与六项核心能力照旧
//   2. 路由：关闭时直接访问 /configs 等 URL 会被重定向回总览（不是渲染一个取数全失败的页面）
//   3. 门禁纯函数：未返回该字段 / 未加载完 / 老控制面 一律按「关闭」处理（fail-closed）
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { describe, expect, it } from 'vitest'

import type { SystemStatus } from '@beacon/contracts'

import AppShell from '../shell/app-shell'
import DocumentTitle from '../shell/document-title'
import { NAV_GROUPS } from '../routes'
import { CONTROL_PLANE_RESOURCES_QUERY_KEY } from '../shell/use-control-plane-resources'
import {
  featureGatesFromStatus,
  isNavPageVisible,
  visibleNavGroups,
  visiblePages,
} from '../shell/use-feature-gates'
import '../i18n'

/** 构造一份控制面状态；不传 configDeliveryEnabled 即模拟「旧控制面不带该字段」。 */
function status(overrides: Partial<SystemStatus> = {}): SystemStatus {
  return {
    version: 'v0.0.0-test',
    startedAt: '2026-01-01T00:00:00Z',
    uptimeSeconds: 1,
    db: { connected: true },
    onlineInstances: 0,
    samplerEnabled: true,
    runtime: { goroutines: 1, heapAlloc: 1, heapSys: 1 },
    cpuAvailable: true,
    cpuPercent: 0,
    ...overrides,
  }
}

/** 在指定路径下渲染 Shell，并把控制面状态预置为给定值。 */
function renderAt(path: string, systemStatus: SystemStatus): void {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  queryClient.setQueryData(CONTROL_PLANE_RESOURCES_QUERY_KEY, systemStatus)
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <DocumentTitle />
        <AppShell />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** 桌面侧栏作用域（与小屏抽屉内可能重复的导航区分开）。 */
function desktopSidebar(): HTMLElement {
  const el = document.querySelector('[data-slot="desktop-sidebar"]')
  expect(el).not.toBeNull()
  return el as HTMLElement
}

describe('门禁纯函数（FR-284）', () => {
  it('未返回 configDeliveryEnabled 时按关闭处理（老控制面 / 加载中）', () => {
    expect(featureGatesFromStatus(null).configDelivery).toBe(false)
    expect(featureGatesFromStatus(undefined).configDelivery).toBe(false)
    expect(featureGatesFromStatus(status()).configDelivery).toBe(false)
  })

  it('只有显式 true 才算开启（不把真值型字段当开关）', () => {
    expect(featureGatesFromStatus(status({ configDeliveryEnabled: true })).configDelivery).toBe(true)
    expect(featureGatesFromStatus(status({ configDeliveryEnabled: false })).configDelivery).toBe(false)
  })

  it('关闭时配置域四页全部不可见，其余页面不受影响', () => {
    // 关闭 + 只读网关也关：此时连历史都不可达，四页与只读历史页全不出现（FR-284 + FR-285）
    const gates = { configDelivery: false, configDeliveryReadOnly: false }
    const pages = visiblePages(NAV_GROUPS.flatMap((group) => group.pages), gates)
    const paths = pages.map((page) => page.path)
    for (const hidden of ['/configs', '/assets', '/changes', '/changes/history', '/config-history']) {
      expect(paths).not.toContain(hidden)
    }
    // 审批不属配置域：配置能力关闭后仍需处理其它域的历史审批，故必须保留。
    expect(paths).toContain('/approvals')
    // 六项核心能力页面照旧。
    for (const kept of ['/servers', '/zones', '/topology', '/messages', '/audits', '/alert-events']) {
      expect(paths).toContain(kept)
    }
  })

  it('开启时配置域四页全部可见（与现状逐页一致）', () => {
    const gates = { configDelivery: true, configDeliveryReadOnly: false }
    const paths = visiblePages(NAV_GROUPS.flatMap((group) => group.pages), gates).map((page) => page.path)
    for (const shown of ['/configs', '/assets', '/changes', '/changes/history']) {
      expect(paths).toContain(shown)
    }
    // 完整能力下只读历史页反而是多余的（信息已被上面几页覆盖且功能更全）
    expect(paths).not.toContain('/config-history')
  })

  it('visibleNavGroups 不返回空分组', () => {
    // 构造一个「整组都属于配置域」的分组，模拟未来可能出现的纯配置域分组。
    const groups = [
      {
        titleKey: 'nav.groups.delivery',
        pages: NAV_GROUPS.flatMap((group) => group.pages).filter((page) => page.configDelivery === true),
      },
    ]
    expect(visibleNavGroups(groups, { configDelivery: false, configDeliveryReadOnly: false })).toHaveLength(0)
    expect(visibleNavGroups(groups, { configDelivery: true, configDeliveryReadOnly: false })).toHaveLength(1)
  })

  it('isNavPageVisible 只对声明了 configDelivery 的页面生效', () => {
    const configPage = NAV_GROUPS.flatMap((group) => group.pages).find((page) => page.path === '/configs')
    const corePage = NAV_GROUPS.flatMap((group) => group.pages).find((page) => page.path === '/servers')
    expect(configPage).toBeDefined()
    expect(corePage).toBeDefined()
    if (!configPage || !corePage) {
      return
    }
    expect(isNavPageVisible(configPage, { configDelivery: false, configDeliveryReadOnly: false })).toBe(false)
    expect(isNavPageVisible(corePage, { configDelivery: false, configDeliveryReadOnly: false })).toBe(true)
  })
})

describe('关闭态前端收敛（FR-284）', () => {
  it('侧栏不渲染配置 / 资产 / 变更单入口，但保留审批与核心能力', () => {
    renderAt('/dashboard', status({ configDeliveryEnabled: false }))
    const nav = within(desktopSidebar())
    expect(nav.queryByRole('link', { name: '配置中心' })).toBeNull()
    expect(nav.queryByRole('link', { name: '文件资产' })).toBeNull()
    expect(nav.queryByRole('link', { name: '变更单' })).toBeNull()
    expect(nav.queryByRole('link', { name: '交付历史' })).toBeNull()
    // 审批与六项核心能力的入口仍在。
    expect(nav.getByRole('link', { name: '审批' })).toBeInTheDocument()
    expect(nav.getByRole('link', { name: '服务器' })).toBeInTheDocument()
    expect(nav.getByRole('link', { name: '拓扑' })).toBeInTheDocument()
    expect(nav.getByRole('link', { name: '告警事件' })).toBeInTheDocument()
  })

  it('直接访问 /configs 会被重定向回总览（路由未注册）', async () => {
    renderAt('/configs', status({ configDeliveryEnabled: false }))
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 运维总览')
    })
  })

  it('开启态下 /configs 正常渲染为配置中心（对照组）', async () => {
    renderAt('/configs', status({ configDeliveryEnabled: true }))
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 配置中心')
    })
    // 菜单入口也在。
    expect(within(desktopSidebar()).getByRole('link', { name: '配置中心' })).toBeInTheDocument()
  })

  it('关闭态下未匹配路由不会渲染空白页（兜底重定向生效）', async () => {
    renderAt('/changes/history', status({ configDeliveryEnabled: false }))
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 运维总览')
    })
    // 总览页确实渲染出来了，而不是一片空白。
    expect(screen.getByRole('heading', { level: 1 })).toBeInTheDocument()
  })
})

// FR-285（spec §9.3）：关闭态「读留、写绝」在前端的三条落点。
//
// 这三个用例与后端 config_delivery_readonly_test.go 一一对应：
// 后端保证「写端点 404 / 读端点还在」，前端保证「不给用户一个点进去就 404 的入口」。
// 两侧都测是必要的——只测后端会让「后端全对但界面仍是老样子」这件事不被发现。
describe('关闭态只读历史（FR-285）', () => {
  it('只读网关开启时侧栏出现「配置历史」入口、写页面入口不出现', () => {
    renderAt('/dashboard', status({ configDeliveryEnabled: false, configDeliveryReadOnly: true }))
    const nav = within(desktopSidebar())
    // 只读入口在：历史可查是审计追溯的前提（spec §9.3）。
    expect(nav.getByRole('link', { name: '配置历史' })).toBeInTheDocument()
    // 写页面全不在：这些页面里每处按钮在关闭态都是 404。
    expect(nav.queryByRole('link', { name: '配置中心' })).toBeNull()
    expect(nav.queryByRole('link', { name: '文件资产' })).toBeNull()
    expect(nav.queryByRole('link', { name: '变更单' })).toBeNull()
    expect(nav.queryByRole('link', { name: '交付历史' })).toBeNull()
  })

  it('只读网关关闭时连「配置历史」也不出现（彻底不可达）', () => {
    renderAt('/dashboard', status({ configDeliveryEnabled: false, configDeliveryReadOnly: false }))
    const nav = within(desktopSidebar())
    expect(nav.queryByRole('link', { name: '配置历史' })).toBeNull()
    // 核心能力与审批不受这条影响。
    expect(nav.getByRole('link', { name: '服务器' })).toBeInTheDocument()
    expect(nav.getByRole('link', { name: '审批' })).toBeInTheDocument()
  })

  it('能力开启时不渲染只读历史页（那时 /configs 更好用）', () => {
    renderAt('/dashboard', status({ configDeliveryEnabled: true, configDeliveryReadOnly: false }))
    const nav = within(desktopSidebar())
    expect(nav.queryByRole('link', { name: '配置历史' })).toBeNull()
    expect(nav.getByRole('link', { name: '配置中心' })).toBeInTheDocument()
  })

  it('只读网关开启时直接访问 /config-history 能进页面（路由已注册）', async () => {
    renderAt('/config-history', status({ configDeliveryEnabled: false, configDeliveryReadOnly: true }))
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 配置历史')
    })
  })

  it('只读网关关闭时直接访问 /config-history 被重定向回总览（路由未注册）', async () => {
    renderAt('/config-history', status({ configDeliveryEnabled: false, configDeliveryReadOnly: false }))
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 运维总览')
    })
  })
})

// 门禁推导的边界：能力开启时 readOnly 必须被强制压成 false。
//
// 不压的后果：控制面若因某个 bug 同时返回 enabled=true 与 readOnly=true，
// 前端会同时渲染「配置中心」与「配置历史」，两个入口看同一批数据、语义还不一样。
describe('门禁推导的互斥约束（FR-285）', () => {
  it('configDeliveryEnabled=true 时忽略 configDeliveryReadOnly', () => {
    expect(featureGatesFromStatus(status({ configDeliveryEnabled: true, configDeliveryReadOnly: true }))).toEqual({
      configDelivery: true,
      configDeliveryReadOnly: false,
    })
  })

  it('老控制面未返回 readOnly 字段时按 false（fail-closed）', () => {
    expect(featureGatesFromStatus(status({ configDeliveryEnabled: false })).configDeliveryReadOnly).toBe(false)
  })
})

// BUG 回归（评审发现）：门禁加载期间兜底路由不得抢先重定向。
//
// 修复前：`path="*"` 的 Navigate 在门禁 fail-closed 默认值下立即生效——书签 / 刷新直开
// /configs 时 URL 在状态请求返回前就被替换成 /dashboard，能力实际开启也永远回不去。
// 修复后：isLoading 期间兜底渲染空内容等一拍，门禁到达后路由注册、自然命中真实页面。
describe('门禁加载期不重定向（回归）', () => {
  it('直开 /configs 时等待门禁返回，URL 不被替换，能力开启后正常进入页面', async () => {
    // MSW 人为延迟 system/status 响应：划出一段确定的「门禁加载中」窗口。
    // 其余请求 bypass——Shell 首屏其它查询失败与否不影响本用例的判定链路。
    const server = setupServer(
      http.get('*/admin/v1/system/status', async () => {
        await new Promise((resolve) => {
          setTimeout(resolve, 60)
        })
        return HttpResponse.json(status({ configDeliveryEnabled: true }))
      }),
    )
    server.listen({ onUnhandledRequest: 'bypass' })
    try {
      const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      render(
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={['/configs']}>
            <DocumentTitle />
            <AppShell />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      // 加载窗口内：不得被重定向到总览（修复前这里 title 已经是 运维总览）。
      await new Promise((resolve) => {
        setTimeout(resolve, 20)
      })
      expect(document.title).not.toBe('Beacon - 运维总览')
      // 门禁返回后：路由注册、命中 /configs 真实页面。
      await waitFor(() => {
        expect(document.title).toBe('Beacon - 配置中心')
      })
    } finally {
      server.close()
    }
  })
})
