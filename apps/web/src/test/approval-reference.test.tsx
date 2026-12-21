import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@beacon/ui'

import { ApprovalReference, ApprovalReferences } from '../features/approvals/approval-reference'
import type { ApprovalReferenceTarget } from '../features/approvals/reference-model'
import { i18next } from '../i18n'

const { gates, query } = vi.hoisted(() => ({
  gates: vi.fn(),
  query: vi.fn(),
}))
vi.mock('../shell/use-feature-gates', () => ({ useFeatureGates: gates }))
vi.mock('../features/approvals/reference-query', () => ({
  ReferenceQuery({ target }: { target: ApprovalReferenceTarget }) {
    query(target)
    return <button type="button">查询正文</button>
  },
}))

const server: ApprovalReferenceTarget = {
  kind: 'server',
  namespaceName: '正式服',
  server: {
    serverId: 'game-1', namespaceId: 7, rowId: 81, displayName: '游戏一服',
    source: 'snapshot', zoneName: '小区甲', online: false,
  },
}
const approval: ApprovalReferenceTarget = { kind: 'approval', requestId: 'apr_ia_9200' }
const zone: ApprovalReferenceTarget = { kind: 'zone', id: 3, namespaceId: 7, name: '小区甲', path: '集群甲 / 大区乙' }

function RouteProbe() {
  const { pathname, search } = useLocation()
  return <output>{pathname}{search}</output>
}

function view(children: ReactNode, request = 'apr_current') {
  return (
    <MemoryRouter initialEntries={['/approvals/apr_current']}>
      <RouteProbe />
      <ApprovalReferences key={request}>{children}</ApprovalReferences>
    </MemoryRouter>
  )
}

beforeEach(() => {
  gates.mockClear().mockReturnValue({ configDelivery: true, configDeliveryReadOnly: false, isLoading: false })
  query.mockClear()
})

