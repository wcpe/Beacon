import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'

import type { ApprovalRequest } from '@beacon/contracts'

import { ApprovalReferences } from '../features/approvals/approval-reference'
import EvidencePanel from '../features/approvals/evidence-panel'
import IntentCard, { buildIntentModel } from '../features/approvals/intent-card'
import { serverRowIdFromLabel, type ApprovalNameResolver } from '../features/approvals/name-resolution'
import { i18next } from '../i18n'

const request: ApprovalRequest = {
  id: 1,
  requestId: 'apr_structured',
  operationKind: 'topology.server_assign',
  operationKey: 'topology.server_assign',
  resourceType: 'server',
  resourceId: '26,27',
  namespaceId: 3,
  status: 'pending',
  riskLevel: 'high',
  requestReason: '',
  safeSummary: '原摘要',
  frozenPayloadSha256: '',
  requesterType: 'human',
  requesterId: 'ops',
  deciderType: null,
  deciderId: null,
  rejectReason: null,
  decisionReason: null,
  expiresAt: null,
  version: 1,
}

const servers = Array.from({ length: 63 }, (_, index) => ({
  rowId: 26 + index,
  serverId: `game-${String(index + 1)}`,
  namespaceId: 3,
  displayName: '同名服',
  source: 'snapshot' as const,
}))

function serverRef(id: string | number) {
  return servers.find((server) => server.rowId === id || server.serverId === id) ?? null
}

const resolver: ApprovalNameResolver = {
  namespaceId: 3,
  namespaceName: (id) => id === 3 ? '正式区' : null,
  targetName: (kind, id) => kind === 'zone' && id === 8 ? '八区' : null,
  targetPath: () => null,
  zoneRegionId: () => null,
  bareServerRef: (value) => serverRef(value)?.serverId ?? null,
  serverRef,
  serverRowIdFromLabel,
  serverName: (id) => {
    if (id == null) return null
    const server = serverRef(id)
    return server ? `${server.displayName} (${server.serverId})` : String(id)
  },
}

function intent(overrides: Partial<ApprovalRequest>) {
  return buildIntentModel(i18next.getFixedT('zh-CN'), resolver, { ...request, ...overrides }, request.safeSummary)
}

function references(kind: string) {
  return [...document.querySelectorAll(`[data-reference-kind="${kind}"]`)]
}

vi.mock('../shell/use-feature-gates', () => ({
  useFeatureGates: () => ({ configDelivery: true, configDeliveryReadOnly: false, isLoading: false }),
}))

function renderReferences(children: ReactNode) {
  const client = new QueryClient()
  return render(children, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ApprovalReferences>{children}</ApprovalReferences>
        </MemoryRouter>
      </QueryClientProvider>
    ),
  })
}

function renderIntent(overrides: Partial<ApprovalRequest>) {
  renderReferences(<IntentCard row={{ ...request, ...overrides }} resolver={resolver} fallbackSentence={request.safeSummary} hideSentence />)
}

function renderEvidence(overrides: Partial<ApprovalRequest>) {
  const count = overrides.currentDiff?.filter((line) => line.changed).length ?? 0
  renderReferences(<EvidencePanel detail={{ ...request, ...overrides }} resolver={resolver} driftCount={count} drifted={count > 0} />)
}

