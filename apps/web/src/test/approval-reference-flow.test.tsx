import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest'

import { allHandlers, resetMockData, setMockScenario } from '@beacon/devmock'
import { rejectApproval } from '../api/approvals'
import ApprovalsPage from '../pages/approvals'
import { resetApprovalsViewModeForTests } from '../state/approvals-view'
import '../i18n'

const server = setupServer(...allHandlers)
beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})
afterEach(() => {
  server.resetHandlers()
  resetApprovalsViewModeForTests()
})
afterAll(() => {
  server.close()
})

function CurrentPath() {
  return <span data-testid="path">{useLocation().pathname}</span>
}

function renderDetail(mode: 'workbench' | 'table') {
  setMockScenario('normal')
  resetMockData()
  resetApprovalsViewModeForTests(mode)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/approvals/apr_rezone_9109']}>
        <CurrentPath />
        <Routes>
          <Route path="/approvals/:requestId" element={<ApprovalsPage />} />
          <Route path="/approvals" element={<ApprovalsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

function slot(name: string) {
  const node = document.querySelector(`[data-slot="${name}"]`)
  if (!(node instanceof HTMLElement)) throw new Error(`未找到 ${name}`)
  return node
}

it.each(['workbench', 'table'] as const)('%s 在申请理由中原位查服，关闭后保留详情和选中项', async (mode) => {
  const user = userEvent.setup()
  const scopes: string[] = []
  server.use(
    http.get('*/admin/v2/health/game-1', ({ request }) => {
      scopes.push(new URL(request.url).searchParams.get('namespaceId') ?? '')
      return HttpResponse.json({
        namespaceId: 1, serverId: 'game-1', level: 'healthy', score: 96, schedulable: true,
        sampledAtMs: Date.now(), factors: [], reasons: [], weightsRev: 1,
      })
    }),
  )
  renderDetail(mode)
  const reason = await waitFor(() => slot('approval-reason-card'))
  const link = await within(reason).findByRole('link', { name: 'game-1' })
  const panel = slot('approval-detail-panel')
  await user.hover(link)
  const preview = await waitFor(() => slot('approval-reference-preview'))
  expect(preview).toHaveTextContent('game-1')
  expect(scopes).toHaveLength(0)
  await user.click(link)
  const popup = await waitFor(() => slot('approval-reference-panel'))
  await waitFor(() => {
    expect(scopes).toEqual(['1'])
    expect(popup).toHaveTextContent('96')
  })
  expect(popup).toHaveTextContent('game-1')
  await user.keyboard('j{ArrowDown}{Control>}{Enter}{/Control}')
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(screen.getByTestId('path')).toHaveTextContent(/^\/approvals\/apr_rezone_9109$/)
  await user.keyboard('{Escape}')
  await waitFor(() => {
    expect(popup).not.toBeInTheDocument()
    expect(link).toHaveFocus()
  })
  expect(slot('approval-detail-panel')).toBe(panel)
  expect(screen.getByTestId('path')).toHaveTextContent(/^\/approvals\/apr_rezone_9109$/)
  if (mode === 'table') expect(slot('sheet-content')).toContainElement(panel)
})

it('预览关联申请不会切换当前申请，明确打开完整页时才导航', async () => {
  const user = userEvent.setup()
  renderDetail('workbench')
  const reason = await waitFor(() => slot('approval-reason-card'))
  const link = await within(reason).findByRole('link', { name: 'apr_change_9101' })
  // 同页已有安全摘要时，悬浮就能核对对象，不必先离开待审单。
  await user.hover(link)
  const tip = await screen.findByRole('tooltip')
  expect(tip).toHaveTextContent('经济系统配置调优')
  expect(tip).toHaveTextContent('待审批')
  expect(tip).not.toHaveTextContent('按变更窗口执行')
  await user.click(link)
  const popup = await waitFor(() => slot('approval-reference-panel'))
  expect(await within(popup).findByText(/经济系统配置调优/)).toBeInTheDocument()
  expect(within(popup).queryByRole('button', { name: '批准并执行' })).not.toBeInTheDocument()
  expect(screen.getByTestId('path')).toHaveTextContent(/^\/approvals\/apr_rezone_9109$/)
  await user.click(within(popup).getByRole('link', { name: '打开完整页' }))
  await waitFor(() => {
    expect(screen.getByTestId('path')).toHaveTextContent(/^\/approvals\/apr_change_9101$/)
    expect(popup).not.toBeInTheDocument()
    expect(slot('approval-detail-headline')).toHaveTextContent('#5002')
  })
})

it.each(['行内拒绝', '批量拒绝', '行内拒绝遇到 409'])('%s 后立即重开关联申请，速查状态与服务端一致', async (mode) => {
  const user = userEvent.setup()
  renderDetail('workbench')
  const targetId = 'apr_change_9101'
  const reason = await waitFor(() => slot('approval-reason-card'))
  const link = await within(reason).findByRole('link', { name: targetId })
  await user.click(link)
  const popup = await waitFor(() => slot('approval-reference-panel'))
  expect(await within(popup).findByText('待审批')).toBeInTheDocument()
  await user.keyboard('{Escape}')
  await waitFor(() => {
    expect(popup).not.toBeInTheDocument()
  })

  const checkbox = await screen.findByRole('checkbox', { name: `选择申请 ${targetId}` })
  const batch = mode === '批量拒绝'
  if (batch) {
    await user.click(checkbox)
    await user.click(screen.getByRole('button', { name: '批量拒绝' }))
  } else {
    const card = checkbox.closest<HTMLElement>('[data-slot="approval-card"]')
    if (!card) throw new Error('未找到关联申请行')
    await user.click(within(card).getByRole('button', { name: '拒绝' }))
  }
  const dialog = await screen.findByRole('alertdialog')
  await user.type(within(dialog).getByLabelText('原因'), '窗口关闭')
  const conflict = mode === '行内拒绝遇到 409'
  // 模拟另一位审批人在二次确认期间抢先处理，不经过当前页面的缓存更新。
  if (conflict) await rejectApproval(targetId, '已由另一人处理')
  await user.click(within(dialog).getByRole('button', { name: batch ? '批量拒绝' : '拒绝' }))
  if (conflict) {
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('审批状态已变化')
    await user.click(within(dialog).getByRole('button', { name: '取消' }))
  }
  await waitFor(() => {
    expect(dialog).not.toBeInTheDocument()
  })

  await user.click(link)
  const reopened = await waitFor(() => slot('approval-reference-panel'))
  expect(await within(reopened).findByText('已拒绝')).toBeInTheDocument()
  expect(screen.getByTestId('path')).toHaveTextContent(/^\/approvals\/apr_rezone_9109$/)
})

it('行内拒绝后迟到的旧速查不能写回待审批，也不取消其他申请的查询', async () => {
  const user = userEvent.setup()
  const targetId = 'apr_change_9101'
  const key = ['approval-reference', 'approval', targetId]
  let release: (() => void) | undefined
  const hold = new Promise<void>((resolve) => { release = resolve })
  let started = false
  // 只拦住第一次读取，重开时仍经现有模拟服务读取真实的拒绝结果。
  server.use(http.get(`*/admin/v2/approval-requests/${targetId}`, async () => {
    started = true
    await hold
    return HttpResponse.json({ requestId: targetId, safeSummary: '旧快照', status: 'pending', riskLevel: 'high' })
  }, { once: true }))
  const client = renderDetail('workbench')
  const reason = await waitFor(() => slot('approval-reason-card'))
  const link = await within(reason).findByRole('link', { name: targetId })
  const otherKey = ['approval-reference', 'approval', 'apr_withdraw_9108']
  const other = client.query({
    queryKey: otherKey,
    queryFn: async () => {
      await hold
      return { status: 'pending' }
    },
  })
  try {
    await user.click(link)
    await waitFor(() => { expect(started).toBe(true) })
    await user.keyboard('{Escape}')
    expect(document.querySelector('[data-slot="approval-reference-panel"]')).toBeNull()
    expect(client.isFetching({ queryKey: key, exact: true })).toBe(1)

    const checkbox = await screen.findByRole('checkbox', { name: `选择申请 ${targetId}` })
    const card = checkbox.closest<HTMLElement>('[data-slot="approval-card"]')
    if (!card) throw new Error('未找到关联申请行')
    await user.click(within(card).getByRole('button', { name: '拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.type(within(dialog).getByLabelText('原因'), '窗口关闭')
    await user.click(within(dialog).getByRole('button', { name: '拒绝' }))
    await waitFor(() => {
      expect(dialog).not.toBeInTheDocument()
      expect(client.isMutating()).toBe(0)
    })
    expect(client.isFetching({ queryKey: otherKey, exact: true })).toBe(1)
  } finally {
    release?.()
    await other
  }
  await waitFor(() => { expect(client.isFetching({ queryKey: key, exact: true })).toBe(0) })
  await user.click(link)
  const reopened = await waitFor(() => slot('approval-reference-panel'))
  expect(await within(reopened).findByText('已拒绝')).toBeInTheDocument()
  expect(reopened).not.toHaveTextContent('旧快照')
})
