// /notifications 通知中心全量页（PR-C + PR-E 行交互改版）：状态/类型过滤、分页、全部已读、
// 行内展开/收起（点击行不再跳走）、行尾直达跳转按钮、展开区「前往审批」跳转、空态分态文案、zh/en 镜像。
// 页面不进侧边导航（铃铛是唯一入口），路由注册与浏览器标题由 shell 层用例锁定。
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { setupServer } from 'msw/node'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { Toaster } from '@beacon/ui'
import { allHandlers, resetMockData, setMockScenario, type MockScenario } from '@beacon/devmock'

import { i18next } from '../i18n'
import NotificationsPage from '../pages/notifications'
import { setLocale } from '../state/locale'
import '../i18n'

const server = setupServer(...allHandlers)

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' })
})

afterEach(async () => {
  server.resetHandlers()
  setLocale('zh-CN')
  await i18next.changeLanguage('zh-CN')
})

afterAll(() => {
  server.close()
})

function renderPage(scenario: MockScenario = 'normal') {
  setMockScenario(scenario)
  resetMockData()
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/notifications']}>
        <PathProbe />
        <NotificationsPage />
      </MemoryRouter>
      <Toaster position="top-center" richColors closeButton />
    </QueryClientProvider>,
  )
}

function PathProbe() {
  const location = useLocation()
  return <span data-testid="current-path">{location.pathname}</span>
}

function pageList(): HTMLElement {
  const el = document.querySelector('[data-slot="notifications-page-list"]')
  expect(el).not.toBeNull()
  return el as HTMLElement
}


/** 向上取通知行容器：用 instanceof 收窄而不是 as/! 断言（仓库 eslint 同时禁用两种写法） */
function notificationRow(element: HTMLElement): HTMLElement {
  const row = element.closest('[data-slot="notification-page-row"]')
  if (!(row instanceof HTMLElement)) {
    throw new Error('未找到通知行容器')
  }
  return row
}

/** 取行尾直达跳转图标按钮（无关联行不存在该按钮，故返回可空但做 instanceof 校验） */
function jumpButtonOf(row: HTMLElement): HTMLElement | null {
  const btn = row.parentElement?.querySelector('[data-slot="notification-jump"]')
  if (btn === null || btn === undefined) {
    return null
  }
  if (!(btn instanceof HTMLElement)) {
    throw new Error('跳转图标按钮类型异常')
  }
  return btn
}

/** 打开 radix Select 并选择指定文案的选项 */
async function pickFilter(user: ReturnType<typeof userEvent.setup>, label: string, optionName: string) {
  await user.click(screen.getByRole('combobox', { name: label }))
  await user.click(await screen.findByRole('option', { name: optionName }, { timeout: 3000 }))
}

