// /mcp-clients 页面测试：常规渲染、空态、配置卡（启用 / 未启用）、
// 创建提审（幂等键 + 一次性明文）、轮换、吊销直执、详情面板。
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'
import { http, HttpResponse } from 'msw'

import { fetchMcpClients } from '../../api/mcp'
import { i18next } from '../../i18n'
import McpClientsPage from '../../pages/mcp-clients'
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

describe('/mcp-clients MCP 客户端页', () => {
  it('常规态渲染客户端列表与 profile', async () => {
    useScenario('normal')
    renderPage(<McpClientsPage />)

    expect(await screen.findByText('巡检观测端')).toBeInTheDocument()
    expect(await screen.findByText('内网自动化平台')).toBeInTheDocument()
    // profile 与状态都有中文标签（不止原始枚举值）
    expect(screen.getAllByText('只读').length).toBeGreaterThan(0)
    expect(screen.getAllByText('自动化').length).toBeGreaterThan(0)
    expect(screen.getAllByText('已吊销').length).toBeGreaterThan(0)
  })

  it('空态给出创建引导，且配置卡显示未启用指引', async () => {
    useScenario('empty')
    renderPage(<McpClientsPage />)

    expect(
      await screen.findByText('暂无 MCP 客户端，点击「申请创建客户端」接入第一个外部 Agent'),
    ).toBeInTheDocument()
    // empty 场景的配置为未启用：展示配置指引而非报错
    expect(
      await screen.findByText(
        'MCP 入口未启用，外部 Agent 无法连接。在配置文件设置 mcp.enabled 并完成公网基址与可信反代配置后重启控制面。',
      ),
    ).toBeInTheDocument()
  })

  it('配置卡展示部署事实与启动项提示', async () => {
    useScenario('normal')
    renderPage(<McpClientsPage />)

    expect(screen.getByRole('heading', { level: 1, name: 'MCP 客户端' })).toBeVisible()
    expect(await screen.findByText('MCP 入口配置')).toBeVisible()
    expect(await screen.findByText('https://beacon.example.com')).toBeVisible()
    expect(await screen.findByText('反向代理')).toBeVisible()
    const toggle = screen.getByRole('button', { name: '查看接入配置' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('机器注册')).toBeNull()
    await userEvent.setup().click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('10.0.0.0/8, 172.16.0.0/12')).toBeVisible()
    expect(screen.getByText('automation 可执行审批决定')).toBeVisible()
    // 展开完整配置后说明必须通过启动项修改
    expect(
      screen.getByText('这些是启动项：修改需编辑配置文件并重启控制面，管理台不提供写入。'),
    ).toBeInTheDocument()
    // 文档入口存在
    expect(screen.getByRole('link', { name: /查看部署文档/ })).toBeInTheDocument()
  })

  it('配置端点失败时展示错误态而非静默', async () => {
    useScenario('normal')
    server.use(http.get('/admin/v2/mcp/config', () => HttpResponse.json({ code: 'boom', message: '配置读取失败' }, { status: 500 })))
    renderPage(<McpClientsPage />)

    // 列表仍可渲染（两卡独立）
    expect(await screen.findByText('巡检观测端')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText(/配置读取失败/)).toBeInTheDocument()
    })
  })

  it('申请创建客户端：带幂等键、提交原因、展示一次性明文', async () => {
    useScenario('normal')
    server.use(
      http.post('/admin/v2/mcp-clients', async ({ request }) => {
        expect(request.headers.get('Idempotency-Key')).not.toBeNull()
        expect((await request.json()) as Record<string, unknown>).toMatchObject({
          displayName: '新接入平台',
          profile: 'automation',
          reason: '用于内网自动化',
        })
        return HttpResponse.json(
          {
            approvalRequestId: 'apr_mcp_create',
            clientId: 'mcp_new',
            clientSecret: 'mcs_plaintext_once',
            status: 'pending',
          },
          { status: 202 },
        )
      }),
    )
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    await screen.findByText('巡检观测端')
    await user.click(screen.getByRole('button', { name: '申请创建客户端' }))

    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText('名称'), '新接入平台')
    // profile 选择（默认 observer，此处显式改选 automation）
    await user.click(within(dialog).getByRole('combobox', { name: 'profile' }))
    await user.click(await screen.findByRole('option', { name: '自动化' }))
    await user.type(within(dialog).getByLabelText('审批原因'), '用于内网自动化')
    await user.click(within(dialog).getByRole('button', { name: '提交申请' }))

    // 一次性明文弹窗：secret 只此一次可见
    expect(await screen.findByText('创建申请已提交，请保存 secret')).toBeVisible()
    expect(screen.getByText('mcs_plaintext_once')).toBeVisible()
    await user.click(screen.getByRole('button', { name: '我已保存' }))
    expect(screen.queryByText('mcs_plaintext_once')).toBeNull()
    expect(screen.getByRole('link', { name: '前往审批中心查看进度' })).toHaveAttribute('href', '/approvals/apr_mcp_create')
    expect(screen.getByText('申请已提交，需在审批中心批准后才会生效。')).toBeVisible()
  })

  it('提审响应缺失明文时给出重新申请提示（不静默）', async () => {
    useScenario('normal')
    server.use(
      http.post('/admin/v2/mcp-clients', () =>
        // 幂等重放：服务端不再返回 clientSecret
        HttpResponse.json({ approvalRequestId: 'apr_replay', clientId: 'mcp_replay', status: 'pending' }, { status: 202 }),
      ),
    )
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    await screen.findByText('巡检观测端')
    await user.click(screen.getByRole('button', { name: '申请创建客户端' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText('名称'), '重复提交')
    await user.type(within(dialog).getByLabelText('审批原因'), '重试')
    await user.click(within(dialog).getByRole('button', { name: '提交申请' }))

    expect(
      await screen.findByText('该申请为重复提交，服务端未生成新的明文 secret。请重新申请轮换以获取新明文。'),
    ).toBeInTheDocument()
  })

  it('点击行展开非模态详情面板并显示 profile 能力说明', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    expect(screen.queryByText('客户端详情')).not.toBeInTheDocument()
    await user.click(await screen.findByText('巡检观测端'))

    expect(await screen.findByText('客户端详情')).toBeInTheDocument()
    // 非模态：不应出现 role=dialog
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.getByText('只能调用只读观测工具，不能发起任何变更申请。'),
    ).toBeInTheDocument()
    // 生效态提供轮换与吊销
    expect(screen.getByRole('button', { name: '轮换 secret' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '立即吊销' })).toBeInTheDocument()
  })

  it('已吊销客户端只提供重新启用', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    await user.click(await screen.findByText('内网自动化平台'))
    await screen.findByText('客户端详情')

    expect(screen.getByRole('button', { name: '重新启用' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '轮换 secret' })).not.toBeInTheDocument()
  })

  it('开发模式下 Web 重新启用仍提交带原因的审批申请，不显示明文且状态仍为吊销', async () => {
    useScenario('huge')
    const requests: string[] = []
    server.use(http.post('/admin/v2/mcp-clients/:clientId/enable', async ({ request }) => {
      requests.push(request.headers.get('Idempotency-Key') ?? '')
      expect(await request.clone().json()).toEqual({ reason: '恢复接入' })
    }))
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)
    await user.click(await screen.findByText('外部集成 01'))
    await user.click(await screen.findByRole('button', { name: '重新启用' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByRole('button', { name: '提交申请' })).toBeDisabled()
    await user.type(dialog.getByLabelText('审批原因'), '恢复接入')
    await user.click(dialog.getByRole('button', { name: '提交申请' }))
    expect(await screen.findByRole('link', { name: '前往审批中心查看进度' })).toHaveAttribute('href', expect.stringMatching(/^\/approvals\/apr_mcp_/))
    expect(requests).toHaveLength(1)
    expect(requests[0]).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(within(screen.getByRole('complementary')).getByText('已吊销')).toBeVisible()
  })

  it('英文目录清楚标注客户端角色、可用工具与控制台审批边界', async () => {
    useScenario('normal')
    const original = i18next.language
    await i18next.changeLanguage('en')
    try {
      const view = renderPage(<McpClientsPage />)
      expect(screen.getByRole('heading', { name: 'MCP clients', level: 1 })).toBeVisible()
      await userEvent.setup().click(await screen.findByText('发布验证端'))
      const panel = within(await screen.findByRole('complementary', { name: 'Client details' }))
      expect(await panel.findByText('248 tools')).toBeVisible()
      expect(panel.getByText(/Development mode does not grant decision rights/)).toBeVisible()
      expect(panel.getByRole('link', { name: 'View invocation trail' })).toBeVisible()
      view.unmount()
    } finally {
      await i18next.changeLanguage(original)
    }
  })

  it('轮换需要填写原因并带幂等键，成功后展示新明文', async () => {
    useScenario('normal')
    server.use(
      http.post('/admin/v2/mcp-clients/:clientId/rotate', async ({ request }) => {
        expect(request.headers.get('Idempotency-Key')).not.toBeNull()
        expect((await request.json()) as Record<string, unknown>).toMatchObject({ reason: '凭据疑似泄露' })
        return HttpResponse.json(
          {
            approvalRequestId: 'apr_rotate',
            clientId: 'mcp_7f3a91c4e8b25d60a1f9',
            clientSecret: 'mcs_rotated_once',
            status: 'pending',
          },
          { status: 202 },
        )
      }),
    )
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    await user.click(await screen.findByText('巡检观测端'))
    await user.click(await screen.findByRole('button', { name: '轮换 secret' }))

    const dialog = await screen.findByRole('dialog')
    // 未填原因时提交按钮禁用
    expect(within(dialog).getByRole('button', { name: '提交申请' })).toBeDisabled()
    await user.type(within(dialog).getByLabelText('审批原因'), '凭据疑似泄露')
    await user.click(within(dialog).getByRole('button', { name: '提交申请' }))

    expect(await screen.findByText('轮换申请已提交，请保存新 secret')).toBeInTheDocument()
    expect(screen.getByText('mcs_rotated_once')).toBeInTheDocument()
  })

  it('吊销为直执：二次确认后立即生效且不等待审批', async () => {
    useScenario('normal')
    server.use(
      http.post('/admin/v2/mcp-clients/:clientId/revoke', () => HttpResponse.json({ ok: true })),
    )
    const user = userEvent.setup()
    renderPage(<McpClientsPage />)

    await user.click(await screen.findByText('巡检观测端'))
    await user.click(await screen.findByRole('button', { name: '立即吊销' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(
      within(dialog).getByText(
        '吊销是止损动作，立即执行且不需要审批。该客户端已签发的 token 全部即时失效，且无法再换取新 token。',
      ),
    ).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: '确认吊销' }))

    // 吊销后详情收起，列表出现第二个「已吊销」
    await waitFor(() => {
      expect(screen.queryByText('客户端详情')).not.toBeInTheDocument()
    })
  })

  it('错误场景展示列表加载失败', async () => {
    useScenario('error')
    renderPage(<McpClientsPage />)

    // 列表卡与配置卡各自独立取数，error 场景下两处都失败 → 各出现一次错误文案。
    // 断言精确条数（而非 >0），才能真正证明"两卡独立降级"。
    await waitFor(() => {
      expect(screen.getAllByText(/模拟内部错误/)).toHaveLength(2)
    })
  })

  it('超量目录按服务端总数翻页；筛选查到末页记录，重置到首页并清除旧详情', async () => {
    useScenario('huge')
    const user = userEvent.setup()
    const calls: URLSearchParams[] = []
    server.use(http.get('/admin/v2/mcp-clients', ({ request }) => {
      calls.push(new URL(request.url).searchParams)
    }))
    renderPage(<McpClientsPage />)
    expect(await screen.findByText('外部集成 01')).toBeVisible()
    expect(screen.getAllByRole('row')).toHaveLength(21)
    expect(screen.queryByText('外部集成 60')).toBeNull()
    expect(screen.getByText('客户端总数').parentElement).toHaveTextContent('60')
    expect(screen.getByText('第 1 / 3 页 · 共 60 条')).toBeVisible()
    await user.click(screen.getByRole('button', { name: '下一页' }))
    const row = await screen.findByRole('row', { name: /外部集成 21/ })
    row.focus()
    await user.keyboard('{Enter}')
    expect(await screen.findByRole('complementary', { name: '客户端详情' })).toBeVisible()
    await user.type(screen.getByLabelText('搜索客户端'), '集成 60')
    expect(await screen.findByText('外部集成 60')).toBeVisible()
    expect(screen.queryByRole('complementary', { name: '客户端详情' })).toBeNull()
    expect(screen.getAllByRole('row')).toHaveLength(2)
    await user.click(screen.getByRole('combobox', { name: '角色' }))
    await user.click(await screen.findByRole('option', { name: '只读' }))
    await user.click(screen.getByRole('combobox', { name: '状态' }))
    await user.click(await screen.findByRole('option', { name: '生效' }))
    await waitFor(() => {
      expect(Object.fromEntries(calls.at(-1) ?? [])).toMatchObject({
        keyword: '集成 60', profile: 'observer', status: 'active', page: '1', pageSize: '20',
      })
    })
    expect(await screen.findByText('外部集成 60')).toBeVisible()
    await user.click(screen.getByRole('button', { name: '重置筛选' }))
    expect(await screen.findByText('外部集成 01')).toBeVisible()
  })

  it('深链按 ID 读取不在第一页的客户端，工具数来自部署配置，开发免审不影响 Web', async () => {
    useScenario('huge')
    const id = `mcp_huge057${'x'.repeat(20)}`
    server.use(http.get('/admin/v2/mcp/config', () => HttpResponse.json({
      enabled: true, trustedProxyCidrs: [], allowedHosts: [], developmentMode: true, productionMode: false,
      allowApprovalDecide: false, toolCounts: { observer: 13, automation: 157 },
    })))
    renderPage(<McpClientsPage />, `/mcp-clients?client=${id}`)
    const panel = await screen.findByRole('complementary', { name: '客户端详情' })
    expect(await within(panel).findByText('外部集成 58')).toBeVisible()
    expect(await within(panel).findByText('157 个')).toBeVisible()
    expect(within(panel).getByRole('link', { name: '查看调用流水' })).toHaveAttribute('href', `/mcp-invocations?client=${id}`)
    expect(screen.getByText(/开发免审仅作用于 MCP 业务调用/)).toBeVisible()
    expect(screen.getByText(/Web 创建、轮换与启用仍需人工审批/)).toBeVisible()
    expect(within(panel).getByText(/不授予审批决定权限/)).toBeVisible()
    await userEvent.setup().keyboard('{Escape}')
    expect(screen.queryByRole('complementary', { name: '客户端详情' })).toBeNull()
  })

  it('生产模式隐藏关键工具，已吊销客户端不能使用角色目录中的工具', async () => {
    useScenario('normal')
    server.use(http.get('/admin/v2/mcp/config', () => HttpResponse.json({
      enabled: true, trustedProxyCidrs: [], allowedHosts: [], productionMode: true, developmentMode: false,
      allowApprovalDecide: true, toolCounts: { observer: 10, automation: 30 },
    })))
    renderPage(<McpClientsPage />)
    await userEvent.setup().click(await screen.findByText('内网自动化平台'))
    const panel = await screen.findByRole('complementary', { name: '客户端详情' })
    expect(await within(panel).findByText('0 个')).toBeVisible()
    expect(within(panel).getByText(/已吊销，无法发起新调用/)).toBeVisible()
    expect(within(panel).getByText(/生产模式隐藏关键风险工具/)).toBeVisible()
    expect(within(panel).queryByText('automation 可执行审批决定')).toBeNull()
  })

  it('旧接口无总数和工具数时保留列表与角色说明，不把当前页当全量或推算权限', async () => {
    useScenario('normal')
    const { items } = await fetchMcpClients()
    server.use(
      http.get('/admin/v2/mcp-clients', () => HttpResponse.json({ items })),
      http.get('/admin/v2/mcp/config', () => HttpResponse.json({
        enabled: true, trustedProxyCidrs: [], allowedHosts: [], productionMode: false, developmentMode: false,
      })),
    )
    renderPage(<McpClientsPage />)
    await userEvent.setup().click(await screen.findByText('巡检观测端'))
    expect(screen.getByText('客户端总数').parentElement).toHaveTextContent('—')
    expect(screen.queryByRole('button', { name: '下一页' })).toBeNull()
    expect(await screen.findByText(/未取得当前部署的工具数/)).toBeVisible()
    expect(screen.getByText(/只能调用只读观测工具/)).toBeVisible()
  })

  it('列表失败但配置正常时，配置卡不受影响（独立降级）', async () => {
    useScenario('normal')
    server.use(
      http.get('/admin/v2/mcp-clients', () =>
        HttpResponse.json({ code: 'boom', message: '客户端列表加载失败' }, { status: 500 }),
      ),
    )
    renderPage(<McpClientsPage />)

    // 列表报错，但配置卡正常展示部署事实
    await waitFor(() => {
      expect(screen.getByText(/客户端列表加载失败/)).toBeInTheDocument()
    })
    expect(await screen.findByText('MCP 入口配置')).toBeInTheDocument()
    expect(screen.getByText('https://beacon.example.com')).toBeInTheDocument()
  })
})
