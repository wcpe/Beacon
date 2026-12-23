// MCP 客户端是全局管理资源，不受页眉的观测范围或开发免审策略重定向。
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bot, Plus, RefreshCw, ShieldCheck } from 'lucide-react'
import { Badge, Button, PageHeader } from '@beacon/ui'
import { fetchMcpConfig } from '../api/mcp'
import { McpDocs, useMcpParams } from './mcp-shared/presentation'
import ConfigCard from './mcp-clients/config-card'
import ClientDirectory from './mcp-clients/client-directory'
import ClientActions, { type ClientAction } from './mcp-clients/client-actions'

export default function McpClientsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const config = useQuery({ queryKey: ['mcp-config'], queryFn: fetchMcpConfig })
  const { params, change } = useMcpParams()
  const [action, setAction] = useState<ClientAction | null>(null)

  return (
    <section className="grid min-w-0 grid-cols-1 gap-4 pb-10">
      <PageHeader
        className="[&>div]:max-w-full [&_p]:whitespace-normal"
        icon={<Bot />}
        title={t('nav.mcpClients')}
        description={t('system.mcpClients.mission')}
        actions={<>
          <Badge variant="brand" className="h-7 gap-1.5 px-2.5"><ShieldCheck />{t('system.mcpClients.scope')}</Badge>
          <Button variant="ghost" size="icon-sm" aria-label={t('system.mcpClients.refresh')} onClick={() => {
            void config.refetch()
            void queryClient.invalidateQueries({ queryKey: ['mcp-clients'] })
          }}><RefreshCw /></Button>
          <Button size="sm" onClick={() => { setAction({ kind: 'create' }) }}><Plus />{t('system.mcpClients.create')}</Button>
          <McpDocs />
        </>}
      />
      <ConfigCard query={config} />
      <ClientActions
        action={action}
        onClose={() => { setAction(null) }}
        onRevoked={(id) => {
          if (params.get('client') === id) change({ client: undefined })
        }}
      />
      <ClientDirectory config={config.isSuccess ? config.data : undefined} onAction={setAction} />
    </section>
  )
}
