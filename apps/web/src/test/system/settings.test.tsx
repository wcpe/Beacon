// /settings 运维设置页测试：常规渲染、保存热改项、健康权重保存 rev 递增、归档总览渲染。
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { approveApproval, fetchApprovalDetail } from '../../api/approvals'
import { fetchSettings } from '../../api/system'
import { i18next } from '../../i18n'
import SettingsPage from '../../pages/settings'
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

describe('/settings 运维设置页', () => {
  it('分区导航切换渲染对应分区内容（不同时长堆三块）', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SettingsPage />)

    // 默认「运行参数」分区：热改项种子含 health.ttl-sec；其它分区内容此时不渲染
    expect(await screen.findByText('health.ttl-sec')).toBeInTheDocument()
    expect(screen.queryByText('健康因子权重')).not.toBeInTheDocument()

    // 切到「健康权重」分区
    await user.click(screen.getByRole('button', { name: '健康权重' }))
    expect(await screen.findByText('健康因子权重')).toBeInTheDocument()

    // 切到「归档清理」分区
    await user.click(screen.getByRole('button', { name: '归档清理' }))
    expect(await screen.findByText('归档与清理')).toBeInTheDocument()
  }, 20_000)

  it('归档任务点行展开非模态详情面板（不产生遮罩）', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SettingsPage />)

    await user.click(screen.getByRole('button', { name: '归档清理' }))

    // 点第一个任务行（任务号 #N）
    const jobCell = (await screen.findAllByText(/^#\d+$/))[0]
    await user.click(jobCell)

    // 详情面板为布局内列（非 role=dialog 遮罩）
    expect(await screen.findByText('归档任务详情')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('44 项设置均具备独立的中英说明', async () => {
    useScenario('normal')
    const { items } = await fetchSettings()
    expect(items).toHaveLength(44)
    for (const item of items) {
      const key = `system.settings.descs.${item.key}`
      for (const locale of ['zh-CN', 'en']) {
        expect(i18next.getResource(locale, 'translation', key), `${locale}: ${item.key}`).toEqual(expect.any(String))
      }
    }
  })

  it('运行参数按告警分组显示两个新阈值，离线时间从最后一次心跳起算', async () => {
    useScenario('normal')
    renderPage(<SettingsPage />)
    const alerts = (await screen.findByText('alert.webhook-url')).closest('table') as HTMLElement
    for (const key of ['alert.health-repeat-interval-sec', 'connection.clock-skew-warn-sec']) {
      const row = within(alerts).getByText(key).closest('tr') as HTMLElement
      expect(within(row).getByText('300')).toBeInTheDocument()
    }
    expect(within(alerts).getByText(/0 表示每次/)).toBeInTheDocument()
    expect(within(alerts).getByText(/传输延迟/)).toBeInTheDocument()
    expect(screen.getByText(/最后一次心跳/)).toBeInTheDocument()
    const en = i18next.getFixedT('en')
    expect(en('system.settings.descs.alert.health-repeat-interval-sec')).toContain('86400')
    expect(en('system.settings.descs.connection.clock-skew-warn-sec')).toContain('86399')
    expect(en('system.settings.descs.health.offline-grace-sec')).toContain('last heartbeat')
  })

  it.each([
    ['health.ttl-sec', '30', '0', '45'],
    ['alert.health-repeat-interval-sec', '300', '-1', '0'],
    ['connection.clock-skew-warn-sec', '300', '86400', '86399'],
  ])('高影响设置 %s 拒绝越界、提交申请并在审批执行后生效', async (key, initial, invalid, valid) => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SettingsPage />)
    const row = within((await screen.findByText(key)).closest('tr') as HTMLElement)
    await user.click(row.getByRole('button', { name: '编辑' }))
    const value = row.getByRole('textbox', { name: key })
    const submit = row.getByRole('button', { name: '创建审批申请' })
    expect(submit).toBeDisabled()
    await user.type(row.getByRole('textbox', { name: '申请原因' }), '调整阈值')
    await user.clear(value)
    await user.type(value, invalid)
    await user.click(submit)
    expect(await row.findByRole('alert')).toHaveTextContent(/范围/)
    await user.clear(value)
    await user.type(value, valid)
    await user.click(submit)
    const link = await row.findByRole('link', { name: '查看统一审批' })
    const id = link.getAttribute('href')?.split('/').at(-1) ?? ''
    expect(row.getByText(initial)).toBeInTheDocument()
    expect(await fetchApprovalDetail(id)).toMatchObject({
      status: 'pending', operationKey: 'settings.update.dangerous', resourceId: key, requestReason: '调整阈值',
    })
    await approveApproval(id)
    await waitFor(async () => { expect((await fetchApprovalDetail(id)).status).toBe('succeeded') })
    expect((await fetchSettings()).items.find((item) => item.key === key)?.value).toBe(valid)
  })

  it('普通设置直接保存并刷新当前值', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SettingsPage />)

    const row = within((await screen.findByText('log.level')).closest('tr') as HTMLElement)
    await user.click(row.getByRole('button', { name: '编辑' }))
    const input = row.getByRole('textbox')
    await user.clear(input)
    await user.type(input, 'DEBUG')
    await user.click(row.getByRole('button', { name: '保存' }))
    expect(await row.findByText('DEBUG')).toBeInTheDocument()
    expect(row.queryByRole('link')).not.toBeInTheDocument()
  })

  it('健康权重块展示当前版本 rev', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    renderPage(<SettingsPage />)

    // 切到「健康权重」分区
    await user.click(screen.getByRole('button', { name: '健康权重' }))

    // normal 场景种子权重历史含 rev 2
    expect(await screen.findByText(/当前版本/)).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getAllByText(/#2/).length).toBeGreaterThan(0)
    })
  })
})
