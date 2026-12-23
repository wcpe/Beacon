import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import NamespaceSelect from '../../features/cluster/namespace-select'
import EnvsPage from '../../pages/envs'
import NamespacesPage from '../../pages/namespaces'
import { i18next } from '../../i18n'
import { createTestServer, renderPage, useScenario } from './harness'

const server = createTestServer()
beforeAll(() => { server.listen({ onUnhandledRequest: 'error' }) })
afterEach(async () => { server.resetHandlers(); await i18next.changeLanguage('zh-CN') })
afterAll(() => { server.close() })

describe('资源组织目录', () => {
  it('旧集群选择器保留百条后的目标，查询可见候选时不重置作用域', async () => {
    useScenario('huge')
    const picked: number[] = []
    renderPage(<NamespaceSelect value={121} onChange={(id) => { picked.push(id) }} />)
    const input = await screen.findByDisplayValue('ns-121')
    await userEvent.type(input, 'ns-125')
    expect(await screen.findByRole('option', { name: 'ns-125' })).toBeInTheDocument()
    expect(picked).toEqual([])
  })

  it('按主键直达后页环境，按映射成员跳至对应命名空间', async () => {
    useScenario('huge')
    renderPage(<EnvsPage />, '/envs?envId=121')
    expect(await screen.findByRole('link', { name: /ns-121/ })).toHaveAttribute('href', '/namespaces?namespaceId=121')
  })

  it('命名空间反向链接按环境主键定位，信任只请求当前对象并保留方向过滤', async () => {
    useScenario('normal')
    const user = userEvent.setup()
    const requests: URLSearchParams[] = []
    server.use(http.get('/admin/v2/namespace-trusts', ({ request }) => {
      requests.push(new URL(request.url).searchParams)
      return HttpResponse.json({ items: [], total: 0 })
    }))
    renderPage(<NamespacesPage />, '/namespaces?namespaceId=2')
    expect(await screen.findByRole('link', { name: /测试/ })).toHaveAttribute('href', '/envs?envId=2')
    await waitFor(() => { expect(requests[0]?.get('namespaceId')).toBe('2') })
    await user.selectOptions(screen.getByLabelText('信任方向'), 'incoming')
    await waitFor(() => { expect(requests.at(-1)?.get('toNamespaceId')).toBe('2') })
    expect(requests.at(-1)?.get('page')).toBe('1')
    expect(requests.at(-1)?.has('fromNamespaceId')).toBe(false)
  })

  it('完整映射包含候选页之外的成员，刷新时合并并发新增，保存携带最新版本', async () => {
    useScenario('huge')
    const user = userEvent.setup({ delay: null })
    const writes: { namespaceIds: number[]; expectedVersion: string }[] = []
    server.use(
      http.get('/admin/v2/envs', () => {
        const ids = writes.length === 0 ? [1, 131, 135] : [1, 131, 135, 148]
        return HttpResponse.json({ total: 1, items: [{
          id: 1, name: 'env-1', namespaceCount: ids.length, mappingVersion: writes.length === 0 ? 'version-1' : 'version-2',
          namespaces: ids.map((id) => ({ id, name: id === 1 ? 'prod' : `ns-${String(id)}` })),
        }] })
      }),
      http.put('/admin/v2/envs/1/namespaces', async ({ request }) => {
        writes.push(await request.json() as typeof writes[number])
        return writes.length === 1 ? HttpResponse.json({ code: 'ENV_NAMESPACE_CONFLICT', message: '映射已变化' }, { status: 409 }) : HttpResponse.json({})
      }),
    )
    renderPage(<EnvsPage />, '/envs?envId=1')
    await user.click(await screen.findByRole('button', { name: '设置映射' }))
    const dialog = within(await screen.findByRole('dialog'))
    await user.click(await dialog.findByRole('checkbox', { name: 'prod' }))
    await user.click(dialog.getByRole('button', { name: '保存映射' }))
    await user.click(await dialog.findByRole('button', { name: '刷新并核对' }))
    const save = dialog.getByRole('button', { name: '保存映射' })
    await waitFor(() => { expect(save).toBeEnabled() })
    await user.click(save)
    expect(await screen.findByRole('status')).toHaveTextContent('映射已保存')
    expect(writes).toEqual([
      { namespaceIds: [131, 135], expectedVersion: 'version-1' },
      { namespaceIds: [131, 135, 148], expectedVersion: 'version-2' },
    ])
  })

  it('整集跨页勾选保留首尾成员，冲突后能保留草稿并重新核对', async () => {
    useScenario('huge')
    const user = userEvent.setup()
    const bodies: { namespaceIds: number[]; expectedVersion: string }[] = []
    server.use(http.put('/admin/v2/envs/1/namespaces', async ({ request }) => {
      bodies.push(await request.json() as typeof bodies[number])
      return HttpResponse.json({ code: 'ENV_NAMESPACE_CONFLICT', message: '映射已变化' }, { status: 409 })
    }))
    renderPage(<EnvsPage />, '/envs?envId=1')
    await user.click(await screen.findByRole('button', { name: '设置映射' }))
    const dialog = within(await screen.findByRole('dialog'))
    await user.click(await dialog.findByRole('checkbox', { name: 'prod' }))
    await user.click(dialog.getByRole('button', { name: '未分配' }))
    await user.click(await dialog.findByRole('checkbox', { name: 'ns-131' }))
    await user.click(dialog.getByRole('button', { name: '下一页' }))
    await user.click(await dialog.findByRole('checkbox', { name: 'ns-145' }))
    expect(dialog.getByText(/新增 2/)).toBeInTheDocument()
    expect(dialog.getByText(/移除 1/)).toBeInTheDocument()
    await user.click(dialog.getByRole('button', { name: '保存映射' }))
    expect(await dialog.findByText(/保留.*选择/)).toBeInTheDocument()
    expect(bodies[0].namespaceIds).toEqual([131, 145])
    expect(bodies[0].expectedVersion).toBeTruthy()
    await user.click(dialog.getByRole('button', { name: '刷新并核对' }))
    await user.click(dialog.getByRole('button', { name: '已选' }))
    expect(await dialog.findByRole('checkbox', { name: 'ns-131' })).toBeChecked()
    expect(dialog.getByRole('checkbox', { name: 'ns-145' })).toBeChecked()
  })

  it('归档状态禁改，永久删除先核对影响和完整编码，提交只返回审批申请', async () => {
    useScenario('huge')
    const user = userEvent.setup({ delay: null })
    renderPage(<NamespacesPage />, '/namespaces?namespaceId=149')
    await user.click(await screen.findByRole('button', { name: '生命周期操作' }))
    expect(screen.queryByRole('button', { name: '轮换接入 token' })).not.toBeInTheDocument()
    const dialog = within(await screen.findByRole('dialog'))
    await user.click(dialog.getByRole('button', { name: '申请永久删除' }))
    expect(await dialog.findByText(/活动服务器/)).toBeInTheDocument()
    await user.type(dialog.getByLabelText('申请原因'), '空间已停用')
    const submit = dialog.getByRole('button', { name: '创建审批申请' })
    expect(submit).toBeDisabled()
    await user.type(dialog.getByLabelText('请输入完整标识确认永久删除'), 'ns-149')
    await user.click(submit)
    expect(await dialog.findByRole('link', { name: '查看统一审批' })).toHaveAttribute('href', expect.stringMatching(/^\/approvals\/apr_/))
  })

  it('失效深链不打开其他对象，英文态给出错误和重试', async () => {
    useScenario('normal')
    await i18next.changeLanguage('en')
    renderPage(<NamespacesPage />, '/namespaces?namespaceId=99999')
    expect(await screen.findByText(/no longer available/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })
})
