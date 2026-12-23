// 控制台的三种提审操作与直接止损分开。申请票号可追溯，明文只在首次响应时短暂展示。
import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { X } from 'lucide-react'
import { toast } from 'sonner'
import type { CreateMCPClientBody, MCPClientItem } from '@beacon/contracts'
import { Button, DestructiveConfirmDialog } from '@beacon/ui'
import { ApiClientError, createMcpClient, enableMcpClient, revokeMcpClient, rotateMcpClient } from '../../api/mcp'
import { randomId } from '../../lib/random-id'
import PlaintextDialog from '../../features/shared/plaintext-dialog'
import CreateDialog from './create-dialog'
import ReasonDialog, { type ReasonAction } from './reason-dialog'

export type ClientAction = { kind: 'create' } | { kind: 'revoke' | ReasonAction; row: MCPClientItem }
type Application = { kind: 'create'; body: CreateMCPClientBody } | { kind: ReasonAction; row: MCPClientItem; reason: string }

function submit(application: Application) {
  if (application.kind === 'create') return createMcpClient(application.body, randomId())
  const send = application.kind === 'enable' ? enableMcpClient : rotateMcpClient
  return send(application.row.clientId, application.reason, randomId())
}

interface Props {
  action: ClientAction | null
  onClose: () => void
  onRevoked: (clientId: string) => void
}

export default function ClientActions({ action, onClose, onRevoked }: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<{ requestId: string; missing: boolean } | null>(null)
  const [secret, setSecret] = useState<{ title: string; value: string } | null>(null)
  function onError(cause: Error) {
    const message = cause instanceof ApiClientError ? cause.message : t('system.mcpClients.writeFailed')
    setError(message)
    toast.error(message)
  }
  const application = useMutation({
    mutationFn: submit,
    gcTime: 0,
    onError,
    onSuccess: (ticket, input) => {
      onClose()
      setNotice({ requestId: ticket.approvalRequestId, missing: input.kind !== 'enable' && !ticket.clientSecret })
      if (input.kind !== 'enable' && ticket.clientSecret) {
        const title = input.kind === 'create' ? t('system.mcpClients.plaintextCreatedTitle') : t('system.mcpClients.plaintextRotatedTitle')
        setSecret({ title, value: ticket.clientSecret })
      }
      void queryClient.invalidateQueries({ queryKey: ['approvals'] })
    },
  })
  const revoke = useMutation({
    mutationFn: revokeMcpClient,
    onError,
    onSuccess: (_, id) => {
      onClose()
      onRevoked(id)
      toast.success(t('system.mcpClients.revoked'))
      void queryClient.invalidateQueries({ queryKey: ['mcp-clients'] })
    },
  })
  function close(open: boolean) {
    if (open || application.isPending || revoke.isPending) return
    setError(null)
    onClose()
  }
  function apply(input: Application) {
    setError(null)
    application.mutate(input)
  }
  const target = action && action.kind !== 'create' ? action.row.displayName : ''
  return (
    <>
      {notice && (
        <div role="status" className="flex flex-wrap items-center gap-2 rounded-lg border border-brand-100 bg-brand-50 px-3 py-2 text-sm text-brand">
          {notice.missing ? t('system.mcpClients.plaintextMissing') : t('system.mcpClients.approvalSubmitted')}
          <Link className="underline underline-offset-2" to={`/approvals/${encodeURIComponent(notice.requestId)}`}>
            {t('system.mcpClients.viewApproval')}
          </Link>
          <Button size="icon-xs" variant="ghost" className="ml-auto" aria-label={t('system.mcpClients.dismiss')} onClick={() => { setNotice(null) }}><X /></Button>
        </div>
      )}
      <CreateDialog
        open={action?.kind === 'create'} pending={application.isPending} errorText={error}
        onOpenChange={close} onSubmit={(body) => { apply({ kind: 'create', body }) }}
      />
      <ReasonDialog
        action={action?.kind === 'enable' || action?.kind === 'rotate' ? action.kind : null}
        pending={application.isPending} errorText={error} targetName={target} onOpenChange={close}
        onSubmit={(reason) => {
          if (action?.kind === 'rotate' || action?.kind === 'enable') apply({ kind: action.kind, row: action.row, reason })
        }}
      />
      <DestructiveConfirmDialog
        open={action?.kind === 'revoke'} pending={revoke.isPending} errorText={error}
        confirmLabel={t('system.mcpClients.confirmRevoke')}
        description={t('system.mcpClients.confirmRevokeDesc')}
        title={t('system.mcpClients.confirmRevokeTitle', { name: target })}
        onOpenChange={close}
        onConfirm={() => {
          setError(null)
          if (action?.kind === 'revoke') revoke.mutate(action.row.clientId)
        }}
      />
      <PlaintextDialog
        keysPrefix="system.mcpClients" open={secret !== null} title={secret?.title ?? ''} plaintext={secret?.value ?? ''}
        onOpenChange={(open) => {
          if (!open) {
            setSecret(null)
            application.reset()
          }
        }}
      />
    </>
  )
}
