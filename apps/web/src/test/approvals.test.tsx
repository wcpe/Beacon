import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { delay, http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import type { ReactNode } from 'react'
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom'

import ApprovalsPage from '../pages/approvals'
import { setObservationScope } from '../features/env/observation-scope'
import { i18next } from '../i18n'
import { setLocale } from '../state/locale'
import { resetApprovalsViewModeForTests } from '../state/approvals-view'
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

function renderPage(initialEntries: string[] = ['/approvals'], scenario: MockScenario = 'normal', header?: ReactNode): void {
  setMockScenario(scenario)
  resetMockData()
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        {header}
        <Routes>
          <Route path="/approvals" element={<ApprovalsPage />} />
          <Route path="/approvals/:requestId" element={<ApprovalsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/**
 * 详情面板容器（主从工作台右栏）。
 * 卡片流行内也有「批准并执行 / 拒绝」按钮，详情动作断言一律钉在面板作用域内，
 * 避免被行内按钮干扰。嵌套的审批确认弹窗用独立 data-slot="alert-dialog-content"，不会误匹配。
 */
function detailPanel(): HTMLElement {
  const panel = document.querySelector('[data-slot="approval-detail-panel"]')
  if (!(panel instanceof HTMLElement)) {
    throw new Error('详情面板未渲染')
  }
  return panel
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
  it('渲染全量审批列表并保留机器主体行', async () => {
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
    expect(statusFilter).toHaveValue('全部状态')
    expect(screen.getByRole('textbox', { name: '审批关键字' })).toBeInTheDocument()
    // 高级字段默认收起：时间窗输入不应外露
    expect(screen.queryByLabelText('创建时间起')).not.toBeInTheDocument()
    // 审批页不提供命名空间筛选控件，统一查看全局申请
    expect(screen.queryByRole('combobox', { name: '目标命名空间' })).not.toBeInTheDocument()
  })

  it('工作台滚动只归队列与详情正文，短屏保留可用高度，窄屏上下排列', async () => {
    renderPage()
    await within(detailPanel()).findByText('风险与影响')
    await userEvent.setup().click(screen.getByRole('button', { name: /高级筛选/ }))

    const body = document.querySelector('[data-slot="list-card-scroll"]')
    expect(body).not.toHaveClass('md:overflow-y-auto')
    expect(body).not.toHaveClass('max-h-[calc(100vh-22rem)]')
    expect(body?.parentElement).toHaveClass('lg:min-h-min', 'lg:grid-rows-[auto_minmax(clamp(18rem,55dvh,24rem),1fr)_auto]')
    expect(body).toHaveClass('lg:[contain:size]')
    expect(document.querySelector('[data-slot="approval-workbench"]')).toHaveClass('flex-col', 'lg:flex-row')
    expect(document.querySelector('[data-slot="approval-queue"]')).toHaveClass('overflow-y-auto', 'lg:max-h-none')
    expect(document.querySelector('[data-slot="approval-detail-slot"]')).not.toHaveClass('md:overflow-y-auto')
    expect(detailPanel()).toHaveClass('lg:h-full', 'lg:flex-col')
    const scroll = within(detailPanel()).getByRole('region', { name: '审批详情' })
    expect(scroll).toBe(detailPanel().querySelector('[data-slot="approval-detail-scroll"]'))
    expect(scroll).toHaveClass('overflow-y-auto')
    expect(scroll).toHaveAttribute('tabindex', '0')
    expect(detailPanel().querySelector('[data-slot="detail-actions-footer"]')?.parentElement).toBe(detailPanel())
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

    expect(status).toHaveValue('全部状态')
    await user.click(status)
    expect(await screen.findByRole('option', { name: '全部状态' })).toHaveAttribute('aria-selected', 'true')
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
    expect(requestUrl.searchParams.has('status')).toBe(false)
    expect(requestUrl.searchParams.get('page')).toBe('1')
    expect(requestUrl.searchParams.get('pageSize')).toBe('20')
  })

  it('通过详情 deep-link 直接渲染右栏面板且不播入场动画', async () => {
    renderPage(['/approvals/apr_change_9101'])

    // 深链直开：右栏直接是常驻面板（不是弹窗），选中行仍标记 aria-current
    const selectedRow = await screen.findByRole('button', { name: /apr_change_9101/, current: true })
    expect(selectedRow).toHaveAttribute('data-request-id', 'apr_change_9101')
    expect(selectedRow).toHaveAttribute('aria-current', 'true')
    expect(await screen.findByRole('heading', { name: '风险与影响' })).toBeInTheDocument()
    // 主从布局没有任何 dialog（面板不是模态），确认弹窗只在动作时出现
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(within(detailPanel()).getByRole('heading', { level: 2 })).toBeInTheDocument()
    expect(document.querySelector('[data-slot="detail-actions-footer"]')).toHaveClass('shrink-0')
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

    await within(detailPanel()).findByText('风险与影响')
    await user.click(within(detailPanel()).getByRole('button', { name: '批准并执行' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))

    expect(called).toBe(true)
    // 审批动作完成后清空右栏选中，回到「在左侧选择一条申请」空态（alertdialog 是独立角色不误判）
    await waitFor(() => {
      expect(
        document.querySelector('[data-slot="approval-detail-empty"][data-kind="none"]'),
      ).not.toBeNull()
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('机器主体隐藏批准和拒绝动作', async () => {
    renderPage(['/approvals/apr_server_9102'])

    expect(await within(detailPanel()).findByText('当前主体没有可执行的审批操作。')).toBeInTheDocument()
    expect(within(detailPanel()).queryByRole('button', { name: '批准并执行' })).not.toBeInTheDocument()
    expect(within(detailPanel()).queryByRole('button', { name: '拒绝' })).not.toBeInTheDocument()
  })

  it('空态显示暂无审批记录', async () => {
    renderPage(['/approvals'], 'empty')

    expect(await screen.findByText('暂无审批记录')).toBeInTheDocument()
  })

  it('超大量态保持服务端分页', async () => {
    const user = userEvent.setup()
    renderPage(['/approvals'], 'huge')

    // 总数只由分页条展示一次（工具栏不再重复计数）；插值文案会跨多个元素节点，用文本函数匹配
    expect(await screen.findByText(/共 \d+ 条/)).toBeInTheDocument()
    // 全量视图保留服务端返回的总数，不把申请按 pending 与终态拆成前端分区。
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

    await user.click(await within(detailPanel()).findByRole('button', { name: '拒绝' }))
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

    await user.click(await within(detailPanel()).findByRole('button', { name: '撤回' }))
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

    await user.click(await within(detailPanel()).findByRole('button', { name: '拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.type(within(dialog).getByLabelText('原因'), '第一次拒绝理由')
    await user.click(within(dialog).getByRole('button', { name: '拒绝' }))

    expect(await within(dialog).findByText('模拟拒绝失败')).toBeInTheDocument()
    expect(screen.getByRole('alertdialog')).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: '取消' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())

    await user.click(within(detailPanel()).getByRole('button', { name: '拒绝' }))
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

    await user.click(await within(detailPanel()).findByRole('button', { name: '批准并执行' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))

    // 状态筛选项已改为组件库 Select（不再渲染原生 option 文本），
    // 因此这条断言改为只认状态徽标：详情确实被刷新成了「执行中」。
    expect((await screen.findAllByText('执行中', { selector: '[data-slot="badge"]' })).length).toBeGreaterThan(0)
    expect(detailReads).toBeGreaterThan(1)
  })

  it('快照漂移时禁用批准并给出重新申请原因', async () => {
    renderPage(['/approvals/apr_drift_9106'])

    expect(await within(detailPanel()).findByText('当前事实已漂移，需按当前事实重新申请')).toBeInTheDocument()
    expect(within(detailPanel()).getByRole('button', { name: '批准并执行' })).toBeDisabled()
  })

  it('执行中申请轮询到最终结果', async () => {
    // 默认筛选是「待审批」，执行中的申请不在队列里；先切到「全部状态」把它纳入队列。
    // 不能用「执行中」筛选：轮询把它推进到 succeeded 后就不再属于该筛选，右栏会按
    // 主从语义转成「不在当前筛选结果中」空态，反而看不到终态徽标。
    renderPage(['/approvals'])
    const user = userEvent.setup()
    const status = await screen.findByRole('combobox', { name: '审批状态' })
    await user.click(status)
    await user.click(await screen.findByRole('option', { name: '全部状态' }))

    // 选中执行中的那条（列表按状态排序，它不是首行，须显式点击）
    const row = approvalCard(await screen.findByText('发布经济系统配置版本 cfg-1842'))
    await user.click(row)

    // 状态文案同时出现在状态徽标与详情时间线里，断言钉在右栏面板的徽标上避免多义
    // （列表行里也有同名徽标，故必须限定在面板作用域内）
    const panel = detailPanel()
    expect(await within(panel).findByText('执行中', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
    expect(await within(panel).findByText('已完成', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
  }, 10_000)

  it('卡片行四段信息层级：摘要、理由两行、meta 一行且不含 requestId', async () => {
    renderPage()
    const summary = await screen.findByText('提审变更单 #5002：经济系统配置调优')
    // 摘要是唯一视觉焦点：font-medium 加粗
    expect(summary).toHaveClass('font-medium')
    const card = approvalCard(summary)
    expect(card).toHaveAttribute('role', 'button')
    // 理由独立两行（line-clamp-2），字号提到 sm、颜色提到 ink-2——它是决策第一依据
    const reason = within(card).getByText('按变更窗口执行，需统一审批留痕')
    expect(reason).toHaveClass('line-clamp-2')
    expect(reason).toHaveClass('text-sm', 'text-ink-2')
    expect(reason).not.toHaveClass('truncate')
    // meta 压缩一行小字：requestId 已移出列表（详情底部有完整值）
    const meta = card.querySelector('[data-slot="approval-card-meta"]')
    expect(meta).not.toBeNull()
    expect(meta?.textContent ?? '').not.toContain('apr_change_9101')
    expect(meta?.textContent ?? '').toContain('批准交付变更单')
    // 行内只留拒绝通道（列表无实时证据，批准必须进详情）
    expect(within(card).queryByRole('button', { name: '批准并执行' })).not.toBeInTheDocument()
    expect(within(card).getByRole('button', { name: '拒绝' })).toBeInTheDocument()
    expect(within(card).getByRole('checkbox')).toBeInTheDocument()
    // 机器主体行（canApprove/canReject 为 false）不渲染行内按钮与勾选框
    const machineCard = approvalCard(screen.getByText('归档离线 backend-37，退出默认观测范围'))
    expect(within(machineCard).queryByRole('button', { name: '拒绝' })).not.toBeInTheDocument()
    expect(within(machineCard).queryByRole('checkbox')).not.toBeInTheDocument()
  })

  it('高风险行带左侧风险边条，低风险行无色', async () => {
    renderPage()
    // critical 行用 crit 边条、high 行用 warn 边条——扫一眼分出轻重
    const criticalCard = approvalCard(await screen.findByText('归档离线 backend-37，退出默认观测范围'))
    expect(criticalCard).toHaveAttribute('data-risk', 'critical')
    expect(criticalCard).toHaveClass('border-l-crit')
    const highCard = approvalCard(screen.getByText('提审变更单 #5002：经济系统配置调优'))
    expect(highCard).toHaveClass('border-l-warn')
  })

  it('行内拒绝走统一拒绝端点且不打开详情模态框', async () => {
    let reason = ''
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/reject', async ({ request }) => {
        reason = (await request.json() as { reason: string }).reason
        return HttpResponse.json({ requestId: 'apr_change_9101', status: 'rejected' })
      }),
    )
    renderPage()
    const user = userEvent.setup()

    const card = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(within(card).getByRole('button', { name: '拒绝' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.type(within(dialog).getByLabelText('原因'), '窗口已关闭')
    await user.click(within(dialog).getByRole('button', { name: '拒绝' }))

    await waitFor(() => {
      expect(reason).toBe('窗口已关闭')
    })
    // 行内快操作不打开详情模态框：dialog-content 始终未出现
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

  it('点击卡片行在右栏切换选中，行不再是「打开弹窗」入口', async () => {
    renderPage()
    const user = userEvent.setup()

    // 默认已有自动选中的首行：点击另一行把右栏换到该行（路由 replace，不弹窗）
    const card = approvalCard(await screen.findByText('提审变更单 #5002：经济系统配置调优'))
    await user.click(card)

    expect(await within(detailPanel()).findByText('风险与影响')).toBeInTheDocument()
    expect(card).toHaveAttribute('aria-current', 'true')
    // 主从布局没有 dialog：Esc 不再关闭详情（面板是常驻的）
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(within(detailPanel()).getByText('风险与影响')).toBeInTheDocument()
    // 行内也不再渲染「详情箭头」——整行就是选中入口
    expect(within(card).queryByRole('button', { name: '关闭详情' })).not.toBeInTheDocument()
  })

  it('全量卡片保留接口返回顺序、显示状态徽标并限制 pending 操作', async () => {
    const makeRow = (requestId: string, status: string, safeSummary: string, id: number, expiresAt: string | null) => ({
      id,
      requestId,
      operationKey: 'server.archive',
      operationKind: 'server.archive',
      resourceType: 'server',
      resourceId: `backend-${String(id)}`,
      riskLevel: 'low',
      status,
      requestReason: '状态徽标回归用例',
      safeSummary,
      frozenPayloadSha256: 'safe-hash',
      requesterType: 'human',
      requesterId: 'ops-test',
      deciderType: null,
      deciderId: null,
      rejectReason: null,
      decisionReason: null,
      expiresAt,
      createdAt: new Date(Date.now() - id * 1000).toISOString(),
      version: 1,
      namespaceId: 1,
      canApprove: status === 'pending',
      canReject: status === 'pending',
      canWithdraw: false,
      frozenPayloadSummary: [],
      currentFactsSummary: [],
      currentDiff: [],
      timeline: [],
    })
    const rows = [
      makeRow('apr_order_pending', 'pending', '接口顺序第一条', 1, new Date(Date.now() + 3_600_000).toISOString()),
      makeRow('apr_order_succeeded', 'succeeded', '接口顺序第二条', 2, null),
      makeRow('apr_order_failed', 'failed', '接口顺序第三条', 3, null),
    ]
    server.use(
      http.get('*/admin/v2/approval-requests', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.get('*/admin/v2/approval-requests/:requestId', ({ params }) => {
        const row = rows.find((item) => item.requestId === params.requestId)
        return row ? HttpResponse.json(row) : HttpResponse.json({ code: 'not_found' }, { status: 404 })
      }),
    )
    renderPage()

    await screen.findByText('接口顺序第三条')
    const cards = [...document.querySelectorAll('[data-slot="approval-card"]')]
    expect(cards.map((card) => card.getAttribute('data-request-id'))).toEqual(
      rows.map((row) => row.requestId),
    )
    expect(within(approvalCard(screen.getByText('接口顺序第一条'))).getByText('待审批', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
    expect(within(approvalCard(screen.getByText('接口顺序第二条'))).getByText('已完成', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
    expect(within(approvalCard(screen.getByText('接口顺序第三条'))).getByText('执行失败', { selector: '[data-slot="badge"]' })).toBeInTheDocument()
    expect(within(approvalCard(screen.getByText('接口顺序第一条'))).getByRole('button', { name: '拒绝' })).toBeEnabled()
    expect(within(approvalCard(screen.getByText('接口顺序第二条'))).queryByRole('button', { name: '拒绝' })).not.toBeInTheDocument()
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
    // 全量视图不按状态重排或折叠；全选只覆盖页面中仍处于 pending 且可拒绝的卡片。
    const selectableCount = screen.getAllByRole('checkbox', { name: /^选择申请 / }).length
    expect(screen.getByText(`已选 ${String(selectableCount)} 条`)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '清除选择' }))
    expect(screen.queryByText(/已选 \d+ 条/)).not.toBeInTheDocument()
  })
})

// 主从工作台：右栏常驻面板、自动选中、键盘导航与归属对照
describe('/approvals 主从工作台', () => {
  /** 当前右栏面板的 headline（面板级一句话标题）文案 */
  function headlineText(): string {
    const node = document.querySelector('[data-slot="approval-detail-headline"]')
    return node?.textContent ?? ''
  }

  /** 造一条最小 pending 行（键盘 / 自动选中用例只需要稳定顺序与可辨识摘要） */
  function mockPendingRow(requestId: string, safeSummary: string): Record<string, unknown> {
    return {
      id: Number(requestId.replace(/\D/g, '')) || 1,
      requestId,
      operationKey: 'delivery.approve',
      operationKind: 'delivery.approve',
      resourceType: 'change-order',
      resourceId: '66',
      riskLevel: 'high',
      status: 'pending',
      requestReason: '键盘导航用例',
      safeSummary,
      frozenPayloadSha256: 'safe-hash',
      requesterType: 'human',
      requesterId: 'ops-chen',
      deciderType: null,
      deciderId: null,
      rejectReason: null,
      decisionReason: null,
      expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
      createdAt: new Date(Date.now() - 600_000).toISOString(),
      version: 1,
      namespaceId: 1,
      canApprove: true,
      canReject: true,
      canWithdraw: false,
      frozenPayloadSummary: [],
      currentFactsSummary: [],
      currentDiff: [],
      timeline: [],
    }
  }

  it('进入页面自动选中队列首行并渲染常驻面板（不弹窗）', async () => {
    renderPage()

    // 默认筛选 pending，队列首行是 apr_change_9101（按过期时间升序）
    await waitFor(() => {
      expect(headlineText()).toContain('批准交付变更单 #5002')
    })
    const selected = approvalCard(screen.getByText('提审变更单 #5002：经济系统配置调优'))
    expect(selected).toHaveAttribute('aria-current', 'true')
    expect(selected).toHaveAttribute('data-selected', 'true')
    // 选中行给 3px 品牌色左边条，压过风险语义色
    expect(selected).toHaveClass('border-l-brand')
    expect(selected).not.toHaveClass('border-l-warn')
    // 全程没有 dialog：详情是常驻面板
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(document.querySelector('[data-slot="approval-workbench"]')).not.toBeNull()
  })

  it('↑↓ 与 j/k 在队列内上下移动选中', async () => {
    renderPage()
    const user = userEvent.setup()

    // 与具体数据排序解耦：只断言「选中项在队列里的位置」按 ↑↓ 前后移动一位
    const queueCards = () => Array.from(document.querySelectorAll('[data-slot="approval-card"]'))
    const selectedIndex = () => queueCards().findIndex((card) => card.getAttribute('aria-current') === 'true')

    await waitFor(() => {
      expect(selectedIndex()).toBe(0)
    })
    // ↓ 下移一行，且始终只有一个选中项
    await user.keyboard('{ArrowDown}')
    await waitFor(() => {
      expect(selectedIndex()).toBe(1)
    })
    expect(document.querySelectorAll('[data-slot="approval-card"][aria-current="true"]').length).toBe(1)

    // j 继续下移，k 回到上一行
    await user.keyboard('j')
    await waitFor(() => {
      expect(selectedIndex()).toBe(2)
    })
    await user.keyboard('k')
    await waitFor(() => {
      expect(selectedIndex()).toBe(1)
    })
  })

  it('键盘切换只滚动队列，向上时让出吸顶批量条的高度', async () => {
    renderPage()
    const user = userEvent.setup()
    await within(detailPanel()).findByText('风险与影响')
    const queue = document.querySelector<HTMLElement>('[data-slot="approval-queue"]')
    const bar = queue?.querySelector('[data-slot="approval-batch-bar"]')
    if (!queue || !bar) throw new Error('未渲染审批队列或批量选择条')
    const [first, second] = queue.querySelectorAll('[data-slot="approval-card"]')
    // jsdom 没有布局：模拟队列高 180、吸顶条高 36，第二行下沿比视口底部低 40。
    Object.defineProperty(queue, 'clientHeight', { value: 180 })
    queue.getBoundingClientRect = () => new DOMRect(0, 40, 360, 180)
    bar.getBoundingClientRect = () => new DOMRect(0, 40, 360, 36)
    first.getBoundingClientRect = () => new DOMRect(0, 76 - queue.scrollTop, 360, 104)
    second.getBoundingClientRect = () => new DOMRect(0, 180 - queue.scrollTop, 360, 80)

    await user.keyboard('j')
    expect(second).toHaveAttribute('aria-current', 'true')
    expect(queue.scrollTop).toBe(40)
    await user.keyboard('k')
    expect(first).toHaveAttribute('aria-current', 'true')
    expect(queue.scrollTop).toBe(0)
  })

  it('在输入框内打字不会触发键盘导航', async () => {
    // 列表端点固定回同一批数据（忽略关键字），让「打字」不会把队列筛空——
    // 否则「选中项消失」与被测行为（键盘是否劫持 j）混在一起，无法判定。
    server.use(
      http.get('*/admin/v2/approval-requests', () =>
        HttpResponse.json({
          items: [
            {
              ...mockPendingRow('apr_kb_1', '第一行用于键盘导航校验'),
            },
            {
              ...mockPendingRow('apr_kb_2', '第二行用于键盘导航校验'),
            },
          ],
          total: 2,
        }),
      ),
    )
    renderPage()
    const user = userEvent.setup()

    const selectedIndex = () =>
      Array.from(document.querySelectorAll('[data-slot="approval-card"]')).findIndex(
        (card) => card.getAttribute('aria-current') === 'true',
      )
    await waitFor(() => {
      expect(selectedIndex()).toBe(0)
    })
    const keyword = await screen.findByRole('textbox', { name: '审批关键字' })
    await user.click(keyword)
    // 关键字里的 j 属于文本编辑，不得切换右侧选中
    await user.type(keyword, 'jj')

    expect(keyword).toHaveValue('jj')
    expect(selectedIndex()).toBe(0)
  })

  it('Cmd/Ctrl+Enter 对当前申请走批准确认弹窗而不是直接执行', async () => {
    let approveCalls = 0
    server.use(
      http.post('*/admin/v2/approval-requests/apr_change_9101/approve', () => {
        approveCalls += 1
        return HttpResponse.json({ requestId: 'apr_change_9101', status: 'executing' }, { status: 202 })
      }),
    )
    renderPage()
    const user = userEvent.setup()

    await waitFor(() => {
      expect(headlineText()).toContain('批准交付变更单 #5002')
    })
    await user.keyboard('{Meta>}{Enter}{/Meta}')

    // 弹的是确认框，真正执行要等用户在弹窗里再点一次
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('确认批准并执行')).toBeInTheDocument()
    expect(approveCalls).toBe(0)

    await user.click(within(dialog).getByRole('button', { name: '批准并执行' }))
    await waitFor(() => {
      expect(approveCalls).toBe(1)
    })
  })

  it('不可批准的申请（漂移）上快捷键不发确认弹窗', async () => {
    renderPage(['/approvals/apr_drift_9106'])
    const user = userEvent.setup()

    expect(await within(detailPanel()).findByText('当前事实已漂移，需按当前事实重新申请')).toBeInTheDocument()
    await user.keyboard('{Control>}{Enter}{/Control}')
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('requestId 被当前筛选排除时仍展示深链详情并保留筛选提示', async () => {
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    await waitFor(() => {
      expect(headlineText()).toContain('批准交付变更单 #5002')
    })
    // 关键字筛掉左栏行，但深链详情仍保持可读，避免通知跳转后只剩空态。
    const keyword = await screen.findByRole('textbox', { name: '审批关键字' })
    await user.type(keyword, '绝无此申请')

    const hint = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-detail-filtered-hint"]')
      if (!(node instanceof HTMLElement)) throw new Error('筛选提示未渲染')
      return node
    })
    expect(hint.textContent).toContain('该申请不在当前筛选结果中')
    expect(within(detailPanel()).getByText('风险与影响')).toBeInTheDocument()
  })

  it('操作条右侧给出快捷键提示', async () => {
    renderPage(['/approvals/apr_change_9101'])

    await within(detailPanel()).findByText('风险与影响')
    const hint = detailPanel().querySelector('[data-slot="approval-shortcuts-hint"]')
    expect(hint?.textContent ?? '').toContain('切换')
    expect(hint?.textContent ?? '').toContain('批准并执行')
  })
})

// 归属对照块：拓扑类有 payload 时渲染「当前 → 审批后」，其余情况不渲染
describe('/approvals 归属对照', () => {
  function topologyRow(operationKind: string, payload: Record<string, unknown>): Record<string, unknown> {
    return {
      id: 9300,
      requestId: 'apr_topo_9300',
      operationKey: operationKind,
      operationKind,
      resourceType: 'server',
      resourceId: 'game-1',
      riskLevel: 'high',
      status: 'pending',
      requestReason: '机房搬迁',
      safeSummary: `${operationKind} server/game-1`,
      frozenPayloadSha256: 'safe-hash',
      requesterType: 'human',
      requesterId: 'ops-chen',
      deciderType: null,
      deciderId: null,
      rejectReason: null,
      decisionReason: null,
      expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
      createdAt: new Date(Date.now() - 600_000).toISOString(),
      version: 1,
      namespaceId: 1,
      canApprove: true,
      canReject: true,
      canWithdraw: false,
      frozenPayloadSummary: [],
      currentFactsSummary: [],
      currentDiff: [],
      timeline: [],
      frozenPayload: payload,
    }
  }

  function serve(row: Record<string, unknown>): void {
    server.use(
      http.get('*/admin/v2/approval-requests/apr_topo_9300', () => HttpResponse.json(row)),
      http.get('*/admin/v2/approval-requests', () => HttpResponse.json({ items: [row], total: 1 })),
    )
  }

  it('换区申请渲染「当前 → 审批后」对照，两侧都用可读名', async () => {
    serve(
      topologyRow('topology.server_rezone', {
        targetId: 2,
        targetKind: 'zone',
        // 快照自带归属：当前在 zoneId=1，审批后去 zoneId=2
        serverSnapshot: [{ id: 26, serverId: 'game-1', zoneId: 1, bcClusterId: 1, lobbyClusterId: null }],
      }),
    )
    renderPage(['/approvals/apr_topo_9300'])

    const block = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-compare"]')
      if (!(node instanceof HTMLElement)) throw new Error('归属对照块未渲染')
      return node
    })
    expect(within(block).getByText('归属变化')).toBeInTheDocument()
    expect(block.querySelector('[data-slot="approval-compare-current"]')?.textContent ?? '').toContain('当前')
    expect(block.querySelector('[data-slot="approval-compare-after"]')?.textContent ?? '').toContain('审批后')
    // 中间说明小字明确「以目标状态校验为准」，避免把意图当成已生效事实
    expect(block.querySelector('[data-slot="approval-compare-note"]')?.textContent ?? '').toContain(
      '实际执行以目标状态校验为准',
    )
  })

  it.each([
    {
      source: 'zone', before: 'area-1', targetKind: 'lobby_cluster', targetId: '901', after: 'prod',
      snapshot: { zoneId: '30', bcClusterId: '10', lobbyClusterId: null },
    },
    {
      source: 'lobby_cluster', before: 'prod', targetKind: 'zone', targetId: '30', after: 'area-1',
      snapshot: { zoneId: null, bcClusterId: null, lobbyClusterId: '901' },
    },
  ])('$source 迁入 $targetKind 时分别引用快照来源和申请目标', async ({ source, before, targetKind, targetId, after, snapshot }) => {
    serve(topologyRow('topology.lobby_member.move', {
      targetKind, targetId, serverSnapshot: { id: '1004', serverId: 'game-1', ...snapshot },
    }))
    renderPage(['/approvals/apr_topo_9300'])
    await waitFor(() => {
      expect(document.querySelector(`[data-slot="approval-compare-current"] [data-reference-kind="${source}"]`)).toHaveTextContent(before)
      expect(document.querySelector(`[data-slot="approval-compare-after"] [data-reference-kind="${targetKind}"]`)).toHaveTextContent(after)
    })
  })

  it.each([
    { reason: '仅有空目标字段', serverSnapshot: [{ id: 26, lobbyClusterId: null }] },
    { reason: '多台来源不同', serverSnapshot: [{ id: 26, zoneId: 30, lobbyClusterId: null }, { id: 27, zoneId: 31, lobbyClusterId: null }] },
  ])('$reason：不把当前归属概括为未分配', async ({ serverSnapshot }) => {
    serve(topologyRow('topology.server_assign', { targetKind: 'lobby_cluster', targetId: 901, serverSnapshot }))
    renderPage(['/approvals/apr_topo_9300'])
    await waitFor(() => {
      expect(document.querySelector('[data-slot="approval-detail-headline"]')).not.toBeNull()
    })
    expect(document.querySelector('[data-slot="approval-compare"]')).toBeNull()
  })

  it('申请与载荷的命名空间冲突时不展示归属对照', async () => {
    serve(topologyRow('topology.server_rezone', {
      namespaceId: 2, targetKind: 'region', targetId: 21,
      serverSnapshot: [{ id: 1004, serverId: 'game-1', zoneId: 30, bcClusterId: 10, lobbyClusterId: null }],
    }))
    renderPage(['/approvals/apr_topo_9300'])
    await waitFor(() => {
      expect(document.querySelector('[data-slot="approval-detail-headline"]')).not.toBeNull()
    })
    expect(document.querySelector('[data-slot="approval-compare"]')).toBeNull()
  })

  it('快照归属全为 null 时「当前」显示未分配，而不是不渲染', async () => {
    serve(
      topologyRow('topology.server_assign', {
        targetId: 2,
        targetKind: 'zone',
        serverSnapshot: [{ id: 26, serverId: 'game-1', zoneId: null, bcClusterId: null, lobbyClusterId: null }],
      }),
    )
    renderPage(['/approvals/apr_topo_9300'])

    const current = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-compare-current"]')
      if (!(node instanceof HTMLElement)) throw new Error('对照块未渲染')
      return node
    })
    expect(current.textContent).toContain('未分配')
  })

  it('非拓扑类操作不渲染对照块', async () => {
    serve(
      topologyRow('delivery.approve', {
        orderId: 66,
        targetId: 2,
        targetKind: 'zone',
        serverSnapshot: [{ id: 26, serverId: 'game-1', zoneId: 1 }],
      }),
    )
    renderPage(['/approvals/apr_topo_9300'])

    // 面板渲染出来后再确认对照块确实缺席（避免「还没渲染完」被误判为不渲染）
    await waitFor(() => {
      expect(document.querySelector('[data-slot="approval-detail-headline"]')).not.toBeNull()
    })
    expect(document.querySelector('[data-slot="approval-compare"]')).toBeNull()
  })

  it('拓扑类但无 payload 时不渲染对照块', async () => {
    const row = topologyRow('topology.server_rezone', {})
    const withoutPayload = { ...row, frozenPayload: undefined }
    serve(withoutPayload)
    renderPage(['/approvals/apr_topo_9300'])

    await waitFor(() => {
      expect(document.querySelector('[data-slot="approval-detail-headline"]')).not.toBeNull()
    })
    expect(document.querySelector('[data-slot="approval-compare"]')).toBeNull()
  })
})

// 详情信息架构：意图卡 / 证据合并分区 / 理由独立成卡 / 机器元信息底栏
describe('/approvals 详情信息架构', () => {
  /** 造一条详情响应：payload / 证据行 / 失败摘要按用例需要覆盖真机形态 */
  function detailRow(overrides: Record<string, unknown>): Record<string, unknown> {
    return {
      id: 9200,
      requestId: 'apr_ia_9200',
      operationKey: 'topology.lobby_member.move',
      operationKind: 'topology.lobby_member.move',
      resourceType: 'server',
      resourceId: 'game-1',
      riskLevel: 'high',
      status: 'pending',
      requestReason: '共享游戏池需要一台常驻大厅服',
      safeSummary: 'topology.lobby_member.move server/game-1',
      frozenPayloadSha256: 'safe-hash',
      requesterType: 'human',
      requesterId: 'ops-chen',
      deciderType: null,
      deciderId: null,
      rejectReason: null,
      decisionReason: null,
      expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
      createdAt: new Date(Date.now() - 600_000).toISOString(),
      version: 1,
      namespaceId: 1,
      canApprove: true,
      canReject: true,
      canWithdraw: false,
      frozenPayloadSummary: [],
      currentFactsSummary: [],
      currentDiff: [],
      timeline: [],
      ...overrides,
    }
  }

  function serveDetail(row: Record<string, unknown>): void {
    server.use(
      http.get('*/admin/v2/approval-requests/apr_ia_9200', () => HttpResponse.json(row)),
      http.get('*/admin/v2/approval-requests', () =>
        HttpResponse.json({ items: [{ ...row, frozenPayload: undefined }], total: 1 }),
      ),
    )
  }

  it('意图卡按 payload 渲染一句话与参数表，历史无 payload 时回落摘要', async () => {
    serveDetail(
      detailRow({
        frozenPayload: {
          serverId: 'game-1',
          targetId: 901,
          targetKind: 'lobby_cluster',
          // 内嵌快照自带 displayName：零额外请求优先采用
          serverSnapshot: { id: 5, serverId: 'game-1', displayName: '主城游戏服 1' },
          // 元信息键不进参数表
          clientIP: '10.0.0.7',
        },
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    const intent = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-intent-card"]')
      if (!(node instanceof HTMLElement)) throw new Error('意图卡未渲染')
      return node
    })
    // 一句话意图已提为面板级标题（意图卡内不再重复同一句），主语/目标来自 payload + 名称解析
    const headline = document.querySelector('[data-slot="approval-detail-headline"]')
    expect(headline?.textContent ?? '').toMatch(/把服务器 .*game-1.* 迁入/)
    expect(within(intent).queryByText(/把服务器 .*game-1.* 迁入/)).not.toBeInTheDocument()
    // 参数表：targetKind 中文化、目标解析为大厅集群名，元信息键不出现
    const params = intent.querySelector('[data-slot="approval-intent-params"]')
    expect(params).not.toBeNull()
    expect(params?.textContent ?? '').toContain('大厅集群')
    expect(params?.textContent ?? '').not.toContain('10.0.0.7')
    // 历史申请无 payload：不渲染参数表，一句话回落为既有摘要翻译
    cleanup()
    serveDetail(
      detailRow({
        operationKind: 'server.archive',
        operationKey: 'server.archive',
        resourceType: 'server',
        resourceId: 'backend-37',
        // 后端回落摘要（kind + 资源路径）：界面必须翻成中文而不是显示原始 kind
        safeSummary: 'server.archive server/backend-37',
        frozenPayload: undefined,
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])
    const legacy = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-intent-card"]')
      if (!(node instanceof HTMLElement)) throw new Error('意图卡未渲染')
      return node
    })
    expect(within(legacy).queryByText('目标')).not.toBeInTheDocument()
    expect(document.querySelector('[data-slot="approval-detail-headline"]')?.textContent ?? '').toContain('归档服务器')
  })

  it('交付变更单号保留为只读文本，不再生成交付页深链', async () => {
    serveDetail(
      detailRow({
        operationKind: 'delivery.approve',
        operationKey: 'delivery.approve',
        resourceType: 'change-order',
        resourceId: '66',
        frozenPayload: { orderId: 66, expectedStatus: 'pending_approval', snapshotHash: 'sha256:abc' },
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    const headline = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-detail-headline"]')
      if (!(node instanceof HTMLElement)) throw new Error('审批标题未渲染')
      return node
    })
    expect(headline.textContent).toContain('#66')
    expect(document.querySelector('[data-slot="approval-intent-change-order-link"]')).toBeNull()
    for (const link of document.querySelectorAll('a')) {
      expect(link.getAttribute('href') ?? '').not.toContain('/changes')
    }
    const orderRef = document.querySelector('[data-reference-kind="change-order"]')
    expect(orderRef?.tagName).toBe('SPAN')
  })

  it('证据无变化时压缩为一致摘要，快照独有行单独子块', async () => {
    serveDetail(
      detailRow({
        frozenPayload: { serverId: 'game-1' },
        frozenPayloadSummary: [
          { label: '当前服务数', value: '1' },
          { label: '批次', value: '2' },
        ],
        currentFactsSummary: [{ label: '当前服务数', value: '1' }],
        currentDiff: [],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    // 三区块合并：只留一个「目标状态」标题，不再有「申请快照 / 当前事实 / 快照 vs 当前」
    expect(await within(detailPanel()).findByRole('heading', { name: '目标状态' })).toBeInTheDocument()
    for (const gone of ['申请快照', '当前事实', '快照 / 当前差异']) {
      expect(within(detailPanel()).queryByRole('heading', { name: gone })).not.toBeInTheDocument()
    }
    const consistent = detailPanel().querySelector('[data-slot="approval-evidence-consistent"]')
    expect(consistent).not.toBeNull()
    expect(consistent?.textContent ?? '').toContain('1 项一致')
    // 快照独有的「批次」不丢，但收在独立子块里
    expect(detailPanel().querySelector('[data-slot="approval-snapshot-only"]')).not.toBeNull()
  })

  it('证据有变化时对照前置、未变化折叠，且漂移禁用批准', async () => {
    serveDetail(
      detailRow({
        // 后端 driftStatus 仍是 none（生产死字段），漂移必须由前端从 currentDiff 聚合
        driftStatus: 'none',
        frozenPayload: { serverId: 'game-1' },
        frozenPayloadSummary: [
          { label: '当前服务数', value: '1' },
          { label: '命名空间', value: '1' },
        ],
        currentFactsSummary: [
          { label: '当前服务数', value: '2' },
          { label: '命名空间', value: '1' },
        ],
        currentDiff: [
          { label: '当前服务数', snapshot: '1', current: '2', changed: true },
          { label: '命名空间', snapshot: '1', current: '1', changed: false },
        ],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    expect(await within(detailPanel()).findByText('当前事实已漂移，需按当前事实重新申请')).toBeInTheDocument()
    // 漂移徽标由前端聚合
    const driftBadge = detailPanel().querySelector('[data-slot="approval-drift-badge"]')
    expect(driftBadge?.textContent ?? '').toContain('1 项漂移')
    // 变化对照前置，未变化事实折叠成一行
    expect(detailPanel().querySelector('[data-slot="approval-evidence-changed"]')).not.toBeNull()
    const unchanged = detailPanel().querySelector('[data-slot="approval-evidence-unchanged"]')
    expect(unchanged?.textContent ?? '').toContain('目标状态与申请时一致 · 1 项')
    // 批准被禁用
    expect(within(detailPanel()).getByRole('button', { name: '批准并执行' })).toBeDisabled()
  })

  it('后端只报漂移而无可对照行时给出兜底徽标，禁用批准', async () => {
    serveDetail(
      detailRow({
        // 老后端可能只置 driftStatus 而不输出逐行 changed
        driftStatus: 'detected',
        frozenPayloadSummary: [{ label: '当前服务数', value: '1' }],
        currentFactsSummary: [{ label: '当前服务数', value: '1' }],
        currentDiff: [],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    const driftBadge = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-drift-badge"]')
      if (!(node instanceof HTMLElement)) throw new Error('漂移徽标未渲染')
      return node
    })
    expect(driftBadge.textContent).toContain('已漂移')
    // 没有可对照的变化行，绝不铺一个空的对照表
    expect(detailPanel().querySelector('[data-slot="approval-evidence-changed"]')).toBeNull()
    expect(within(detailPanel()).getByRole('button', { name: '批准并执行' })).toBeDisabled()
  })

  it('申请理由独立成卡完整展示，机器元信息收在详情底部', async () => {
    serveDetail(detailRow({ requestReason: '第一行理由\n第二行理由，需要完整可读不截断' }))
    renderPage(['/approvals/apr_ia_9200'])
    const user = userEvent.setup()

    const reasonCard = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-reason-card"]')
      if (!(node instanceof HTMLElement)) throw new Error('理由卡未渲染')
      return node
    })
    const reasonText = within(reasonCard).getByText(/第一行理由/)
    // 完整展示（pre-wrap）+ 不截断
    expect(reasonText).toHaveClass('whitespace-pre-wrap')
    expect(reasonText).not.toHaveClass('truncate')
    expect(reasonText).not.toHaveClass('line-clamp-2')
    // 申请人 + 申请时间在理由卡头部
    expect(reasonCard.textContent).toContain('ops-chen')
    // 机器元信息固定在详情底部：申请编号常驻，哈希/版本收进「机器信息」折叠区
    const meta = detailPanel().querySelector('[data-slot="approval-machine-meta"]')
    expect(meta?.textContent ?? '').toContain('apr_ia_9200')
    await user.click(within(detailPanel()).getByRole('button', { name: '机器信息' }))
    expect(within(detailPanel()).getByText(/apr_ia_9200 · 载荷/).textContent).toContain('v1')
  })

  it('失败申请顶部展示 failureSummary 与尝试次数', async () => {
    serveDetail(
      detailRow({
        status: 'failed',
        canApprove: false,
        canReject: false,
        failureSummary: '执行失败：目标服务器已被占用',
        attempt: 3,
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    const failure = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-failure-summary"]')
      if (!(node instanceof HTMLElement)) throw new Error('失败摘要未置顶')
      return node
    })
    expect(failure.textContent).toContain('执行失败：目标服务器已被占用')
    expect(failure.textContent).toContain('第 3 次尝试')
  })

  it('流转记录默认折叠，展开后露出全部条目', async () => {
    serveDetail(
      detailRow({
        status: 'rejected',
        canApprove: false,
        canReject: false,
        timeline: [
          { at: new Date(Date.now() - 600_000).toISOString(), type: 'requested', actorType: 'human', actorId: 'ops-chen', note: '提交审批' },
          { at: new Date(Date.now() - 60_000).toISOString(), type: 'rejected', actorType: 'human', actorId: 'admin', note: '风险过高，拒绝执行' },
        ],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])
    const user = userEvent.setup()

    // 默认折叠：折叠态只露最后一条结果（结局本身就是信息），首条提交记录不外露
    expect(await within(detailPanel()).findByText(/风险过高，拒绝执行/)).toBeInTheDocument()
    expect(within(detailPanel()).queryByText(/提交审批/)).not.toBeInTheDocument()
    // 展开后全部条目都在
    const toggle = within(detailPanel()).getByRole('button', { name: '时间线' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(toggle)
    expect(await within(detailPanel()).findByText(/提交审批/)).toBeInTheDocument()
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
  })

  it('理由与时间线里的机器标识富化为可读引用', async () => {
    serveDetail(
      detailRow({
        status: 'rejected',
        canApprove: false,
        canReject: false,
        requestReason: '关联 apr_other_1234：把服务器迁入 zone_id=30（zone_id=30abc，当前申请 apr_ia_9200）',
        timeline: [
          {
            at: new Date(Date.now() - 60_000).toISOString(),
            type: 'rejected',
            actorType: 'human',
            actorId: 'admin',
            note: '前序 apr_other_1234 因 not_assigned 失败，现 game-1 已迁入 area-1（zone_id=30），unknown-9 未知，归属完成',
          },
        ],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    const reasonCard = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-reason-card"]')
      if (!(node instanceof HTMLElement)) throw new Error('理由卡未渲染')
      return node
    })
    // 其他申请编号变审批深链；当前申请自身的编号保持纯文本，不做自链接
    expect(within(reasonCard).getByRole('link', { name: 'apr_other_1234' })).toHaveAttribute(
      'href',
      '/approvals/apr_other_1234',
    )
    expect(within(reasonCard).queryByRole('link', { name: 'apr_ia_9200' })).not.toBeInTheDocument()
    // 小区解析完成后，原始标识在预览卡内可核对，不再叠加浏览器原生提示。
    const user = userEvent.setup()
    const zone = await within(reasonCard).findByRole('button', { name: 'area-1' })
    await user.hover(zone)
    expect(await screen.findByRole('tooltip')).toHaveTextContent('zone_id=30')
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    })
    // 标识边界不完整时不做局部替换，原 token 保持可核对
    expect(reasonCard.textContent).toContain('zone_id=30abc')

    // 折叠态最后一条时间线同样富化
    const timeline = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-timeline"]')
      if (!(node instanceof HTMLElement)) throw new Error('时间线未渲染')
      return node
    })
    expect(within(timeline).getByRole('link', { name: 'apr_other_1234' })).toHaveAttribute(
      'href',
      '/approvals/apr_other_1234',
    )
    // 前缀已写出小区名 area-1 时，括注里的 zone_id=30 保留原 token，不重复替换成 area-1（area-1）
    expect(timeline.textContent).toContain('area-1（zone_id=30）')
    // 裸 serverId（无 server_id= 前缀）同样证实为已知服务器后链接化
    const serverRef = within(timeline).getByRole('link', { name: 'game-1' })
    expect(serverRef).toHaveAttribute('href', '/servers?health=game-1&healthNamespaceId=1')
    await user.hover(serverRef)
    await waitFor(() => {
      expect(screen.getByRole('tooltip')).toHaveTextContent('game-1')
    })
    // 未被名称解析器确认的业务 id 不生成猜测链接
    expect(within(timeline).queryByRole('link', { name: 'unknown-9' })).not.toBeInTheDocument()
    expect(timeline.textContent).toContain('unknown-9 未知')
  })

  it('已知变更回执降级为只读文本，不生成链接或查询，也不触发审批或更换申请', async () => {
    serveDetail(detailRow({ status: 'succeeded', resultRef: 'change-order-5002-batch-1' }))
    renderPage(['/approvals/apr_ia_9200'])
    const user = userEvent.setup()
    const panel = detailPanel()
    const block = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-result-ref"]')
      if (!(node instanceof HTMLElement)) throw new Error('结果引用块未渲染')
      return node
    })
    expect(block).toHaveTextContent('change-order-5002-batch-1')
    expect(within(block).queryByRole('link')).not.toBeInTheDocument()
    expect(block.querySelector('[data-reference-kind="change-order"]')?.tagName).toBe('SPAN')
    await user.click(within(block).getByText('change-order-5002-batch-1'))
    expect(screen.queryByRole('dialog', { name: /5002/ })).not.toBeInTheDocument()
    expect(detailPanel()).toBe(panel)
  })

  it('敏感回执不提供原值、链接或复制入口', async () => {
    const marker = 'synthetic-private-value'
    serveDetail(detailRow({ status: 'succeeded', resultRef: `/changes?order=5002&token=${marker}` }))
    renderPage(['/approvals/apr_ia_9200'])
    const block = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-result-ref"]')
      if (!(node instanceof HTMLElement)) throw new Error('结果引用块未渲染')
      return node
    })
    expect(block).toHaveTextContent('已脱敏')
    expect(block.outerHTML).not.toContain(marker)
    expect(block.querySelector('a,button')).toBeNull()
  })

  it('resultRef 不是网址时不渲染链接，只给等宽文本', async () => {
    serveDetail(detailRow({ status: 'succeeded', resultRef: 'apr-result-9200' }))
    renderPage(['/approvals/apr_ia_9200'])

    const block = await waitFor(() => {
      const node = document.querySelector('[data-slot="approval-result-ref"]')
      if (!(node instanceof HTMLElement)) throw new Error('结果引用块未渲染')
      return node
    })
    expect(within(block).queryByRole('link')).not.toBeInTheDocument()
    expect(block.textContent).toContain('apr-result-9200')
  })

  it('失败行在列表行第二区展示红色失败原因', async () => {
    const failedRow = detailRow({
      requestId: 'apr_ia_failed',
      status: 'failed',
      canApprove: false,
      canReject: false,
      safeSummary: '控制面升级到 release-0.21.7',
      failureSummary: '升级校验失败：回滚点不可用',
    })
    server.use(
      http.get('*/admin/v2/approval-requests', () => HttpResponse.json({ items: [failedRow], total: 1 })),
      http.get('*/admin/v2/approval-requests/apr_ia_failed', () => HttpResponse.json(failedRow)),
    )
    renderPage(['/approvals'])

    const summary = await screen.findByText('控制面升级到 release-0.21.7')
    const card = approvalCard(summary)
    const failure = card.querySelector('[data-slot="approval-card-failure"]')
    expect(failure?.textContent ?? '').toContain('升级校验失败：回滚点不可用')
    expect(failure).toHaveClass('text-crit')
  })

  it('名称解析失败时回落原值，不阻塞详情渲染', async () => {
    // 三路富化请求全部 500：详情仍要正常渲染，标签回落为原值
    server.use(
      http.get('*/admin/v2/namespaces', () => HttpResponse.json({ code: 'boom', message: 'boom' }, { status: 500 })),
      http.get('*/admin/v2/zone-tree', () => HttpResponse.json({ code: 'boom', message: 'boom' }, { status: 500 })),
      http.get('*/admin/v2/lobby-clusters', () => HttpResponse.json({ code: 'boom', message: 'boom' }, { status: 500 })),
    )
    serveDetail(
      detailRow({
        frozenPayload: { serverId: 'game-1', targetId: 901, targetKind: 'lobby_cluster' },
        frozenPayloadSummary: [{ label: '命名空间', value: '1' }],
        currentFactsSummary: [{ label: '命名空间', value: '1' }],
      }),
    )
    renderPage(['/approvals/apr_ia_9200'])

    // 详情正常出现（富化是增强不是硬依赖），命名空间回落为原始数字。
    // 一致区默认折叠（收起态内容不挂 DOM，与折叠原语 semantic 一致），展开后才看明细。
    expect(await within(detailPanel()).findByRole('heading', { name: '目标状态' })).toBeInTheDocument()
    const consistent = detailPanel().querySelector('[data-slot="approval-evidence-consistent"]')
    expect(consistent).not.toBeNull()
    const user = userEvent.setup()
    await user.click(within(consistent as HTMLElement).getByRole('button'))
    expect(within(detailPanel()).getByText('命名空间')).toBeInTheDocument()
    // 目标解析不到时回落为「大厅集群 #901」形态，仍可读
    const intent = detailPanel().querySelector('[data-slot="approval-intent-card"]')
    expect(intent?.textContent ?? '').toContain('大厅集群 #901')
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

  it('英文界面下筛选控件、批量操作与无障碍名称为英文', async () => {
    await switchToEnglish()
    renderPage()
    const user = userEvent.setup()

    // 常显行：状态 / 关键字 / 高级开关，无障碍名称与占位符均来自 i18n
    const status = await screen.findByRole('combobox', { name: 'Approval status' })
    expect(status).toHaveValue('All statuses')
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

    // 行内映射表（风险 / 主体 / 状态）与命名空间名（meta 行经名称解析显示为命名空间显示名）
    expect((await screen.findAllByText('High risk')).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/Human ·/).length).toBeGreaterThan(0)
    // namespace 数字主键经 /admin/v2/namespaces 解析成显示名（mock 的 namespace 1 = prod）；
    // 降噪后命名空间不在 meta 可见文案里，收进卡片 meta 行的悬浮标题
    expect(document.querySelector('[data-slot="approval-card-meta"][title*="prod"]')).not.toBeNull()

    await user.click(screen.getByRole('checkbox', { name: 'Select all rejectable requests' }))
    expect(screen.getByRole('button', { name: 'Clear selection' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Reject selected' }))
    const dialog = await screen.findByRole('alertdialog', { name: /^Reject \d+ requests$/ })
    expect(within(dialog).getByRole('button', { name: 'Reject selected' })).toBeDisabled()

    // 泄露的 i18n key 视为失败
    expect(screen.queryByText(/delivery\.approvals/)).not.toBeInTheDocument()
  })

  it('英文界面下计数、空态与错误态文案为英文', async () => {
    await switchToEnglish()
    renderPage()
    // 计数文案带插值（共 N 条 → N total），只由分页条展示一次且插值跨元素节点
    expect(await screen.findByText(/\d+ total/)).toBeInTheDocument()

    cleanup()
    renderPage(['/approvals'], 'empty')
    expect(await screen.findByText('No approval records')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clear filters' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1, name: 'Approvals' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Docs' })).toBeInTheDocument()
    const view = within(screen.getByRole('group', { name: 'View mode' }))
    expect(view.getByRole('button', { name: 'Workbench' })).toBeInTheDocument()
    expect(view.getByRole('button', { name: 'Table' })).toBeInTheDocument()
    // 空态没有来自服务端的用户内容，可以检查整页及读屏文案。
    await userEvent.click(screen.getByRole('button', { name: /Advanced filters/ }))
    expect(document.body).not.toHaveTextContent(/\p{Script=Han}/u)
    for (const element of document.querySelectorAll('[aria-label], [placeholder], [title]')) {
      for (const attribute of ['aria-label', 'placeholder', 'title']) {
        expect(element.getAttribute(attribute) ?? '').not.toMatch(/\p{Script=Han}/u)
      }
    }

    cleanup()
    renderPage(['/approvals'], 'error')
    expect(await screen.findByText('Failed to load the approval list')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent(/\p{Script=Han}/u)
  })

  it('英文界面下详情区块、动作与二次确认文案为英文', async () => {
    await switchToEnglish()
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()

    // 详情区块标题：快照 / 事实 / 差异合并为单一「目标状态」分区，
    // 申请理由独立成卡，流转记录仍在
    for (const title of ['Risk and impact', 'Request reason', 'Target state', 'Timeline']) {
      expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument()
    }
    // 主从布局不再有「关闭详情」按钮（面板常驻），改为操作条右侧的快捷键提示
    expect(screen.queryByRole('button', { name: 'Close detail' })).not.toBeInTheDocument()
    expect((await screen.findAllByText(/Ctrl\+Enter approve and run/)).length).toBeGreaterThan(0)

    // 审批动作按钮（钉在模态框作用域内：卡片流行内也有同名按钮）
    await user.click(within(detailPanel()).getByRole('button', { name: 'Approve and run' }))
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

// 视图切换：工作台（默认，右栏常驻）↔ 表格（详情抽屉）
describe('/approvals 视图切换', () => {
  const VIEW_KEY = 'beacon.approvals.viewMode'

  /** 视图切换控件容器 */
  function viewSwitch(): HTMLElement {
    const node = document.querySelector('[data-slot="approval-view-switch"]')
    if (!(node instanceof HTMLElement)) throw new Error('视图切换控件未渲染')
    return node
  }

  /** 表格视图容器（表格模式才有） */
  function tableView(): HTMLElement | null {
    const node = document.querySelector('[data-slot="approval-table"]')
    return node instanceof HTMLElement ? node : null
  }

  /** 表格里的某一行（按申请编号定位） */
  function tableRow(requestId: string): HTMLElement {
    const node = document.querySelector(
      `[data-slot="approval-table"] tr[data-request-id="${CSS.escape(requestId)}"]`,
    )
    if (!(node instanceof HTMLElement)) throw new Error(`表格里没有 ${requestId} 这一行`)
    return node
  }

  afterEach(async () => {
    // setup.ts 不清 localStorage，视图偏好是模块级单例，必须逐用例复位
    resetApprovalsViewModeForTests()
    await i18next.changeLanguage('zh-CN')
  })

  it('默认是工作台视图：没有表格，工作台结构在', async () => {
    renderPage()

    expect(await screen.findByText('提审变更单 #5002：经济系统配置调优')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="approval-workbench"]')).not.toBeNull()
    expect(tableView()).toBeNull()
    // 切换控件自身带当前模式，便于读屏与断言
    expect(viewSwitch()).toHaveAttribute('data-mode', 'workbench')
    expect(within(viewSwitch()).getByRole('button', { name: '工作台' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(viewSwitch()).getByRole('button', { name: '表格' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('点「表格」后出现表格、工作台结构消失，并把偏好写进 localStorage', async () => {
    renderPage()
    const user = userEvent.setup()

    await screen.findByText('提审变更单 #5002：经济系统配置调优')
    await user.click(within(viewSwitch()).getByRole('button', { name: '表格' }))

    await waitFor(() => {
      expect(tableView()).not.toBeNull()
    })
    // 工作台原本自动选中了第一条；切表格时不能因为 URL 清理晚一帧而闪出详情抽屉。
    expect(document.querySelector('[data-slot="sheet-content"]')).toBeNull()
    // 两种视图互斥：工作台的双栏结构整体让位，而不是叠在一起
    expect(document.querySelector('[data-slot="approval-workbench"]')).toBeNull()
    expect(document.querySelector('[data-slot="approval-queue"]')).toBeNull()
    expect(viewSwitch()).toHaveAttribute('data-mode', 'table')
    expect(localStorage.getItem(VIEW_KEY)).toBe('table')

    // 切回工作台：结构回来、偏好改写
    await user.click(within(viewSwitch()).getByRole('button', { name: '工作台' }))
    await waitFor(() => {
      expect(document.querySelector('[data-slot="approval-workbench"]')).not.toBeNull()
    })
    expect(tableView()).toBeNull()
    expect(localStorage.getItem(VIEW_KEY)).toBe('workbench')
  })

  it('切表格不闪抽屉，后续同页通知深链在切换和关闭后仍可重开相同申请', async () => {
    renderPage(['/approvals'], 'normal', <Link to="/approvals/apr_change_9101">前往审批</Link>)
    const user = userEvent.setup()
    await within(detailPanel()).findByText('风险与影响')
    const addedSheets: Node[] = []
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) {
          if (node instanceof Element && node.matches('[data-slot="sheet-content"]')) addedSheets.push(node)
        }
      }
    })
    observer.observe(document.body, { childList: true, subtree: true })
    try {
      await user.click(within(viewSwitch()).getByRole('button', { name: '表格' }))
      await waitFor(() => {
        expect(tableRow('apr_change_9101')).not.toHaveAttribute('aria-current')
      })
      expect(addedSheets).toHaveLength(0)
    } finally {
      observer.disconnect()
    }

    const link = screen.getByRole('link', { name: '前往审批' })
    await user.click(link)
    expect(tableRow('apr_change_9101')).toHaveAttribute('aria-current', 'true')
    expect(await screen.findByRole('dialog')).toContainElement(detailPanel())
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    // 抽屉关闭时表格行仍可聚焦；组合键不能被当成普通回车，再次打开详情。
    tableRow('apr_change_9101').focus()
    await user.keyboard('j{ArrowDown}{Control>}{Enter}{/Control}')
    expect(tableView()?.querySelector('[aria-current]')).toBeNull()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    await user.click(link)
    expect(await screen.findByRole('dialog')).toContainElement(detailPanel())
  })

  it('队列加载完成前切表格不自动开抽屉，行上普通回车仍可开详情', async () => {
    renderPage()
    // 同步点击，保证事件早于异步列表和工作台的自动选中。
    expect(document.querySelector('[data-slot="approval-card"]')).toBeNull()
    fireEvent.click(within(viewSwitch()).getByRole('button', { name: '表格' }))
    const row = await waitFor(() => tableRow('apr_change_9101'))
    expect(row).not.toHaveAttribute('aria-current')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    row.focus()
    await userEvent.setup().keyboard('{Enter}')
    expect(await screen.findByRole('dialog')).toContainElement(detailPanel())
    expect(row).toHaveAttribute('aria-current', 'true')
  })

  it('表格滚动区可独立横纵滚动，批量条与分页不随宽表移动', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage()
    await waitFor(() => tableRow('apr_change_9101'))
    const table = tableView()
    expect(table).toHaveClass('min-w-0', 'overflow-x-auto', 'lg:overflow-y-auto')
    expect(table).toHaveAttribute('tabindex', '0')
    expect(table?.closest('[data-slot="list-card-scroll"]')).not.toHaveClass('md:overflow-y-auto')
    expect(table).not.toContainElement(document.querySelector('[data-slot="approval-batch-bar"]'))
    expect(table).not.toContainElement(screen.getByRole('button', { name: '下一页' }))
  })

  it('引用触发点聚焦时不劫持方向键、j/k 和批准快捷键', async () => {
    renderPage()
    const user = userEvent.setup()
    await within(detailPanel()).findByText('风险与影响')
    const current = approvalCard(screen.getByText('提审变更单 #5002：经济系统配置调优'))
    const references = render(
      <>
        <button data-slot="approval-reference">查看关联申请</button>
        <button data-reference-kind="server">查看服务器</button>
      </>,
    )
    for (const trigger of references.container.querySelectorAll('button')) {
      trigger.focus()
      await user.keyboard('j{ArrowDown}')
      expect(current).toHaveAttribute('aria-current', 'true')
      await user.keyboard('{Control>}{Enter}{/Control}')
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    }
  })

  it('表格抽屉不抢引用窗的焦点、按键或 Esc，窗关闭后 Esc 仍可退出抽屉', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage(['/approvals/apr_change_9101'])
    const user = userEvent.setup()
    await within(detailPanel()).findByText('风险与影响')
    const sheet = screen.getByRole('dialog')
    // 模拟挂在抽屉之外的查询浮层，独立验证外层守卫，不依赖引用组件本身的事件拦截。
    const popup = render(<div data-slot="approval-reference-panel"><button>刷新关联对象</button></div>)
    await user.click(screen.getByRole('button', { name: '刷新关联对象' }))
    expect(sheet).toBeInTheDocument()
    // 即使非模态小窗的焦点暂时回到抽屉，审批快捷键仍应让位。
    sheet.focus()
    await user.keyboard('j{ArrowDown}')
    expect(tableRow('apr_change_9101')).toHaveAttribute('aria-current', 'true')
    await user.keyboard('{Control>}{Enter}{/Control}')
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(sheet).toBeInTheDocument()
    popup.unmount()
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(sheet).not.toBeInTheDocument()
    })
  })

  it('预置 localStorage 为 table 时首屏直接是表格', async () => {
    // 模块级快照只在 import 时读过一次 storage，故用 reset 的封装把偏好写进去再挂载页面
    resetApprovalsViewModeForTests('table')
    renderPage()

    await waitFor(() => {
      expect(tableView()).not.toBeNull()
    })
    expect(document.querySelector('[data-slot="approval-workbench"]')).toBeNull()
    expect(viewSwitch()).toHaveAttribute('data-mode', 'table')
    // 表格模式不自动打开抽屉：首屏不该被 560px 侧栏盖住整张表
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('非法偏好值回落到默认的工作台视图', async () => {
    localStorage.setItem(VIEW_KEY, 'kanban')
    // reset 不传参只清内存快照与 storage；这里改回非法值以验证读取侧的回落
    resetApprovalsViewModeForTests()
    localStorage.setItem(VIEW_KEY, 'kanban')
    renderPage()

    await screen.findByText('提审变更单 #5002：经济系统配置调优')
    expect(viewSwitch()).toHaveAttribute('data-mode', 'workbench')
    expect(document.querySelector('[data-slot="approval-workbench"]')).not.toBeNull()
  })

  it('已有缓存时重开表格详情，不自动聚焦首个关联对象，按一次 Esc 即可退出', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage(['/approvals/apr_rezone_9109'])
    const user = userEvent.setup()
    await within(detailPanel()).findByRole('button', { name: '华东大区' })
    await user.keyboard('{Escape}')
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument() })
    await user.click(tableRow('apr_rezone_9109'))
    const drawer = await screen.findByRole('dialog', { name: '审批详情' })
    expect(drawer).toHaveFocus()
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    await user.keyboard('{Escape}')
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument() })
  })
  it('表格模式点行打开详情抽屉并复用同一份详情内容', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage()
    const user = userEvent.setup()

    const row = await waitFor(() => tableRow('apr_change_9101'))
    await user.click(row)

    // 抽屉内是同一个 approval-detail-panel 锚点（作用域变了、语义没变）
    const panel = await waitFor(() => {
      const node = document.querySelector('[data-slot="sheet-content"] [data-slot="approval-detail-panel"]')
      if (!(node instanceof HTMLElement)) throw new Error('详情抽屉未打开')
      return node
    })
    expect(await within(panel).findByText('风险与影响')).toBeInTheDocument()
    // 被点的那一行给出选中态：抽屉里看的就是它
    expect(tableRow('apr_change_9101')).toHaveAttribute('data-selected', 'true')
  })

  it('深链 /approvals/:id 在表格模式下直接开抽屉', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage(['/approvals/apr_change_9101'])

    const panel = await waitFor(() => {
      const node = document.querySelector('[data-slot="sheet-content"] [data-slot="approval-detail-panel"]')
      if (!(node instanceof HTMLElement)) throw new Error('详情抽屉未打开')
      return node
    })
    expect(await within(panel).findByText('风险与影响')).toBeInTheDocument()
  })

  it('表格模式下批量选择与工作台共用同一份勾选范围', async () => {
    resetApprovalsViewModeForTests('table')
    renderPage()
    const user = userEvent.setup()

    // 批量条随「有可选行」出现：等数据行落地，loading 骨架阶段还没有可勾选的东西
    await waitFor(() => {
      expect(tableRow('apr_change_9101')).toBeInTheDocument()
    })
    await user.click(await screen.findByRole('checkbox', { name: '全选可批量操作的申请' }))
    // 全量表格保留接口顺序；全选范围只包含当前页仍处于 pending 且可拒绝的行。
    const selectableCount = screen.getAllByRole('checkbox', { name: /^选择申请 / }).length
    expect(screen.getByText(`已选 ${String(selectableCount)} 条`)).toBeInTheDocument()
  })

  it('表格模式的列头、切换控件与过期提示走同一套 i18n', async () => {
    setLocale('en')
    await act(async () => {
      await i18next.changeLanguage('en')
    })
    resetApprovalsViewModeForTests('table')
    renderPage()

    await waitFor(() => {
      expect(tableView()).not.toBeNull()
    })
    const headText = document.querySelector('[data-slot="approval-table"] thead')?.textContent ?? ''
    expect(headText).toContain('Summary')
    expect(headText).toContain('Risk')
    expect(headText).toContain('Actions')
    expect(headText).not.toMatch(/[\u4e00-\u9fff]/)
    expect(within(viewSwitch()).getByRole('button', { name: 'Table' })).toHaveAttribute('aria-pressed', 'true')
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
