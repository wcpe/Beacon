import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { ApprovalRequest } from '@beacon/contracts'

import { fetchLobbyClusters, fetchServers, fetchZoneTree, type ServerQuery } from '../api/cluster'
import { serverResourceIds, serverRowIdFromLabel, useApprovalNames } from '../features/approvals/name-resolution'
import { orderTarget } from '../features/approvals/reference-model'

const row: ApprovalRequest = {
  id: 1, requestId: 'apr_names', operationKind: 'topology.server_assign', operationKey: 'topology.server_assign',
  resourceType: 'server', resourceId: '26,27', riskLevel: 'high', status: 'pending', requestReason: '',
  safeSummary: '', frozenPayloadSha256: '', requesterType: 'human', requesterId: 'ops', deciderType: null,
  deciderId: null, rejectReason: null, decisionReason: null, expiresAt: null, version: 1,
}

vi.mock('../api/cluster', () => ({
  fetchNamespaces: () => Promise.resolve({ items: [{ id: 3, name: '正式服' }] }),
  fetchZoneTree: vi.fn(() => Promise.resolve({ namespaceId: 3, clusters: [{
    id: 1, name: '集群甲', regions: [{ id: 4, name: '北部', zones: [{ id: 8, name: '八区' }] }],
  }] })),
  fetchLobbyClusters: vi.fn(() => Promise.resolve({ items: [{ id: 1, namespaceId: 3, namespaceName: '正式服' }] })),
  fetchServers: vi.fn(({ serverIds }: ServerQuery) => Promise.resolve({ items: serverIds ? [] : [
    { id: 26, namespaceId: 3, serverId: 'game-1' },
    { id: 27, namespaceId: 3, serverId: '26' },
  ] })),
}))

function renderNames(initial: ApprovalRequest) {
  const client = new QueryClient()
  const hook = renderHook(useApprovalNames, {
    initialProps: initial,
    wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  })
  return { ...hook, idle: () => waitFor(() => { expect(client.isFetching()).toBe(0) }) }
}

beforeEach(() => { vi.clearAllMocks() })

describe('审批名称解析', () => {
  it('仅从完整资源编号和约定的服务证据标签提取行号', () => {
    expect(serverResourceIds('26,27')).toEqual([26, 27])
    expect(serverResourceIds('26,27x')).toEqual([])
    expect(serverRowIdFromLabel('服务 26')).toBe(26)
    expect(serverRowIdFromLabel('服务 26 当前生命周期')).toBe(26)
    for (const label of ['批次 26', '服务 26 后缀', '原服务 26', '服务 0', '服务 2.6']) {
      expect(serverRowIdFromLabel(label)).toBeNull()
    }
  })

  it('按申请范围读取有限的一页，区分行号与同值的业务编号，并还原拓扑路径', async () => {
    const { result, rerender, idle } = renderNames({ ...row, namespaceId: 3 })
    await waitFor(() => {
      expect(result.current.serverRef(26)).toMatchObject({ namespaceId: 3, rowId: 26, serverId: 'game-1' })
      expect(result.current.targetPath('zone', 8)).toBe('集群甲 / 北部 / 八区')
      expect(result.current.targetName('lobby_cluster', 1)).toBe('正式服')
    })
    const [query] = vi.mocked(fetchServers).mock.calls[0]
    expect(query.pageSize).toBeGreaterThan(0)
    expect(query.pageSize).toBeLessThanOrEqual(200)
    expect(query.serverIds).toBeUndefined()
    expect(result.current.serverRef('26')?.rowId).toBe(27)
    expect(result.current.serverRef('game-1')?.rowId).toBe(26)
    expect(result.current.bareServerRef('game-1')).toBe('game-1')
    expect(result.current.zoneRegionId(8)).toBe(4)

    // 切换申请后，模拟接口仍返回旧范围的同号资产、区服树和大厅。
    rerender({ ...row, namespaceId: 8 })
    await idle()
    expect(vi.mocked(fetchServers).mock.calls.map(([params]) => params.namespaceId)).toEqual([3, 8])
    expect(vi.mocked(fetchZoneTree).mock.calls).toEqual([[3], [8]])
    expect(vi.mocked(fetchLobbyClusters).mock.calls).toEqual([[3], [8]])
    expect(result.current.serverRef(26)).toBeNull()
    expect(result.current.bareServerRef('game-1')).toBeNull()
    expect(result.current.zoneRegionId(8)).toBeNull()
    expect(result.current.targetName('lobby_cluster', 1)).toBeNull()
  })

  it('范围缺失、非法或与快照冲突时，不发服务器、区服树或大厅查询', async () => {
    const { result, rerender, idle } = renderNames(row)
    for (const namespaceId of [0, -1, 1.5, Number.MAX_SAFE_INTEGER + 1]) rerender({ ...row, namespaceId })
    rerender({ ...row, namespaceId: 3, frozenPayload: { server: { id: 26, serverId: 'game-1', namespaceId: 8 } } })
    await idle()
    expect(fetchServers).not.toHaveBeenCalled()
    expect(fetchZoneTree).not.toHaveBeenCalled()
    expect(fetchLobbyClusters).not.toHaveBeenCalled()
    expect(result.current.serverRef(26)).toBeNull()
    expect(result.current.bareServerRef('game-1')).toBeNull()
  })

  it('变更单只有真正的全局申请可不带范围；范围冲突或非法不创建查询入口', () => {
    const global = { ...row, resourceType: 'change-order', resourceId: '42', namespaceId: null }
    const { result, rerender } = renderNames(global)
    expect(orderTarget(result.current, 42)).toEqual({ kind: 'change-order', id: 42, namespaceId: null })
    rerender({ ...global, namespaceId: 3, frozenPayload: { namespaceId: 8 } })
    expect(orderTarget(result.current, 42)).toBeNull()
    rerender({ ...global, namespaceId: 3, frozenPayload: { server: { namespaceId: -1, serverId: 'game-7' } } })
    expect(result.current.serverRef('game-7')).toBeNull()
    rerender({ ...global, namespaceId: -1 })
    expect(orderTarget(result.current, 42)).toBeNull()
  })

  it('仅差异中出现服务证据时，快照与当前编号一致才可按行号定位', async () => {
    const request = { ...row, namespaceId: 3, resourceType: 'zone', resourceId: '8' }
    const line = { label: '服务 77', snapshot: 'game-7', current: 'game-7', changed: false }
    const { result, rerender, idle } = renderNames({ ...request, currentDiff: [line] })
    await idle()
    expect(result.current.serverRef(77)).toMatchObject({ namespaceId: 3, rowId: 77, serverId: 'game-7' })
    rerender({ ...request, currentDiff: [{ ...line, current: 'game-8', changed: true }] })
    await idle()
    expect(result.current.serverRef(77)).toBeNull()
  })

  it('可从明确的申请参数恢复范围，但未查实的业务编号不用于自由文本匹配', async () => {
    const { result, idle } = renderNames({ ...row, resourceId: 'game-9', frozenPayload: { namespaceId: 3 } })
    await idle()
    expect(fetchServers).toHaveBeenCalledWith(expect.objectContaining({ namespaceId: 3, serverIds: 'game-9' }))
    expect(result.current.bareServerRef('game-9')).toBeNull()
  })
})
