// MCP 调用流水只读追溯：列表显示本页统计，详情按调用 ID 独立读取，不从受理结果猜测执行结果。
import { useTranslation } from 'react-i18next'
import { Activity, CircleAlert, RefreshCw, ShieldAlert, ShieldCheck, XCircle } from 'lucide-react'
import { Badge, Button, Checkbox, PageHeader } from '@beacon/ui'
import { McpDocs, Metrics } from './mcp-shared/presentation'
import { Workspace } from './mcp-shared/workspace'
import InvocationDetailPanel from './mcp-invocations/invocation-detail-panel'
import InvocationList from './mcp-invocations/invocation-list'
import { isDangerous } from './mcp-invocations/invocation-visuals'
import { useInvocations } from './mcp-invocations/use-invocations'

export default function McpInvocationsPage() {
  const { t } = useTranslation()
  const trail = useInvocations()
  const { query, filters, update, selectedId, select, refresh } = trail
  const rows = query.isSuccess ? query.data.items : undefined
  return (
    <section className="grid min-w-0 grid-cols-1 gap-4 pb-10">
      <PageHeader
        className="[&>div]:max-w-full [&_p]:whitespace-normal"
        icon={<Activity />} title={t('nav.mcpInvocations')} description={t('system.mcpInvocations.mission')}
        actions={<>
          <Badge variant="outline" className="h-7 gap-1.5 px-2.5"><ShieldCheck />{t('system.mcpInvocations.readonly')}</Badge>
          <label className={`flex min-h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium ${filters.dangerOnly ? 'border-crit-bd bg-crit-bg text-crit' : 'border-border bg-card text-ink-2'}`}>
            <Checkbox checked={filters.dangerOnly} aria-label={t('system.mcpInvocations.danger.view')}
              onCheckedChange={(checked) => { update({ dangerOnly: checked === true }) }} />
            {t('system.mcpInvocations.danger.view')}
            {rows && <span className="font-normal tabular-nums">{t('system.mcpInvocations.danger.page', { count: rows.filter(isDangerous).length })}</span>}
          </label>
          <Button variant="ghost" size="icon-sm" aria-label={t('system.mcpInvocations.refresh')} onClick={refresh}><RefreshCw /></Button>
          <McpDocs />
        </>}
      />
      <Metrics items={[
        { label: t('system.mcpInvocations.summary.rows'), value: rows?.length, icon: <Activity /> },
        { label: t('system.mcpInvocations.summary.rejected'), value: rows?.filter((row) => row.result === 'rejected').length, icon: <XCircle />, color: 'text-crit' },
        { label: t('system.mcpInvocations.summary.critical'), value: rows?.filter((row) => row.riskLevel === 'critical').length, icon: <ShieldAlert />, color: 'text-warn' },
        { label: t('system.mcpInvocations.summary.fail'), value: rows?.filter((row) => row.result === 'fail').length, icon: <CircleAlert />, color: 'text-crit' },
      ]} />
      <Workspace
        title={t('system.mcpInvocations.detailTitle')} hint={t('system.mcpInvocations.selectHint')}
        icon={<Activity />} onClose={() => { select() }}
        detail={selectedId ? <InvocationDetailPanel invocationId={selectedId} /> : null}
      >
        <InvocationList {...trail} />
      </Workspace>
    </section>
  )
}
