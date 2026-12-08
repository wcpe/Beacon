// 功能门禁（FR-284）：把控制面的「配置下发能力」开关读到前端，供侧栏 / 路由 / 命令面板收敛。
//
// 为什么用运行时读取而不是构建期裁剪：同一份二进制要同时服务「只用 Beacon」和
// 「Beacon + JianManager」两类部署。构建期裁剪意味着两套产物，而两套产物一旦
// 版本不同步，就会出现更难排查的问题。
//
// 数据来源是 /admin/v1/system/status 的 configDeliveryEnabled 字段（启动项快照、运行期不变）。
// 该端点本就被页眉以低频轮询命中，故这里**复用同一个查询**（同 queryKey、同 options，
// 见 use-control-plane-resources），不额外产生请求，也不会因两套 options 争夺同一 query
// 的 staleTime / refetchInterval 而产生难懂的时序差异。
import type { NavGroup, NavPage } from '../routes'

import { useControlPlaneResources } from './use-control-plane-resources'

export interface FeatureGates {
  /**
   * 配置下发能力是否开启（配置中心 / 文件资产 / 交付变更单 / 覆盖集）。
   *
   * 默认 **false**（fail-closed）：查询尚未返回、或控制面是未带该字段的旧版本时，
   * 一律按关闭处理。宁可短暂少显示一个菜单项，也不要在真关掉的实例上露出
   * 点进去就 404 的入口——后者会让运维以为功能坏了。
   */
  configDelivery: boolean
  /**
   * 关闭态是否保留只读历史查询（FR-285，spec §9.3）。
   *
   * 只在 `configDelivery=false` 时可能为 true：此时 GET 端点可用（看历史版本、变更单、
   * 资产索引），所有写操作回 404。界面据此把配置域渲染成**只读历史视图**
   * （入口仍在、按钮全禁），而不是把整组菜单藏起来——审计追溯正是要看这些。
   */
  configDeliveryReadOnly: boolean
}

/** 由 system-status 响应推导门禁状态；未返回该字段按关闭处理。 */
export function featureGatesFromStatus(
  status: { configDeliveryEnabled?: boolean; configDeliveryReadOnly?: boolean } | null | undefined,
): FeatureGates {
  const configDelivery = status?.configDeliveryEnabled === true
  return {
    configDelivery,
    // 能力开启时只读网关恒无意义（全部端点本来就在），故强制 false：
    // 不让「既 enabled 又 readOnly」这种自相矛盾的状态流入下游判定。
    configDeliveryReadOnly: !configDelivery && status?.configDeliveryReadOnly === true,
  }
}

/**
 * 读取当前部署的功能门禁。
 *
 * `isLoading` 为 true 时门禁取默认值（关闭），调用方据此**不要**把「加载中」渲染成
 * 「按钮消失了」——菜单会在首帧后补上，而配置能力默认就是关的，故不会闪。
 */
export function useFeatureGates(): FeatureGates & { isLoading: boolean } {
  const { data, isFetching } = useControlPlaneResources()
  // 首帧（还没有任何成功响应）视为加载中。isFetching 在后续轮询期间也为 true，
  // 故必须结合 data 判断，否则每次轮询都会让菜单闪一下。
  return { ...featureGatesFromStatus(data), isLoading: data === null && isFetching }
}

/**
 * 按门禁过滤单页。
 *
 * 三种形态（FR-284 + FR-285，见 spec §5.1 / §9.3）：
 *   1. 能力开启                     → 全部页面可见（配置域用完整入口，只读历史页反而多余）
 *   2. 关闭 + 只读网关开启          → 只显示只读历史页（`readOnlyHistory`），配置域写页面不渲染
 *   3. 关闭 + 只读网关关闭（及加载中）→ 配置域页面全部不可见
 *
 * 形态 2 为什么**不**复用 `/configs` 等页面：那些页面每个都带十几处写按钮
 * （新建 / 编辑 / 删除 / 回退 / 发布），关闭态下点任何一个都是 404。让它们「看着能用但一点就废」
 * 比不给入口更糟，故只读历史走一个单独的、结构上只读的页面。
 */
export function isNavPageVisible(page: NavPage, gates: FeatureGates): boolean {
  if (gates.configDelivery) {
    // 完整能力：只读历史页不出现（/configs 等已覆盖同一信息且更好用）
    return page.readOnlyHistory !== true
  }
  if (page.readOnlyHistory === true) {
    return gates.configDeliveryReadOnly
  }
  return page.configDelivery !== true
}

/**
 * 按门禁过滤导航分组，返回**不含空组**的结果。
 *
 * 去掉空组是必要的：交付域在关闭态下只剩「审批」一页（审批不属配置域），
 * 若将来出现「整组都属于配置域」的情形，不过滤就会留下一个只有标题、
 * 没有任何菜单项的空分组。
 */
export function visibleNavGroups(groups: readonly NavGroup[], gates: FeatureGates): NavGroup[] {
  return groups
    .map((group) => ({ ...group, pages: group.pages.filter((page) => isNavPageVisible(page, gates)) }))
    .filter((group) => group.pages.length > 0)
}

/**
 * 按门禁过滤页面平铺列表（路由注册用）。
 *
 * 关闭时这些页面的路由**不注册**——直接访问其 URL 会命中兜底的重定向 / 404，
 * 与「菜单隐藏但 URL 仍能进」的半开状态不同（spec §13）。
 */
export function visiblePages(pages: readonly NavPage[], gates: FeatureGates): NavPage[] {
  return pages.filter((page) => isNavPageVisible(page, gates))
}
