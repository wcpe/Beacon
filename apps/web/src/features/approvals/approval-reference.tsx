import {
  createContext, useCallback, useContext, useEffect, useId, useMemo, useRef, useState,
  type Dispatch, type KeyboardEvent, type MouseEvent, type ReactNode, type SetStateAction,
} from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ArrowUpRight, Boxes, ClipboardCheck, FileClock, Network, Server, X } from 'lucide-react'
import { Popover } from 'radix-ui'

import type { ApprovalRequest } from '@beacon/contracts'
import { Button, Tooltip, TooltipContent, TooltipProvider, TooltipTrigger, cn } from '@beacon/ui'

import { useFeatureGates } from '../../shell/use-feature-gates'
import type { ApprovalReferenceTarget } from './reference-model'
import { ReferenceQuery } from './reference-query'

type ApprovalPreview = Pick<ApprovalRequest, 'safeSummary' | 'status' | 'riskLevel'>
interface ReferencesState {
  active: string | null
  setActive: Dispatch<SetStateAction<string | null>>
  canLinkOrder: boolean
  summaries: ReadonlyMap<string, ApprovalPreview>
}

const References = createContext<ReferencesState | null>(null)

/** 每张申请共享门禁和唯一的打开位置；相同对象在正文里可能出现多次。 */
export function ApprovalReferences({ children, queue }: { children: ReactNode; queue?: readonly ApprovalRequest[] }) {
  const [active, setActive] = useState<string | null>(null)
  const { configDelivery, isLoading } = useFeatureGates()
  const canLinkOrder = configDelivery && !isLoading
  // 只复用当前页已展示的摘要；移入编号不会预取其他申请的详情、载荷或处理权限。
  const summaries = useMemo(() => {
    const result = new Map<string, ApprovalPreview>()
    for (const { requestId, safeSummary, status, riskLevel } of queue ?? []) {
      result.set(requestId, { safeSummary, status, riskLevel })
    }
    return result
  }, [queue])
  const state = useMemo(() => ({ active, setActive, canLinkOrder, summaries }), [active, canLinkOrder, summaries])
  return <References.Provider value={state}>{children}</References.Provider>
}

/** 仅接受解析后的目标，原文中的标识只用于速览核对，不参与构造链接。 */
function fullPage(target: ApprovalReferenceTarget, canLinkOrder: boolean) {
  switch (target.kind) {
    case 'server':
      return `/servers?health=${encodeURIComponent(target.server.serverId)}&healthNamespaceId=${String(target.server.namespaceId)}`
    case 'approval':
      return `/approvals/${encodeURIComponent(target.requestId)}`
    case 'change-order':
      return canLinkOrder ? `/changes?order=${String(target.id)}` : null
    default:
      return null
  }
}

function referenceName(target: ApprovalReferenceTarget): string {
  switch (target.kind) {
    case 'server':
      return target.server.displayName ?? target.server.serverId
    case 'approval':
      return target.requestId
    case 'change-order':
      return `#${String(target.id)}`
    default:
      return target.name
  }
}

function ReferenceTitle({ target }: { target: ApprovalReferenceTarget }) {
  const { t } = useTranslation()
  const Icon = {
    server: Server, approval: ClipboardCheck, 'change-order': FileClock, namespace: Boxes,
    zone: Network, region: Network, bc_cluster: Network, lobby_cluster: Network,
  }[target.kind]
  const name = referenceName(target)
  return (
    <span className="flex min-w-0 items-start gap-2">
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0">
        <span className="block text-xs font-medium opacity-75">{t(`delivery.approvals.reference.kind.${target.kind}`)}</span>
        <span className="block text-sm font-semibold">{name}</span>
        {target.kind === 'server' && name !== target.server.serverId && (
          <span className="block font-mono text-xs opacity-80">{target.server.serverId}</span>
        )}
      </span>
    </span>
  )
}

function ReferencePreview({ target, token }: { target: ApprovalReferenceTarget; token?: string }) {
  const { t } = useTranslation()
  const summaries = useContext(References)?.summaries
  const namespace = (id: number, name?: string) => `${name ?? t('delivery.approvals.reference.kind.namespace')} #${String(id)}`
  const redundant = token === referenceName(target)
    || (target.kind === 'server' && token === target.server.serverId)
    || ('id' in target && token === String(target.id))
  let summary: ReactNode
  if (target.kind === 'server') {
    const { server } = target
    const placement = [namespace(server.namespaceId, target.namespaceName), server.bcClusterName, server.regionName, server.zoneName]
    const status = [
      t(`delivery.approvals.reference.${server.source}`),
      server.online === undefined ? null : t(`delivery.approvals.reference.${server.online ? 'online' : 'offline'}`),
      server.draining ? t('delivery.approvals.reference.draining') : null,
    ]
    summary = (
      <>
        <span>{placement.filter(Boolean).join(' / ')}</span>
        <span>{status.filter(Boolean).join(' · ')}</span>
      </>
    )
  } else if (target.kind === 'namespace') {
    summary = `#${String(target.id)}`
  } else if (target.kind === 'approval') {
    const row = summaries?.get(target.requestId)
    summary = row ? (
      <>
        <span className="line-clamp-2">{row.safeSummary}</span>
        <span>
          {t(`delivery.approvals.status.${row.status}`)} · {t('delivery.approvals.riskBadge', {
            risk: t(`delivery.approvals.risk.${row.riskLevel}`),
          })}
        </span>
      </>
    ) : t('delivery.approvals.reference.readOnly')
  } else if (target.kind === 'change-order') {
    summary = target.namespaceId === null ? t('delivery.approvals.reference.readOnly') : namespace(target.namespaceId)
  } else {
    summary = `${target.path ?? namespace(target.namespaceId)} · #${String(target.id)}`
  }
  return (
    <span className="grid min-w-0 gap-1 [overflow-wrap:anywhere]">
      <ReferenceTitle target={target} />
      {summary}
      {token && !redundant && <span className="font-mono text-[11px] opacity-80">{token}</span>}
      <span className="mt-1 border-t border-current/20 pt-1 opacity-80">{t('delivery.approvals.reference.hint')}</span>
    </span>
  )
}

