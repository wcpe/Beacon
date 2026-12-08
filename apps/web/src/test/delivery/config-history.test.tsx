// /config-history 只读历史页回归测试（FR-285 评审修复）：
//   1. 版本链翻页——修复前版本查询硬编码 page:1 且无翻页入口，超过 15 个版本不可见
//   2. 切换观测 namespace 后选中文件 / 页码归零——修复前右侧继续展示上一个 namespace 的版本链
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'
import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import ConfigHistoryPage from '../../pages/config-history'
import { setObservationScope } from '../../features/env/observation-scope'
import { createTestServer, renderPage, useScenario } from './harness'

const server = createTestServer()

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
beforeEach(() => {
  setObservationScope({ kind: 'env', envId: 1, namespaceId: 1 })
})
afterEach(() => {
  server.resetHandlers()
})
afterAll(() => {
  server.close()
})

/** 构造一条版本链分页响应（pageSize=15，共 17 条，验证翻页必要且可用）。 */
function useLongVersionChain(): void {
  server.use(
    http.get('*/admin/v2/config-files/:id/versions', ({ request }) => {
      const url = new URL(request.url)
      const page = Number(url.searchParams.get('page') ?? '1')
      const pageSize = Number(url.searchParams.get('pageSize') ?? '15')
      const total = 17
      const start = (page - 1) * pageSize
      const items = Array.from({ length: Math.max(0, Math.min(pageSize, total - start)) }, (_, index) => {
        const versionNo = total - start - index
        return {
          versionId: 9000 + versionNo,
          versionNo,
          contentHash: `hash-${String(versionNo)}`,
          isRemoval: false,
          basedOnVersionId: null,
          remark: `第${String(versionNo)}版`,
          createdBy: 'admin',
          createdAt: '2026-01-01T00:00:00Z',
        }
      })
      return HttpResponse.json({ items, total })
    }),
  )
}

describe('/config-history 只读历史页', () => {
  it('版本链超过一页时可翻页查看更早版本（回归：曾硬编码 page:1 无翻页入口）', async () => {
    useScenario('normal')
    useLongVersionChain()
    const user = userEvent.setup()
    renderPage(<ConfigHistoryPage />)

    // 选中第一个文件，等待版本链渲染：第 1 页应见 v17 且不见 v1
    const fileCell = await screen.findByText('plugins/Essentials/config.yml')
    await user.click(fileCell)
    expect(await screen.findByText('v17')).toBeInTheDocument()
    expect(screen.queryByText('v1')).toBeNull()

    // 翻到第 2 页：v1 可见、v17 消失
    const nextButton = await screen.findByRole('button', { name: /下一页|next/i })
    await user.click(nextButton)
    await waitFor(() => {
      expect(screen.getByText('v1')).toBeInTheDocument()
    })
    expect(screen.queryByText('v17')).toBeNull()
  })

  it('切换观测 namespace 后选中文件与版本链归零（回归：曾跨 namespace 串数据）', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<ConfigHistoryPage />)

    // 选中文件后右侧出现版本链区域
    const fileCell = await screen.findByText('plugins/Essentials/config.yml')
    await user.click(fileCell)
    await waitFor(() => {
      expect(screen.queryByText(/请选择左侧文件|选择文件/) ).toBeNull()
    })

    // 切到 test namespace（id=2）：右侧必须回到「选择文件」引导态，
    // 不得继续展示 ns1 的版本链（跨边界串数据）。
    act(() => {
      setObservationScope({ kind: 'env', envId: 2, namespaceId: 2 })
    })
    await waitFor(() => {
      expect(screen.queryByText('v1')).toBeNull()
      expect(screen.queryByText('v2')).toBeNull()
    })
  })
})
