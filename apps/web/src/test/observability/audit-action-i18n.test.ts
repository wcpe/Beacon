// 审计动作 i18n 覆盖守护：以审计页运行时生成清单为候选集合，
// 断言每个可筛选动作在 zh 与 en 两份 locale 里都有非空映射——
// 防审计页动作列 / 详情面板 / 命令面板 / KPI「最高频动作」露出裸 i18n key 或英文枚举。
//
// 候选集合直接来自应用生成物，并由审计筛选器运行时逐项渲染测试覆盖，避免测试读取仓库源码。
import i18next, { type TFunction } from 'i18next'
import { beforeAll, describe, expect, it } from 'vitest'

import { observability } from '../../i18n/observability'
import { observability as enObservability } from '../../i18n/en/observability'
import { AUDIT_ACTIONS } from '../../pages/audits/audit-actions.generated'

/** 审计 action i18n key 前缀（与 features/observability/audit-action-label.ts 保持一致） */
const ACTION_KEY_PREFIX = 'observability.audits.action'

const zhActionMap: Record<string, string> = observability.audits.action
const enActionMap: Record<string, string> = enObservability.audits.action

// 独立 i18next 实例：不受全局 i18n 初始化顺序与当前语言影响，可同时取 zh / en 译文
let tZh: TFunction
let tEn: TFunction

beforeAll(async () => {
  const instance = i18next.createInstance()
  await instance.init({
    lng: 'zh-CN',
    fallbackLng: 'zh-CN',
    interpolation: { escapeValue: false },
    resources: {
      'zh-CN': { translation: { observability } },
      en: { translation: { observability: enObservability } },
    },
  })
  tZh = instance.getFixedT('zh-CN')
  tEn = instance.getFixedT('en')
})

describe('审计动作运行时清单', () => {
  it('生成动作清单有足够覆盖且没有重复值', () => {
    expect(AUDIT_ACTIONS.length).toBeGreaterThan(50)
    expect(new Set(AUDIT_ACTIONS).size).toBe(AUDIT_ACTIONS.length)
  })

  it('同一前缀的动作在筛选清单中连续排列', () => {
    const prefixes = AUDIT_ACTIONS.map((action) => action.split('.')[0])
    const groups = prefixes.filter((prefix, index) => prefix !== prefixes[index - 1])
    expect(groups.length).toBeGreaterThan(10)
    expect(groups).toEqual([...new Set(prefixes)])
  })
})

describe('审计动作 zh 映射覆盖筛选清单', () => {
  it('每个可筛选动作都有非空中文映射（缺一条即列出全部差集）', () => {
    const missing = AUDIT_ACTIONS.filter((action) => !zhActionMap[action])
    expect(
      missing,
      `以下审计动作缺 observability.audits.action 中文映射——审计页动作列 / KPI 最高频动作会显裸 key：\n${missing.join('\n')}`,
    ).toEqual([])
  })
})

describe('审计动作 en 映射覆盖筛选清单', () => {
  it('每个可筛选动作都有非空英文映射（缺失会回退中文，造成中英混排）', () => {
    const missing = AUDIT_ACTIONS.filter((action) => !enActionMap[action])
    expect(
      missing,
      `以下审计动作缺 en observability.audits.action 映射（回退 zh-CN 造成中英混排）：\n${missing.join('\n')}`,
    ).toEqual([])
  })

  it('zh / en 动作键集合完全一致（不出现只补一侧的漂移）', () => {
    const zhOnly = Object.keys(zhActionMap).filter((key) => !enActionMap[key])
    const enOnly = Object.keys(enActionMap).filter((key) => !zhActionMap[key])
    expect({ zhOnly, enOnly }).toEqual({ zhOnly: [], enOnly: [] })
  })
})

describe('含点号 action 键在 i18next 下解析正确', () => {
  // 点号 key 极易被拆成对象路径（如 instance 下的 register）：必须用真实 t() 取一次值验证，
  // 只读对象只能证明数据在，不能证明运行时取得到。
  const dottedActions = AUDIT_ACTIONS.filter((action) => action.includes('.'))

  it('筛选清单中存在含点号动作（否则本组用例空转）', () => {
    expect(dottedActions.length).toBeGreaterThan(50)
  })

  it.each(dottedActions)('action「%s」经 i18n.t() 取到非空译文且不含裸 key', (action) => {
    for (const [locale, t] of [
      ['zh-CN', () => tZh],
      ['en', () => tEn],
    ] as const) {
      const label = t()(`${ACTION_KEY_PREFIX}.${action}`)
      expect(label, `${locale} 未解析出「${action}」译文`).toBeTruthy()
      expect(label, `${locale} 的「${action}」回显了裸 i18n key`).not.toContain(ACTION_KEY_PREFIX)
      expect(label, `${locale} 的「${action}」回退成了原始枚举`).not.toBe(action)
      expect(label.trim(), `${locale} 的「${action}」译文为空白`).not.toBe('')
    }
  })
})

describe('未映射动作的回退语义', () => {
  it('未知 action 走 defaultValue 回退原文（显英文而非裸 key，不阻断新增动作展示）', () => {
    const unknown = 'not-a-real.action'
    expect(tZh(`${ACTION_KEY_PREFIX}.${unknown}`, { defaultValue: unknown })).toBe(unknown)
  })
})
