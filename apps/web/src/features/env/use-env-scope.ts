// env / 观测范围作用域解析（FR-178 / FR-213）：把页眉观测范围选择器选中的范围解析为其映射的 namespace 集合，
// 供各运维主路径页按范围收窄取数。范围是纯展示 / 过滤维度：只影响前端视图，不改权威数据。
//
// 语义：
// - null →「全部环境」，允许不带 namespace 参数请求；
// - 返回数组 → 仅可请求数组内的 namespace；空数组表示作用域无效或空映射，必须停止请求。
//
// ⚠️ 修复：作用域真源为页眉 observation-scope 选择器（FR-213 起页眉已切到它）。
// 此前误读 state/env-filter（该 store 自 FR-213 起再无写入方、恒为「全部」），
// 导致所有观测 / 集群页的 env 收窄静默失效；现统一以页眉实际选择为准。
import type { EnvItem, NamespaceItem } from '@beacon/contracts'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { fetchEnvList, fetchNamespaceList } from '../../api/system'
import { fetchAllPagedItems } from '../../api/http'
import {
  ALL_OBSERVATION_ENV,
  completeMapping,
  deriveObservationScope,
  type DerivedObservationScope,
  useObservationScopeSelection,
} from './observation-scope'

/** 观测范围需要完整映射（含未在选项页的当前目标）。无参目录兼容全量，按环境选择时仅回查该环境。 */
export function useEnvOptionsQuery() {
  const { t } = useTranslation()
  const selection = useObservationScopeSelection()
  const id = selection.kind === 'env' ? selection.envId : undefined
  return useQuery({
    queryKey: ['envs', 'options', id],
    queryFn: async () => {
      const first = await fetchEnvList({ id })
      // 兼容无参仍有默认页长的控制面。只在确实被截断时补页，复用首页并在范围解析前核对完整性。
      if (id !== undefined || first.items.length === first.total) return first
      if (!first.items.length) throw new Error(t('system.resources.incomplete'))
      const items = await fetchAllPagedItems(first.items.length, (page, pageSize) =>
        page === 1 ? Promise.resolve(first) : fetchEnvList({ page, pageSize }),
      )
      if (items.length !== first.total || new Set(items.map((env) => env.id)).size !== first.total) {
        throw new Error(t('system.resources.incomplete'))
      }
      return { items, total: first.total }
    },
  })
}

/**
 * 全量可用 namespace 候选。
 *
 * namespace 是独立于 env 的隔离边界，未分配到环境的 namespace 也必须可以被页眉选中。
 * 请求 active 目录，避免历史生命周期项占用页眉候选，同时避免候选因环境映射缺失而消失。
 */
export function useNamespaceOptionsQuery() {
  return useQuery({
    queryKey: ['namespaces', 'options'],
    queryFn: async () => {
      const first = await fetchNamespaceList({ lifecycleStatus: 'active' })
      // 兼容把 lifecycleStatus 视为分页查询的实现，避免大目录只显示首页候选。
      const all = first.items.length === first.total || first.items.length === 0
        ? first.items
        : await fetchAllPagedItems(first.items.length, (page, pageSize) =>
            page === 1 ? Promise.resolve(first) : fetchNamespaceList({ lifecycleStatus: 'active', page, pageSize }),
          )
      const items = all.filter((item) => (item.lifecycle ?? 'active') === 'active' && item.effectiveActive !== false)
      return { items, total: items.length }
    },
  })
}

/** 全量可用 namespace 选项（页眉过滤器与作用域解析共用同一 query key）。 */
export function useNamespaceOptions(): NamespaceItem[] {
  const query = useNamespaceOptionsQuery()
  return query.isError ? [] : query.data?.items ?? []
}

/** 全量 env 选项（顶栏过滤器与作用域解析共用同一 query key，避免重复请求）。 */
export function useEnvOptions(): EnvItem[] {
  const query = useEnvOptionsQuery()
  return query.isError ? [] : query.data?.items ?? []
}

