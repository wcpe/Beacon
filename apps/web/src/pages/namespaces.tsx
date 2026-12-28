import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { Globe, Plus, Search, ShieldCheck } from 'lucide-react'
import {
  Button, DestructiveConfirmDialog, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader,
  DialogTitle, Input, Label, PageHeader, TableSkeleton, Textarea, type DataTableColumn,
} from '@beacon/ui'
import type { NamespaceItem, NamespaceTrustItem } from '@beacon/contracts'

import { createNamespace, fetchNamespaceList, grantTrust, revokeTrust, rotateNamespaceToken, updateNamespace } from '../api/system'
import { ResourceDocs, ResourcePicker, ResourceSplit, Retry, useNamespaceRef } from '../features/env/resource-directory'
import Pager from '../features/observability/pager'
import ListCard from '../features/shared/list-card'
import PageAsyncSection from '../features/shared/page-async-section'
import PageDataTable from '../features/shared/page-data-table'
import SystemReasonDialog from '../features/system/reason-dialog'
import GrantDialog from './namespaces/grant-dialog'
import NamespaceDetailPanel, { LifecycleBadge, capabilityLabels } from './namespaces/namespace-detail-panel'
import NamespaceEditDialog from './namespaces/namespace-edit-dialog'
import TokenDialog from './namespaces/token-dialog'

const PAGE_SIZE = 15
const lifecycleOptions = ['active', 'all', 'archived', 'tombstoned'] as const
type LifecycleFilter = (typeof lifecycleOptions)[number]

function readLifecycleFilter(value: string | null): LifecycleFilter {
  return lifecycleOptions.includes(value as LifecycleFilter) ? value as LifecycleFilter : 'active'
}

