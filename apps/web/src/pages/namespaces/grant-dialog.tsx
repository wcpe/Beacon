import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Label, Select, SelectContent, SelectItem, SelectTrigger, SelectValue, Textarea } from '@beacon/ui'
import type { GrantTrustBody } from '../../api/system'
import { isActiveNamespace, resourceName, ResourcePicker, useNamespaceRef } from '../../features/env/resource-directory'

const capabilities = ['schedule', 'message', 'agent_ops'] as const
const labels = { schedule: 'capabilitySchedule', message: 'capabilityMessage', agent_ops: 'capabilityAgentOps' }

export default function GrantDialog({ sourceId, pending, errorText, onOpenChange, onSubmit }: {
  sourceId: number
  pending: boolean
  errorText: string | null
  onOpenChange: (open: boolean) => void
  onSubmit: (body: GrantTrustBody) => void
}) {
  const { t } = useTranslation()
  const [fromId, setFromId] = useState(String(sourceId))
  const [toId, setToId] = useState('')
  const [capability, setCapability] = useState<GrantTrustBody['capability']>('schedule')
  const [note, setNote] = useState('')
  const from = useNamespaceRef(fromId || null)
  const to = useNamespaceRef(toId || null)
  const active = from.data && to.data && isActiveNamespace(from.data) && isActiveNamespace(to.data)
  const canSubmit = active && !from.isError && !to.isError && fromId !== toId && note.trim() !== '' && !pending
  const capLabel = (key: GrantTrustBody['capability']) => t(`system.namespaces.trusts.${labels[key]}`)
  return (
    <Dialog open onOpenChange={(open) => { if (!pending) onOpenChange(open) }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('system.namespaces.trusts.grantTitle')}</DialogTitle>
          <DialogDescription>{t('system.namespaces.trusts.desc')}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          {([['fromLabel', fromId, setFromId], ['toLabel', toId, setToId]] as const).map(([field, value, setValue]) => (
            <div className="grid gap-1.5" key={field}>
              <Label>{t(`system.namespaces.trusts.${field}`)}</Label>
              <ResourcePicker kind="namespaces" activeOnly value={value} onChange={setValue} disabled={pending}
                label={t(`system.namespaces.trusts.${field}`)} placeholder={t('system.namespaces.trusts.selectNamespace')} />
            </div>
          ))}
          <div className="grid gap-1.5">
            <Label>{t('system.namespaces.trusts.capabilityLabel')}</Label>
            <Select value={capability} disabled={pending} onValueChange={(value) => { setCapability(value as GrantTrustBody['capability']) }}>
              <SelectTrigger aria-label={t('system.namespaces.trusts.capabilityLabel')}><SelectValue /></SelectTrigger>
              <SelectContent>{capabilities.map((key) => <SelectItem key={key} value={key}>{capLabel(key)}</SelectItem>)}</SelectContent>
            </Select>
          </div>
          {from.data && to.data && <div className="grid gap-1 break-all rounded-lg bg-surface-2 p-3 text-sm text-ink-2">
            <strong>{resourceName(from.data)} → {resourceName(to.data)} · {capLabel(capability)}</strong>
            {t('system.resources.grantPreview')}
          </div>}
          {fromId && toId && !from.isLoading && !to.isLoading && !active && <p role="alert">{t('system.resources.unavailable')}</p>}
          <div className="grid gap-1.5">
            <Label htmlFor="trust-note">{t('system.namespaces.trusts.noteLabel')}</Label>
            <Textarea id="trust-note" value={note} disabled={pending} onChange={(event) => { setNote(event.target.value) }}
              placeholder={t('system.namespaces.trusts.notePlaceholder')} rows={2} />
          </div>
          {errorText && <p role="alert" className="text-sm text-destructive">{errorText}</p>}
        </div>
        <DialogFooter>
          <Button disabled={!canSubmit} onClick={() => { onSubmit({ fromNamespaceId: Number(fromId), toNamespaceId: Number(toId), capability, note: note.trim() }) }}>
            {t(pending ? 'system.namespaces.trusts.granting' : 'system.namespaces.trusts.grantConfirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
