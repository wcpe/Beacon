import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Server, Settings2, Shield, TriangleAlert } from 'lucide-react'
import {
  Badge, Button, DestructiveConfirmDialog, Dialog, DialogContent, DialogDescription, DialogFooter,
  DialogHeader, DialogTitle, Input, PageHeader, TableSkeleton, Textarea,
} from '@beacon/ui'
import type { AgentSettingItem, AgentSettingsApprovalTicket, AgentSettingsWriteResult, UpdateAgentSettingsBody } from '@beacon/contracts'
import { fetchAgentSettings, readAgentSettingsApprovalTicket, readAgentSettingsReceipt, updateAgentSettings } from '../api/agent-settings'
import { fetchServers } from '../api/cluster'
import { isActiveNamespace, ResourceDocs, Retry, useNamespaceRef } from '../features/env/resource-directory'
import PageAsyncSection from '../features/shared/page-async-section'
import HighRiskNotice from './agent-settings/high-risk-notice'
import LocalOnlyCard from './agent-settings/local-only-card'
import ScopeBar, { isAvailableServer, type AgentTarget } from './agent-settings/scope-bar'
import SettingsTable from './agent-settings/settings-table'
import { ISSUE_MESSAGE_KEY, agentSettingValueIssue, isForbiddenAgentSettingKey, isHighRiskAgentSetting } from './agent-settings/keys'

interface Change {
  item: AgentSettingItem
  next: string | null
}
interface Batch {
  body: UpdateAgentSettingsBody
  changes: Change[]
}
type Result = { ticket: AgentSettingsApprovalTicket } | { saved: AgentSettingsWriteResult }

function Receipt({ result }: { result: Result }) {
  const { t } = useTranslation()
  if ('saved' in result) {
    const { scope, applied, removed, unchanged } = result.saved
    return (
      <div role="status" className="grid gap-1 rounded-lg border border-brand-100 bg-brand-50 px-3 py-2 text-sm text-ink-2">
        <span>{t('system.agentSettings.save.saved')}</span>
        <span className="break-all text-xs">{scope.scopeLabel} · {t('system.resources.receipt', { applied: applied.length, removed: removed.length, unchanged: unchanged.length })}</span>
      </div>
    )
  }
  const { status, approvalRequestId: id } = result.ticket
  const state = status.trim().toLowerCase()
  const terminal = ['rejected', 'withdrawn', 'expired', 'failed'].includes(state)
  return (
    <div role="status" className="flex flex-wrap items-center gap-2 break-all rounded-lg border border-warn-bd bg-warn-bg px-3 py-2 text-sm text-ink-2">
      <span>{state === 'pending' ? t('system.agentSettings.save.submitted', { id })
        : state === 'succeeded' ? t('system.resources.approvalDone')
          : t(terminal ? 'system.agentSettings.save.ticketTerminal' : 'system.agentSettings.save.ticketUnknown', { status })}</span>
      {terminal ? <code className="text-xs">{id}</code> : <Link className="text-brand hover:underline" to={`/approvals/${encodeURIComponent(id)}`}>{t('system.agentSettings.save.viewApproval')}</Link>}
    </div>
  )
}

function Changes({ changes }: { changes: Change[] }) {
  const { t } = useTranslation()
  return (
    <div className="grid gap-2">
      {changes.map(({ item, next }) => (
        <div key={item.key} className="grid gap-1 break-all rounded-lg bg-surface-2 px-3 py-2 text-xs sm:grid-cols-2">
          <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <code className="text-ink-1">{item.key}</code>
            {isHighRiskAgentSetting(item) && <Badge variant="warn">{t('system.agentSettings.highRisk.badge')}</Badge>}
          </div>
          <span className="whitespace-pre-wrap text-ink-3">{t('system.resources.beforeValue')} · {item.value || '—'}</span>
          <span className="whitespace-pre-wrap text-brand">{t('system.resources.afterValue')} · {next === null ? t('system.resources.fallback') : next || t('system.agentSettings.table.blank')}</span>
        </div>
      ))}
    </div>
  )
}

