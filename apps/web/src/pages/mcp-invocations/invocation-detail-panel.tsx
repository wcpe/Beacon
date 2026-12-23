// 详情只渲染明确列出的脱敏字段。受理、当次执行策略与关联申请状态相互独立。
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Bot, ChevronRight, Clock3, FileCheck2, Route } from 'lucide-react'
import { Button } from '@beacon/ui'
import type { MCPInvocationDetail } from '@beacon/contracts'
import { fetchMCPInvocation, fetchMcpClient } from '../../api/mcp'
import { formatIso } from '../../features/system/format'
import { CopyValue, McpQuery } from '../mcp-shared/presentation'
import { ExecutionPolicy, ReasonLabel, ResultBadge, RiskBadge } from './invocation-visuals'

export default function InvocationDetailPanel({ invocationId }: { invocationId: string }) {
  const query = useQuery({
    queryKey: ['mcp-invocations', 'detail', invocationId],
    queryFn: () => fetchMCPInvocation(invocationId),
  })
  return <McpQuery query={query}>{(item) => <InvocationFields item={item} />}</McpQuery>
}

function InvocationFields({ item }: { item: MCPInvocationDetail }) {
  const { t } = useTranslation()
  const client = useQuery({
    queryKey: ['mcp-clients', 'detail', item.clientId], queryFn: () => fetchMcpClient(item.clientId),
    enabled: item.clientId !== '', retry: false,
  })
  const fields: [string, ReactNode][] = [
    ['createdAt', formatIso(item.createdAt)],
    ['clientId', <CopyValue key="client" label={t('system.mcpInvocations.fields.clientId')} value={item.clientId} />],
    ['profile', t(`system.mcpClients.profile.${item.profile}`)],
    ['riskLevel', <RiskBadge key="risk" level={item.riskLevel} />],
    ['reason', <ReasonLabel key="reason" reason={item.reason} />],
    ['targetDigest', item.targetDigest],
    ['argKeys', item.argKeys],
    ['argBytes', t('system.mcpInvocations.byteCount', { count: item.argBytes })],
    ['durationMs', t('system.mcpInvocations.durationMs', { count: item.durationMs })],
    ['traceId', item.traceId && <CopyValue key="trace" label={t('system.mcpInvocations.fields.traceId')} value={item.traceId} />],
    ['clientIp', item.clientIp],
    ['errorSummary', item.errorSummary],
  ]
  return (
    <div className="grid min-w-0 grid-cols-1 gap-4 text-sm">
      <div className="grid gap-1">
        <h3 className="font-mono font-semibold break-all text-ink-1">{item.toolName}</h3>
        <span className="text-xs text-ink-3">{t('system.mcpInvocations.fields.invocationId')}</span>
        <CopyValue value={item.invocationId} label={t('system.mcpInvocations.fields.invocationId')} />
      </div>
      <ExecutionTimeline item={item} />
      {client.isSuccess && client.data.status === 'revoked' && (
        <p className="rounded-lg border border-crit-bd bg-crit-bg px-3 py-2 text-xs leading-5 text-crit">{t('system.mcpInvocations.revokedHistory')}</p>
      )}
      <div className="grid gap-1 rounded-lg border border-border bg-surface-2/70 px-3 py-2 text-xs leading-5 text-ink-3">
        <h4 className="font-medium text-ink-1">{t('system.mcpInvocations.redaction')}</h4>
        <p>{t('system.mcpInvocations.digestNotice')}</p>
      </div>
      <dl className="grid min-w-0 gap-2 text-xs">
        {fields.map(([key, value]) => (
          <div key={key} className="flex min-w-0 items-baseline justify-between gap-3">
            <dt className="max-w-[44%] shrink-0 text-ink-3">{t(`system.mcpInvocations.fields.${key}`)}</dt>
            <dd className="min-w-0 text-right font-mono break-all text-ink-1">{value === '' ? t('system.mcpInvocations.dash') : value}</dd>
          </div>
        ))}
      </dl>
      {item.clientId && <Button variant="secondary" size="sm" asChild>
        <Link to={`/mcp-clients?client=${encodeURIComponent(item.clientId)}`}>
          <Bot />{t('system.mcpInvocations.inspect')}<ChevronRight className="ml-auto" />
        </Link>
      </Button>}
    </div>
  )
}

function ExecutionTimeline({ item }: { item: MCPInvocationDetail }) {
  const { t } = useTranslation()
  const { executionStatus, approvalRequestId } = item
  return (
    <ol className="grid gap-2.5 text-xs leading-5">
      <Step title={t('system.mcpInvocations.acceptance')} icon={<FileCheck2 />}>
        <ResultBadge result={item.result} />
        <p>{t('system.mcpInvocations.acceptanceHint')}</p>
      </Step>
      <Step title={t('system.mcpInvocations.policy')} icon={<Route />}>
        <ExecutionPolicy policy={item.executionPolicy} />
        {approvalRequestId && <p className="break-all">
          {t('system.mcpInvocations.request')}{' '}
          <Link className="font-mono text-brand underline underline-offset-2" to={`/approvals/${encodeURIComponent(approvalRequestId)}`}>{approvalRequestId}</Link>
        </p>}
      </Step>
      <Step title={t('system.mcpInvocations.final')} icon={<Clock3 />}>
        <p className={executionStatus === 'failed' ? 'text-crit' : executionStatus === 'succeeded' ? 'text-ok' : undefined}>
          {executionStatus ? t(`delivery.approvals.status.${executionStatus}`, { defaultValue: executionStatus }) : t('system.mcpInvocations.unknownResult')}
        </p>
        {item.resultRef && <div className="grid gap-0.5">{t('system.mcpInvocations.receipt')}
          <CopyValue label={t('system.mcpInvocations.receipt')} value={item.resultRef} />
        </div>}
        {item.failureSummary && <p className="break-all text-crit">{item.failureSummary}</p>}
      </Step>
    </ol>
  )
}

function Step({ title, icon, children }: { title: string; icon: ReactNode; children: ReactNode }) {
  return (
    <li className="relative flex min-w-0 gap-2.5 after:absolute after:top-7 after:-bottom-2.5 after:left-3.5 after:w-px after:bg-border last:after:hidden">
      <span aria-hidden className="grid size-7 shrink-0 place-items-center rounded-full bg-brand-50 text-brand [&_svg]:size-3.5">{icon}</span>
      <div className="min-w-0 text-ink-3"><h4 className="font-semibold text-ink-1">{title}</h4>{children}</div>
    </li>
  )
}
