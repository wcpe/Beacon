// 只读配置历史页（/config-history，FR-285，spec §9.3）。
//
// 存在理由：Beacon 关闭配置下发能力后**不删表**（数据保留供 JM 迁移与审计追溯），
// 但写路径必须彻底消失。于是这里只做一件事：用**只读端点**把历史翻出来看。
//
// 与 /configs 的关键差别——不是「按钮被 disabled」，而是页面里**根本没有写操作**：
// 没有新建 / 编辑 / 删除 / 发布 / 回退，也没有任何会触发命令下发或唤醒 agent 的调用。
// 「按钮禁灰」的形态一旦哪天漏禁一个按钮就会真的发请求并拿到 404，而结构上没有按钮
// 就没有这个失败面。这也是它不复用 /configs 页面的原因（那页有十几处写入口）。
//
// 能看到什么：配置文件清单 → 该文件的各层贡献概览 → 每层版本链（版本号 / 备注 / 创建人 / 时间）
// → 单个版本的脱敏内容。这套链路恰好是审计追溯要回答的问题：
// 「这个配置当时是谁改的、改成了什么」。
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Archive, History } from 'lucide-react'

import { Badge, Button, Combobox, Input, PageHeader, TableSkeleton, type DataTableColumn } from '@beacon/ui'
import type {
  ConfigFileItem,
  ConfigScopeLevel,
  ConfigScopeSummary,
  ConfigVersionListItem,
} from '@beacon/contracts'

import { fetchConfigFiles, fetchConfigScopes, fetchConfigVersions } from '../api/delivery-configs'
import { useObservationNamespaceState } from '../features/env/use-default-namespace'
import DeliveryScopeError from '../features/delivery/scope-error'
import PageAsyncSection from '../features/shared/page-async-section'
import PageDataTable from '../features/shared/page-data-table'
import Pager from '../features/delivery/pager'
import VersionViewDialog from '../pages/configs/version-view-dialog'

const PAGE_SIZE = 15

// scopeKey 把「层 + 实体 id」压成下拉值（与 /configs 版本 Tab 同形）。
function scopeKey(scope: { scopeLevel: ConfigScopeLevel; scopeRefId: number }): string {
  return `${scope.scopeLevel}:${String(scope.scopeRefId)}`
}

