import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@beacon/ui'
import type { ServerItem } from '@beacon/contracts'

import { fetchServers } from '../../api/cluster'
import { DirectoryPicker, OPTION_PAGE_SIZE, ResourcePicker, useDirectorySearch } from '../../features/env/resource-directory'
import { formatIso } from '../../features/system/format'

export interface AgentTarget {
  namespaceId: number
  serverId: string
}

export function isAvailableServer(item: ServerItem, namespaceId: number) {
  return item.namespaceId === namespaceId && item.kind === 'backend' && (item.lifecycle ?? 'active') === 'active' && item.effectiveActive !== false
}

function ServerPicker({ namespaceId, serverId, disabled, onChange }: AgentTarget & {
  disabled: boolean
  onChange: (next: AgentTarget) => void
}) {
  const { t } = useTranslation()
  const search = useDirectorySearch()
  const params = { namespaceId, kind: 'backend', lifecycleStatus: 'active' as const, keyword: search.keyword.trim(), page: search.page, pageSize: OPTION_PAGE_SIZE }
  const query = useQuery({
    queryKey: ['agent-settings', 'servers', params],
    queryFn: () => fetchServers(params), enabled: namespaceId > 0 && !disabled,
  })
  const options = (query.data?.items ?? []).filter((row) => isAvailableServer(row, namespaceId)).map((row) => ({
    value: row.serverId,
    label: row.displayName && row.displayName !== row.serverId ? `${row.displayName} · ${row.serverId}` : row.serverId,
  }))
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      <span className="text-xs font-medium text-ink-2">{t('system.agentSettings.scope.server')}</span>
      <DirectoryPicker {...search} value={serverId} onChange={(next) => { onChange({ namespaceId, serverId: next }) }}
        label={t('system.agentSettings.scope.server')} placeholder={t('system.agentSettings.scope.serverPlaceholder')}
        options={options} current={serverId ? { value: serverId, label: serverId } : undefined} total={query.data?.total ?? 0}
        clearable clearLabel={t('system.agentSettings.scope.serverClear')} disabled={disabled || namespaceId <= 0}
        loading={query.isLoading} error={query.error} retry={() => { void query.refetch() }} />
      {!search.keyword && query.isSuccess && query.data.total === 0 && <span className="text-xs text-ink-3">{t('system.agentSettings.scope.serverEmpty')}</span>}
    </div>
  )
}

export default function ScopeBar({ target, onChange, updatedAt, disabled, validNamespace, label }: {
  target: AgentTarget
  onChange: (next: AgentTarget) => void
  updatedAt?: string | null
  disabled: boolean
  validNamespace: boolean
  label?: string
}) {
  const { t } = useTranslation()
  const { namespaceId, serverId } = target
  return (
    <div className="grid gap-3 rounded-xl border border-border bg-card p-4 shadow-card">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-ink-1">{t('system.resources.target')}</h2>
        {label && <code className="break-all text-xs text-ink-2">{label}</code>}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid min-w-0 content-start gap-1.5">
          <span className="text-xs font-medium text-ink-2">{t('system.agentSettings.scope.namespace')}</span>
          <ResourcePicker kind="namespaces" activeOnly clearable disabled={disabled} value={namespaceId > 0 ? String(namespaceId) : ''}
            onChange={(value) => { onChange({ namespaceId: Number(value), serverId: '' }) }}
            label={t('system.agentSettings.scope.namespace')} placeholder={t('system.agentSettings.scope.namespacePlaceholder')} />
        </div>
        <ServerPicker key={namespaceId} {...target} disabled={disabled || !validNamespace} onChange={onChange} />
      </div>
      {namespaceId > 0 && <div className="flex flex-wrap items-center gap-2 text-xs text-ink-3">
        <Badge variant={serverId ? 'brand' : 'outline'} className="whitespace-normal">
          {t(serverId ? 'system.agentSettings.scope.hintServer' : 'system.agentSettings.scope.hintNamespace')}
        </Badge>
        {updatedAt !== undefined && <span>{updatedAt ? t('system.agentSettings.scope.updatedAt', { time: formatIso(updatedAt) }) : t('system.agentSettings.scope.neverUpdated')}</span>}
      </div>}
    </div>
  )
}
