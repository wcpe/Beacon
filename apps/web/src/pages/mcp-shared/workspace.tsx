// 两页共用主从布局：桌面保留右栏和选中行，窄屏沿用管理台的非模态抽屉。
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'
import { Button } from '@beacon/ui'
import MasterDetail from '../../features/shared/master-detail'

function observeWidth() {
  const screen = typeof window.matchMedia === 'function' ? window.matchMedia('(max-width: 63.999rem)') : undefined
  return {
    narrow: () => screen?.matches ?? false,
    subscribe: (listener: () => void) => {
      screen?.addEventListener('change', listener)
      return () => { screen?.removeEventListener('change', listener) }
    },
  }
}

interface WorkspaceProps {
  children: ReactNode
  detail: ReactNode | null
  title: string
  hint: string
  icon: ReactNode
  onClose: () => void
}

export function Workspace({ children, detail, title, hint, icon, onClose }: WorkspaceProps) {
  const { t } = useTranslation()
  const [width] = useState(observeWidth)
  const narrow = useSyncExternalStore(width.subscribe, width.narrow)
  const open = detail !== null
  const panel = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const source = document.activeElement
    const target = panel.current
    target?.focus({ preventScroll: !narrow })
    return () => {
      if (source instanceof HTMLElement && (document.activeElement === document.body || target?.contains(document.activeElement))) {
        source.focus({ preventScroll: true })
      }
    }
  }, [open, narrow])

  useEffect(() => {
    if (narrow || !open) return
    function close(event: KeyboardEvent) {
      if (event.key === 'Escape' && !event.defaultPrevented && !document.querySelector('[role="dialog"], [role="alertdialog"], [role="listbox"]')) {
        onClose()
      }
    }
    window.addEventListener('keydown', close)
    return () => { window.removeEventListener('keydown', close) }
  }, [narrow, open, onClose])

  const content = open ? <div ref={panel} tabIndex={-1} className="min-w-0 outline-none">{detail}</div> : null
  const closeLabel = t('system.common.close')
  // 横屏手机的可用高度可能低于列表卡默认预留值，给数据区保留可用的最小高度。
  const master = <div className="min-w-0 [&_[data-slot=list-card-scroll]]:max-h-[max(15rem,min(58dvh,34rem))]">{children}</div>
  if (narrow) {
    return <MasterDetail master={master} detail={content} detailTitle={title} onClose={onClose} closeLabel={closeLabel} />
  }
  return (
    <div className="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(300px,360px)]">
      {master}
      {open ? (
        <aside aria-label={title} className="sticky top-4 grid min-w-0 overflow-hidden rounded-xl border border-border bg-card shadow-card">
          <div className="flex items-center gap-2 border-b border-border px-4 py-2.5">
            <span className="text-brand [&_svg]:size-4">{icon}</span>
            <h2 className="mr-auto text-sm font-semibold text-ink-1">{title}</h2>
            <Button size="icon-sm" variant="ghost" aria-label={closeLabel} onClick={onClose}><X /></Button>
          </div>
          <div className="max-h-[max(18rem,calc(100dvh-12rem))] overflow-y-auto p-4">{content}</div>
        </aside>
      ) : (
        <div className="sticky top-4 hidden min-h-64 place-items-center rounded-xl border border-dashed border-border bg-card px-6 text-center text-sm text-ink-3 lg:grid">
          <div><span className="mb-3 flex justify-center text-ink-4 [&_svg]:size-7">{icon}</span>{hint}</div>
        </div>
      )}
    </div>
  )
}
