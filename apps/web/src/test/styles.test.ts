import { afterEach, describe, expect, it } from 'vitest'

import '../styles.css'

describe('全局样式', () => {
  afterEach(() => {
    document.documentElement.style.removeProperty('--background')
    document.body.replaceChildren()
  })

  it('页面背景跟随主题，body 使用 Geist Variable 字体栈', () => {
    for (const color of ['rgb(18, 18, 18)', 'rgb(248, 248, 248)']) {
      document.documentElement.style.setProperty('--background', color)
      expect(getComputedStyle(document.documentElement).backgroundColor).toBe(color)
    }
    const bodyStyle = getComputedStyle(document.body)
    expect(bodyStyle.fontFamily).toContain('Geist Variable')
    expect(bodyStyle.margin).toBe('0px')
    expect(bodyStyle.minWidth).toBe('320px')
  })

  it('路由从下方上浮入场，减弱动态偏好下仍保留路由动画', () => {
    const route = document.createElement('main')
    route.dataset.slot = 'route-transition'
    document.body.append(route)
    const style = getComputedStyle(route)
    expect(style.animationName).toBe('shell-route-enter')
    expect(style.animationDuration).toBe('0.3s')
    expect(style.animationTimingFunction).toBe('cubic-bezier(0.22, 1, 0.36, 1)')
    expect(style.animationFillMode).toBe('both')

    const rules = Array.from(document.styleSheets).flatMap((sheet) => Array.from(sheet.cssRules))
    const frames = rules.find(
      (rule): rule is CSSKeyframesRule =>
        rule instanceof CSSKeyframesRule && rule.name === style.animationName,
    )
    expect(frames?.findRule('0%')?.style.transform).toBe('translateY(14px) scale(0.995)')
    expect(frames?.findRule('100%')?.style.transform).toBe('translateY(0px) scale(1)')

    // jsdom 不模拟系统动态偏好，临时激活真实样式表中的减弱动态规则。
    const reduced = rules.filter(
      (rule): rule is CSSMediaRule =>
        rule instanceof CSSMediaRule && rule.conditionText === '(prefers-reduced-motion: reduce)',
    )
    const indicator = document.createElement('span')
    indicator.className = 'animate-status-breathe'
    document.body.append(indicator)
    expect(getComputedStyle(indicator).animationName).toBe('status-breathe')
    try {
      for (const rule of reduced) rule.media.mediaText = 'all'
      expect(getComputedStyle(indicator).animationName).toBe('none')
      expect(getComputedStyle(route).animationName).toBe('shell-route-enter')
    } finally {
      for (const rule of reduced) rule.media.mediaText = '(prefers-reduced-motion: reduce)'
    }
  })
})
