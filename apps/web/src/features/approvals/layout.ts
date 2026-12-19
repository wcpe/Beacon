// 审批详情共用的列网格。
//
// 意图参数表与证据对照表同处一个面板：各自写死 6rem / 7rem 时，两块的标签列边
// 对不齐，扫读要来回重新找列。这里收成一处 token，两个组件共用同一条标签列宽。
// 类名保持完整字面量（Tailwind 只认源码中出现过的完整类名）。

/** 两列布局：标签 + 值（意图参数、证据行共用）。 */
export const APPROVAL_LABEL_GRID = 'grid grid-cols-[minmax(5.5rem,7rem)_1fr] gap-2'

/** 三列布局：项目 / 申请时 / 现在（差异对照表头与行共用）。 */
export const APPROVAL_DIFF_GRID = 'grid grid-cols-[minmax(5.5rem,7rem)_1fr_1fr] gap-2'
