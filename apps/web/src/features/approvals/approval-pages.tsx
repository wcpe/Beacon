import { useState, type ReactNode } from 'react'

import Pager from '../observability/pager'

const PAGE_SIZE = 20

/** 只对可见页创建引用组件。刷新缩短列表时同步收敛页号，不先渲染一帧空白。 */
export default function ApprovalPages<T>({ items, children }: { items: T[]; children: (visible: T[]) => ReactNode }) {
  const [selected, setSelected] = useState(1)
  if (items.length <= PAGE_SIZE) return children(items)
  const page = Math.min(selected, Math.ceil(items.length / PAGE_SIZE))
  const start = (page - 1) * PAGE_SIZE
  return (
    <>
      <div data-slot="approval-detail-pager" className="mb-1 min-w-0 [&>div]:flex-wrap [&>div]:gap-1 [&>div]:text-xs [&_button]:h-6 [&_button]:px-1.5 [&_button]:text-xs">
        <Pager page={page} pageCount={Math.ceil(items.length / PAGE_SIZE)} total={items.length} onPageChange={setSelected} />
      </div>
      {children(items.slice(start, start + PAGE_SIZE))}
    </>
  )
}
