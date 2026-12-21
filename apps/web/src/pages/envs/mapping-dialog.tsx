import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { EnvItem, EnvNamespaceRef } from '@beacon/contracts'
import { Badge, Button, Checkbox, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input, TableSkeleton } from '@beacon/ui'
import { ApiClientError, fetchEnvList, fetchNamespaceList, setEnvNamespaces } from '../../api/system'
import { OPTION_PAGE_SIZE, resourceName, Retry } from '../../features/env/resource-directory'
import { completeMapping } from '../../features/env/observation-scope'
import Pager from '../../features/observability/pager'

const filters = ['all', 'selected', 'unassigned', 'occupied'] as const
type Member = EnvNamespaceRef & { envId?: number | null; envName?: string | null }

function asMap(members: Member[]) {
  return new Map(members.map((item) => [item.id, item]))
}

export default function MappingDialog({ env, onSaved, onClose }: { env: EnvItem; onSaved: () => Promise<void>; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  // 基准快照与完整草稿只在打开时初始化；候选翻页、后台刷新不能覆盖正在做的选择。
  const [base, setBase] = useState(env)
  const [selected, setSelected] = useState(() => asMap(env.namespaces))
  const [keyword, setKeyword] = useState('')
  const [filter, setFilter] = useState<typeof filters[number]>('all')
  const [page, setPage] = useState(1)
  const search = keyword.trim().toLowerCase()
  const params = {
    keyword: keyword.trim(), page, pageSize: OPTION_PAGE_SIZE,
    unassigned: filter === 'unassigned' ? true : undefined,
    occupiedByOtherThan: filter === 'occupied' ? env.id : undefined,
  }
  const candidates = useQuery({
    queryKey: ['namespaces', 'mapping', params], queryFn: () => fetchNamespaceList(params), enabled: filter !== 'selected',
  })
  const picked = [...selected.values()].filter((ns) => resourceName(ns).toLowerCase().includes(search))
  const rows: Member[] = filter === 'selected' ? picked.slice((page - 1) * OPTION_PAGE_SIZE, page * OPTION_PAGE_SIZE) : candidates.data?.items ?? []
  const total = filter === 'selected' ? picked.length : candidates.data?.total ?? 0
  const initial = asMap(base.namespaces)
  const incomplete = initial.size !== base.namespaceCount || !completeMapping({ id: env.id, namespaces: [...selected.values()] })
  const added = [...selected.values()].filter((ns) => !initial.has(ns.id))
  const removed = base.namespaces.filter((ns) => !selected.has(ns.id))
  const save = useMutation({
    mutationFn: () => setEnvNamespaces(env.id, [...selected.keys()], base.mappingVersion),
    onSuccess: onSaved,
  })
  const conflict = save.error instanceof ApiClientError && save.error.status === 409
  const refresh = useMutation({
    mutationFn: async () => {
      const latest = (await fetchEnvList({ id: env.id, page: 1, pageSize: 1 })).items.find((item) => item.id === env.id)
      if (!latest || !completeMapping(latest)) throw new Error(t('system.resources.incomplete'))
      return latest
    },
    onSuccess: async (latest) => {
      // 只重放用户增删意图，保留别人在当前草稿期间新加的成员，不能用旧整集覆盖新版本。
      const next = asMap(latest.namespaces)
      for (const item of added) next.set(item.id, item)
      for (const item of removed) next.delete(item.id)
      setBase(latest)
      setSelected(next)
      setPage(1)
      save.reset()
      await client.invalidateQueries({ queryKey: ['namespaces', 'mapping'] })
    },
  })
  const pending = save.isPending || refresh.isPending
  function toggle(ns: Member, checked: boolean) {
    const next = new Map(selected)
    if (checked) next.set(ns.id, ns)
    else next.delete(ns.id)
    setSelected(next)
    if (filter === 'selected' && rows.length === 1 && page > 1) setPage(page - 1)
  }
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !pending) onClose() }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="break-all">{t('system.envs.mappingTitle')} · {resourceName(base)}</DialogTitle>
          <DialogDescription>{t('system.envs.mappingDesc')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label={t('system.resources.membership')}>
          {filters.map((key) => <Button key={key} size="sm" variant={filter === key ? 'secondary' : 'outline'} aria-pressed={filter === key}
            onClick={() => { setFilter(key); setPage(1) }}>{t(`system.resources.${key}`)}</Button>)}
        </div>
        <Input aria-label={t('system.resources.memberSearch')} placeholder={t('system.resources.memberSearch')} value={keyword}
          onChange={(event) => { setKeyword(event.target.value); setPage(1) }} />
        <div className="grid max-h-60 gap-0.5 overflow-y-auto">
          {filter !== 'selected' && candidates.isLoading ? <TableSkeleton columns={2} rows={4} /> : filter !== 'selected' && candidates.isError ? (
            <Retry error={candidates.error} retry={() => { void candidates.refetch() }} />
          ) : rows.length === 0 ? <p className="py-3 text-center text-sm text-ink-3">{t('system.envs.mappingEmpty')}</p> : rows.map((ns) => {
            const occupied = ns.envId != null && ns.envId !== base.id
            const checked = selected.has(ns.id)
            return (
              <label key={ns.id} className="flex min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-muted/50">
                <Checkbox checked={checked} disabled={pending || (occupied && !checked)} onCheckedChange={(value) => { toggle(ns, value === true) }} aria-label={resourceName(ns)} />
                <span className="min-w-0 break-all text-sm text-ink-1">{resourceName(ns)}</span>
                <Badge variant={occupied ? 'warn' : checked ? 'brand' : 'secondary'} className="ml-auto max-w-[50%] truncate">
                  {occupied ? t('system.envs.occupiedBy', { env: ns.envName ?? `#${String(ns.envId)}` }) : checked ? t('system.resources.selected') : initial.has(ns.id) ? t('system.resources.removed', { count: 1 }) : t('system.resources.unassigned')}
                </Badge>
              </label>
            )
          })}
        </div>
        {total > OPTION_PAGE_SIZE && <Pager page={page} total={total} pageCount={Math.ceil(total / OPTION_PAGE_SIZE)} onPageChange={setPage} />}
        <div className="grid gap-1 rounded-lg bg-surface-2 p-3 text-xs text-ink-2" aria-live="polite">
          <div className="flex flex-wrap justify-between gap-2"><strong>{t('system.resources.preview')}</strong>{t('system.resources.after', { count: selected.size })}</div>
          {([['added', added], ['removed', removed]] as const).map(([key, changes]) => (
            <div key={key} className="max-h-20 overflow-y-auto break-all"><b>{t(`system.resources.${key}`, { count: changes.length })}</b> {changes.map(resourceName).join(' · ')}</div>
          ))}
        </div>
        {save.error && <p role="alert" className="text-sm text-destructive">{save.error.message}</p>}
        {(conflict || incomplete) && <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-warn">
          <span>{t(conflict ? 'system.resources.conflict' : 'system.resources.incomplete')}</span>
          <Button disabled={pending} size="sm" variant="outline" onClick={() => { refresh.mutate() }}>{t('system.resources.refresh')}</Button>
        </div>}
        {refresh.error && <p role="alert" className="text-sm text-destructive">{refresh.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={pending} onClick={onClose}>{t('system.common.cancel')}</Button>
          <Button disabled={pending || conflict || incomplete || added.length + removed.length === 0} onClick={() => { save.mutate() }}>
            {t(save.isPending ? 'system.envs.mappingSaving' : 'system.envs.mappingSave')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