export default function NamespacesPage() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [params, setParams] = useSearchParams()
  const [keyword, setKeyword] = useState(params.get('keyword') ?? '')
  const [page, setPage] = useState(1)
  const [envId, setEnvId] = useState(params.get('envId') ?? '')
  const [unassigned, setUnassigned] = useState(false)
  // 默认只展示仍可使用的命名空间。归档与墓碑项仍可通过显式筛选找回，避免历史数据占满首屏。
  const [lifecycle, setLifecycle] = useState<LifecycleFilter>(readLifecycleFilter(params.get('lifecycle')))
  const ref = params.get('namespaceId')
  const detail = useNamespaceRef(ref)
  const selected = detail.data
  const [createOpen, setCreateOpen] = useState(false)
  const [code, setCode] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [description, setDescription] = useState('')
  const [token, setToken] = useState<{ value: string; rotated: boolean } | null>(null)
  const [grantSource, setGrantSource] = useState<number | null>(null)
  const [revoking, setRevoking] = useState<NamespaceTrustItem | null>(null)
  const [rotateTarget, setRotateTarget] = useState<NamespaceItem | null>(null)
  const [editing, setEditing] = useState<NamespaceItem | null>(null)
  const filters = {
    keyword: keyword.trim(), page, pageSize: PAGE_SIZE, lifecycleStatus: lifecycle,
    envId: envId ? Number(envId) : undefined, unassigned: unassigned || undefined,
  }
  const query = useQuery({ queryKey: ['namespaces', 'list', filters], queryFn: () => fetchNamespaceList(filters) })
  const total = query.data?.total ?? 0
  const select = (id?: number, nextEnvId = envId) => {
    const next = new URLSearchParams(params)
    if (id === undefined) next.delete('namespaceId')
    else next.set('namespaceId', String(id))
    if (nextEnvId) next.set('envId', nextEnvId)
    else next.delete('envId')
    setParams(next, { replace: true })
  }
  const resetList = (nextEnvId = envId) => { setPage(1); select(undefined, nextEnvId) }
  const changeLifecycle = (next: LifecycleFilter) => {
    setLifecycle(next)
    setPage(1)
    const nextParams = new URLSearchParams(params)
    if (next === 'active') nextParams.delete('lifecycle')
    else nextParams.set('lifecycle', next)
    nextParams.delete('namespaceId')
    setParams(nextParams, { replace: true })
  }
  const invalidate = async () => {
    await Promise.all(['namespaces', 'namespace-trusts', 'envs'].map((key) => client.invalidateQueries({ queryKey: [key] })))
  }
  // 一次性明文只存弹窗状态，不写目录缓存；关闭后释放对应变更响应。
  const create = useMutation({
    gcTime: 0,
    mutationFn: () => createNamespace({ code: code.trim(), displayName: displayName.trim(), description: description.trim() || undefined }),
    onSuccess: async (created) => {
      setCreateOpen(false)
      setToken({ value: created.accessToken, rotated: false })
      await invalidate()
    },
  })
  const grant = useMutation({ mutationFn: grantTrust, onSuccess: () => { setGrantSource(null) } })
  const revoke = useMutation({
    mutationFn: ({ id, reason }: { id: number; reason: string }) => revokeTrust(id, reason),
    onSuccess: async () => { await invalidate(); setRevoking(null) },
  })
  const edit = useMutation({
    mutationFn: ({ id, displayName, description }: { id: number; displayName: string; description: string }) => updateNamespace(id, { displayName, description }),
    onSuccess: async () => { await invalidate(); setEditing(null) },
  })
  const rotate = useMutation({
    gcTime: 0,
    mutationFn: rotateNamespaceToken,
    onSuccess: (rotated) => {
      setRotateTarget(null)
      setToken({ value: rotated.accessToken, rotated: true })
    },
  })
  const columns: DataTableColumn<NamespaceItem>[] = [
    {
      header: t('system.namespaces.columns.name'),
      cell: (row) => (
        <div className="grid gap-0.5">
          <button type="button" aria-pressed={selected?.id === row.id} className="w-fit break-all text-left font-medium hover:text-brand">{row.displayName ?? row.name}</button>
          <code className="break-all text-xs text-ink-4">{row.code ?? row.name}</code>
          <span className="text-xs text-ink-3">{row.envName ?? (row.envId ? `#${String(row.envId)}` : t('system.resources.unassigned'))}</span>
        </div>
      ),
    },
    { header: t('system.resources.lifecycle'), cell: (row) => <LifecycleBadge item={row} /> },
    { header: t('system.namespaces.columns.serverCount'), cell: (row) => row.serverCount },
    {
      header: t('system.namespaces.trustDegreeHeader'),
      cell: (row) => <span className="whitespace-nowrap text-ink-2 tnum">{t('system.namespaces.trustDegree', { out: row.outgoingTrustCount ?? '—', in: row.incomingTrustCount ?? '—' })}</span>,
    },
  ]
  const toolbar = (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-baseline gap-2">
        <h2 className="text-sm font-semibold text-ink-1">{t('system.namespaces.listTitle')}</h2>
        {lifecycle === 'active' && <span className="rounded-full bg-ok/10 px-2 py-0.5 text-[11px] font-medium text-ok">{t('system.namespaces.availableDefault')}</span>}
        {query.data && <span className="text-xs text-ink-4">{t('observability.common.total', { count: total })}</span>}
      </div>
      <div className="flex flex-wrap items-start gap-2">
        <div className="relative min-w-44 flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-ink-4" aria-hidden />
          <Input aria-label={t('system.namespaces.keyword')} placeholder={t('system.namespaces.keyword')} value={keyword} className="pl-8"
            onChange={(event) => { setKeyword(event.target.value); resetList() }} />
        </div>
        <select aria-label={t('system.resources.lifecycle')} className="h-9 rounded-lg border border-input bg-card px-2 text-sm text-ink-2 focus-visible:ring-2 focus-visible:ring-ring"
          value={lifecycle} onChange={(event) => { changeLifecycle(event.target.value as LifecycleFilter) }}>
          {lifecycleOptions.map((key) => <option key={key} value={key}>{t(`system.resources.statuses.${key}`)}</option>)}
        </select>
      </div>
      <div className="flex flex-wrap items-start gap-2">
        <div className="min-w-44 flex-1">
          <ResourcePicker kind="envs" label={t('system.resources.env')} value={envId} clearable placeholder={t('system.resources.allEnvs')}
            onChange={(next) => { setEnvId(next); setUnassigned(false); resetList(next) }} />
        </div>
        <Button size="sm" variant={unassigned ? 'secondary' : 'outline'} aria-pressed={unassigned}
          onClick={() => { setUnassigned(!unassigned); setEnvId(''); resetList('') }}>{t('system.resources.unassigned')}</Button>
      </div>
    </div>
  )
  const master = (
    <ListCard toolbar={toolbar} footer={total > PAGE_SIZE ? <Pager page={page} pageCount={Math.ceil(total / PAGE_SIZE)} total={total}
      onPageChange={(next) => { setPage(next); select() }} /> : undefined}>
      <PageAsyncSection isLoading={query.isLoading} skeleton={<TableSkeleton columns={columns.length} rows={6} />}>
        {query.isError ? <Retry error={query.error} retry={() => { void query.refetch() }} /> : (
          <PageDataTable columns={columns} rows={query.data?.items ?? []} rowKey={(row) => String(row.id)} density="compact"
            emptyText={t(keyword.trim() || envId || unassigned || lifecycle !== 'active' ? 'system.resources.noMatches' : 'system.namespaces.empty')}
            onRowClick={(row) => { select(row.id) }} rowClassName={(row) => row.id === selected?.id ? 'bg-brand-50/60' : undefined} />
        )}
      </PageAsyncSection>
    </ListCard>
  )
  return (
    <section className="grid min-w-0 grid-cols-1 gap-5 pb-8">
      <PageHeader className="[&>div]:max-w-full [&_p]:whitespace-normal" icon={<Globe />} title={t('nav.namespaces')} description={t('system.resources.namespaceDescription')}
        actions={<>
          <Button size="sm" onClick={() => { create.reset(); setCode(''); setDisplayName(''); setDescription(''); setCreateOpen(true) }}>
            <Plus />{t('system.namespaces.create')}
          </Button>
          <ResourceDocs topic="namespaces" />
        </>} />
      <div className="flex items-start gap-2 rounded-xl border border-brand-100 bg-brand-50 px-3.5 py-2.5 text-sm text-ink-2">
        <ShieldCheck className="mt-0.5 size-4 shrink-0 text-brand" aria-hidden />{t('system.namespaces.isolationHint')}
      </div>
      {grant.data && <div className="flex flex-wrap items-center gap-2 rounded-md border border-brand-100 bg-brand-50 px-3 py-2 text-sm text-ink-2" role="status">
        <span>{t(grant.data.status === 'pending' ? 'system.resources.grantPending' : 'system.resources.approvalCheck')}</span>
        <Link className="text-brand hover:underline" to={`/approvals/${encodeURIComponent(grant.data.approvalRequestId)}`}>{t('system.resources.approvalLink')}</Link>
      </div>}
      {revoke.isSuccess && <p role="status" className="text-sm text-ok">{t('system.namespaces.trusts.revoked')}</p>}
      <ResourceSplit master={master} title={t('system.namespaces.detailTitle')} hint={t('system.namespaces.selectHint')}
        open={ref !== null} loading={detail.isLoading} error={detail.error} onClose={() => { select() }} retry={() => { void detail.refetch() }}>
        {selected && <NamespaceDetailPanel key={selected.id} item={selected}
          onGrant={() => { grant.reset(); revoke.reset(); setGrantSource(selected.id) }}
          onRevoke={(tr) => { revoke.reset(); grant.reset(); setRevoking(tr) }}
          onRotate={() => { rotate.reset(); setRotateTarget(selected) }} onEdit={() => { edit.reset(); setEditing(selected) }} />}
      </ResourceSplit>
      <Dialog open={createOpen} onOpenChange={(open) => { if (!create.isPending) setCreateOpen(open) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('system.namespaces.createTitle')}</DialogTitle>
            <DialogDescription>{t('system.namespaces.isolationHint')}</DialogDescription>
          </DialogHeader>
          <div className="grid gap-4">
            <div className="grid gap-1.5">
              <Label htmlFor="namespace-code">{t('system.namespaces.codeLabel')}</Label>
              <Input id="namespace-code" value={code} onChange={(event) => { setCode(event.target.value) }} placeholder={t('system.namespaces.codePlaceholder')} />
              <p className="text-xs text-ink-4">{t('system.namespaces.codeHint')}</p>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="namespace-display-name">{t('system.namespaces.displayNameLabel')}</Label>
              <Input id="namespace-display-name" value={displayName} onChange={(event) => { setDisplayName(event.target.value) }} placeholder={t('system.namespaces.displayNamePlaceholder')} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="namespace-desc">{t('system.namespaces.descLabel')}</Label>
              <Textarea id="namespace-desc" value={description} onChange={(event) => { setDescription(event.target.value) }} rows={2} />
            </div>
            {create.error && <p role="alert" className="text-sm text-destructive">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button disabled={!code.trim() || !displayName.trim() || create.isPending} onClick={() => { create.mutate() }}>
              {t(create.isPending ? 'system.namespaces.creating' : 'system.namespaces.createConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <NamespaceEditDialog open={editing !== null} initialCode={editing?.code ?? editing?.name ?? ''}
        initialDisplayName={editing?.displayName ?? editing?.name ?? ''} initialDescription={editing?.description ?? ''}
        pending={edit.isPending} errorText={edit.error?.message ?? null} onOpenChange={(open) => { if (!open && !edit.isPending) setEditing(null) }}
        onSubmit={(name, desc) => { if (editing) edit.mutate({ id: editing.id, displayName: name, description: desc }) }} />
      <DestructiveConfirmDialog open={rotateTarget !== null} onOpenChange={(open) => { if (!open && !rotate.isPending) setRotateTarget(null) }}
        title={t('system.namespaces.token.rotateTitle', { name: rotateTarget?.displayName ?? rotateTarget?.name ?? '' })}
        description={t('system.namespaces.token.rotateDesc')} confirmLabel={t('system.namespaces.token.rotateConfirm')} cancelLabel={t('system.common.cancel')}
        impacts={[t('system.namespaces.token.rotateImpactAgents'), t('system.namespaces.token.rotateImpactOnce')]}
        confirmPhrase={rotateTarget?.code ?? rotateTarget?.name} confirmPhraseLabel={(phrase) => t('system.namespaces.token.rotatePhraseLabel', { code: phrase })}
        confirmPhraseAriaLabel={t('system.namespaces.token.rotatePhraseAria')} pending={rotate.isPending} errorText={rotate.error?.message}
        onConfirm={() => { if (rotateTarget) rotate.mutate(rotateTarget.id) }} />
      {token && <TokenDialog open token={token.value} rotated={token.rotated} onOpenChange={(open) => {
        if (!open) { setToken(null); create.reset(); rotate.reset() }
      }} />}
      {grantSource !== null && <GrantDialog sourceId={grantSource} onOpenChange={(open) => { if (!open) setGrantSource(null) }}
        pending={grant.isPending} errorText={grant.error?.message ?? null} onSubmit={(body) => { grant.mutate(body) }} />}
      <SystemReasonDialog open={revoking !== null} onOpenChange={(open) => { if (!open && !revoke.isPending) setRevoking(null) }}
        title={t('system.namespaces.trusts.confirmRevokeTitle')} description={t('system.namespaces.trusts.confirmRevokeDesc')}
        confirmLabel={t('system.namespaces.trusts.confirmRevoke')} cancelLabel={t('system.common.cancel')}
        reasonLabel={t('system.namespaces.trusts.revokeReasonLabel')} reasonPlaceholder={t('system.namespaces.trusts.revokeReasonPlaceholder')}
        impacts={revoking ? [`${revoking.fromNamespaceName} → ${revoking.toNamespaceName} · ${t(capabilityLabels[revoking.capability])}`] : undefined}
        pending={revoke.isPending} errorText={revoke.error?.message ?? null}
        onConfirm={(reason) => { if (revoking) revoke.mutate({ id: revoking.id, reason }) }} />
    </section>
  )
}