/**
 * 观测范围是否仍在解析（已选具体环境或命名空间，映射仍未就绪）。
 *
 * 此间 `useEnvNamespaceScope()` 会返回空集合（fail-closed）——页面**应显示骨架而非空态**，
 * 否则会把「范围还在解析」误报成「无数据」。全部环境无需 env 选项即可解析，故不算 pending。
 */
export function useEnvScopePending(): boolean {
  const selection = useObservationScopeSelection()
  const envQuery = useEnvOptionsQuery()
  const namespaceQuery = useNamespaceOptionsQuery()
  const envPending = selection.kind === 'env' && envQuery.isLoading
  const namespacePending = selection.kind === 'all' && !!selection.namespaceId && namespaceQuery.isLoading
  return envPending || namespacePending
}

/** 将选中的 env id 解析为 namespace id 作用域；失效选项和空映射均停止查询。 */
export function resolveEnvNamespaceScope(
  envId: number,
  envs: readonly Pick<EnvItem, 'id' | 'namespaces'>[],
): number[] | null {
  if (envId === ALL_OBSERVATION_ENV) {
    return null
  }
  const env = envs.find((item) => item.id === envId)
  return env && completeMapping(env) ? env.namespaces.map((namespace) => namespace.id) : []
}

/** 把页眉观测范围映射为受限 namespace id 集合（null=全部；[]=无效 / 空映射，必须停止请求）。 */
export function resolveObservationScopeNamespaceIds(
  scope: DerivedObservationScope,
  envs: readonly Pick<EnvItem, 'id' | 'namespaces'>[],
): number[] | null {
  if (scope.kind === 'invalid') {
    return []
  }
  // 页眉可进一步选具体 namespace（env 级或「全部环境」级）→ 收窄到该单 namespace。
  if (scope.namespaceId > 0) {
    return [scope.namespaceId]
  }
  if (scope.kind === 'all') {
    return null
  }
  return resolveEnvNamespaceScope(scope.envId, envs)
}

/** 当前页眉观测范围对应的 namespace id 集合（数据收窄真源）。 */
export function useEnvNamespaceScope(): number[] | null {
  const envs = useEnvOptions()
  const namespaces = useNamespaceOptions()
  const scope = deriveObservationScope(useObservationScopeSelection(), envs, namespaces.map((namespace) => namespace.id))
  return resolveObservationScopeNamespaceIds(scope, envs)
}

/** 将选中的 env id 解析为 namespace 名称作用域；失效选项和空映射均停止查询。 */
export function resolveEnvNamespaceCodes(
  envId: number,
  envs: readonly Pick<EnvItem, 'id' | 'namespaces'>[],
): string[] | null {
  if (envId === ALL_OBSERVATION_ENV) {
    return null
  }
  const env = envs.find((item) => item.id === envId)
  return env && completeMapping(env) ? env.namespaces.map((namespace) => namespace.code ?? namespace.name) : []
}

/** 当前页眉观测范围映射的 namespace 名称集合。 */
export function useEnvNamespaceCodes(): string[] | null {
  const envs = useEnvOptions()
  const namespaces = useNamespaceOptions()
  const scope = deriveObservationScope(useObservationScopeSelection(), envs, namespaces.map((namespace) => namespace.id))
  const ids = resolveObservationScopeNamespaceIds(scope, envs)
  if (ids === null) {
    return null
  }
  const nameById = new Map([
    ...envs.flatMap((env) => env.namespaces).map((namespace) => [namespace.id, namespace.code ?? namespace.name] as const),
    ...namespaces.map((namespace) => [namespace.id, namespace.code ?? namespace.name] as const),
  ])
  return ids.map((id) => nameById.get(id)).filter((name): name is string => name !== undefined)
}

/** 页眉观测范围对应的 scope 查询参数（envId/namespaceId），供 scope 感知端点带参（FR-213）。 */
export interface ObservationScopeQuery {
  envId?: number
  namespaceId?: number
}