interface ReferenceProps {
  target: ApprovalReferenceTarget | null
  children: ReactNode
  token?: string
  className?: string
  'data-slot'?: string
}

export function ApprovalReference({ target, children, token, className, 'data-slot': slot }: ReferenceProps) {
  const refs = useContext(References)
  const id = useId()
  const [preview, setPreview] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const open = target !== null && refs?.active === id
  const setActive = refs?.setActive
  const close = useCallback(() => {
    setActive?.((current) => current === id ? null : current)
  }, [id, setActive])
  // 展开区收起或解析结果消失时触发器会直接卸载，不能让旧位置一直压制后续速览。
  useEffect(() => open ? close : undefined, [open, close])
  if (target === null || refs === null) return children

  const href = fullPage(target, refs.canLinkOrder)
  const props = {
    'data-slot': slot ?? 'approval-reference',
    'data-reference-kind': target.kind,
    className: cn(
      'max-w-full cursor-pointer rounded-sm text-left text-brand underline decoration-dotted underline-offset-2 [overflow-wrap:anywhere] hover:decoration-solid focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none aria-expanded:bg-accent',
      className,
    ),
    onClick(event: MouseEvent<HTMLElement>) {
      event.stopPropagation()
      if (href !== null && (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0)) return
      event.preventDefault()
      setPreview(false)
      refs.setActive(open ? null : id)
    },
    onKeyDown(event: KeyboardEvent<HTMLElement>) {
      event.stopPropagation()
      // 链接的回车沿用浏览器行为；空格也应能打开原位查询，不能滚走正文。
      if (href !== null && event.key === ' ') {
        event.preventDefault()
        if (!event.repeat) event.currentTarget.click()
      }
    },
  }
  return (
    <Popover.Root
      modal={false}
      open={open}
      onOpenChange={(next) => {
        // 打开只由上面的普通点击决定；组合键保留原生导航，旧窗迟到的关闭也不能关掉新窗。
        if (!next) close()
      }}
    >
      {/* 各引用独立跟踪移入卡片的路径，避免上一张卡的容错区吞掉下一处悬停。 */}
      <TooltipProvider delayDuration={200} skipDelayDuration={0}>
        <Tooltip open={preview && refs.active === null} onOpenChange={setPreview}>
          <TooltipTrigger asChild>
            <Popover.Trigger asChild ref={trigger}>
              {href === null
                ? <button type="button" {...props}>{children}</button>
                : <a type={undefined} href={href} {...props}>{children}</a>}
            </Popover.Trigger>
          </TooltipTrigger>
          <TooltipContent
            data-slot="approval-reference-preview"
            sideOffset={6}
            collisionPadding={12}
            className="z-[60] max-w-[min(20rem,calc(100vw-1.5rem))] py-2.5 motion-reduce:animate-none"
          >
            <ReferencePreview target={target} token={token} />
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>
      {open && (
        <ReferencePanel
          target={target}
          href={href}
          titleId={id}
          restoreFocus={() => {
            trigger.current?.focus({ preventScroll: true })
            setPreview(false)
          }}
        />
      )}
    </Popover.Root>
  )
}

function ReferencePanel({ target, href, titleId, restoreFocus }: {
  target: ApprovalReferenceTarget
  href: string | null
  titleId: string
  restoreFocus: () => void
}) {
  const { t } = useTranslation()
  return (
    <Popover.Portal>
      <Popover.Content
        data-slot="approval-reference-panel"
        aria-labelledby={titleId}
        sideOffset={8}
        collisionPadding={12}
        className="z-[60] max-h-[min(32rem,var(--radix-popover-content-available-height))] w-[min(24rem,calc(100vw-1.5rem))] overflow-y-auto overscroll-contain rounded-xl border border-border bg-popover text-sm text-popover-foreground shadow-pop [overflow-wrap:anywhere]"
        onClick={(event) => { event.stopPropagation() }}
        onKeyDown={(event) => {
          event.stopPropagation()
          if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) event.preventDefault()
        }}
        onCloseAutoFocus={(event) => {
          // 点到其他控件时不抢焦点；显式关闭则归还焦点，避免立即再次弹出速览。
          event.preventDefault()
          if (document.activeElement === document.body) restoreFocus()
        }}
      >
        <div className="flex items-start justify-between gap-3 border-b border-border px-4 py-3">
          <h3 id={titleId} className="min-w-0"><ReferenceTitle target={target} /></h3>
          <Popover.Close asChild>
            <Button type="button" variant="ghost" size="icon-sm" aria-label={t('delivery.approvals.reference.close')}>
              <X aria-hidden />
            </Button>
          </Popover.Close>
        </div>
        <div className="p-4">
          <ReferenceQuery target={target} />
        </div>
        {href !== null && (
          <div className="flex justify-end border-t border-border px-4 py-2">
            <Button variant="link" size="sm" asChild>
              <Link to={href}>{t('delivery.approvals.reference.openPage')}<ArrowUpRight aria-hidden /></Link>
            </Button>
          </div>
        )}
      </Popover.Content>
    </Popover.Portal>
  )
}
