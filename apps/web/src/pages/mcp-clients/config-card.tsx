// 部署策略来自配置查询，绝不从前端构建模式推断；配置是启动项，只能展开查看。
import { useState, type ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExternalLink, KeyRound, SlidersHorizontal } from 'lucide-react'
import { Badge, Button, Skeleton } from '@beacon/ui'
import type { MCPConfigView } from '@beacon/contracts'
import { McpQuery } from '../mcp-shared/presentation'

export default function ConfigCard({ query }: { query: UseQueryResult<MCPConfigView> }) {
  return (
    <section className="min-w-0 rounded-xl border border-brand-100 bg-brand-50/55">
      <McpQuery query={query} skeleton={<Skeleton className="h-20 w-full" />}>
        {(data) => <Deployment data={data} />}
      </McpQuery>
    </section>
  )
}

function Deployment({ data }: { data: MCPConfigView }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const mode = data.productionMode ? 'productionMode' : data.developmentMode ? 'developmentMode' : 'regularMode'
  return (
    <>
      <div className="flex flex-wrap items-center gap-3 px-4 py-3">
        <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-card text-brand shadow-card"><KeyRound className="size-4" /></span>
        <div className="grid min-w-0 flex-[1_1_22rem] gap-1">
          <div className="flex flex-wrap items-center gap-2 text-xs text-ink-2">
            <h2 className="text-sm font-semibold text-ink-1">{t('system.mcpClients.config.title')}</h2>
            <Badge variant={data.enabled ? 'ok' : 'off'}>{t(`system.mcpClients.config.${data.enabled ? 'enabled' : 'disabled'}`)}</Badge>
            {data.enabled && <>
              <Badge variant={data.developmentMode ? 'warn' : 'outline'}>{t(`system.mcpClients.config.${mode}`)}</Badge>
              <span>{t(`system.mcpClients.config.${data.directMode ? 'deployModeDirect' : 'deployModeProxy'}`)}</span>
              <code className="min-w-0 break-all select-all">{data.publicBaseUrl || '—'}</code>
            </>}
          </div>
          <p className="text-xs leading-5 text-ink-3">
            {!data.enabled ? t('system.mcpClients.config.disabledHint') : <>
              {data.developmentMode && <strong className="mr-1.5 text-ink-1">{t('system.mcpClients.config.developmentOnly')}</strong>}
              {t('system.mcpClients.config.webBoundary')}
            </>}
          </p>
        </div>
        <Button variant="ghost" size="sm" aria-expanded={open} aria-controls="mcp-startup" onClick={() => { setOpen(!open) }}>
          <SlidersHorizontal />{t(`system.mcpClients.config.${open ? 'collapse' : 'expand'}`)}
        </Button>
      </div>
      {open && <div id="mcp-startup" className="grid gap-2.5 border-t border-brand-100 px-4 py-3 text-xs text-ink-3">
        <dl className="grid min-w-0 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Flag label={t('system.mcpClients.config.publicBaseUrl')}>{data.publicBaseUrl || '—'}</Flag>
          <Flag label={t('system.mcpClients.config.proxyCidrs')}>{data.trustedProxyCidrs.join(', ') || '—'}</Flag>
          <Flag label={t('system.mcpClients.config.allowedHosts')}>{data.allowedHosts.join(', ') || '—'}</Flag>
          <Flag label={t('system.mcpClients.config.internal')}>{t(`system.mcpClients.config.${data.allowInsecureInternal ? 'enabled' : 'disabled'}`)}</Flag>
          <Flag label={t('system.mcpClients.config.developmentMode')}>{t(`system.mcpClients.config.${data.developmentMode ? 'enabled' : 'disabled'}`)}</Flag>
          <Flag label={t('system.mcpClients.config.productionMode')}>{t(`system.mcpClients.config.${data.productionMode ? 'productionModeOn' : 'productionModeOff'}`)}</Flag>
          <Flag label={t('system.mcpClients.config.approvalDecide')}>
            {data.enabled && !data.productionMode
              ? t(`system.mcpClients.config.${data.allowApprovalDecide ? 'approvalDecideOn' : 'approvalDecideOff'}`)
              : t(`system.mcpClients.config.${data.allowApprovalDecide ? 'approvalDecideInactive' : 'approvalDecideOff'}`)}
          </Flag>
          <Flag label={t('system.mcpClients.config.machineRegister')}>{t(`system.mcpClients.config.${data.allowMachineRegister ? 'machineRegisterOn' : 'machineRegisterOff'}`)}</Flag>
        </dl>
        <p>{t('system.mcpClients.config.restartHint')}</p>
        <div className="flex flex-wrap items-center gap-2 text-[11px]">
          <a className="inline-flex items-center gap-1 text-brand hover:underline" href="https://github.com/wcpe/Beacon/blob/master/docs/OPERATIONS.md#9-mcp-反向代理验收" target="_blank" rel="noreferrer">
            {t('system.mcpClients.config.docsLink')}<ExternalLink className="size-3" />
          </a>
          <span>{t('system.mcpClients.config.docsPathHint')}</span>
        </div>
      </div>}
    </>
  )
}

function Flag({ label, children }: { label: string; children: ReactNode }) {
  return <div className="grid min-w-0 content-start gap-1"><dt>{label}</dt><dd className="break-words text-ink-1 [overflow-wrap:anywhere]">{children}</dd></div>
}
