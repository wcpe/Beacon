import '../styles.css'

import { afterEach, describe, expect, it } from 'vitest'

// 由 Vitest 的 CSS 处理器注入真实应用样式，断言 DOM 的最终计算样式，不读取磁盘源码。

describe('全局样式运行时行为', () => {
  afterEach(() => {
    document.documentElement.style.removeProperty('--background')
    document.body.replaceChildren()
  })

  it('html 使用主题背景，body 使用 Geist Variable 字体栈', () => {
    document.documentElement.style.setProperty('--background', 'rgb(18, 18, 18)')

    const htmlStyle = getComputedStyle(document.documentElement)
    const bodyStyle = getComputedStyle(document.body)

    expect(htmlStyle.backgroundColor).toBe('rgb(18, 18, 18)')
    expect(bodyStyle.fontFamily).toContain('Geist Variable')
    expect(bodyStyle.margin).toBe('0px')
    expect(bodyStyle.minWidth).toBe('320px')
  })

  it('路由内容节点获得上浮入场动画', () => {
    const route = document.createElement('main')
    route.dataset.slot = 'route-transition'
    document.body.append(route)

    const style = getComputedStyle(route)

    expect(style.animationName).toBe('shell-route-enter')
    expect(style.animationDuration).toBe('0.3s')
    expect(style.animationTimingFunction).toBe('cubic-bezier(0.22, 1, 0.36, 1)')
    expect(style.animationFillMode).toBe('both')
  })
})