export default function ConfigHistoryPage() {
  const { t } = useTranslation()
  const scope = useObservationNamespaceState()
  const namespaceId = scope.namespaceId
  const scopeReady = namespaceId > 0

  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [selectedFile, setSelectedFile] = useState<ConfigFileItem | null>(null)
  const [viewVersionId, setViewVersionId] = useState<number | null>(null)
  const [versionsPage, setVersionsPage] = useState(1)
  const [activeScope, setActiveScope] = useState<string>('')

  // 切换观测 namespace 后全部选中态归零：文件列表已是新 namespace 的数据，
  // 保留旧选中文件 / 页码会让右侧继续展示上一个 namespace 的版本链（跨边界串数据）。
  // 只依赖 namespaceId：这是「输入源变化 → 派生选中态归零」的重置语义，
  // 把各 setter 或其 state 列入依赖反而会让每次选中都触发重置。
  useEffect(() => {
    setPage(1)
    setSelectedFile(null)
    setActiveScope('')
    setVersionsPage(1)
    setViewVersionId(null)
  }, [namespaceId])

  const filesQuery = useQuery({
    queryKey: ['config-history', 'files', namespaceId, keyword, page],
    queryFn: () =>
      fetchConfigFiles({
        namespaceId,
        keyword: keyword.trim() === '' ? undefined : keyword.trim(),
        page,
        pageSize: PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
    enabled: scopeReady,
  })

  const scopesQuery = useQuery({
    queryKey: ['config-history', 'scopes', selectedFile?.id ?? 0],
    queryFn: () => fetchConfigScopes(selectedFile?.id ?? 0),
    enabled: selectedFile !== null,
  })

  const scopes: ConfigScopeSummary[] = scopesQuery.data?.scopes ?? []
  // 选中的层失效时（切换文件后）退回首层，避免版本链查询参数悬空。
  const effectiveScope = scopes.some((item) => scopeKey(item) === activeScope)
    ? activeScope
    : scopes.length > 0
      ? scopeKey(scopes[0])
      : ''
  const [level, refId] = splitScopeKey(effectiveScope)

  const versionsQuery = useQuery({
    queryKey: ['config-history', 'versions', selectedFile?.id ?? 0, level, refId, versionsPage],
    queryFn: () =>
      fetchConfigVersions(selectedFile?.id ?? 0, {
        scopeLevel: level as ConfigScopeLevel,
        scopeRefId: refId,
        page: versionsPage,
        pageSize: PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
    enabled: selectedFile !== null && effectiveScope !== '',
  })

  const total = filesQuery.data?.total ?? 0

  const fileColumns: DataTableColumn<ConfigFileItem>[] = [
    {
      header: t('delivery.configs.list.columns.name'),
      cell: (row) => <span className="block max-w-64 truncate font-mono text-xs" title={row.name}>{row.name}</span>,
    },
    { header: t('delivery.configs.list.columns.format'), cell: (row) => <Badge variant="outline">{row.format}</Badge> },
    {
      header: t('delivery.configs.list.columns.layers'),
      cell: (row) => <span className="tnum text-xs text-ink-3">{row.contributingLayerCount}</span>,
    },
    {
      header: t('delivery.configs.list.columns.updatedAt'),
      cell: (row) => <span className="text-xs text-ink-3">{formatTime(row.updatedAt)}</span>,
    },
  ]

  const versionColumns: DataTableColumn<ConfigVersionListItem>[] = [
    {
      header: t('delivery.configs.detail.versions.columns.version'),
      cell: (row) => <span className="tnum text-xs text-ink-3">v{row.versionNo}</span>,
    },
    {
      header: t('delivery.configs.detail.versions.columns.remark'),
      cell: (row) => (
        <span className="block max-w-56 truncate" title={row.remark}>
          {row.isRemoval ? t('delivery.configs.detail.versions.removal') : row.remark}
        </span>
      ),
    },
    // 创建人与时间：审计追溯的两个关键列，只读页尤其不能省
    { header: t('delivery.configs.detail.versions.columns.createdBy'), cell: (row) => row.createdBy },
    {
      header: t('delivery.configs.detail.versions.columns.createdAt'),
      cell: (row) => <span className="text-xs text-ink-3">{formatTime(row.createdAt)}</span>,
    },
    {
      header: '',
      cell: (row) => (
        <Button
          variant="ghost"
          size="sm"
          disabled={row.isRemoval}
          onClick={() => {
            setViewVersionId(row.versionId)
          }}
        >
          {t('delivery.configs.detail.versions.view')}
        </Button>
      ),
    },
  ]

  return (
    <section className="grid gap-4 md:flex md:h-full md:min-h-0 md:flex-col">
      <PageHeader
        icon={<History />}
        title={t('nav.configHistory')}
        description={t('delivery.configHistory.pageDesc')}
      />

      {scope.error !== null ? (
        <DeliveryScopeError error={scope.error} onRetry={scope.retry} />
      ) : !scopeReady ? (
        <p className="rounded-xl border border-border bg-surface-2 px-3 py-2.5 text-sm text-ink-3">
          {t('delivery.configHistory.needNamespace')}
        </p>
      ) : (
        <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
          {/* 左：配置文件清单（只读，无新建 / 删除 / 回收站入口） */}
          <div className="flex min-h-0 flex-col gap-3 rounded-xl border border-border bg-card p-3">
            <div className="flex items-center gap-2">
              <Input
                value={keyword}
                onChange={(e) => {
                  setKeyword(e.target.value)
                  setPage(1)
                  setSelectedFile(null)
                }}
                placeholder={t('delivery.configs.list.searchPlaceholder')}
                className="h-8"
              />
              {scope.pending ? <span className="text-xs text-ink-3">{t('common.loading')}</span> : null}
            </div>
            <PageAsyncSection
              isLoading={filesQuery.isLoading}
              isError={filesQuery.isError}
              error={filesQuery.error}
              skeleton={<TableSkeleton columns={4} rows={6} />}
            >
              {total === 0 ? (
                <p className="flex items-center gap-2 px-3 py-6 text-sm text-ink-3">
                  <Archive className="size-4" aria-hidden />
                  {t('delivery.configHistory.empty')}
                </p>
              ) : (
                <PageDataTable
                  columns={fileColumns}
                  rows={filesQuery.data?.items ?? []}
                  rowKey={(row) => String(row.id)}
                  rowClassName={(row) =>
                    selectedFile !== null && row.id === selectedFile.id ? 'bg-surface-2' : undefined
                  }
                  onRowClick={(row) => {
                    setSelectedFile(row)
                    setActiveScope('')
                    setVersionsPage(1)
                  }}
                />
              )}
            </PageAsyncSection>
            <Pager page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
          </div>

          {/* 右：选中文件的层与版本链（仍只读） */}
          <div className="flex min-h-0 flex-col gap-3 rounded-xl border border-border bg-card p-3">
            {selectedFile === null ? (
              <p className="px-3 py-6 text-sm text-ink-3">{t('delivery.configHistory.pickFile')}</p>
            ) : (
              <>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs text-ink-2">{selectedFile.name}</span>
                  <Combobox
                    value={effectiveScope}
                    onChange={(value) => {
                      setActiveScope(value)
                      setVersionsPage(1)
                    }}
                    options={scopes.map((item) => ({
                      value: scopeKey(item),
                      label: `${item.scopeLevel} #${String(item.scopeRefId)} · v${String(item.headVersionNo)}`,
                    }))}
                    allowCustom={false}
                    placeholder={t('delivery.configs.detail.versions.scopePlaceholder')}
                    className="h-8 w-56"
                  />
                </div>
                <PageAsyncSection
                  isLoading={versionsQuery.isLoading || scopesQuery.isLoading}
                  isError={versionsQuery.isError || scopesQuery.isError}
                  error={versionsQuery.error ?? scopesQuery.error}
                  skeleton={<TableSkeleton columns={5} rows={6} />}
                >
                  <PageDataTable
                    columns={versionColumns}
                    rows={versionsQuery.data?.items ?? []}
                    rowKey={(row) => String(row.versionId)}
                  />
                  <Pager
                    page={versionsPage}
                    pageSize={PAGE_SIZE}
                    total={versionsQuery.data?.total ?? 0}
                    onPageChange={setVersionsPage}
                  />
                </PageAsyncSection>
              </>
            )}
          </div>
        </div>
      )}

      {viewVersionId !== null && (
        <VersionViewDialog
          versionId={viewVersionId}
          onOpenChange={(open) => {
            if (!open) {
              setViewVersionId(null)
            }
          }}
        />
      )}
    </section>
  )
}

// splitScopeKey 把 `level:refId` 拆回两个值；非法形态返回空层，调用方据此禁用查询。
// split 至少返回一个元素，故 level 恒为 string（空键拆出 ''，与「空层」语义一致），无需 ?? 兜底。
function splitScopeKey(key: string): [string, number] {
  const [level, rawRefId] = key.split(':')
  const refId = Number(rawRefId)
  return [level, Number.isFinite(refId) ? refId : 0]
}

// formatTime 把 ISO 时间渲染成与其它页面一致的本地化短格式。
function formatTime(iso: string): string {
  if (iso === '') {
    return '—'
  }
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return iso
  }
  return date.toLocaleString('zh-CN', { hour12: false })
}
