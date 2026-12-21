import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { Badge, Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input, Label, Textarea } from '@beacon/ui'
import type { LifecycleAction, LifecycleStatus, NamespaceLifecycleImpact, ServerLifecycleImpact } from '@beacon/contracts'

import { randomId } from '../../lib/random-id'
import { createLifecycleApprovalRequest } from '../../api/approvals'
import { fetchServerLifecycleImpact } from '../../api/cluster'
import { fetchNamespaceLifecycleImpact, fetchNamespacePermanentDeletionImpact } from '../../api/system'
import { isDemoMode } from '../../demo-mode'
import { Retry } from '../env/resource-directory'

type LifecycleSubject = 'namespace' | 'server'
type Impact = NamespaceLifecycleImpact | ServerLifecycleImpact

interface LifecycleApprovalControlProps {
  subject: LifecycleSubject
  id: number
  stableID: string
  lifecycle?: LifecycleStatus
  onRequested?: () => void
}

export default function LifecycleApprovalControl({ subject, id, stableID, lifecycle = 'active', onRequested }: LifecycleApprovalControlProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [action, setAction] = useState<LifecycleAction>(lifecycle === 'archived' ? 'restore' : 'archive')
  const [reason, setReason] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [ticketID, setTicketID] = useState<string | null>(null)

  const impact = useQuery({
    queryKey: ['lifecycle-impact', subject, id, action],
    queryFn: async () => {
      const result = await loadImpact(subject, id, action)
      // 防止旧目标或过期生命周期的影响预览被用于另一个申请。
      const matches = result.action === action || (action === 'permanent-delete' && result.action === 'namespace.permanent_delete')
      if (subject === 'namespace' && (!('code' in result) || result.namespaceId !== id || result.code !== stableID || !matches || result.currentLifecycle !== lifecycle)) {
        throw new Error(t('system.resources.unavailable'))
      }
      return result
    },
    enabled: open && ticketID === null,
  })
  const submit = useMutation({
    mutationFn: () => createLifecycleApprovalRequest(requestBody(subject, id, action, reason, confirmation), lifecycleIdempotencyKey(subject, id, action)),
    onSuccess: (ticket) => { setTicketID(ticket.approvalRequestId); onRequested?.() },
  })
  const close = () => {
    if (submit.isPending) return
    setOpen(false)
    setReason('')
    setConfirmation('')
    setTicketID(null)
    submit.reset()
  }
  if (isDemoMode() && subject === 'server') return null
  if (lifecycle === 'tombstoned') return <Badge variant="off">{t('system.resources.statuses.tombstoned')}</Badge>

  const permanent = action === 'permanent-delete'
  const canSubmit = impact.isSuccess && !impact.isFetching && reason.trim() !== '' && (!permanent || confirmation === stableID) && !submit.isPending
  const availableActions: LifecycleAction[] = lifecycle === 'archived' ? ['restore', 'permanent-delete'] : ['archive']
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => { setOpen(true) }}>
        {t(lifecycle === 'archived' ? 'system.resources.operations' : 'system.resources.action.archive')}
      </Button>
      <Dialog open={open} onOpenChange={(next) => { if (!next) close() }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{t('system.resources.approvalTitle', { subject: t(`system.lifecycle.subject.${subject}`) })}</DialogTitle>
            <DialogDescription>{t('system.resources.approvalDesc')}</DialogDescription>
          </DialogHeader>
          <code className="break-all text-xs">{stableID} · #{id}</code>
          {ticketID ? (
            <div className="grid gap-2 rounded-lg border border-brand-100 bg-brand-50 px-3 py-3 text-sm text-ink-2" role="status">
              <span>{t(submit.data?.status === 'pending' ? 'system.resources.approvalCreated' : 'system.resources.approvalCheck')}</span>
              <Link className="w-fit text-brand hover:underline" to={`/approvals/${encodeURIComponent(ticketID)}`}>{t('system.resources.approvalLink')}</Link>
            </div>
          ) : (
            <>
              <div className="flex flex-wrap gap-2">
                {availableActions.map((candidate) => (
                  <Button key={candidate} size="sm" disabled={submit.isPending} variant={candidate === action ? 'secondary' : 'outline'}
                    onClick={() => { setAction(candidate); setConfirmation(''); submit.reset() }}>
                    {t(`system.resources.action.${candidate}`)}
                  </Button>
                ))}
              </div>
              <ImpactPreview query={impact} />
              <div className="grid gap-1.5">
                <Label htmlFor={`lifecycle-reason-${subject}-${String(id)}`}>{t('system.resources.reason')}</Label>
                <Textarea id={`lifecycle-reason-${subject}-${String(id)}`} disabled={submit.isPending} value={reason} onChange={(event) => { setReason(event.target.value) }} rows={2} />
              </div>
              {permanent && (
                <div className="grid gap-1.5">
                  <Label htmlFor={`lifecycle-confirm-${subject}-${String(id)}`}>{t('system.resources.requireCode')}</Label>
                  <Input id={`lifecycle-confirm-${subject}-${String(id)}`} disabled={submit.isPending} value={confirmation} onChange={(event) => { setConfirmation(event.target.value) }} placeholder={stableID} />
                  <p className="text-xs text-destructive">{t('system.resources.irreversible')}</p>
                </div>
              )}
              {submit.error && <p role="alert" className="text-sm text-destructive">{submit.error.message}</p>}
            </>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={submit.isPending} onClick={close}>{t(ticketID ? 'system.common.close' : 'system.common.cancel')}</Button>
            {!ticketID && <Button disabled={!canSubmit} onClick={() => { submit.mutate() }}>{t(submit.isPending ? 'system.resources.submitting' : 'system.resources.submit')}</Button>}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function loadImpact(subject: LifecycleSubject, id: number, action: LifecycleAction): Promise<Impact> {
  if (subject === 'namespace') {
    return action === 'permanent-delete' ? fetchNamespacePermanentDeletionImpact(id) : fetchNamespaceLifecycleImpact(id, action)
  }
  return fetchServerLifecycleImpact(id, action)
}

function requestBody(subject: LifecycleSubject, id: number, action: LifecycleAction, reason: string, confirmation: string) {
  const suffix = action === 'permanent-delete' ? 'permanent_delete' : action
  if (subject === 'namespace') {
    return { operationKey: `namespace.${suffix}` as const, parameters: { namespaceId: id, confirmationCode: confirmation }, reason: reason.trim() }
  }
  return { operationKey: `server.${suffix}` as const, parameters: { serverRowId: id, confirmationServerId: confirmation }, reason: reason.trim() }
}

function lifecycleIdempotencyKey(subject: LifecycleSubject, id: number, action: LifecycleAction): string {
  return `${subject}-${String(id)}-${action}-${randomId()}`
}

function ImpactPreview({ query }: { query: ReturnType<typeof useQuery<Impact>> }) {
  const { t } = useTranslation()
  if (query.isError) return <Retry error={query.error} retry={() => { void query.refetch() }} />
  const impact = query.data
  if (!impact || query.isFetching) {
    return <div className="grid gap-2 rounded-lg bg-surface-2 px-3 py-3" aria-label={t('system.resources.loadingImpact')}><div className="h-4 w-1/3 animate-pulse rounded bg-surface-3" /><div className="h-10 animate-pulse rounded bg-surface-3" /></div>
  }
  const lines = 'summary' in impact ? [
    t('system.resources.impactNamespace', { servers: impact.serverCount, active: impact.activeServerCount, identities: impact.identityCount }),
    ...impact.summary,
  ] : [
    t('system.resources.impactIdentity', { total: impact.identityCount, active: impact.activeIdentityCount }),
    t('system.resources.impactServer', { total: impact.activeCommandCount, online: t(impact.online ? 'system.resources.yes' : 'system.resources.no') }),
  ]
  return (
    <div className="grid gap-1.5 rounded-lg bg-surface-2 px-3 py-3 text-sm">
      <span className="font-medium text-ink-1">{t('system.resources.impact')}</span>
      {lines.map((line) => <span key={line} className="text-ink-3">{line}</span>)}
    </div>
  )
}