describe('/notifications 全量页', () => {
  it('渲染页面骨架与通知行：本地化标题、级别徽章、摘要、相对时间', async () => {
    renderPage()

    expect(screen.getByRole('heading', { level: 1, name: '通知中心' })).toBeInTheDocument()
    expect(screen.getByText(/审批闭环事件的操作员收件箱/)).toBeInTheDocument()

    const list = await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    expect(list).toBeInTheDocument()
    // 四类类型标题与级别徽章都按 type/level 本地化渲染
    expect(within(pageList()).getAllByText('新审批申请').length).toBeGreaterThan(0)
    expect(within(pageList()).getAllByText('审批执行完成').length).toBeGreaterThan(0)
    expect(within(pageList()).getAllByText(/严重|警告|提示/).length).toBeGreaterThan(0)
    // 未读行带未读点与加重底色标记，已读行没有
    const unreadRows = document.querySelectorAll('[data-slot="notification-page-row"][data-unread="true"]')
    const readRows = document.querySelectorAll('[data-slot="notification-page-row"][data-unread="false"]')
    expect(unreadRows.length).toBe(4)
    expect(readRows.length).toBe(4)
    // 行尾直达跳转图标按钮：有审批关联的行才渲染（种子里 8 行只有 1 行无关联）
    expect(document.querySelectorAll('[data-slot="notification-jump"]').length).toBe(7)
    // 收起态不渲染展开详情区
    expect(document.querySelectorAll('[data-slot="notification-detail"]').length).toBe(0)
  })

  it('状态过滤未读：只剩未读行；再过滤到已读：只剩已读行', async () => {
    renderPage()
    const user = userEvent.setup()
    await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })

    await pickFilter(user, '已读状态', '未读')
    await waitFor(() => {
      expect(document.querySelectorAll('[data-slot="notification-page-row"][data-unread="true"]').length).toBe(4)
      expect(document.querySelectorAll('[data-slot="notification-page-row"][data-unread="false"]').length).toBe(0)
    })
    // 未读过滤下已读条目（如命名空间恢复那条）不出现
    expect(screen.queryByText('恢复测试命名空间只读归档状态')).not.toBeInTheDocument()

    await pickFilter(user, '已读状态', '已读')
    await waitFor(() => {
      expect(document.querySelectorAll('[data-slot="notification-page-row"][data-unread="false"]').length).toBe(4)
      expect(document.querySelectorAll('[data-slot="notification-page-row"][data-unread="true"]').length).toBe(0)
    })
    expect(screen.getByText('恢复测试命名空间只读归档状态')).toBeInTheDocument()
  })

  it('类型过滤：只显示所选类型的通知', async () => {
    renderPage()
    const user = userEvent.setup()
    await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })

    await pickFilter(user, '通知类型', '审批已过期')
    await waitFor(() => {
      const rows = document.querySelectorAll('[data-slot="notification-page-row"]')
      // 种子里 expired 两条（已读 + 未读各一）
      expect(rows.length).toBe(2)
    })
    expect(screen.queryByText('提审变更单 #5002：经济系统配置调优')).not.toBeInTheDocument()
    expect(screen.getByText('证据已过期的配置发布申请')).toBeInTheDocument()
  })

  it('行点击：就地展开详情并标记已读，但绝不跳走（路径不变）', async () => {
    renderPage()
    const user = userEvent.setup()
    const summary = await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = notificationRow(summary)
    expect(row).toHaveAttribute('data-unread', 'true')
    expect(row).toHaveAttribute('aria-expanded', 'false')

    await user.click(row)

    // 展开区出现：summary 全文 + reason + 状态描述句 + meta + 前往审批按钮
    expect(row).toHaveAttribute('aria-expanded', 'true')
    const detail = await within(document.body).findByText('该申请已提交，正等待审批人裁决', {}, { timeout: 3000 })
    expect(detail).toBeInTheDocument()
    expect(within(document.body).getAllByText('按变更窗口执行，需统一审批留痕').length).toBeGreaterThan(0)
    expect(within(document.body).getAllByText('前往审批').length).toBeGreaterThan(0)
    // meta 区：类型/级别/时间/关联对象标签
    expect(within(document.body).getAllByText('关联对象').length).toBeGreaterThan(0)

    // 点击行绝不跳走：路径仍是 /notifications
    expect(screen.getByTestId('current-path')).toHaveTextContent('/notifications')

    // 已读标记不丢：行转为已读态（data-unread 翻转为 false）
    await waitFor(() => {
      expect(document.querySelector('[data-slot="notification-page-row"][data-unread="true"]') !== null).toBe(true)
    })
    await waitFor(() => {
      const rows = document.querySelectorAll('[data-slot="notification-page-row"][data-unread="true"]')
      expect(rows.length).toBe(3)
    })

    // 再点同一行收起：展开区消失，aria-expanded 复位
    await user.click(row)
    await waitFor(() => {
      expect(document.querySelectorAll('[data-slot="notification-detail"]').length).toBe(0)
    })
    expect(row).toHaveAttribute('aria-expanded', 'false')
  })

  it('已读审批通知的摘要、标题和键盘只切换详情，详情正文不触发跳转', async () => {
    renderPage()
    const user = userEvent.setup()
    const summary = await screen.findByText('恢复测试命名空间只读归档状态')
    const row = notificationRow(summary)
    expect(row).toHaveAttribute('data-unread', 'false')
    expect(jumpButtonOf(row)).not.toBeNull()

    await user.click(summary)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    await user.click(screen.getByText('关联对象'))
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('current-path')).toHaveTextContent(/^\/notifications$/)

    await user.click(within(row).getByText('审批执行完成'))
    expect(row).toHaveAttribute('aria-expanded', 'false')
    await user.keyboard('{Enter}')
    expect(row).toHaveAttribute('aria-expanded', 'true')
    await user.keyboard(' ')
    expect(row).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByTestId('current-path')).toHaveTextContent(/^\/notifications$/)
  })

  it('行尾直达图标按钮：一键深链审批详情，且不触发展开与已读', async () => {
    renderPage()
    const user = userEvent.setup()
    const summary = await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = notificationRow(summary)
    // 该行未读；容器内（兄弟节点）的跳转图标按钮
    const jump = jumpButtonOf(row)
    expect(jump).not.toBeNull()
    if (jump === null) {
      throw new Error('未找到行尾直达跳转图标按钮')
    }

    await user.click(jump)

    // 直达深链 → /approvals/apr_change_9101
    await waitFor(() => {
      expect(screen.getByTestId('current-path')).toHaveTextContent('/approvals/apr_change_9101')
    })
    // 直达按钮不触发展开（且无详情区出现过）
    expect(document.querySelectorAll('[data-slot="notification-detail"]').length).toBe(0)
  })

  it('展开区内「前往审批」按钮：展开后跳转深链', async () => {
    renderPage()
    const user = userEvent.setup()
    const summary = await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = notificationRow(summary)
    await user.click(row)
    const detail = await within(document.body).findByText('该申请已提交，正等待审批人裁决', {}, { timeout: 3000 })
    expect(detail).toBeInTheDocument()

    const goButton = document.querySelector('[data-slot="notification-go-ref"]')
    if (!(goButton instanceof HTMLElement)) {
      throw new Error('未找到展开区前往审批按钮')
    }
    await user.click(goButton)
    await waitFor(() => {
      expect(screen.getByTestId('current-path')).toHaveTextContent('/approvals/apr_change_9101')
    })
  })

  it('无关联对象的行：展开后无跳转按钮、显示无关联提示，行尾也无直达图标', async () => {
    renderPage()
    const user = userEvent.setup()
    const summary = await within(document.body).findByText('历史审批申请批量过期迁移完成', {}, { timeout: 3000 })
    const row = notificationRow(summary)
    expect(row).toHaveAttribute('data-unread', 'false')
    // 无 refType/refId → 行尾不渲染直达图标按钮
    expect(jumpButtonOf(row)).toBeNull()

    await user.click(row)
    // 已读行展开不重复标记（无写操作失败/闪烁断言，只验证展开内容与无关联提示）
    expect(await within(document.body).findByText('申请已过期未完成审批，操作未执行', {}, { timeout: 3000 })).toBeInTheDocument()
    expect(within(document.body).getByText('无关联对象，无跳转目标')).toBeInTheDocument()
    expect(document.querySelector('[data-slot="notification-go-ref"]')).toBeNull()
    // 已读行展开后仍不跳走
    expect(screen.getByTestId('current-path')).toHaveTextContent('/notifications')
  })

  it('全部已读：toast 汇总后行全部转为已读态；未读过滤下呈空态', async () => {
    renderPage()
    const user = userEvent.setup()
    await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })

    await user.click(screen.getByRole('button', { name: '全部已读' }))
    expect(await screen.findByText('已将 4 条通知标记为已读', {}, { timeout: 3000 })).toBeInTheDocument()

    await waitFor(() => {
      expect(document.querySelectorAll('[data-slot="notification-page-row"][data-unread="true"]').length).toBe(0)
    })

    // 切到未读过滤：已经没有未读，空态文案是分态的「没有未读通知」
    await pickFilter(user, '已读状态', '未读')
    expect(await screen.findByText('没有未读通知', {}, { timeout: 3000 })).toBeInTheDocument()
  })

  it('分页：超大量场景出现分页器并可翻页', async () => {
    renderPage('huge')
    const user = userEvent.setup()
    // huge 场景 1008 条 → 分页器出现
    await within(document.body).findByText(/第 1 \/ \d+ 页 · 共 1\d{3} 条/, {}, { timeout: 3000 })
    // 头部计数必须完成插值（防回归：{{total}} 原样泄漏）
    await within(document.body).findByText('共 1008 条', {}, { timeout: 3000 })
    expect(document.body.textContent).not.toContain('{{total}}')

    // 翻页后行集变化（第一页头部条目消失）
    const firstSummary = (await within(document.body).findAllByText('归档离线 backend-37，退出默认观测范围', {}, { timeout: 3000 }))[0]
    expect(firstSummary).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '下一页' }))
    await within(document.body).findByText(/第 2 \/ \d+ 页/, {}, { timeout: 3000 })
  })

  it('空场景：空态文案与禁用态分页不出现', async () => {
    renderPage('empty')
    expect(await screen.findByText('暂无通知', {}, { timeout: 3000 })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '下一页' })).not.toBeInTheDocument()
  })

  it('英文 locale 下标题、类型与操作渲染英文键（i18n 镜像）', async () => {
    renderPage()
    setLocale('en')
    await i18next.changeLanguage('en')

    expect(await screen.findByRole('heading', { level: 1, name: 'Notifications' }, { timeout: 3000 })).toBeInTheDocument()
    expect((await within(document.body).findAllByText('New approval request', {}, { timeout: 3000 })).length).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: 'Mark all read' })).toBeInTheDocument()
    // 过滤器选项（含「全部」组合项）也走英文字典
    await userEvent.setup().click(screen.getByRole('combobox', { name: 'Read status' }))
    expect(await screen.findByRole('option', { name: 'Unread' }, { timeout: 3000 })).toBeInTheDocument()
    // 按 Escape 关掉下拉，避免遮挡行点击
    await userEvent.setup().keyboard('{Escape}')

    // 展开区英文镜像：状态描述句 / meta 标签 / 前往按钮 / 无关联提示
    const summary = await within(document.body).findByText('提审变更单 #5002：经济系统配置调优', {}, { timeout: 3000 })
    const row = notificationRow(summary)
    await userEvent.setup().click(row)
    expect(await within(document.body).findByText('The request was submitted and awaits a decision', {}, { timeout: 3000 })).toBeInTheDocument()
    expect(within(document.body).getAllByText('Linked object').length).toBeGreaterThan(0)
    expect(within(document.body).getAllByRole('button', { name: 'Go to approval' }).length).toBeGreaterThan(0)

    // 无关联行的英文提示
    const noRefSummary = await within(document.body).findByText('历史审批申请批量过期迁移完成', {}, { timeout: 3000 })
    const noRefRow = notificationRow(noRefSummary)
    await userEvent.setup().click(noRefRow)
    expect(await within(document.body).findByText(/No linked object/, {}, { timeout: 3000 })).toBeInTheDocument()
  })
})
