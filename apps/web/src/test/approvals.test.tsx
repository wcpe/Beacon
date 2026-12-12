import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { delay, http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

import ApprovalsPage from '../pages/approvals'
import { setObservationScope } from '../features/env/observation-scope'
import { i18next } from '../i18n'
import { setLocale } from '../state/locale'
import { allHandlers, resetMockData, setMockScenario, type MockScenario } from '@beacon/devmock'

import '../i18n'

const server = setupServer(...allHandlers)

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})

afterEach(async () => {
  server.resetHandlers()
  // 观测范围是模块级单例，测试之间必须复位，否则会串味
  setObservationScope({ kind: 'all' })
  setLocale('zh-CN')
  await i18next.changeLanguage('zh-CN')
})

afterAll(() => {
  server.close()
})

function renderPage(initialEntries: string[] = ['/approvals'], scenario: MockScenario = 'normal'): void {
  setMockScenario(scenario)
  resetMockData()
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <Routes>
          <Route path="/approvals" element={<ApprovalsPage />} />
          <Route path="/approvals/:requestId" element={<ApprovalsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/**
 * 详情模态框容器：卡片流行内也有「批准并执行 / 拒绝」按钮，
 * 详情动作断言一律钉在模态框作用域内，避免被行内按钮干扰。
 * 嵌套的审批确认弹窗用独立 data-slot="alert-dialog-content"，不会误匹配。
 */
function detailModal(): HTMLElement {
  const modal = document.querySelector('[data-slot="dialog-content"]')
  if (!(modal instanceof HTMLElement)) {
    throw new Error('详情模态框未打开')
  }
  return modal
}

/** 向上取审批卡片容器：用 instanceof 收窄而不是非空断言（仓库 eslint 同时禁用 as 与 !） */
function approvalCard(element: HTMLElement): HTMLElement {
  const card = element.closest('[data-slot="approval-card"]')
  if (!(card instanceof HTMLElement)) {
    throw new Error('未找到审批卡片容器')
  }
  return card
}

describe('/approvals 审批中心', () => {
  it('渲染待审批列表并保留机器主体行', async () => {
    renderPage()

    expect(await screen.findByText('提审变更单 #5002：经济系统配置调优')).toBeInTheDocument()
    expect(screen.getByText('归档离线 backend-37，退出默认观测范围')).toBeInTheDocument()
    // 页面骨架：大标题 + 一行说明；说明明确本页不继承页眉范围（页内也不重复设置命名空间筛选）。
    expect(screen.getByRole('heading', { level: 1, name: '审批' })).toBeInTheDocument()
    expect(screen.getByText(/统一审批入口/)).toBeInTheDocument()
    expect(screen.getByText(/不继承页眉环境或命名空间筛选/)).toBeInTheDocument()
    // 筛选区为「常显一行 + 高级筛选折叠」：分组标题已移除，默认只露状态与关键字
    expect(screen.getByRole('button', { name: /高级筛选/ })).toBeInTheDocument()
    const statusFilter = screen.getByRole('combobox', { name: '审批状态' })
    expect(statusFilter).toHaveValue('待审批')
    expect(screen.getByRole('textbox', { name: '审批关键字' })).toBeInTheDocument()
    // 高级字段默认收起：时间窗输入不应外露
    expect(screen.queryByLabelText('创建时间起')).not.toBeInTheDocument()
    // 审批页不提供命名空间筛选控件，统一查看全局申请
    expect(screen.queryByRole('combobox', { name: '目标命名空间' })).not.toBeInTheDocument()
  })

  it('桌面列表使用卡片内滚动并吸顶批量选择条', async () => {
    renderPage()
    expect(await screen.findByText('提审变更单 #5002：经济系统配置调优')).toBeInTheDocument()

    const scrollArea = document.querySelector('[data-slot="list-card-scroll"]')
    expect(scrollArea).toHaveClass('md:min-h-0', 'md:overflow-y-auto')
    expect(scrollArea).not.toHaveClass('max-h-[calc(100vh-22rem)]')
    // 列表不再是列对齐表格：无表头列名，批量选择条吸顶取而代之
    expect(screen.queryByText('摘要')).not.toBeInTheDocument()
    expect(document.querySelector('[data-slot="approval-batch-bar"]')).toHaveClass('sticky', 'top-0', 'z-10')
  })

  it('审批状态保留预选标签并支持输入筛选', async () => {
    const urls: string[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        urls.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()
    const user = userEvent.setup()
    const status = await screen.findByRole('combobox', { name: '审批状态' })

    expect(status).toHaveValue('待审批')
    await user.click(status)
    expect(await screen.findByRole('option', { name: '待审批' })).toHaveAttribute('aria-selected', 'true')
    await user.type(status, '执行中')
    await user.click(await screen.findByRole('option', { name: '执行中' }))

    await waitFor(() => {
      expect(status).toHaveValue('执行中')
      expect(urls.some((url) => new URL(url).searchParams.get('status') === 'executing')).toBe(true)
    })
  })

  it('高级审批枚举支持搜索并保留全部哨兵映射', async () => {
    const urls: string[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        urls.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /高级筛选/ }))

    const risk = await screen.findByRole('combobox', { name: '风险级别' })
    expect(risk).toHaveValue('全部风险')
    await user.click(risk)
    expect(await screen.findByRole('option', { name: '全部风险' })).toHaveAttribute('aria-selected', 'true')
    await user.type(risk, '严重')
    await user.click(await screen.findByRole('option', { name: '严重' }))

    const requesterType = screen.getByRole('combobox', { name: '申请主体类型' })
    expect(requesterType).toHaveValue('全部主体')
    await user.click(requesterType)
    await user.type(requesterType, 'API 密钥')
    await user.click(await screen.findByRole('option', { name: 'API 密钥' }))

    await waitFor(() => {
      expect(risk).toHaveValue('严重')
      expect(requesterType).toHaveValue('API 密钥')
      expect(urls.some((url) => new URL(url).searchParams.get('riskLevel') === 'critical')).toBe(true)
      expect(urls.some((url) => new URL(url).searchParams.get('requesterType') === 'api_key')).toBe(true)
    })
  })

  it('全局审批列表不继承页眉命名空间范围，仍保留自身筛选和分页', async () => {
    const urls: string[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        urls.push(request.url)
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    setObservationScope({ kind: 'env', envId: 1, namespaceId: 1 })
    renderPage()

    await waitFor(() => {
      expect(urls.length).toBeGreaterThan(0)
    })
    const requestUrl = new URL(urls[urls.length - 1] ?? '')
    expect(requestUrl.searchParams.has('namespaceId')).toBe(false)
    expect(requestUrl.searchParams.get('status')).toBe('pending')
    expect(requestUrl.searchParams.get('page')).toBe('1')
    expect(requestUrl.searchParams.get('pageSize')).toBe('20')
  })

  it('通过详情 deep-link 打开指定审批申请', async () => {
    renderPage(['/approvals/apr_change_9101'])

    // 模态框打开后背景列表被 aria-hidden（Radix modal 焦点隔离），
    // 行的可访问性断言须带 hidden: true 才能在隐藏子树里命中
    const selectedRow = await screen.findByRole('button', { name: /apr_change_9101/, hidden: true })
    expect(selectedRow).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('heading', { name: '风险与影响' })).toBeInTheDocument()
    expect(document.querySelector('[data-slot="detail-actions-footer"]')).toHaveClass('sticky', 'bottom-0', 'mt-auto')
  })

  it('批准动作只调用统一审批批准端点', async () => {
    let called = false
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/approve', ({ request }) => {
        called = request.method === 'POST'
        return HttpResponse.json({ requestId: 'apr_change_9101', status: 'executing' }, { status: 202 })
      }),
    )
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    await within(detailModal()).findByText('风险与影响')
    await user.click(within(detailModal()).getByRole('button', { name: '批准并执行' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))

    expect(called).toBe(true)
    // 审批动作完成后详情模态框关闭回到列表（alertdialog 是独立角色不误判）
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('机器主体隐藏批准和拒绝动作', async () => {
    renderPage(['/approvals/apr_server_9102'])

    expect(await within(detailModal()).findByText('当前主体没有可执行的审批操作。')).toBeInTheDocument()
    expect(within(detailModal()).queryByRole('button', { name: '批准并执行' })).not.toBeInTheDocument()
    expect(within(detailModal()).queryByRole('button', { name: '拒绝' })).not.toBeInTheDocument()
  })

  it('空态区分全局暂无待审批', async () => {
    renderPage(['/approvals'], 'empty')

    expect(await screen.findByText('全局暂无待审批')).toBeInTheDocument()
  })

  it('超大量态保持服务端分页', async () => {
    const user = userEvent.setup()
    renderPage(['/approvals'], 'huge')

    expect((await screen.findAllByText(/共 \d+ 条/)).length).toBeGreaterThan(1)
    expect(screen.getByText('共 255 条')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '下一页' }))
    expect(await screen.findByText(/第 2 \/ \d+ 页/)).toBeInTheDocument()
  })

  it('异常态保留筛选并显示列表重试入口', async () => {
    renderPage(['/approvals'], 'error')

    expect(await screen.findByText('审批列表加载失败')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '重试' })).toBeInTheDocument()
  })

  it('拒绝要求原因并调用统一拒绝端点', async () => {
    let reason = ''
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/reject', async ({ request }) => {
        reason = (await request.json() as { reason: string }).reason
        return HttpResponse.json({ requestId: 'apr_change_9101', status: 'rejected' })
      }),
    )
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    await user.click(await within(detailModal()).findByRole('button', { name: '拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    const confirm = within(dialog).getByRole('button', { name: '拒绝' })
    expect(confirm).toBeDisabled()
    await user.type(within(dialog).getByLabelText('原因'), '风险窗口冲突')
    await user.click(confirm)

    await waitFor(() => {
      expect(reason).toBe('风险窗口冲突')
    })
  })

  it('申请人可撤回自己的 pending 申请', async () => {
    let called = false
    server.use(
      http.post('*/admin/v2/approval-requests/apr_withdraw_9108/withdraw', () => {
        called = true
        return HttpResponse.json({ requestId: 'apr_withdraw_9108', status: 'withdrawn' })
      }),
    )
    renderPage(['/approvals/apr_withdraw_9108'])
    const user = userEvent.setup()

    await user.click(await within(detailModal()).findByRole('button', { name: '撤回' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '撤回' }))

    expect(called).toBe(true)
  })

  it('拒绝失败留在弹窗内，关闭后重新打开会清空原因与旧错误', async () => {
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/reject', async () => {
        await delay(100)
        return HttpResponse.json(
          { code: 'temporary_failure', message: '模拟拒绝失败' },
          { status: 503 },
        )
      }),
    )
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    await user.click(await within(detailModal()).findByRole('button', { name: '拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.type(within(dialog).getByLabelText('原因'), '第一次拒绝理由')
    await user.click(within(dialog).getByRole('button', { name: '拒绝' }))

    expect(await within(dialog).findByText('模拟拒绝失败')).toBeInTheDocument()
    expect(screen.getByRole('alertdialog')).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: '取消' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())

    await user.click(within(detailModal()).getByRole('button', { name: '拒绝' }))
    const reopened = await screen.findByRole('alertdialog')
    expect(within(reopened).queryByText('模拟拒绝失败')).not.toBeInTheDocument()
    expect(within(reopened).getByLabelText('原因')).toHaveValue('')
    expect(within(reopened).getByRole('button', { name: '拒绝' })).toBeDisabled()
  })

  it('并发 409 后刷新服务器详情', async () => {
    let detailReads = 0
    server.use(
      http.get('*/admin/v2/approval-requests/apr_change_9101', () => {
        detailReads += 1
        return HttpResponse.json(approvalDetail(detailReads > 1 ? 'executing' : 'pending'))
      }),
      http.post('*/admin/v2/approval-requests/apr_change_9101/approve', () =>
        HttpResponse.json({ code: 'approval_state_changed', message: '审批状态已变化' }, { status: 409 }),
      ),
    )
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    await user.click(await within(detailModal()).findByRole('button', { name: '批准并执行' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))

    // 状态筛选项已改为组件库 Select（不再渲染原生 option 文本），
    // 因此这条断言改为只认状态徽标：详情确实被刷新成了「执行中」。
    expect((await screen.findAllByText('执行中', { selector: '[data-slot="badge"]' })).length).toBeGreaterThan(0)
    expect(detailReads).toBeGreaterThan(1)
  })

  it('快照漂移时禁用批准并给出重新申请原因', async () => {
    renderPage(['/approvals/apr_drift_9106'])

    expect(await within(detailModal()).findByText('当前事实已漂移，需按当前事实重新申请')).toBeInTheDocument()
    expect(within(detailModal()).getByRole('button', { name: '批准并执行' })).toBeDisabled()
  })

  it('执行中申请轮询到最终结果', async () => {
    renderPage(['/approvals/apr_config_9103'])

    // 状态文案同时出现在状态徽标与详情时间线里，断言钉在状态徽标上避免多义
    expect(await screen.findByText('执行中', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
    expect(await screen.findByText('已完成', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
  }, 5_000)

  it('卡片行两段紧凑式：摘要大字、理由一行截断与 meta 同排，行内快操作齐备', async () => {
    renderPage()
    const summary = await screen.findByText('提审变更单 #5002：经济系统配置调优')
    // 摘要是唯一视觉焦点：font-medium 加粗
    expect(summary).toHaveClass('font-medium')
    const card = approvalCard(summary)
    expect(card).toHaveAttribute('role', 'button')
    // 第二行：理由单行截断（truncate 而非 line-clamp-2）与 meta（requestId 审计关联键）同排
    const reason = within(card).getByText('按变更窗口执行，需统一审批留痕')
    expect(reason).toHaveClass('truncate')
    expect(reason).not.toHaveClass('line-clamp-2')
    expect(within(card).getByText(/apr_change_9101/)).toBeInTheDocument()
    // 行内快操作：批准 / 拒绝按钮与勾选框（该行 pending 且 canReject）
    expect(within(card).getByRole('button', { name: '批准并执行' })).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: '拒绝' })).toBeInTheDocument()
    expect(within(card).getByRole('checkbox')).toBeInTheDocument()
    // 机器主体行（canApprove/canReject 为 false）不渲染行内按钮与勾选框
    const machineCard = approvalCard(screen.getByText('归档离线 backend-37，退出默认观测范围'))
    expect(within(machineCard).queryByRole('button', { name: '批准并执行' })).not.toBeInTheDocument()
    expect(within(machineCard).queryByRole('checkbox')).not.toBeInTheDocument()
  })

  it('行内批准走统一批准端点且不打开详情模态框', async () => {
    let called = false
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/approve', () => {
        called = true
        return HttpResponse.json({ requestId: 'apr_change_9101', status: 'executing' }, { status: 202 })
      }),
    )
    renderPage()
    const user = userEvent.setup()

    const card = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(within(card).getByRole('button', { name: '批准并执行' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))

    expect(called).toBe(true)
    // 行内快操作不打开详情模态框：dialog-content 始终未出现
    // （确认弹窗是独立 data-slot="alert-dialog-content"，不误判）
    expect(document.querySelector('[data-slot="dialog-content"]')).toBeNull()
  })

  it('行内勾选不触发详情打开', async () => {
    renderPage()
    const user = userEvent.setup()

    const card = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    const checkbox = within(card).getByRole('checkbox')
    await user.click(checkbox)

    expect(checkbox).toBeChecked()
    expect(screen.getByText('已选 1 条')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="dialog-content"]')).toBeNull()
  })

  it('点击卡片行打开详情模态框，Esc 与关闭按钮均可关闭', async () => {
    renderPage()
    const user = userEvent.setup()

    // 行点击经路由打开模态框（与深链同一入口）
    const card = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(card)
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(await within(detailModal()).findByText('风险与影响')).toBeInTheDocument()

    // Esc 关闭回到列表
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })

    // 再次打开，关闭按钮（i18n 无障碍名）同样可关
    await user.click(approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优')))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    await user.click(within(detailModal()).getByRole('button', { name: '关闭详情' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('时间过期的 pending 申请归入底部已过期折叠区', async () => {
    renderPage()
    const user = userEvent.setup()

    // 先等主列表加载完成，再断言分区行为
    await screen.findByText('提审变更单 #5002：经济系统配置调优')
    // 默认收起：apr_evidence_9107 的摘要不出现，分区标题带计数与清理提示
    expect(screen.queryByText('证据已过期的配置发布申请')).not.toBeInTheDocument()
    expect(screen.getByText(/可批量拒绝清理/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /可批量拒绝清理/ }))

    // 展开后过期行可见，且行内拒绝仍可用（过期行清理通道）；批准按钮被禁用
    const expiredCard = approvalCard(await screen.findByText('证据已过期的配置发布申请'))
    expect(within(expiredCard).getByRole('button', { name: '拒绝' })).toBeEnabled()
    expect(within(expiredCard).getByRole('button', { name: '批准并执行' })).toBeDisabled()
    // 已过期徽标保留红色语义
    expect(within(expiredCard).getByText('已过期', { selector: '[data-slot="badge"]' })).toBeInTheDocument()

    // 再点收起：过期行重新隐藏（弹簧收起动画期间元素短暂滞留 DOM，
    // 与 dialog 关闭断言同例，用 waitFor 等退场完毕——219/316 行已有此先例）
    await user.click(screen.getByRole('button', { name: /可批量拒绝清理/ }))
    await waitFor(() => {
      expect(screen.queryByText('证据已过期的配置发布申请')).not.toBeInTheDocument()
    })
  })

  it('批量选择后批量拒绝：整批共用理由调用 batch-reject 端点并清空选择', async () => {
    const seen: { requestIds: string[]; reason: string }[] = []
    server.use(
      http.post('*/admin/v2/approval-requests/batch-reject', async ({ request }) => {
        seen.push((await request.json()) as { requestIds: string[]; reason: string })
        return HttpResponse.json({
          results: [
            { requestId: 'apr_change_9101', ok: true },
            { requestId: 'apr_withdraw_9108', ok: true },
          ],
        })
      }),
    )
    renderPage()
    const user = userEvent.setup()

    // 勾选两行：9101 与 9108（均 pending 且 canReject）
    const card9101 = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(within(card9101).getByRole('checkbox'))
    const card9108 = approvalCard(screen.getByText('重新启用已禁用身份 identity-disabled-8'))
    await user.click(within(card9108).getByRole('checkbox'))
    expect(screen.getByText('已选 2 条')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '批量拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('批量拒绝 2 条申请')).toBeInTheDocument()
    // 共用理由必填：不填时确认按钮禁用
    const confirm = within(dialog).getByRole('button', { name: '批量拒绝' })
    expect(confirm).toBeDisabled()
    await user.type(within(dialog).getByLabelText('原因'), '变更窗口已关闭')
    await user.click(confirm)

    await waitFor(() => {
      expect(seen).toHaveLength(1)
    })
    expect(seen[0]?.reason).toBe('变更窗口已关闭')
    expect(seen[0]?.requestIds).toEqual(expect.arrayContaining(['apr_change_9101', 'apr_withdraw_9108']))
    // 全部成功后选择集清空，计数条消失
    await waitFor(() => {
      expect(screen.queryByText('已选 2 条')).not.toBeInTheDocument()
    })
  })

  it('批量拒绝部分失败时失败行保留勾选', async () => {
    server.use(
      http.post('*/admin/v2/approval-requests/batch-reject', () =>
        HttpResponse.json({
          results: [
            { requestId: 'apr_change_9101', ok: true },
            { requestId: 'apr_withdraw_9108', ok: false, error: '审批状态已变化' },
          ],
        }),
      ),
    )
    renderPage()
    const user = userEvent.setup()

    const card9101 = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(within(card9101).getByRole('checkbox'))
    const card9108 = approvalCard(screen.getByText('重新启用已禁用身份 identity-disabled-8'))
    await user.click(within(card9108).getByRole('checkbox'))

    await user.click(screen.getByRole('button', { name: '批量拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.type(within(dialog).getByLabelText('原因'), '统一清理')
    await user.click(within(dialog).getByRole('button', { name: '批量拒绝' }))

    // 成功行移出选择集、失败行保留：计数从 2 变 1
    await waitFor(() => {
      expect(screen.getByText('已选 1 条')).toBeInTheDocument()
    })
  })

  it('全选与清除选择只作用于当前可见可选行', async () => {
    renderPage()
    const user = userEvent.setup()

    await screen.findByText('提审变更单 #5002：经济系统配置调优')
    const selectAll = screen.getByRole('checkbox', { name: '全选可批量操作的申请' })
    await user.click(selectAll)
    // 主列表可选行：9101 / 9106 / 9108 共 3 条（9102 机器主体不可选；
    // 9107 在已过期折叠区内且未展开，不计入可见范围）
    expect(screen.getByText('已选 3 条')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '清除选择' }))
    expect(screen.queryByText(/已选 \d+ 条/)).not.toBeInTheDocument()
  })
})