describe('审批意图的结构化引用', () => {
  it.each(['change-order', 'change_order'])('历史 %s 没有载荷也保留原摘要和可查的变更单入口', (resourceType) => {
    const row = { resourceType, resourceId: '66' }
    expect(intent(row)).toMatchObject({ sentence: request.safeSummary, params: [], changeOrderId: 66 })
    renderIntent(row)
    const entry = document.querySelector('[data-slot="approval-intent-change-order-link"]')
    expect(entry).toHaveAttribute('data-reference-kind', 'change-order')
    expect(entry).toHaveAttribute('href', '/changes?order=66')
  })

  it('冲突的命名空间保留变更单参数，不显示无法操作的查看提示', () => {
    const row = { ...request, resourceType: 'change-order', resourceId: '66', frozenPayload: { orderId: 66 } }
    const conflict: ApprovalNameResolver = { ...resolver, namespaceId: null, namespaceConflict: true }
    renderReferences(<IntentCard row={row} resolver={conflict} fallbackSentence={request.safeSummary} hideSentence />)
    expect(screen.getByText('#66')).toBeInTheDocument()
    expect(screen.queryByText(/查看变更单/)).not.toBeInTheDocument()
    expect(references('change-order')).toHaveLength(0)
  })

  it.each(['topology.server_assign', 'topology.server_rezone', 'topology.lobby_member.move'])(
    '%s 的标题与参数一致解析十进制字符串，残缺目标回退原摘要', (operationKind) => {
      const payload = { serverId: 'game-1', targetKind: 'zone', targetId: '8' }
      const model = intent({ operationKind, frozenPayload: payload })
      expect(model.sentence).toContain('八区')
      expect(model.params.find((param) => param.key === 'targetId')?.value).toBe('八区')
      for (const invalid of [{ targetId: '8x' }, { targetKind: 'other' }, { targetId: 0 }, { targetKind: '' }, { targetId: null }]) {
        expect(intent({ operationKind, frozenPayload: { ...payload, ...invalid } }).sentence).toBe(request.safeSummary)
      }
      expect(intent({ operationKind, frozenPayload: { serverId: 'game-1' } }).sentence).toBe(request.safeSummary)
    },
  )

  it('只有允许取消归属的操作且明确传空类型与零编号，才显示未分配', () => {
    for (const operationKind of ['topology.server_assign', 'topology.lobby_member.move']) {
      for (const targetId of [0, '0']) {
        const frozenPayload = { serverId: 'game-1', targetKind: '', targetId }
        const model = intent({ operationKind, frozenPayload })
        expect(model.sentence).toContain('未分配')
        expect(model.params.find((param) => param.key === 'targetId')?.value).toBe('未分配')
        expect(intent({ operationKind: 'topology.server_rezone', frozenPayload }).sentence).toBe(request.safeSummary)
      }
    }
    expect(intent({ frozenPayload: { serverId: 'game-1', targetId: 0 } }).sentence).toBe(request.safeSummary)
  })

  it('变更单号要求完整安全正整数，不从资源编号的前缀提取', () => {
    for (const resourceId of ['66a', '5.5', '1e2', '-1', '0', '9007199254740992']) {
      const row = { resourceType: 'change-order', resourceId, operationKind: 'delivery.approve', frozenPayload: { batchNo: 1 } }
      expect(intent(row)).toMatchObject({ sentence: request.safeSummary, changeOrderId: null })
    }
    expect(intent({ frozenPayload: { orderId: -3 } }).changeOrderId).toBeNull()
    expect(intent({ frozenPayload: { orderId: '66' } }).changeOrderId).toBe(66)
  })

  it('按参数原始标识逐项绑定，展示名相同不合并，白名单外的值只做文本', async () => {
    const frozenPayload = { serverIds: [26, 'game-2'], namespaceId: 3, targetKind: 'zone', targetId: 8, note: 'game-1' }
    const model = intent({ frozenPayload })
    expect(model.params.find((param) => param.key === 'serverIds')).toMatchObject({
      value: '同名服 (game-1)、同名服 (game-2)',
      references: [{ id: 26 }, { id: 'game-2' }],
    })
    expect(model.extraParams).toEqual([{ key: 'note', label: 'note', value: 'game-1' }])
    renderIntent({ frozenPayload })
    await userEvent.setup().click(screen.getByRole('button', { name: /更多参数/ }))
    expect(screen.getByText('game-1')).toBeInTheDocument()
    expect(references('server')).toHaveLength(2)
    expect(references('namespace')[0]).toHaveTextContent('正式区')
    expect(references('zone')[0]).toHaveTextContent('八区')
  })

  it('兼容只有文案的旧模型，不从摘要或已翻译参数反推服务器', () => {
    const model = {
      sentence: '分配 game-1',
      params: [{ key: 'serverId', label: '服务器', value: '同名服 (game-1)' }],
      extraParams: [],
      changeOrderId: null,
    }
    renderReferences(<IntentCard row={request} resolver={resolver} fallbackSentence={request.safeSummary} model={model} />)
    expect(screen.getByText(model.sentence)).toBeInTheDocument()
    expect(screen.getByText(model.params[0].value)).toBeInTheDocument()
    expect(references('server')).toHaveLength(0)
  })

  it('分开保留数值行号和字符串业务编号，英文摘要和标识互不影响', () => {
    const frozenPayload = { serverRowId: '26', serverId: 'game-2', orderId: '66', targetKind: 'server', targetId: '28,29' }
    const model = buildIntentModel(i18next.getFixedT('en'), resolver, { ...request, frozenPayload }, request.safeSummary)
    expect(model.params.find((param) => param.key === 'targetId')).toMatchObject({
      value: '同名服 (game-3), 同名服 (game-4)',
      references: [{ id: 28 }, { id: 29 }],
    })
    expect(model.params.find((param) => param.key === 'serverRowId')?.references?.[0].id).toBe(26)
    expect(model.params.find((param) => param.key === 'serverId')?.references?.[0].id).toBe('game-2')
    renderIntent({ frozenPayload })
    expect(references('server')).toHaveLength(4)
    expect(references('change-order')).toHaveLength(2)
  })

  it('仅有内嵌快照也可查服务器，不平铺其他快照字段', () => {
    const serverSnapshot = { id: 26, serverId: 'game-1', internalNote: '不应出现在界面' }
    renderIntent({ frozenPayload: { serverSnapshot } })
    expect(references('server')[0]).toHaveTextContent('同名服 (game-1)')
    expect(document.body).not.toHaveTextContent('不应出现在界面')
  })

  it('旧服务器资源只补可靠入口，并避免同一台服在摘要中由快照和行号重复列出', () => {
    expect(intent({})).toMatchObject({
      sentence: request.safeSummary,
      params: [{ key: 'serverIds', references: [{ id: 26 }, { id: 27 }] }],
    })
    expect(intent({ resourceId: '999' }).params).toEqual([])
    const frozenPayload = { serverIds: [26], serverSnapshot: [{ id: 26, serverId: 'game-1' }], targetKind: 'zone', targetId: 8 }
    const model = intent({ frozenPayload })
    expect(model.sentence.match(/game-1/g)).toHaveLength(1)
    expect(model.sentence).not.toContain('26、')
    expect(model.params.filter((param) => param.key === 'serverIds')).toHaveLength(1)
  })

  it('长列表保留参数摘要，展开后逐台可查，不预取单服详情，未解析的行号不生成入口', async () => {
    const fetchSpy = vi.fn()
    vi.stubGlobal('fetch', fetchSpy)
    try {
      const frozenPayload = { serverRowIds: [26, 27, 28, 29, 999] }
      expect(intent({ frozenPayload }).params[0].value).toBe('5 台服务器')
      renderIntent({ frozenPayload })
      expect(references('server')).toHaveLength(0)
      await userEvent.setup().click(screen.getByRole('button', { name: /5 台服务器/ }))
      expect(references('server')).toHaveLength(4)
      expect(references('server')[3]).toHaveTextContent('game-4')
      expect(document.body).toHaveTextContent('999')
      expect(fetchSpy).not.toHaveBeenCalled()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe('审批明细分段显示', () => {
  it('多服展开只挂载本页，刷新缩短时不越界，切换单据回到首屏', async () => {
    const user = userEvent.setup()
    function card(count: number, requestId = request.requestId) {
      const frozenPayload = { serverIds: servers.slice(0, count).map(({ rowId }) => rowId) }
      return <IntentCard row={{ ...request, requestId, frozenPayload }} resolver={resolver} fallbackSentence="" hideSentence />
    }
    const { rerender } = renderReferences(card(41))
    expect(references('server')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: /41 台服务器/ }))
    expect(references('server')).toHaveLength(20)
    expect(screen.getByText(/共 41 条/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '上一页' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: '下一页' }))
    expect(references('server')[0]).toHaveTextContent('game-21')
    await user.click(screen.getByRole('button', { name: '下一页' }))
    expect(references('server')).toHaveLength(1)
    expect(references('server')[0]).toHaveTextContent('game-41')
    expect(screen.getByRole('button', { name: '下一页' })).toBeDisabled()
    rerender(card(21))
    expect(references('server')[0]).toHaveTextContent('game-21')
    rerender(card(21, 'apr_next'))
    expect(references('server')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: /21 台服务器/ }))
    expect(references('server')[0]).toHaveTextContent('game-1)')
    rerender(card(20, 'apr_next'))
    expect(screen.queryByRole('button', { name: '下一页' })).not.toBeInTheDocument()
    expect(references('server')).toHaveLength(20)
  })

  it('变化、未变化与快照独有分别翻页，保留完整漂移计数', async () => {
    const currentDiff = servers.slice(0, 42).map(({ rowId }, index) => ({
      label: `服务 ${String(rowId)} 当前生命周期`, snapshot: 'active',
      current: index < 21 ? 'archived' : 'active', changed: index < 21,
    }))
    const frozenPayloadSummary = servers.slice(42).map(({ rowId }) => ({ label: `服务 ${String(rowId)} 当前生命周期`, value: 'active' }))
    renderEvidence({ currentDiff, frozenPayloadSummary })
    expect(screen.getByText('21 项漂移')).toBeInTheDocument()
    expect(references('server')).toHaveLength(20)
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /与申请时一致/ }))
    await user.click(screen.getByRole('button', { name: /申请时快照/ }))
    for (const slot of ['approval-evidence-changed', 'approval-evidence-unchanged', 'approval-snapshot-only']) {
      const section = document.querySelector<HTMLElement>(`[data-slot="${slot}"]`)
      if (!section) throw new Error(`缺少证据区 ${slot}`)
      expect(section.querySelectorAll('[data-reference-kind="server"]')).toHaveLength(20)
      await user.click(within(section).getByRole('button', { name: '下一页' }))
      expect(section.querySelectorAll('[data-reference-kind="server"]')).toHaveLength(1)
      expect(section).toHaveTextContent('第 2 / 2 页 · 共 21 条')
    }
    expect(references('server')).toHaveLength(3)
  })

  it('无变化时的事实明细和单行多服证据也按页挂载', async () => {
    const ids = servers.slice(0, 21).map(({ rowId }) => rowId)
    const currentFactsSummary = ids.map((id) => ({ label: `服务 ${String(id)} 当前生命周期`, value: 'active' }))
    renderEvidence({ currentFactsSummary, frozenPayloadSummary: [{ label: '目标', value: `server:${ids.join(',')}` }] })
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /项一致/ }))
    expect(references('server')).toHaveLength(20)
    await user.click(screen.getByRole('button', { name: '下一页' }))
    expect(references('server')).toHaveLength(1)
    await user.click(screen.getByRole('button', { name: /申请时快照/ }))
    expect(references('server')).toHaveLength(21)
    await user.click(screen.getAllByRole('button', { name: '下一页' })[1])
    expect(references('server')).toHaveLength(2)
    expect(document.body).toHaveTextContent('server:46')
  })
})

