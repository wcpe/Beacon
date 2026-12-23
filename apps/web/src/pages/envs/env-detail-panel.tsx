// env 详情面板（FR-178）：展示该 env 概要、映射的 namespace，以及编辑 / 设置映射 / 删除入口。
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { resourceName } from '../../features/env/resource-directory'
import Pager from '../../features/observability/pager'

import type { EnvItem } from '@beacon/contracts'
import { Button } from '@beacon/ui'

import { formatIso } from '../../features/system/format'

interface EnvDetailPanelProps {
  env: EnvItem
  onEdit: () => void
  onSetMapping: () => void
  onDelete: () => void
}

export default function EnvDetailPanel({ env, onEdit, onSetMapping, onDelete }: EnvDetailPanelProps) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const pages = Math.max(1, Math.ceil(env.namespaces.length / 12))
  const current = Math.min(page, pages)
  return (
    <div className="grid gap-4">
      <div className="min-w-0 break-all">
        <h3 className="text-base font-semibold text-ink-1">{env.displayName ?? env.name}</h3>
        <code className="mt-1 block text-xs text-ink-4">{env.code ?? env.name}</code>
        {env.description && <p className="mt-1 text-sm text-ink-2">{env.description}</p>}
      </div>

      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={onEdit}>
          {t('system.envs.edit')}
        </Button>
        <Button size="sm" variant="outline" onClick={onSetMapping}>
          {t('system.envs.mapping')}
        </Button>
        <Button size="sm" variant="destructive" onClick={onDelete}>
          {t('system.envs.delete')}
        </Button>
      </div>

      <div className="grid gap-2">
        <span className="text-[13px] font-semibold text-ink-1">{t('system.envs.mappedNamespaces')}</span>
        {env.namespaces.length === 0 ? (
          <p className="text-sm text-ink-3">{t('system.envs.noNamespaces')}</p>
        ) : (
          <>
            <div className="flex flex-wrap gap-1.5">
              {env.namespaces.slice((current - 1) * 12, current * 12).map((ns) => (
                <Link key={ns.id} to={`/namespaces?namespaceId=${String(ns.id)}`} className="max-w-full break-all rounded-md bg-surface-2 px-2 py-1 text-xs text-ink-2 hover:text-brand hover:underline">
                  {resourceName(ns)}
                </Link>
              ))}
            </div>
            {pages > 1 && <Pager page={current} pageCount={pages} total={env.namespaces.length} onPageChange={setPage} />}
          </>
        )}
      </div>

      <div className="text-xs text-ink-4">
        {t('system.envs.columns.updatedAt')}: {formatIso(env.updatedAt)}
      </div>
    </div>
  )
}
