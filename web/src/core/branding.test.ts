import {describe, expect, it} from 'vitest'
import {brandingCssVars, contrastOn, defaultBranding, resolveBranding, safeLogoUrl} from './branding.ts'

describe('resolveBranding', () => {
  it('falls back to neutral defaults', () => {
    expect(resolveBranding(null)).toEqual(defaultBranding)
    expect(resolveBranding({name: '  '}).name).toBe(defaultBranding.name)
    expect(resolveBranding({name: 'X', logoUrl: null}).logoUrl).toBeUndefined()
    expect(resolveBranding({name: 'X', homeText: ' '}).homeText).toBe(defaultBranding.homeText)
    expect(resolveBranding({name: 'X', homeText: '範例工作室的知識入口'}).homeText).toBe('範例工作室的知識入口')
  })
  it('rejects unsafe logo urls, bad color values and bad property names', () => {
    expect(safeLogoUrl('javascript:alert(1)')).toBeUndefined()
    expect(safeLogoUrl('//evil.example/x.png')).toBeUndefined()
    expect(safeLogoUrl('/brand/logo.svg')).toBe('/brand/logo.svg')
    expect(safeLogoUrl('https://cdn.example/logo.png')).toBe('https://cdn.example/logo.png')
    const b = resolveBranding({name: 'X', colors: {primary: 'red; background:url(x)', accent: '#fa0', 'a b': '#fff', '--x': '#fff'}})
    expect(b.colors).toEqual({accent: '#fa0'})
  })
})

describe('brandingCssVars', () => {
  it('maps contract colors to custom properties with readable text on primary', () => {
    const vars = brandingCssVars(resolveBranding({name: 'X', colors: {primary: '#112233', accent: '#fa0'}}))
    expect(vars).toEqual({'--primary': '#112233', '--accent': '#fa0', '--on-primary': '#ffffff'})
    expect(contrastOn('#ffee00')).toBe('#111827')
  })
  it('emits nothing for the neutral default', () => {
    expect(brandingCssVars(resolveBranding(null))).toEqual({})
  })
})