describe('审批证据的结构化引用', () => {
  it('变化行按快照和当前值分别查服务器；生命周期只关联项目，不给枚举值加服务器名', async () => {
    renderEvidence({
      currentDiff: [
        { label: '服务 26', snapshot: 'game-1', current: 'game-2', changed: true },
        { label: '服务 26 当前生命周期', snapshot: 'active', current: 'archived', changed: true },
        { label: '命名空间', snapshot: '3', current: '3', changed: false },
      ],
      frozenPayloadSummary: [{ label: '变更单', value: '66' }],
    })
    expect(references('server').map((node) => node.textContent)).toEqual([
      '服务 同名服 (game-1)', '同名服 (game-1)', '同名服 (game-2)', '服务 同名服 (game-1) 当前生命周期',
    ])
    expect(screen.getByText('有效')).toBeInTheDocument()
    expect(screen.getByText('已归档')).toBeInTheDocument()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /与申请时一致/ }))
    expect(references('namespace')[0]).toHaveTextContent('正式区 (命名空间 3)')
    await user.click(screen.getByRole('button', { name: /申请时快照/ }))
    expect(references('change-order')[0]).toHaveTextContent('66')
  })

  it('精确拆分目标资源中的多个服务器行号，非完整数字序列不做部分匹配', async () => {
    renderEvidence({
      currentFactsSummary: [
        { label: '目标', value: 'server:26,27' },
        { label: '目标资源', value: 'server:26,27x' },
      ],
    })
    await userEvent.setup().click(screen.getByRole('button', { name: /项一致/ }))
    const links = references('server')
    expect(links).toHaveLength(2)
    expect(links[0].getAttribute('href')).toContain('game-1')
    expect(links[1].getAttribute('href')).toContain('game-2')
    expect(screen.getByText('server:26,27x')).toBeInTheDocument()
  })

  it('一致事实和独有快照只关联有依据的原始字段，批次、代码、含尾缀行号保持原文', async () => {
    renderEvidence({
      currentFactsSummary: [
        { label: '服务器', value: 'game-1' },
        { label: '批次 26', value: 'game-2' },
        { label: '服务 26 后缀', value: 'game-2' },
        { label: '当前小区', value: '8' },
      ],
      frozenPayloadSummary: [{ label: '目标资源', value: 'zone:8' }, { label: '目标命名空间', value: '3' }],
    })
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /项一致/ }))
    expect(references('server')).toHaveLength(1)
    expect(screen.getByText('批次 26')).toBeInTheDocument()
    expect(screen.getByText('服务 26 后缀')).toBeInTheDocument()
    expect(references('zone')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: /申请时快照/ }))
    expect(references('zone')).toHaveLength(1)
    expect(references('namespace')).toHaveLength(1)
  })
})
