// motion 弹簧动画预设：审批页 / 通知中心共用的 Apple 式流体交互参数集。
// 设计依据（apple-design skill，译自 WWDC Designing Fluid Interfaces）：
//   - 阻尼比 1.0（临界阻尼，无超调）是默认 UI 弹簧——click 驱动的桌面交互不带惯性，
//     overshoot 会让「只是点开看看」的界面元素显得浮夸；
//   - response 0.3~0.45s 对应 motion 的 duration 弹簧参数（注意：弹簧没有固定时长，
//     这里的 duration 是「到达目标的速度感」，落定时长由参数涌现，不是关键帧时长）；
//   - reduced-motion 降级：位移/缩放全部替换为短促纯透明度交叉淡入（§14）。
import type { Transition, Variants } from 'motion/react'

/** 临界阻尼弹簧：无超调，快速收敛。模态滑入 / 高度展开的主弹簧。 */
export const springSnappy: Transition = {
  type: 'spring',
  bounce: 0,
  duration: 0.4,
}

/** sheet 大位移弹簧：稍缓一档，大屏面位移不抢戏。 */
export const springSheet: Transition = {
  type: 'spring',
  bounce: 0,
  duration: 0.45,
}

/** 小元素弹簧：箭头旋转、批量条滑入等小幅度运动，再快半拍。 */
export const springGentle: Transition = {
  type: 'spring',
  bounce: 0,
  duration: 0.3,
}

/** reduced-motion 降级过渡：150ms 纯透明度，无任何位移/缩放。 */
export const reducedFade: Transition = {
  duration: 0.15,
  ease: 'easeOut',
}

/**
 * sheet 进出场 variants（详情模态用）：进出场同路径——从底部偏下位置弹簧滑入居中，
 * 关闭时反向滑回底部（§7 空间一致性）。reduced 变体退化为纯淡入淡出。
 */
export const sheetVariants: Variants = {
  initial: { y: '18%', opacity: 0 },
  animate: { y: '0%', opacity: 1 },
  exit: { y: '18%', opacity: 0 },
}

export const sheetVariantsReduced: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
}

/** 遮罩淡入淡出（进出场 always 都是纯透明度，reduced 下只是更快）。 */
export const scrimVariants: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
}

/**
 * 高度展开 variants（过期分区 / 通知行内展开用）：height auto 弹簧展开 + 内容渐显。
 * 收起反向。reduced 变体不做高度动画（高度跳变会闪），只做瞬间挂载下的短淡入。
 */
export const heightExpandVariants: Variants = {
  initial: { height: 0, opacity: 0, overflow: 'hidden' },
  animate: { height: 'auto', opacity: 1, overflow: 'hidden' },
  exit: { height: 0, opacity: 0, overflow: 'hidden' },
}

export const heightExpandVariantsReduced: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
}

/** 批量操作条滑入：从上方小幅下沉进入（吸顶条从顶栏方向来符合空间直觉）。 */
export const batchBarVariants: Variants = {
  initial: { y: -8, opacity: 0 },
  animate: { y: 0, opacity: 1 },
  exit: { y: -8, opacity: 0 },
}

export const batchBarVariantsReduced: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
}

/** 行退场：审批动作成功后行从列表移除——透明度 + 高度收缩，强化「已处理掉」的因果反馈。 */
export const rowExitVariants: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0, height: 0, overflow: 'hidden' },
}

export const rowExitVariantsReduced: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1 },
  exit: { opacity: 0 },
}
