// 折叠原语（@beacon/ui Collapsible）行为守护：
// 无障碍状态（aria-expanded / aria-controls）、开合内容卸载、计数与说明槽位、
// 以及 SectionLabel 的 heading 语义。这些是此前五处手写折叠共同缺 / 不一致的部分，
// 必须在原语层一次性钉住，页面不用再各自断言。
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'

import { Collapsible, CollapsibleContent, CollapsibleTrigger, SectionLabel } from '@beacon/ui'

afterEach(cleanup)

describe('@beacon/ui Collapsible 折叠原语', () => {
  it('默认收起：aria-expanded=false，内容不在 DOM（收起不占无障碍树）', () => {
    render(
      <Collapsible>
        <CollapsibleTrigger>明细</CollapsibleTrigger>
        <CollapsibleContent>
          <span>隐藏的内容</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    const trigger = screen.getByRole('button', { name: /明细/ })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('隐藏的内容')).not.toBeInTheDocument()
  })

  it('点击展开：aria-expanded=true、内容出现，触发器与内容同步 data-state=open', async () => {
    const user = userEvent.setup()
    render(
      <Collapsible>
        <CollapsibleTrigger>明细</CollapsibleTrigger>
        <CollapsibleContent>
          <span>隐藏的内容</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    await user.click(screen.getByRole('button', { name: /明细/ }))
    expect(screen.getByRole('button', { name: /明细/ })).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('隐藏的内容')).toBeInTheDocument()
    // 内容容器带 data-state=open，供 CSS（高度动画 / 箭头旋转）驱动
    const content = document.querySelector('[data-slot="collapsible-content"]')
    expect(content).toHaveAttribute('data-state', 'open')
  })

  it('再点一次收起：内容重新卸载（不是残留可见）', async () => {
    const user = userEvent.setup()
    render(
      <Collapsible defaultOpen>
        <CollapsibleTrigger>明细</CollapsibleTrigger>
        <CollapsibleContent>
          <span>隐藏的内容</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    expect(screen.getByText('隐藏的内容')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /明细/ }))
    expect(screen.queryByText('隐藏的内容')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /明细/ })).toHaveAttribute('aria-expanded', 'false')
  })

  it('count 与 hint 槽位渲染在触发器内，不再由调用方拼 span', () => {
    render(
      <Collapsible>
        <CollapsibleTrigger count="(3)" hint="· 可批量清理">
          已过期申请
        </CollapsibleTrigger>
        <CollapsibleContent>
          <span>行</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    const trigger = screen.getByRole('button', { name: /已过期申请/ })
    expect(trigger.textContent).toContain('(3)')
    expect(trigger.textContent).toContain('· 可批量清理')
  })

  it('block 让触发器占满整行（整行可点为一行标题），默认不满宽', () => {
    render(
      <Collapsible>
        <CollapsibleTrigger>默认</CollapsibleTrigger>
        <CollapsibleContent>
          <span>a</span>
        </CollapsibleContent>
      </Collapsible>,
    )
    const plain = document.querySelector('[data-slot="collapsible-trigger"]')
    expect(plain).not.toHaveClass('w-full')

    cleanup()
    render(
      <Collapsible>
        <CollapsibleTrigger block>占满</CollapsibleTrigger>
        <CollapsibleContent>
          <span>b</span>
        </CollapsibleContent>
      </Collapsible>,
    )
    expect(document.querySelector('[data-slot="collapsible-trigger"]')).toHaveClass('w-full')
  })

  it('heading 把标题文字包成 heading 语义（读屏可按标题导航定位区段）', () => {
    render(
      <Collapsible>
        <CollapsibleTrigger heading count="(2)">
          时间线
        </CollapsibleTrigger>
        <CollapsibleContent>
          <span>条目</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    expect(screen.getByRole('heading', { level: 3, name: '时间线' })).toBeInTheDocument()
  })

  it('aria-label 覆盖后，读屏按 aria-label 命名触发器（标题文案不够独定的场景）', () => {
    render(
      <Collapsible>
        <CollapsibleTrigger aria-label="时间线">时间线（2）</CollapsibleTrigger>
        <CollapsibleContent>
          <span>条目</span>
        </CollapsibleContent>
      </Collapsible>,
    )

    expect(screen.getByRole('button', { name: '时间线' })).toBeInTheDocument()
  })

  it('SectionLabel 渲染为 h3 并带统一小标题样式（不可折叠的区段标题）', () => {
    render(<SectionLabel>风险与影响</SectionLabel>)

    const heading = screen.getByRole('heading', { level: 3, name: '风险与影响' })
    expect(heading).toHaveAttribute('data-slot', 'section-label')
    expect(heading).toHaveClass('text-xs', 'font-semibold', 'uppercase', 'tracking-wide', 'text-ink-3')
  })
})