describe('审批关联对象速查', () => {
  it('不确定的目标只保留原文；同一详情共享门禁，悬浮只延迟预览已有字段', async () => {
    render(view(
      <p>
        <ApprovalReference target={null}>server_id=不存在</ApprovalReference>
        <ApprovalReference target={server} token="server_id=81">游戏一服</ApprovalReference>
        <ApprovalReference target={approval}>另一个申请</ApprovalReference>
      </p>,
    ))
    expect(screen.getByText('server_id=不存在').tagName).toBe('P')
    expect(gates).toHaveBeenCalledTimes(1)
    const trigger = screen.getByRole('link', { name: '游戏一服' })
    expect(trigger).toHaveAttribute('data-slot', 'approval-reference')
    expect(trigger).toHaveAttribute('data-reference-kind', 'server')
    expect(trigger).toHaveAttribute('href', '/servers?health=game-1&healthNamespaceId=7')
    expect(trigger).not.toHaveAttribute('title')
    fireEvent.pointerMove(trigger, { pointerType: 'mouse' })
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    const preview = await screen.findByRole('tooltip')
    expect(preview.closest('[data-slot="approval-reference-preview"]')).not.toBeNull()
    for (const text of ['游戏一服', 'game-1', '正式服', '小区甲', '申请时快照', '离线', 'server_id=81', '点击查看详情']) {
      expect(preview).toHaveTextContent(text)
    }
    expect(preview.querySelector('button, a')).toBeNull()
    expect(query).not.toHaveBeenCalled()
  })

  it('指针从预览卡直接移到另一个引用，不需要再次晃动鼠标', async () => {
    const user = userEvent.setup()
    render(view(<>
      <ApprovalReference target={server}>游戏一服</ApprovalReference>
      <ApprovalReference target={approval}>相关申请</ApprovalReference>
    </>))
    await user.hover(screen.getByRole('link', { name: '游戏一服' }))
    const card = (await screen.findByRole('tooltip')).closest('[data-slot="approval-reference-preview"]')
    if (card === null) throw new Error('未渲染预览卡')
    await user.hover(card)
    expect(card).toBeVisible()
    await user.hover(screen.getByRole('link', { name: '相关申请' }))
    await waitFor(() => {
      expect(screen.getByRole('tooltip')).toHaveTextContent('apr_ia_9200')
    })
    expect(query).not.toHaveBeenCalled()
  })

  it('已打开的引用随区块收起时释放位置，其他引用仍可速览，业务编号不重复显示', async () => {
    const user = userEvent.setup()
    const refs = (expanded: boolean) => view(
      <>
        {expanded && <ApprovalReference target={approval}>关联申请</ApprovalReference>}
        <ApprovalReference target={server} token="game-1">游戏一服</ApprovalReference>
      </>,
    )
    const { rerender } = render(refs(true))
    await user.click(screen.getByRole('link', { name: '关联申请' }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    rerender(refs(false))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await user.hover(screen.getByRole('link', { name: '游戏一服' }))
    const preview = await screen.findByRole('tooltip')
    expect(preview.textContent.match(/game-1/g)).toHaveLength(1)
  })

  it('英文速览保留拓扑路径和原标识，重复点击同一引用收起查询', async () => {
    const user = userEvent.setup()
    await i18next.changeLanguage('en')
    const { unmount } = render(view(<ApprovalReference target={zone} token="zone_id=3">小区甲</ApprovalReference>))
    try {
      const trigger = screen.getByRole('button', { name: '小区甲' })
      await user.tab()
      const preview = await screen.findByRole('tooltip')
      expect(preview).toHaveTextContent('Zone')
      expect(preview).toHaveTextContent('集群甲 / 大区乙')
      expect(preview).toHaveTextContent('zone_id=3')
      expect(preview).toHaveTextContent('Click to view details')
      await user.click(trigger)
      expect(screen.getByRole('button', { name: 'Close lookup' })).toBeInTheDocument()
      await user.click(trigger)
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    } finally {
      unmount()
      await i18next.changeLanguage('zh-CN')
    }
  })

  it('普通点击只挂载原位查询，显式选择完整页才离开，触发点和浮窗不会误选行', async () => {
    const user = userEvent.setup()
    const rowClick = vi.fn()
    const { container } = render(view(
      <div onClick={rowClick}>
        <ApprovalReference target={server} data-slot="approval-special" className="font-mono">游戏一服</ApprovalReference>
      </div>,
    ))
    const trigger = screen.getByRole('link')
    expect(trigger).toHaveAttribute('data-slot', 'approval-special')
    expect(trigger).toHaveClass('font-mono')
    await user.click(trigger)
    const panel = screen.getByRole('dialog', { name: /游戏一服/ })
    expect(panel).toHaveAttribute('data-slot', 'approval-reference-panel')
    expect(container).not.toContainElement(panel)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    expect(query).toHaveBeenCalledWith(server)
    await user.click(within(panel).getByRole('button', { name: '查询正文' }))
    expect(screen.getByRole('status')).toHaveTextContent('/approvals/apr_current')
    const link = within(panel).getByRole('link', { name: '打开完整页' })
    expect(link).toHaveAttribute('href', trigger.getAttribute('href'))
    await user.click(link)
    expect(screen.getByRole('status')).toHaveTextContent('/servers?health=game-1&healthNamespaceId=7')
    expect(rowClick).not.toHaveBeenCalled()
  })

  it('有深链时，组合键和中键保留浏览器默认行为，不弹查询', () => {
    render(view(<ApprovalReference target={approval} token="另有备注">关联申请</ApprovalReference>))
    const trigger = screen.getByRole('link')
    expect(trigger).toHaveAttribute('href', '/approvals/apr_ia_9200')
    // 防止 jsdom 对未实现的跨页导航报错，仍检查事件未被取消。
    trigger.setAttribute('target', '_blank')
    expect(fireEvent.click(trigger, { ctrlKey: true })).toBe(true)
    expect(fireEvent.click(trigger, { metaKey: true })).toBe(true)
    expect(fireEvent(trigger, new MouseEvent('auxclick', { button: 1, bubbles: true, cancelable: true }))).toBe(true)
    expect(query).not.toHaveBeenCalled()
  })

  it('键盘聚焦速览，空格和回车均能原位查询，Esc 和关闭按钮只退一层并归还焦点', async () => {
    const user = userEvent.setup()
    const onKey = vi.fn()
    render(view(
      <Sheet defaultOpen modal={false}>
        <SheetContent showOverlay={false} showCloseButton={false}>
          <SheetTitle>表格详情</SheetTitle>
          <SheetDescription>待审批单</SheetDescription>
          <button type="button">上一项</button>
          <div onKeyDown={onKey}>
            <ApprovalReference target={approval}>关联申请</ApprovalReference>
          </div>
        </SheetContent>
      </Sheet>,
    ))
    const trigger = screen.getByRole('link', { name: '关联申请' })
    await user.tab()
    expect(trigger).toHaveFocus()
    expect(await screen.findByRole('tooltip')).toHaveTextContent('apr_ia_9200')
    expect(query).not.toHaveBeenCalled()
    await user.keyboard(' ')
    expect(screen.getByRole('button', { name: '关闭查询' })).toHaveFocus()
    await user.keyboard('{ArrowDown}j{Control>}{Enter}{/Control}')
    expect(screen.getByRole('dialog', { name: /apr_ia_9200/ })).toBeInTheDocument()
    expect(onKey).not.toHaveBeenCalled()
    await user.keyboard('{Escape}')
    await waitFor(() => { expect(trigger).toHaveFocus() })
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('dialog', { name: /apr_ia_9200/ })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '关闭查询' }))
    await waitFor(() => { expect(trigger).toHaveFocus() })
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('拓扑和命名空间用按钮；触屏打开、切换、点外部关闭和换单卸载均不残留', async () => {
    const user = userEvent.setup()
    const refs = (
      <>
        <ApprovalReference target={zone}>小区甲</ApprovalReference>
        <ApprovalReference target={{ kind: 'namespace', id: 7, name: '正式服' }}>正式服</ApprovalReference>
        <button type="button">其它操作</button>
      </>
    )
    const { rerender } = render(view(refs))
    const trigger = screen.getByRole('button', { name: '小区甲' })
    await user.pointer({ target: trigger, keys: '[TouchA]' })
    expect(screen.getByRole('dialog', { name: /小区甲/ })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '正式服' }))
    expect(screen.getByRole('dialog')).toHaveAccessibleName(/正式服/)
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    const outside = screen.getByRole('button', { name: '其它操作' })
    await user.click(outside)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(outside).toHaveFocus()
    await user.click(trigger)
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    rerender(view(refs, 'apr_next'))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it.each([
    { configDelivery: true, configDeliveryReadOnly: false, isLoading: false, canLink: true },
    { configDelivery: false, configDeliveryReadOnly: true, isLoading: false, canLink: false },
    { configDelivery: false, configDeliveryReadOnly: false, isLoading: false, canLink: false },
    { configDelivery: false, configDeliveryReadOnly: false, isLoading: true, canLink: false },
  ])('变更单完整页受功能门禁约束：$configDelivery / $configDeliveryReadOnly / $isLoading', async (state) => {
    const user = userEvent.setup()
    gates.mockReturnValue(state)
    const order: ApprovalReferenceTarget = { kind: 'change-order', id: 7701, namespaceId: 7 }
    render(view(<ApprovalReference target={order}>变更单 7701</ApprovalReference>))
    const trigger = screen.getByRole(state.canLink ? 'link' : 'button', { name: '变更单 7701' })
    if (state.canLink) expect(trigger).toHaveAttribute('href', '/changes?order=7701')
    await user.click(trigger)
    expect(query).toHaveBeenCalledWith(order)
    if (state.canLink) {
      expect(within(screen.getByRole('dialog')).getByRole('link')).toHaveAttribute('href', '/changes?order=7701')
    } else {
      expect(screen.queryByRole('link')).not.toBeInTheDocument()
    }
  })
})
