// /system 控制面健康页测试：常规渲染运行时与子系统、空态、加载错误可重试。
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import SystemPage from '../../pages/system'
import { DEMO_VERSION } from '@beacon/devmock'
import { createTestServer, renderPage, useScenario } from './harness'

const server = createTestServer()

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
})
afterAll(() => {
  server.close()
})

describe('/system 控制面健康页', () => {
  it('常规态渲染进程运行时与子系统健康', async () => {
    useScenario('normal')
    renderPage(<SystemPage />)

    // 运行时块展示版本
    expect(await screen.findByText(DEMO_VERSION)).toBeInTheDocument()
    // 子系统块标题存在
    expect(await screen.findByText('子系统健康')).toBeInTheDocument()
    // 子系统列表存在
    expect(await screen.findByText('子系统列表')).toBeInTheDocument()
  })

  it('点击子系统行展开非模态明细面板（不产生遮罩）', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SystemPage />)

    // 初始无连接池明细、无模态遮罩
    await screen.findByText('子系统列表')
    expect(screen.queryByText('连接池明细')).not.toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // 点「数据库连接池」子系统行（列表内为可点按钮，区别于仪表环标签）
    await user.click(screen.getByRole('button', { name: /数据库连接池/ }))

    // 明细面板为布局内列（非 role=dialog 遮罩）
    expect(await screen.findByText('连接池明细')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('后端移除配置和文件长轮询字段后仍可展开明细', async () => {
    useScenario('normal')
    server.use(
      http.get('*/admin/v1/system/observability', () =>
        HttpResponse.json({
          dbPool: {
            maxOpenConnections: 20,
            openConnections: 3,
            inUse: 2,
            idle: 1,
            waitCount: 0,
            waitDurationMs: 0,
          },
          longpoll: { topology: 1, command: 2, total: 3 },
          registryByStatus: { online: 1 },
          registryTotal: 1,
          commandByStatus: { pending: 1 },
        }),
      ),
    )
    const user = userEvent.setup()
    renderPage(<SystemPage />)

    await screen.findByText('子系统列表')
    await user.click(screen.getByRole('button', { name: /长轮询挂起/ }))

    expect(await screen.findByText('长轮询挂起明细')).toBeInTheDocument()
    expect(screen.getByText('拓扑')).toBeInTheDocument()
    expect(screen.getByText('命令')).toBeInTheDocument()
    expect(screen.getByText('合计')).toBeInTheDocument()
  })

  it('空态（无在线实例）仍渲染运行时卡片', async () => {
    useScenario('empty')
    renderPage(<SystemPage />)

    // empty 场景无在线实例，运行时块依旧展示（控制面本身在跑）
    expect(await screen.findByText('进程运行时')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText('在线实例')).toBeInTheDocument()
    })
  })
})
