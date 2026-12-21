import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { Layers, Plus, Search } from 'lucide-react'

import { Badge, Button, DestructiveConfirmDialog, Input, PageHeader, TableSkeleton, type DataTableColumn } from '@beacon/ui'
import type { EnvItem } from '@beacon/contracts'
import { createEnv, deleteEnv, fetchEnvList, updateEnv } from '../api/system'
import { ResourceDocs, ResourceSplit, Retry, useEnvRef, useNamespaceRef } from '../features/env/resource-directory'
import Pager from '../features/observability/pager'
import ListCard from '../features/shared/list-card'
import PageAsyncSection from '../features/shared/page-async-section'
import PageDataTable from '../features/shared/page-data-table'
import EnvDetailPanel from './envs/env-detail-panel'
import EnvFormDialog from './envs/env-form-dialog'
import MappingDialog from './envs/mapping-dialog'

const PAGE_SIZE = 15

export default function EnvsPage() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [params, setParams] = useSearchParams()
  const [keyword, setKeyword] = useState(params.get('keyword') ?? '')
  const [page, setPage] = useState(1)
  const [form, setForm] = useState<EnvItem | 'create' | null>(null)
  const [mapping, setMapping] = useState<EnvItem | null>(null)
  const [deleting, setDeleting] = useState<EnvItem | null>(null)
  const [notice, setNotice] = useState('')
  const filters = { keyword: keyword.trim(), page, pageSize: PAGE_SIZE }
  const query = useQuery({ queryKey: ['envs', 'list', filters], queryFn: () => fetchEnvList(filters) })
  const total = query.data?.total ?? 0
  const nsRef = params.has('envId') ? null : params.get('namespaceId')
  const namespace = useNamespaceRef(nsRef)
  const envRef = params.get('envId') ?? (namespace.data?.envId ? String(namespace.data.envId) : null)
  const detail = useEnvRef(envRef)
  const selected = detail.data
  const select = (id?: number) => {
    const next = new URLSearchParams(params)
    next.delete('namespaceId')
    if (id === undefined) next.delete('envId')
    else next.set('envId', String(id))
    setParams(next, { replace: true })
  }
  const invalidate = async () => {
    await Promise.all(['envs', 'namespaces'].map((key) => client.invalidateQueries({ queryKey: [key] })))
  }
  const edit = form && form !== 'create' ? form : null
  const save = useMutation({
    mutationFn: ({ code, displayName, description }: { code: string; displayName: string; description: string }) =>
      edit ? updateEnv(edit.id, { displayName, description }) : createEnv({ code, displayName, description: description || undefined }),
    onSuccess: async () => {
      await invalidate()
      setNotice('system.resources.saved')
      setForm(null)
    },
  })
  const remove = useMutation({
    mutationFn: deleteEnv,
    onSuccess: async () => {
      select()
      setDeleting(null)
      setNotice('system.resources.deleted')
      if (query.data?.items.length === 1 && page > 1) setPage(page - 1)
      await invalidate()
    },
  })
  const columns: DataTableColumn<EnvItem>[] = [
    {
      header: t('system.envs.columns.name'),
      cell: (row) => (
        <div className="grid gap-1">
          <button type="button" className="w-fit break-all text-left font-medium text-ink-1 hover:text-brand" aria-pressed={selected?.id === row.id}>
            {row.displayName ?? row.name}
          </button>
          <code className="break-all text-xs text-ink-4">{row.code ?? row.name}</code>
          {row.description && <span className="line-clamp-2 break-words text-xs text-ink-3">{row.description}</span>}
        </div>
      ),
    },
    {
      header: t('system.envs.columns.namespaceCount'),
      cell: (row) => <Badge variant={row.namespaceCount > 0 ? 'brand' : 'secondary'}>{t('system.envs.namespaceCountLabel', { count: row.namespaceCount })}</Badge>,
    },
  ]
  const master = (
    <ListCard
      toolbar={
        <div className="grid gap-3">
          <div className="flex items-baseline gap-2">
            <h2 className="text-sm font-semibold text-ink-1">{t('system.envs.listTitle')}</h2>
            {query.data && <span className="text-xs text-ink-4">{t('system.envs.total', { count: total })}</span>}
          </div>
          <div className="relative max-w-md">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-ink-4" aria-hidden />
            <Input className="pl-8" aria-label={t('system.envs.keyword')} placeholder={t('system.envs.keyword')} value={keyword}
              onChange={(event) => { setKeyword(event.target.value); setPage(1); select() }} />
          </div>
        </div>
      }
      footer={total > PAGE_SIZE ? <Pager page={page} pageCount={Math.ceil(total / PAGE_SIZE)} total={total} onPageChange={(next) => { setPage(next); select() }} /> : undefined}
    >
      <PageAsyncSection isLoading={query.isLoading} skeleton={<TableSkeleton columns={columns.length} rows={6} />}>
        {query.isError ? <Retry error={query.error} retry={() => { void query.refetch() }} /> : (
          <PageDataTable columns={columns} rows={query.data?.items ?? []} rowKey={(row) => String(row.id)}
            emptyText={t(keyword.trim() ? 'system.resources.noMatches' : 'system.envs.empty')} density="compact"
            onRowClick={(row) => { select(row.id); setNotice('') }} rowClassName={(row) => row.id === selected?.id ? 'bg-brand-50/60' : undefined} />
        )}
      </PageAsyncSection>
    </ListCard>
  )
  return (
    <section className="grid min-w-0 grid-cols-1 gap-5 pb-8">
      <PageHeader className="[&>div]:max-w-full [&_p]:whitespace-normal" icon={<Layers />} title={t('nav.envs')} description={t('system.resources.envDescription')}
        actions={<>
          <Button size="sm" onClick={() => { save.reset(); setForm('create') }}><Plus />{t('system.envs.create')}</Button>
          <ResourceDocs topic="envs" />
        </>} />
      <div className="flex items-start gap-2 rounded-xl border border-brand-100 bg-brand-50 px-3.5 py-2.5 text-sm text-ink-2">
        <Layers className="mt-0.5 size-4 shrink-0 text-brand" aria-hidden />{t('system.resources.envHint')}
      </div>
      {notice && <p role="status" className="text-sm text-ok">{t(notice)}</p>}
      <ResourceSplit master={master} title={t('system.envs.detailTitle')} hint={t('system.envs.selectHint')}
        open={envRef !== null || nsRef !== null} loading={namespace.isLoading || detail.isLoading} error={namespace.error ?? detail.error}
        onClose={() => { select() }} retry={() => { if (nsRef !== null) void namespace.refetch(); if (envRef !== null) void detail.refetch() }}>
        {selected && <EnvDetailPanel key={selected.id} env={selected}
          onEdit={() => { save.reset(); setForm(selected) }} onSetMapping={() => { setMapping(selected) }}
          onDelete={() => { remove.reset(); setDeleting(selected) }} />}
      </ResourceSplit>
      <EnvFormDialog open={form !== null} mode={edit ? 'edit' : 'create'} initialCode={edit?.code ?? edit?.name ?? ''}
        initialDisplayName={edit?.displayName ?? edit?.name ?? ''} initialDescription={edit?.description ?? ''}
        pending={save.isPending} errorText={save.error?.message ?? null} onOpenChange={(open) => { if (!open && !save.isPending) setForm(null) }}
        onSubmit={(code, displayName, description) => { save.mutate({ code, displayName, description }) }} />
      {mapping && <MappingDialog env={mapping} onClose={() => { setMapping(null) }} onSaved={async () => {
        await invalidate(); setMapping(null); setNotice('system.resources.mapped')
      }} />}
      <DestructiveConfirmDialog open={deleting !== null} onOpenChange={(open) => { if (!open && !remove.isPending) setDeleting(null) }}
        title={t('system.envs.confirmDeleteTitle', { name: deleting?.displayName ?? deleting?.name ?? '' })}
        description={t('system.resources.envHint')} confirmLabel={t('system.envs.confirmDelete')} cancelLabel={t('system.common.cancel')}
        impacts={deleting ? [deleting.code ?? deleting.name, t('system.envs.namespaceCountLabel', { count: deleting.namespaceCount })] : undefined}
        pending={remove.isPending} errorText={remove.error?.message} onConfirm={() => { if (deleting) remove.mutate(deleting.id) }} />
    </section>
  )
}
