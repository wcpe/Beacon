// 服务器页（/servers）：主从布局。页面主体是服务器资产列表（吸顶筛选 + 分页表），
// 注册待确认收敛为吸顶条上的「待确认 N」入口 → 右侧抽屉里处理，健康详情走右侧抽屉。
// 高频任务「接入新服」的第一步（待确认），确认后到 /zones 分配。
// FR-178：待确认计数与抽屉列表跟随顶栏 env 作用域。
// URL ?keyword= 承接区服树搜索跳转；?health= 承接首页问题服务器行直达健康详情。
import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'

import { fetchIdentities } from '../api/cluster'
import { fetchPagedItemsByEnvScope, useEnvNamespaceScope, useEnvScopePending } from '../features/env/use-env-scope'
import PageTitle from '../shell/page-title'
import AssetsPanel from './servers/assets-panel'
import HealthSheet from './servers/health-sheet'
import PendingSheet from './servers/pending-sheet'

export default function ServersPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  // 区服树 / 告警互跳：?keyword=serverId 预填资产搜索
  const initialKeyword = searchParams.get('keyword') ?? ''
  // 首页「不健康实例」卡下钻：?level=unhealthy 预置健康等级过滤
  const initialLevel = searchParams.get('level') ?? 'all'
  // 健康详情抽屉当前查看的复合键；?health=serverId&healthNamespaceId=n 供首页问题服务器行直达详情。
  const initialHealthServerId = searchParams.get('health')
  const initialHealthNamespaceId = Number(searchParams.get('healthNamespaceId'))
  const initialNamespace = Number.isFinite(initialHealthNamespaceId) && initialHealthNamespaceId > 0 ? initialHealthNamespaceId : null
  const [healthTarget, setHealthTarget] = useState<{ serverId: string; namespaceId: number | null } | null>(
    initialHealthServerId === null || initialHealthServerId === ''
      ? null
      : { serverId: initialHealthServerId, namespaceId: initialNamespace },
  )
  useEffect(() => {
    if (initialHealthServerId !== null && initialHealthServerId !== '') {
      setHealthTarget({ serverId: initialHealthServerId, namespaceId: initialNamespace })
    }
  }, [initialHealthServerId, initialNamespace])
  // 注册待确认抽屉开关
  const [pendingOpen, setPendingOpen] = useState(false)
  const envScope = useEnvNamespaceScope()
  // 观测范围未就绪 → envScope 为 fail-closed 空集合，此间计数是「未知」而非 0，须传 null 由下游隐藏徽标。
  const envPending = useEnvScopePending()

  // 待确认数：按每个命名空间受限请求并汇总，绝不拉全量后过滤。
  const pendingQuery = useQuery({
    queryKey: ['identities', 'pending', envScope],
    queryFn: () =>
      fetchPagedItemsByEnvScope(envScope, (namespaceId) =>
        fetchIdentities({ status: 'pending', namespaceId, pageSize: 100 }),
      ),
    // 观测范围未就绪时不发请求，交回 react-query 原生 pending 态
    enabled: !envPending,
  })
  const pendingCount = useMemo(
    // 未解析或首屏取数中都算「未知」：置 null 让徽标不渲染、KPI 显示「—」，杜绝「假 0」
    () => (pendingQuery.isPending ? null : (pendingQuery.data?.items.length ?? 0)),
    [pendingQuery.isPending, pendingQuery.data],
  )

  return (
    <section className="grid gap-4">
      {/* 页面级 h1（sr-only）：本页无可见大标题，只补语义，不参与布局 */}
      <PageTitle titleKey="nav.servers" />
      <AssetsPanel
        initialKeyword={initialKeyword}
        initialLevel={initialLevel}
        onViewHealth={(serverId, namespaceId) => {
          setHealthTarget({ serverId, namespaceId })
        }}
        onOpenPending={() => {
          setPendingOpen(true)
        }}
        pendingCount={pendingCount}
      />
      <PendingSheet
        open={pendingOpen || searchParams.get('status') === 'pending'}
        onOpenChange={(open) => {
          setPendingOpen(open)
          if (!open && searchParams.get('status') === 'pending') {
            const next = new URLSearchParams(searchParams)
            next.delete('status')
            setSearchParams(next, { replace: true })
          }
        }}
      />
      <HealthSheet
        serverId={healthTarget?.serverId ?? null}
        namespaceId={healthTarget?.namespaceId ?? null}
        onOpenChange={(open) => {
          if (!open) {
            setHealthTarget(null)
            if (searchParams.get('health') !== null) {
              const next = new URLSearchParams(searchParams)
              next.delete('health')
              next.delete('healthNamespaceId')
              setSearchParams(next, { replace: true })
            }
          }
        }}
      />
    </section>
  )
}