/** 取当前页眉观测范围的 scope 查询参数；「全部环境」返回空对象（server 端即全量）。 */
export function useObservationScopeQuery(): ObservationScopeQuery {
  const envs = useEnvOptions()
  const namespaces = useNamespaceOptions()
  const scope = deriveObservationScope(useObservationScopeSelection(), envs, namespaces.map((namespace) => namespace.id))
  if (scope.kind === 'invalid') {
    // 无效范围：显式传一个必然越界的 namespaceId，令 scope 端点 fail-closed（不回退全量）。
    return { namespaceId: -1 }
  }
  if (scope.kind === 'all') {
    return scope.namespaceId > 0 ? { namespaceId: scope.namespaceId } : {}
  }
  return scope.namespaceId > 0 ? { envId: scope.envId, namespaceId: scope.namespaceId } : { envId: scope.envId }
}

/** 带分页元数据的受限请求结果。多 namespace 不提供跨 namespace 游标。 */
export interface EnvScopePage<T> {
  items: T[]
  total: number | null
  nextCursor?: string | null
}

interface EnvScopePageRequest {
  page?: number
  pageSize?: number
}

interface EnvScopePageOptions<T> extends EnvScopePageRequest {
  compare?: (left: T, right: T) => number
}

/** 按作用域聚合分页响应，保留全部环境/单 namespace 的游标；多 namespace 拉足前缀后归并裁剪。 */
export async function fetchPagedItemsByEnvScope<T, TNamespace extends string | number>(
  scope: readonly TNamespace[] | null,
  fetchPage: (namespace: TNamespace | undefined, pageRequest?: EnvScopePageRequest) => Promise<EnvScopePage<T>>,
  options: EnvScopePageOptions<T> = {},
): Promise<EnvScopePage<T>> {
  const page = options.page ?? 1
  const pageSize = options.pageSize
  const pageRequest = pageSize === undefined ? undefined : { page, pageSize }
  if (scope === null) {
    return pageRequest === undefined ? fetchPage(undefined) : fetchPage(undefined, pageRequest)
  }
  if (scope.length === 0) {
    return { items: [], total: 0, nextCursor: null }
  }
  if (scope.length === 1) {
    return pageRequest === undefined ? fetchPage(scope[0]) : fetchPage(scope[0], pageRequest)
  }
  const mergedRequest = pageSize === undefined ? undefined : { page: 1, pageSize: page * pageSize }
  const pages = await Promise.all(
    scope.map((namespace) =>
      mergedRequest === undefined ? fetchPage(namespace) : fetchPage(namespace, mergedRequest),
    ),
  )
  const items = pages.flatMap((current) => current.items)
  if (options.compare) {
    items.sort(options.compare)
  }
  return {
    items: pageSize === undefined ? items : items.slice((page - 1) * pageSize, page * pageSize),
    total: pages.every((current) => current.total !== null)
      ? pages.reduce((total, current) => total + (current.total ?? 0), 0)
      : null,
    nextCursor: null,
  }
}

/** 将页内 namespace 选择与 env 作用域合成受限请求范围。 */
export function resolveRequestNamespaceScope(
  selected: number | null | undefined,
  envScope: number[] | null,
): number[] | null {
  if (selected === null || selected === undefined || selected <= 0) {
    return envScope
  }
  if (envScope === null) {
    return [selected]
  }
  return envScope.includes(selected) ? [selected] : []
}

/**
 * 将页内 namespace 选择合成为单值 API 参数：
 * - undefined 仅表示全部环境；
 * - null 表示需要停止该单值请求（多 namespace、空映射或无效选择）；
 * - 数字表示可安全传给单值 API。
 */
export function resolveApiNamespaceId(
  selected: number | null | undefined,
  envScope: number[] | null,
): number | null | undefined {
  const scope = resolveRequestNamespaceScope(selected, envScope)
  if (scope === null) {
    return undefined
  }
  return scope.length === 1 ? scope[0] : null
}