export default function AgentSettingsPage() {
  const { t } = useTranslation()
  const client = useQueryClient()
  // 写入目标不继承页眉范围，不通过候选排序推断默认空间。
  const [target, setTarget] = useState<AgentTarget>({ namespaceId: 0, serverId: '' })
  const { namespaceId, serverId } = target
  const [switchTo, setSwitchTo] = useState<AgentTarget | null>(null)
  const [drafts, setDrafts] = useState<Record<string, string | null | undefined>>({})
  const [editingKey, setEditingKey] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  const [keyword, setKeyword] = useState('')
  const [formError, setFormError] = useState('')
  const [batch, setBatch] = useState<Batch | null>(null)
  const [receipt, setReceipt] = useState<Result | null>(null)
  const namespace = useNamespaceRef(namespaceId ? String(namespaceId) : null)
  const validNamespace = namespace.isSuccess && !!namespace.data && isActiveNamespace(namespace.data)
  // 服务端标识可能跨空间重名；候选翻页之后单独用复合键核对，不把未命中当作清空服务器。
  const selectedServer = useQuery({
    queryKey: ['agent-settings', 'target', namespaceId, serverId],
    queryFn: async () => {
      const result = await fetchServers({ namespaceId, serverIds: serverId, kind: 'backend', lifecycleStatus: 'active', page: 1, pageSize: 2 })
      const matches = result.items.filter((row) => row.serverId === serverId && isAvailableServer(row, namespaceId))
      return matches.length === 1 ? matches[0] : null
    },
    enabled: validNamespace && serverId !== '',
  })
  const valid = validNamespace && (serverId === '' || (selectedServer.isSuccess && !!selectedServer.data))
  const checking = namespace.isLoading || (validNamespace && serverId !== '' && selectedServer.isLoading)
  const values = useQuery({
    queryKey: ['agent-settings', 'values', namespaceId, serverId],
    queryFn: async () => {
      const result = await fetchAgentSettings({ namespaceId, serverId: serverId || undefined })
      if ((result.namespaceId !== undefined && result.namespaceId !== namespaceId) ||
        (result.serverId !== undefined && result.serverId !== serverId)) throw new Error(t('system.resources.unavailable'))
      return result
    },
    enabled: valid,
  })
  const layer = serverId ? 'server' : 'namespace'
  const scopeLabel = values.data?.scopeLabel ?? ''
  const items = (values.data?.items ?? []).filter((item) => !isForbiddenAgentSettingKey(item.key))
  const highRisk = items.filter(isHighRiskAgentSetting)
  const search = keyword.trim().toLowerCase()
  const visibleItems = items.filter((item) => !search || `${item.key} ${t(`system.agentSettings.descs.${item.key}`, { defaultValue: item.desc })}`.toLowerCase().includes(search))
  // 搜索只影响渲染。差异、校验和最终请求均基于同一批草稿，不能丢失隐藏行或撤销继承层。
  const changes: Change[] = []
  let issueMessage = ''
  for (const [key, draft] of Object.entries(drafts)) {
    if (draft === undefined) continue
    const item = items.find((row) => row.key === key)
    if (!item || item.known === false || (draft === null && item.source !== layer)) {
      issueMessage = t('system.resources.unavailable')
      continue
    }
    const next = draft === null ? null : draft.trim()
    if (next === item.value) continue
    const issue = next === null ? null : agentSettingValueIssue(item, next)
    if (issue) issueMessage = t(ISSUE_MESSAGE_KEY[issue])
    changes.push({ item, next })
  }
  const resetDraft = () => {
    setDrafts({}); setEditingKey(null); setReason(''); setFormError(''); setBatch(null)
  }
  const mutation = useMutation({
    mutationFn: async (body: UpdateAgentSettingsBody): Promise<Result> => {
      const response = await updateAgentSettings(body)
      const ticket = readAgentSettingsApprovalTicket(response)
      if (ticket) return { ticket }
      const saved = readAgentSettingsReceipt(response, body)
      if (!saved) throw new Error(t('system.resources.noReceipt'))
      return { saved }
    },
    onSuccess: async (result) => {
      setBatch(null)
      setReceipt(result)
      if ('saved' in result || ['pending', 'succeeded'].includes(result.ticket.status.trim().toLowerCase())) resetDraft()
      await client.invalidateQueries({ queryKey: ['agent-settings', 'values', namespaceId, serverId] })
    },
    onError: (error) => { setBatch(null); setFormError(t('system.agentSettings.save.failed', { message: error.message })) },
  })
  const changeTarget = (next: AgentTarget) => {
    resetDraft(); setReceipt(null); setKeyword(''); setSwitchTo(null); setTarget(next)
  }
  const trySwitch = (next: AgentTarget) => {
    if (next.namespaceId === namespaceId && next.serverId === serverId) return
    if (changes.length || reason.trim() || issueMessage) setSwitchTo(next)
    else changeTarget(next)
  }
  const discard = (key: string) => {
    setDrafts((prev) => Object.fromEntries(Object.entries(prev).filter(([k]) => k !== key)))
    if (editingKey === key) setEditingKey(null)
    setFormError('')
  }
  const canSave = valid && !namespace.isFetching && !selectedServer.isFetching && values.isSuccess &&
    !values.isFetching && !mutation.isPending && changes.length > 0 && !issueMessage && !!scopeLabel.trim()
  const preview = () => {
    if (!canSave) return
    if (!reason.trim()) { setFormError(t('system.agentSettings.save.reasonRequired')); return }
    setFormError(''); setReceipt(null)
    setBatch({
      body: { namespaceId, serverId: serverId || undefined, confirmationScope: scopeLabel, reason: reason.trim(),
        values: Object.fromEntries(changes.map(({ item, next }) => [item.key, next])) },
      changes,
    })
  }
  // 预览后若背景刷新改变了本批基线、目标或风险级别，要求重新核对，绝不悄悄改写待提交请求。
  const matchesPreview = batch?.body.namespaceId === namespaceId && (batch.body.serverId ?? '') === serverId &&
    batch.body.confirmationScope === scopeLabel && changes.length === batch.changes.length && batch.changes.every(({ item, next }, index) => {
      const current = changes[index]
      return current.next === next && current.item.key === item.key && current.item.value === item.value &&
        current.item.source === item.source && isHighRiskAgentSetting(current.item) === isHighRiskAgentSetting(item)
    })
  return (
    <section className="grid min-w-0 grid-cols-1 gap-5 pb-8">
      <PageHeader className="[&>div]:max-w-full [&_p]:whitespace-normal" icon={<Settings2 />} title={t('nav.agentSettings')} description={t('system.resources.agentDescription')}
        actions={<>
          <Button asChild size="sm" variant="outline"><Link to="/servers?status=pending"><Server />{t('system.resources.pending')}</Link></Button>
          <Button asChild size="sm" variant="outline"><Link to="/identity-conflicts"><TriangleAlert />{t('system.resources.conflicts')}</Link></Button>
          <ResourceDocs topic="agent" />
        </>} />
      <div className="flex items-start gap-2 rounded-xl border border-brand-100 bg-brand-50 px-3.5 py-2.5 text-sm text-ink-2">
        <Shield className="mt-0.5 size-4 shrink-0 text-brand" aria-hidden />{t('system.resources.agentHint')}
      </div>
      <ScopeBar target={target} onChange={trySwitch} disabled={mutation.isPending} validNamespace={validNamespace}
        label={valid && values.isSuccess ? scopeLabel : undefined} updatedAt={valid && values.isSuccess ? values.data.updatedAt : undefined} />
      {!namespaceId ? (
        <div className="grid min-h-44 place-content-center gap-2 rounded-xl border border-border bg-card p-6 text-center shadow-card">
          <Settings2 className="mx-auto size-7 text-ink-4" aria-hidden />
          <strong className="text-sm text-ink-1">{t('system.agentSettings.scopeRequired')}</strong>
        </div>
      ) : checking ? <TableSkeleton columns={4} rows={6} /> : !valid ? (
        <Retry error={namespace.error ?? selectedServer.error} retry={() => { if (validNamespace && serverId) void selectedServer.refetch(); else void namespace.refetch() }} />
      ) : values.isError ? <Retry error={values.error} retry={() => { void values.refetch() }} /> : (
        <PageAsyncSection isLoading={values.isLoading} skeleton={<TableSkeleton columns={4} rows={6} />}>
          <fieldset disabled={mutation.isPending} className="grid min-w-0 gap-4">
            {highRisk.length > 0 && <HighRiskNotice keys={highRisk.map((item) => item.key)} />}
            <div className="min-w-0 overflow-hidden rounded-xl border border-border bg-card shadow-card">
              <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
                <h2 className="text-sm font-semibold text-ink-1">{t('system.agentSettings.listTitle')}</h2>
                <span className="text-xs text-ink-4">{t('system.agentSettings.listHint', { count: visibleItems.length })}</span>
                <Input className="ml-auto max-w-xs" aria-label={t('system.resources.searchKeys')} placeholder={t('system.resources.searchKeys')}
                  value={keyword} onChange={(event) => { setKeyword(event.target.value) }} />
              </div>
              {visibleItems.length === 0 ? <p className="px-4 py-8 text-center text-sm text-ink-3">{t(search ? 'system.resources.noMatches' : 'system.agentSettings.empty')}</p> : (
                <SettingsTable items={visibleItems} layer={layer} drafts={drafts} editingKey={editingKey}
                  onEdit={(key) => {
                    setFormError(''); setReceipt(null); setEditingKey(key)
                    setDrafts((prev) => ({ ...prev, [key]: prev[key] ?? items.find((item) => item.key === key)?.value ?? '' }))
                  }}
                  onRevoke={(key) => {
                    setFormError(''); setReceipt(null); setEditingKey(null)
                    setDrafts((prev) => ({ ...prev, [key]: null }))
                  }}
                  onUndoRevoke={discard} onCancel={discard}
                  onDraftChange={(key, value) => { setFormError(''); setReceipt(null); setDrafts((prev) => ({ ...prev, [key]: value })) }} />
              )}
            </div>
            <div className="grid gap-3 rounded-xl border border-border bg-card p-4 shadow-card">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-semibold text-ink-1">{t('system.resources.preview')}</h2>
                <Badge variant={changes.length ? 'brand' : 'secondary'}>{changes.length}</Badge>
                <code className="ml-auto break-all text-xs text-ink-3">{scopeLabel}</code>
              </div>
              {changes.length ? <Changes changes={changes} /> : <p className="text-xs text-ink-3">{t('system.agentSettings.save.noChange')}</p>}
              <label className="grid gap-1.5 text-xs font-medium text-ink-2">
                {t('system.agentSettings.save.reason')}
                <Textarea aria-label={t('system.agentSettings.save.reason')} placeholder={t('system.agentSettings.save.reasonPlaceholder')}
                  value={reason} rows={2} onChange={(event) => { setReason(event.target.value); setFormError('') }} />
              </label>
              {issueMessage && <p className="text-xs text-destructive">{issueMessage}</p>}
              {!scopeLabel && changes.length > 0 && <p className="text-xs text-ink-3">{t('system.agentSettings.save.scopeUnconfirmed')}</p>}
              {formError && <p role="alert" className="text-xs text-destructive">{formError}</p>}
              <Button className="ml-auto" size="sm" disabled={!canSave} onClick={preview}>
                {mutation.isPending ? t('system.agentSettings.save.submitting') : t('system.agentSettings.save.submit', { count: changes.length })}
              </Button>
              {receipt && <Receipt result={receipt} />}
            </div>
          </fieldset>
        </PageAsyncSection>
      )}
      <LocalOnlyCard />
      <DestructiveConfirmDialog open={switchTo !== null} onOpenChange={(open) => { if (!open) setSwitchTo(null) }}
        title={t('system.resources.discardTitle')} description={t('system.resources.discardDesc')}
        confirmLabel={t('system.resources.discard')} cancelLabel={t('system.common.cancel')}
        onConfirm={() => { if (switchTo) changeTarget(switchTo) }} />
      {batch && <Dialog open onOpenChange={(open) => { if (!open && !mutation.isPending) setBatch(null) }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t('system.resources.confirmTitle')}</DialogTitle>
            <DialogDescription className="break-all">{t('system.resources.target')} · {batch.body.confirmationScope}</DialogDescription>
          </DialogHeader>
          <Changes changes={batch.changes} />
          {batch.changes.some(({ item }) => isHighRiskAgentSetting(item)) && <p className="text-sm text-warn">{t('system.resources.batchRisk')}</p>}
          <p className="whitespace-pre-wrap break-words text-sm text-ink-2">{t('system.agentSettings.save.reason')} · {batch.body.reason}</p>
          {(!matchesPreview || !valid || values.isError) && <p role="alert" className="text-sm text-destructive">{t('system.resources.unavailable')}</p>}
          <DialogFooter>
            <Button variant="outline" disabled={mutation.isPending} onClick={() => { setBatch(null) }}>{t('system.common.cancel')}</Button>
            <Button disabled={!canSave || !matchesPreview} onClick={() => { mutation.mutate(batch.body) }}>
              {t(mutation.isPending ? 'system.resources.submitting' : 'system.resources.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>}
    </section>
  )
}
