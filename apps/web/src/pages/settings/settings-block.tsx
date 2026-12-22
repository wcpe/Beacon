// 运行参数块：按前缀分组，普通项直接保存，高影响项提交审批并展示票据。
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { randomId } from '../../lib/random-id'

import { Gauge } from 'lucide-react'

import {
  Badge,
  Button,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  FormSkeleton,
} from '@beacon/ui'
import PageAsyncSection from '../../features/shared/page-async-section'
import type { SettingItem } from '@beacon/contracts'

import { ApiClientError, fetchSettings, updateSetting } from '../../api/system'

// 分组定义：前缀 → i18n 分组键
const GROUPS: { key: string; prefixes: string[] }[] = [
  { key: 'sampling', prefixes: ['metric.'] },
  { key: 'health', prefixes: ['health.'] },
  { key: 'longpoll', prefixes: ['longpoll.', 'alert.', 'connection.'] },
  { key: 'update', prefixes: ['update.', 'reverse-fetch.'] },
  { key: 'archive', prefixes: ['archive.'] },
  { key: 'other', prefixes: ['log.'] },
]

function groupOf(key: string): string {
  const hit = GROUPS.find((g) => g.prefixes.some((p) => key.startsWith(p)))
  return hit?.key ?? 'other'
}

function messageOf(error: unknown): string {
  return error instanceof ApiClientError ? error.message : String(error)
}

export default function SettingsBlock() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [editKey, setEditKey] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const [reason, setReason] = useState('')
  const [requestKey, setRequestKey] = useState('')

  const query = useQuery({
    queryKey: ['settings', 'list'],
    queryFn: fetchSettings,
  })

  const mutation = useMutation({
    mutationFn: (item: SettingItem) => updateSetting(item.key, draft, item.dangerous
      ? { reason: reason.trim(), idempotencyKey: requestKey }
      : undefined),
    onSuccess: async (result) => {
      if ('approvalRequestId' in result) {
        await queryClient.invalidateQueries({ queryKey: ['approvals'] })
      } else {
        await queryClient.invalidateQueries({ queryKey: ['settings'] })
      }
      setEditKey(null)
    },
  })
  const ticket = mutation.data && 'approvalRequestId' in mutation.data ? mutation.data : null

  // 按分组归拢
  const grouped = useMemo(() => {
    const map = new Map<string, SettingItem[]>()
    for (const g of GROUPS) {
      map.set(g.key, [])
    }
    for (const item of query.data?.items ?? []) {
      map.get(groupOf(item.key))?.push(item)
    }
    return map
  }, [query.data])

  const startEdit = (item: SettingItem) => {
    mutation.reset()
    setEditKey(item.key)
    setDraft(item.value)
    setReason('')
    setRequestKey(randomId())
  }

  // 失败后原样重试沿用幂等键；修改任一申请字段则视为新申请。
  const revise = (setter: (value: string) => void, value: string) => {
    if (mutation.isError) {
      mutation.reset()
      setRequestKey(randomId())
    }
    setter(value)
  }

  const renderValueCell = (item: SettingItem) => {
    if (editKey !== item.key) {
      return item.value === '' ? <span className="text-muted-foreground">-</span> : <span>{item.value}</span>
    }
    if (item.valueType === 'bool') {
      return (
        <Select disabled={mutation.isPending} value={draft} onValueChange={(value) => { revise(setDraft, value) }}>
          <SelectTrigger className="w-28" aria-label={item.key}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="true">true</SelectItem>
            <SelectItem value="false">false</SelectItem>
          </SelectContent>
        </Select>
      )
    }
    return (
      <Input
        aria-label={item.key}
        value={draft}
        disabled={mutation.isPending}
        onChange={(e) => {
          revise(setDraft, e.target.value)
        }}
        className="w-40"
      />
    )
  }

  return (
    <PageAsyncSection
      isLoading={query.isLoading}
      isError={query.isError}
      error={query.error}
      skeleton={<FormSkeleton fields={5} withHint withActions />}
    >
      <div className="grid gap-4">
        {GROUPS.map((g) => {
          const items = grouped.get(g.key) ?? []
          if (items.length === 0) {
            return null
          }
          return (
            <div key={g.key} className="grid gap-3 rounded-xl border border-border bg-card p-4 shadow-card">
              <div className="flex items-center gap-2">
                <span className="grid size-[26px] shrink-0 place-items-center rounded-lg bg-brand-50 text-brand" aria-hidden>
                  <Gauge className="size-[15px]" />
                </span>
                <h3 className="text-[13px] font-semibold text-ink-1">{t(`system.settings.groups.${g.key}`)}</h3>
              </div>
              <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('system.settings.table.key')}</TableHead>
                      <TableHead>{t('system.settings.table.value')}</TableHead>
                      <TableHead>{t('system.settings.table.desc')}</TableHead>
                      <TableHead className="text-right">{t('system.settings.table.actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {items.map((item) => (
                      <TableRow key={item.key}>
                        <TableCell className="font-mono text-xs">{item.key}</TableCell>
                        <TableCell>
                          <div className="flex flex-col gap-1">
                            {renderValueCell(item)}
                            {editKey === item.key && item.dangerous && (
                              <Input
                                aria-label={t('system.resources.reason')}
                                placeholder={t('system.resources.reason')}
                                value={reason}
                                disabled={mutation.isPending}
                                onChange={(e) => { revise(setReason, e.target.value) }}
                                className="w-40"
                              />
                            )}
                            {editKey === item.key && mutation.isError && (
                              <span role="alert" className="text-xs text-destructive">{messageOf(mutation.error)}</span>
                            )}
                            {ticket && mutation.variables?.key === item.key && (
                              <div role="status" className="grid gap-1 text-xs">
                                <span>{t(ticket.status === 'pending' ? 'system.resources.approvalCreated' : 'system.resources.approvalCheck')}</span>
                                <Link className="text-brand hover:underline" to={`/approvals/${encodeURIComponent(ticket.approvalRequestId)}`}>
                                  {t('system.resources.approvalLink')}
                                </Link>
                              </div>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          {t(`system.settings.descs.${item.key}`, { defaultValue: item.desc })}
                          {item.isStartup && (
                            <Badge variant="warn" className="ml-1">
                              {t('system.settings.table.startup')}
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="text-right">
                          {editKey === item.key ? (
                            <div className="flex justify-end gap-1.5">
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={mutation.isPending}
                                onClick={() => {
                                  setEditKey(null)
                                }}
                              >
                                {t('system.settings.table.cancel')}
                              </Button>
                              <Button
                                size="sm"
                                disabled={mutation.isPending || (item.dangerous && reason.trim() === '')}
                                onClick={() => { mutation.mutate(item) }}
                              >
                                {item.dangerous
                                  ? t(mutation.isPending ? 'system.resources.submitting' : 'system.resources.submit')
                                  : t(mutation.isPending ? 'system.settings.table.saving' : 'system.settings.table.save')}
                              </Button>
                            </div>
                          ) : (
                            <Button
                              size="sm"
                              variant="ghost"
                              disabled={mutation.isPending}
                              onClick={() => {
                                startEdit(item)
                              }}
                            >
                              {t('system.settings.table.edit')}
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
            </div>
          )
        })}
      </div>
    </PageAsyncSection>
  )
}
