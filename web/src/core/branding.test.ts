import {describe, expect, it} from 'vitest'
import {brandingCssVars, contrastOn, contrastRatio, defaultBranding, readableOn, resolveBranding} from './branding.ts'

describe('resolveBranding', () => {
  it('falls back to neutral defaults', () => {
    expect(resolveBranding(null)).toEqual(defaultBranding)
    expect(resolveBranding({name: '  '}).name).toBe(defaultBranding.name)
    expect(resolveBranding({name: 'X', logoUrl: null}).logoUrl).toBeUndefined()
    expect(resolveBranding({name: 'X', homeText: ' '}).homeText).toBe(defaultBranding.homeText)
    expect(resolveBranding({name: 'X', homeText: '範例工作室的知識入口'}).homeText).toBe('範例工作室的知識入口')
  })
  it('rejects unsafe logo urls, bad color values and bad property names', () => {
    expect(resolveBranding({name: 'X', logoUrl: 'javascript:alert(1)'}).logoUrl).toBeUndefined()
    expect(resolveBranding({name: 'X', logoUrl: '/brand/logo.svg'}).logoUrl).toBe('/brand/logo.svg')
    expect(resolveBranding({name: 'X', logoUrl: 'https://cdn.example/logo.png'}).logoUrl).toBeUndefined() // 外部網址一律不顯示
    const b = resolveBranding({name: 'X', colors: {primary: 'red; background:url(x)', accent: '#ffaa00', 'a b': '#fff', '--x': '#fff'}})
    expect(b.colors).toEqual({accent: '#ffaa00'})
  })
  it('契約的格式是 #RRGGBB：三位數的簡寫不收', () => {
    expect(resolveBranding({name: 'X', colors: {primary: '#fa0'}}).colors).toEqual({})
  })
  it('只收 primary 與 accent：其他名稱（例如深色模式的底色）部署設定蓋不到', () => {
    const b = resolveBranding({name: 'X', colors: {primary: '#2f55c8', 'color-bg': '#ffffff', 'color-surface': '#fff', 'color-text': '#fff', bg: '#000'}})
    expect(b.colors).toEqual({primary: '#2f55c8'})
    expect(Object.keys(brandingCssVars(b)).sort()).toEqual(['--on-primary', '--primary', '--primary-text-dark', '--primary-text-light'])
  })
})

describe('brandingCssVars', () => {
  it('maps contract colors to custom properties with readable text on primary', () => {
    const vars = brandingCssVars(resolveBranding({name: 'X', colors: {primary: '#112233', accent: '#ffaa00'}}))
    expect(vars['--primary']).toBe('#112233')
    expect(vars['--accent']).toBe('#ffaa00')
    expect(vars['--on-primary']).toBe('#ffffff')
    expect(contrastOn('#ffee00')).toBe('#111827')
  })
  it('常見的企業藍 #2f55c8 疊在深色底上只有約 2.6，當文字用的版本在兩種模式都達到 4.5', () => {
    expect(contrastRatio('#2f55c8', '#25272c')).toBeLessThan(3)
    const vars = brandingCssVars(resolveBranding({name: 'X', colors: {primary: '#2f55c8'}}))
    expect(contrastRatio(vars['--primary-text-dark']!, '#25272c')).toBeGreaterThanOrEqual(4.5)
    expect(contrastRatio(vars['--primary-text-dark']!, '#1b1c20')).toBeGreaterThanOrEqual(4.5)
    expect(contrastRatio(vars['--primary-text-light']!, '#eff0f2')).toBeGreaterThanOrEqual(4.5)
    expect(vars['--primary']).toBe('#2f55c8') // 按鈕底色照原樣
  })
  it('任何主色都推得到 4.5：極亮、極暗、純黑白', () => {
    for (const c of ['#000000', '#ffffff', '#ffee00', '#0a0a0a', '#7f7f7f', '#2f55c8'])
      for (const bg of ['#25272c', '#eff0f2', '#111214', '#ffffff']) expect(contrastRatio(readableOn(c, bg), bg)).toBeGreaterThanOrEqual(4.5)
  })
  it('emits nothing for the neutral default', () => {
    expect(brandingCssVars(resolveBranding(null))).toEqual({})
  })
})
