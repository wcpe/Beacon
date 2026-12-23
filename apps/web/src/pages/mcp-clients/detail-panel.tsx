import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Activity, Ban, ChevronRight, RefreshCw } from 'lucide-react'
import { Badge, Button } from '@beacon/ui'
import type { MCPClientItem, MCPConfigView } from '@beacon/contracts'
import { formatIso } from '../../features/system/format'
import { CopyValue } from '../mcp-shared/presentation'
import type { ClientAction } from './client-actions'

interface DetailPanelProps {
  item: MCPClientItem
  config?: MCPConfigView
  onAction: (action: ClientAction) => void
}

// 工具目录由服务端的真实开关决定。已吊销或未启用时不可调用；配置未取回时保持未知。
export function toolCount(item: MCPClientItem, config?: MCPConfigView) {
  if (item.status === 'revoked' || config?.enabled === false) return 0
  return config?.toolCounts?.[item.profile]
}

export default function DetailPanel({ item, config, onAction }: DetailPanelProps) {
  const { t } = useTranslation()
  const active = item.status === 'active'
  const count = toolCount(item, config)
  const fields = [
    [t('system.mcpClients.columns.profile'), `${t(`system.mcpClients.profile.${item.profile}`)} · ${item.profile}`],
    [t('system.mcpClients.columns.secretPrefix'), `${item.secretPrefix}…`],
    [t('system.mcpClients.columns.secretVersion'), `v${String(item.secretVersion)}`],
    [t('system.mcpClients.tools'), count === undefined ? '—' : t('system.mcpClients.toolCount', { count })],
    [t('system.mcpClients.createdBy'), item.createdBy],
    [t('system.mcpClients.columns.createdAt'), formatIso(item.createdAt)],
    [t('system.mcpClients.updatedAt'), formatIso(item.updatedAt)],
  ]
  if (item.revokedAt) fields.push([t('system.mcpClients.revokedAt'), formatIso(item.revokedAt)])
  return (
    <div className="grid min-w-0 grid-cols-1 gap-3 text-sm">
      <div className="grid min-w-0 gap-1">
        <div className="flex items-start gap-2">
          <h3 className="min-w-0 flex-1 font-semibold break-all text-ink-1">{item.displayName}</h3>
          <Badge variant={active ? 'ok' : 'crit'}>{t(`system.mcpClients.status.${item.status}`)}</Badge>
        </div>
        <div className="text-ink-3"><CopyValue label={t('system.mcpClients.clientId')} value={item.clientId} /></div>
      </div>
      <dl className="grid gap-2 text-xs">
        {fields.map(([label, value]) => (
          <div key={label} className="flex items-baseline justify-between gap-2">
            <dt className="shrink-0 text-ink-3">{label}</dt>
            <dd className="text-right break-all text-ink-1">{value}</dd>
          </div>
        ))}
      </dl>
      <div className="grid gap-1 rounded-lg border border-border bg-surface-2/70 px-3 py-2 text-xs leading-5 text-ink-2">
        <h4 className="font-semibold text-ink-1">{t('system.mcpClients.capability')}</h4>
        <p>{t(`system.mcpClients.profileHint.${item.profile}`)}</p>
        {!active && <p className="text-crit">{t('system.mcpClients.revokedLimit')}</p>}
        {config?.enabled === false && <p className="text-crit">{t('system.mcpClients.disabledLimit')}</p>}
        {config?.productionMode && <p>{t('system.mcpClients.productionLimit')}</p>}
        {count === undefined && <p>{t('system.mcpClients.unknownTools')}</p>}
      </div>
      <div className="grid gap-1 rounded-lg border border-brand-100 bg-brand-50/60 px-3 py-2 text-xs leading-5 text-ink-2">
        <h4 className="font-semibold text-brand">{t('system.mcpClients.boundary')}</h4>
        <p>{t('system.mcpClients.boundaryHint')}</p>
        {active && config?.enabled && !config.productionMode && item.profile === 'automation' && (
          <p>{t(`system.mcpClients.config.${config.allowApprovalDecide ? 'approvalDecideOn' : 'approvalDecideOff'}`)}</p>
        )}
      </div>
      <Button asChild size="sm" variant="secondary">
        <Link to={`/mcp-invocations?client=${encodeURIComponent(item.clientId)}`}>
          <Activity />{t('system.mcpClients.trail')}<ChevronRight className="ml-auto" />
        </Link>
      </Button>
      {active ? (
        <div className="flex flex-wrap gap-2">
          <Button size="sm" className="flex-1" variant="outline" onClick={() => { onAction({ kind: 'rotate', row: item }) }}>
            <RefreshCw />{t('system.mcpClients.rotate')}
          </Button>
          <Button size="sm" className="flex-1" variant="destructive" onClick={() => { onAction({ kind: 'revoke', row: item }) }}>
            <Ban />{t('system.mcpClients.revoke')}
          </Button>
        </div>
      ) : (
        <Button size="sm" variant="outline" onClick={() => { onAction({ kind: 'enable', row: item }) }}>{t('system.mcpClients.enable')}</Button>
      )}
    </div>
  )
}
