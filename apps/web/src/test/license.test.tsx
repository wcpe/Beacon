// FR-190：站内开源协议页（项目 MIT + 第三方依赖清单）
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it } from 'vitest'

import type { SystemStatus } from '@beacon/contracts'

import licenseData from '../data/third-party-licenses.json'
import { MIT_LICENSE_TEXT } from '../pages/license'
import AppShell from '../shell/app-shell'
import DocumentTitle from '../shell/document-title'
import { CONTROL_PLANE_RESOURCES_QUERY_KEY } from '../shell/use-control-plane-resources'
import { useShellStore } from '../store'
import '../i18n'

// Shell 渲染会读 /admin/v1/system/status 拿功能门禁（FR-284）；本文件不关心
// 开关语义，预置一份开启状态的缓存即可，避免发一个注定失败的请求把门禁留在关闭态。
function enabledFeatureStatus(): SystemStatus {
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
    configDeliveryEnabled: true,
  }
}

function renderAt(path: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(CONTROL_PLANE_RESOURCES_QUERY_KEY, enabledFeatureStatus())
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <DocumentTitle />
        <AppShell />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('开源协议页（FR-190）', () => {
  beforeEach(() => {
    useShellStore.setState({ sidebarCollapsed: false, mobileNavOpen: false })
  })

  it('展示项目 MIT 全文与第三方依赖清单', () => {
    renderAt('/license')
    // 页面身份由浏览器标签标题承担（页眉面包屑已移除，见 docs/UX.md §4）
    expect(document.title).toBe('Beacon - 开源协议')
    const full = document.querySelector('[data-slot="license-full-text"]')
    expect(full).not.toBeNull()
    const body = full?.textContent ?? ''
    expect(body).toContain('MIT License')
    expect(body).toContain('Copyright (c) 2026 wcpe')
    expect(body).toContain('Permission is hereby granted')
    expect(body.replace(/\r\n/g, '\n').trim()).toBe(MIT_LICENSE_TEXT.replace(/\r\n/g, '\n').trim())

    // 依赖清单（单一运行时表）
    expect(document.querySelector('[data-slot="license-deps"]')).not.toBeNull()
    expect(
      screen.getByText(new RegExp(`运行时依赖（${String(licenseData.counts.total)}）`)),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('搜索软件包…')).toBeInTheDocument()
    const firstName = licenseData.groups[0]?.items[0]?.name
    expect(typeof firstName).toBe('string')
    if (typeof firstName !== 'string') {
      throw new Error('license 依赖清单缺少首个软件包名')
    }
    expect(screen.getByText(firstName)).toBeInTheDocument()
    // 不应出现纯类型包
    expect(screen.queryByText('@types/react')).not.toBeInTheDocument()
  })

  it('搜索可过滤依赖表', async () => {
    const user = userEvent.setup()
    renderAt('/license')
    const firstName = licenseData.groups[0]?.items[0]?.name
    expect(typeof firstName).toBe('string')
    if (typeof firstName !== 'string') {
      throw new Error('license 依赖清单缺少首个软件包名')
    }
    const search = screen.getByLabelText('搜索软件包…')
    await user.clear(search)
    await user.type(search, firstName)
    expect(screen.getByText(firstName)).toBeInTheDocument()
    // 搜一个不存在的串
    await user.clear(search)
    await user.type(search, '___no_such_package_xyz___')
    expect(screen.getByText('没有匹配的软件包')).toBeInTheDocument()
  })

  it('从侧栏底栏链进入 /license', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    const desktop = document.querySelector('[data-slot="desktop-sidebar"]')
    expect(desktop).not.toBeNull()
    const footer = desktop?.querySelector('[data-slot="sidebar-footer"]')
    expect(footer).not.toBeNull()
    await user.click(within(footer as HTMLElement).getByRole('link', { name: '开源协议' }))
    // 面包屑已从页眉移除：改用许可页正文与标签标题确认已导航到位
    expect(document.querySelector('[data-slot="license-full-text"]')).not.toBeNull()
    await waitFor(() => {
      expect(document.title).toBe('Beacon - 开源协议')
    })
  })
})
