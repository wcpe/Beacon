import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { fetchMCPInvocations, type MCPInvocationQuery } from '../../api/mcp'
import { useCursorStack } from '../../features/observability/use-cursor-stack'
import { useMcpParams } from '../mcp-shared/presentation'

export const RESULTS = ['ok', 'fail', 'rejected'] as const
export const RISKS = ['low', 'high', 'critical', 'unknown'] as const
export const REASONS = ['unknown_tool', 'production_mode', 'handler_rejected', 'handler_error', 'input_required', 'internal_error'] as const
export const WINDOWS = ['1h', '6h', '24h', '7d', '30d'] as const
const HOURS = { '1h': 1, '6h': 6, '24h': 24, '7d': 168, '30d': 720 }
const PAGE_SIZE = 20

export interface Filters {
  client: string
  tool: string
  result: string
  riskLevel: string
  reason: string
  window: string
  dangerOnly: boolean
}

export const EMPTY_FILTERS: Filters = {
  client: '', tool: '', result: 'all', riskLevel: 'all', reason: 'all', window: 'all', dangerOnly: false,
}

export function useInvocations() {
  const { params, change } = useMcpParams()
  const client = useQueryClient()
  const cursor = useCursorStack()
  const selectedId = params.get('invocationId') ?? ''
  const windowKey = WINDOWS.find((value) => value === params.get('window'))
  const result = RESULTS.find((value) => value === params.get('result'))
  const riskLevel = RISKS.find((value) => value === params.get('riskLevel'))
  const reason = REASONS.find((value) => value === params.get('reason'))
  const filters: Filters = {
    client: params.get('client') ?? '', tool: params.get('tool') ?? '',
    result: result ?? 'all', riskLevel: riskLevel ?? 'all', reason: reason ?? 'all',
    window: windowKey ?? 'all', dangerOnly: params.get('dangerOnly') === 'true',
  }
  // 后端游标相对当前条件。即使选择「全部时间」，也固定上界，避免翻页时新记录挤动后续页。
  const [anchor, setAnchor] = useState(Date.now)
  const request: MCPInvocationQuery = {
    tool: filters.tool.trim(), clientId: filters.client.trim(),
    result, riskLevel, reason,
    dangerOnly: filters.dangerOnly || undefined,
    from: windowKey ? new Date(anchor - HOURS[windowKey] * 3_600_000).toISOString() : undefined,
    to: new Date(anchor).toISOString(), cursor: cursor.cursor, limit: PAGE_SIZE,
  }
  const query = useQuery({
    queryKey: ['mcp-invocations', 'list', request], queryFn: () => fetchMCPInvocations(request),
  })
  function select(invocationId?: string) {
    change({ invocationId })
  }
  function restart() {
    cursor.reset()
    setAnchor(Date.now())
  }
  function refresh() {
    restart()
    if (selectedId) void client.invalidateQueries({ queryKey: ['mcp-invocations', 'detail', selectedId] })
  }
  function update(patch: Partial<Filters>) {
    const next = { ...filters, ...patch }
    const choice = (value: string) => value === 'all' ? undefined : value
    restart()
    change({
      client: next.client, tool: next.tool, result: choice(next.result), riskLevel: choice(next.riskLevel),
      reason: choice(next.reason), window: choice(next.window), dangerOnly: next.dangerOnly ? 'true' : undefined,
      invocationId: undefined,
    })
  }
  const nextCursor = query.data?.nextCursor ?? ''
  const pager = {
    pageIndex: cursor.pageIndex,
    canPrev: cursor.canPrev,
    canNext: nextCursor !== '' && !query.isFetching,
    onPrev: () => { select(); cursor.goPrev() },
    onNext: () => {
      if (nextCursor && !query.isFetching) {
        select()
        cursor.goNext(nextCursor)
      }
    },
  }
  return { query, filters, pager, update, refresh, selectedId, select }
}