// issue #148：筛选与无障碍文案必须来自 i18n，不得硬编码中文。
describe('/approvals 文案 i18n 守护', () => {
  // 切到英文：若文案仍硬编码中文，下面这些英文断言必然失败。
  async function switchToEnglish(): Promise<void> {
    setLocale('en')
    await act(async () => {
      await i18next.changeLanguage('en')
    })
  }

  it('英文界面下筛选控件与无障碍名称全部为英文', async () => {
    await switchToEnglish()
    renderPage()
    const user = userEvent.setup()

    // 常显行：状态 / 关键字 / 高级开关，无障碍名称与占位符均来自 i18n
    const status = await screen.findByRole('combobox', { name: 'Approval status' })
    expect(status).toHaveValue('Pending')
    expect(await screen.findByPlaceholderText('Search request ID / summary')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Advanced filters/ }))

    // 高级行：8 个字段的无障碍名称（时间窗是 datetime-local，无 textbox 角色）
    for (const label of [
      'Operation / domain',
      'Risk level',
      'Requester type',
      'Requester',
      'Created from',
      'Created before',
      'Expires from',
      'Expires before',
    ]) {
      expect(await screen.findByLabelText(label)).toBeInTheDocument()
    }
    expect(screen.getByPlaceholderText('Domain, e.g. config.publish')).toBeInTheDocument()

    // 两个枚举的「不筛选」哨兵选项
    expect(screen.getByRole('combobox', { name: 'Risk level' })).toHaveValue('All risk levels')
    expect(screen.getByRole('combobox', { name: 'Requester type' })).toHaveValue('All requesters')

    // 行内映射表（风险 / 主体 / 状态）与命名空间提示（命名空间并入编号元信息行，按子串匹配）
    expect((await screen.findAllByText('High risk')).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/Human ·/).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/namespace 1/).length).toBeGreaterThan(0)

    // 泄露的 i18n key 视为失败
    expect(screen.queryByText(/delivery\.approvals/)).not.toBeInTheDocument()
  })

  it('英文界面下计数、空态与错误态文案为英文', async () => {
    await switchToEnglish()
    renderPage()
    // 计数文案带插值（共 N 条 → N total）
    expect((await screen.findAllByText(/^\d+ total$/)).length).toBeGreaterThan(0)

    cleanup()
    renderPage(['/approvals'], 'empty')
    expect(await screen.findByText('No pending approvals')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clear filters' })).toBeInTheDocument()

    cleanup()
    renderPage(['/approvals'], 'error')
    expect(await screen.findByText('Failed to load the approval list')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  it('英文界面下详情区块、动作与二次确认文案为英文', async () => {
    await switchToEnglish()
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    for (const title of [
      'Risk and impact',
      'Request snapshot',
      'Current facts',
      'Snapshot vs current',
      'Timeline',
    ]) {
      expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument()
    }
    // 详情主从视图的关闭按钮与面板无障碍名称
    expect(screen.getByRole('button', { name: 'Close detail' })).toBeInTheDocument()

    // 审批动作按钮（钉在模态框作用域内：卡片流行内也有同名按钮）
    await user.click(within(detailModal()).getByRole('button', { name: 'Approve and run' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Confirm approve and run')).toBeInTheDocument()
    expect(
      within(dialog).getByText(/Approving only calls the unified approval API/),
    ).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Approve and run' })).toBeInTheDocument()
    expect(screen.queryByText(/delivery\.approvals/)).not.toBeInTheDocument()
  })

  it('英文界面下批准阻断原因与不可操作提示为英文', async () => {
    await switchToEnglish()
    renderPage(['/approvals/apr_drift_9106'])
    expect(
      await screen.findByText(
        'The underlying facts have drifted; file a new request based on the current facts',
      ),
    ).toBeInTheDocument()

    cleanup()
    renderPage(['/approvals/apr_server_9102'])
    expect(await screen.findByText('Your principal cannot act on this request.')).toBeInTheDocument()
  })

  // 历史申请回归：safe_summary 是提审时刻写库的纯文本，服务端只做
  // `kind + " " + resource/id` 拼接，改不回去。界面必须按 operationKind 翻译，
  // 否则用户看到的就是 `identity.allow_reapply agent-identity/7d16b419-...`。
  it('历史申请的操作 kind 被翻译，不再把原始 key 显示给用户', async () => {
    server.use(
      http.get('*/admin/v2/approval-requests', () =>
        HttpResponse.json({
          items: [
            {
              id: 1,
              requestId: 'apr_00b6312f63e6a88e650569da',
              operationKey: 'identity.allow_reapply',
              operationKind: 'identity.allow_reapply',
              resourceType: 'agent-identity',
              resourceId: '7d16b419-42b8-484b-b901-47a67f2ad2b2',
              riskLevel: 'high',
              status: 'pending',
              requestReason: '实例重装后需要重新申请接入',
              // 后端回落值：kind + 空格 + resource/id
              safeSummary: 'identity.allow_reapply agent-identity/7d16b419-42b8-484b-b901-47a67f2ad2b2',
              impactSummary: 'identity.allow_reapply agent-identity/7d16b419-42b8-484b-b901-47a67f2ad2b2',
              frozenPayloadSha256: 'safe-hash',
              requesterType: 'human',
              requesterId: 'ops-chen',
              deciderType: null,
              deciderId: null,
              rejectReason: null,
              decisionReason: null,
              expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
              version: 1,
              namespaceId: 1,
              canApprove: true,
              canReject: true,
              canWithdraw: false,
              frozenPayloadSummary: [],
              currentFactsSummary: [],
              currentDiff: [],
              timeline: [],
            },
          ],
          total: 1,
        }),
      ),
    )
    renderPage()

    // 翻译后的操作名 + 资源，而不是 kind 原文
    expect((await screen.findAllByText(/允许身份重新申请/)).length).toBeGreaterThan(0)
    expect(screen.queryByText(/identity\.allow_reapply/)).not.toBeInTheDocument()
  })

  it('按页面可见的译名搜索时按精确 operation kind 加资源关键字查询', async () => {
    const seen: { keyword: string | null; operationKey: string | null }[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        const params = new URL(request.url).searchParams
        seen.push({ keyword: params.get('keyword'), operationKey: params.get('operationKey') })
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()

    const input = await screen.findByRole('textbox', { name: '审批关键字' })
    await userEvent.type(input, '允许身份重新申请 agent-identity/abc')

    await waitFor(() => {
      expect(seen).toContainEqual({ keyword: 'agent-identity/abc', operationKey: 'identity.allow_reapply' })
    })
  })

  it('完整操作代码仍按普通关键字搜索而不收窄领域', async () => {
    const seen: { keyword: string | null; operationKey: string | null }[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        const params = new URL(request.url).searchParams
        seen.push({ keyword: params.get('keyword'), operationKey: params.get('operationKey') })
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()

    const input = await screen.findByRole('textbox', { name: '审批关键字' })
    await userEvent.type(input, 'agent.command.imprint')

    await waitFor(() => {
      expect(seen).toContainEqual({ keyword: 'agent.command.imprint', operationKey: null })
    })
  })

  it('高级领域与搜索译名冲突时保留搜索词按交集过滤', async () => {
    const seen: { keyword: string | null; operationKey: string | null }[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        const params = new URL(request.url).searchParams
        seen.push({ keyword: params.get('keyword'), operationKey: params.get('operationKey') })
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: /高级筛选/ }))
    await userEvent.type(await screen.findByRole('textbox', { name: 'operation / 领域' }), 'agent.command.imprint')
    await userEvent.type(await screen.findByRole('textbox', { name: '审批关键字' }), '允许身份重新申请 agent-identity/abc')

    await waitFor(() => {
      expect(seen).toContainEqual({
        keyword: '允许身份重新申请 agent-identity/abc',
        operationKey: 'agent.command.imprint',
      })
    })
  })

  it('译名与父子操作前缀相同也不会串到 confirm 操作', async () => {
    const seen: { keyword: string | null; operationKey: string | null }[] = []
    server.use(
      http.get('*/admin/v2/approval-requests', ({ request }) => {
        const params = new URL(request.url).searchParams
        seen.push({ keyword: params.get('keyword'), operationKey: params.get('operationKey') })
        return HttpResponse.json({ items: [], total: 0 })
      }),
    )
    renderPage()

    const input = await screen.findByRole('textbox', { name: '审批关键字' })
    await userEvent.type(input, '从实例取回文件')

    await waitFor(() => {
      expect(seen).toContainEqual({ keyword: null, operationKey: 'agent.command.imprint' })
    })
  })
})

describe('/approvals 源码不再硬编码中文文案', () => {
  it('页面源文件除注释外不含中文字面量', () => {
    const source = readFileSync(resolve(process.cwd(), 'src/pages/approvals.tsx'), 'utf8')
    // 依次剥掉 JSX 注释、块注释（含 JSDoc）与行注释，剩下的才是会渲染的正文字面量来源
    const code = source
      .replace(/\{\/\*[\s\S]*?\*\/\}/g, '')
      .replace(/\/\*[\s\S]*?\*\//g, '')
      .replace(/\/\/[^\n]*/g, '')
    expect(code).not.toMatch(/[\u4e00-\u9fff]/)
  })
})

function approvalDetail(status: 'pending' | 'executing') {
  return {
    id: 9101,
    requestId: 'apr_change_9101',
    operationKey: 'delivery.change_order.start',
    operationKind: 'delivery.change_order.start',
    resourceType: 'change_order',
    resourceId: '5003',
    riskLevel: 'high',
    status,
    requestReason: '按变更窗口执行',
    safeSummary: '启动反作弊组件热更，目标 12 台 backend',
    frozenPayloadSha256: 'safe-hash',
    requesterType: 'human',
    requesterId: 'ops-chen',
    deciderType: status === 'pending' ? null : 'human',
    deciderId: status === 'pending' ? null : 'admin',
    rejectReason: null,
    decisionReason: null,
    expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
    version: 1,
    namespaceId: 1,
    canApprove: status === 'pending',
    canReject: status === 'pending',
    canWithdraw: false,
    frozenPayloadSummary: [],
    currentFactsSummary: [],
    currentDiff: [],
    timeline: [],
  }
}
