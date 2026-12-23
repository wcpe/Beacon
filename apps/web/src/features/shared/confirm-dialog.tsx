// 通用写操作确认弹窗：可选原因必填 + 内联脱敏错误。
// 承 UX §4 二次确认；原因是否必填按操作决定（拒绝类操作必须写原因）。

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Label,
  Textarea,
} from '@beacon/ui'

export interface ConfirmResult {
  reason: string
}

interface ConfirmDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: string
  confirmLabel: string
  confirmVariant?: 'default' | 'destructive'
  // 影响预览行
  impacts?: string[]
  // 是否要求填写原因
  requireReason?: boolean
  pending: boolean
  // 脱敏错误文案（提交失败时内联展示，不静默隐藏）
  errorText?: string | null
  onConfirm: (result: ConfirmResult) => void
}

export default function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  confirmVariant = 'default',
  impacts,
  requireReason = false,
  pending,
  errorText,
  onConfirm,
}: ConfirmDialogProps) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('')

  // 每次打开清空草稿
  useEffect(() => {
    if (open) {
      setReason('')
    }
  }, [open])

  const reasonOk = !requireReason || reason.trim() !== ''
  const canConfirm = reasonOk && !pending

  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!pending) {
          onOpenChange(next)
        }
      }}
    >
      <AlertDialogContent className="grid-rows-[auto_minmax(0,1fr)_auto] overflow-hidden">
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>

        <div className="min-h-0 overflow-y-auto pr-1">
          {impacts && impacts.length > 0 && (
            <ul className="mb-4 list-disc space-y-1 rounded-md bg-muted/50 px-5 py-3 text-sm text-muted-foreground">
              {impacts.map((line, i) => (
                <li key={i}>{line}</li>
              ))}
            </ul>
          )}

          {requireReason && (
            <div className="space-y-1.5">
              <Label htmlFor="change-confirm-reason">{t('cluster.servers.reason.label')}</Label>
              <Textarea
                id="change-confirm-reason"
                aria-label={t('cluster.servers.reason.label')}
                value={reason}
                onChange={(e) => {
                  setReason(e.target.value)
                }}
                placeholder={t('cluster.servers.reason.placeholder')}
                rows={2}
              />
            </div>
          )}

          {errorText !== null && errorText !== undefined && errorText !== '' && (
            <p role="alert" className="mt-3 text-sm text-destructive">{errorText}</p>
          )}
        </div>

        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>{t('common.cancel')}</AlertDialogCancel>
          <AlertDialogAction
            variant={confirmVariant}
            disabled={!canConfirm}
            onClick={(e) => {
              // 阻止 radix 默认关闭，交由调用方在成功后关闭
              e.preventDefault()
              onConfirm({ reason: reason.trim() })
            }}
          >
            {confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
