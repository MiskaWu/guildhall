import {describe, expect, it} from 'vitest'
import {brandingCssVars, contrastOn, defaultBranding, resolveBranding, safeLogoUrl} from './branding.ts'

describe('resolveBranding', () => {
  it('falls back to neutral defaults', () => {
    expect(resolveBranding(null)).toMatchObject({name: defaultBranding.name})
    expect(resolveBranding({name: '  '}).name).toBe(defaultBranding.name)
  })
  it('rejects unsafe logo urls and bad colors', () => {
    expect(safeLogoUrl('javascript:alert(1)')).toBeUndefined()
    expect(safeLogoUrl('//evil.example/x.png')).toBeUndefined()
    expect(safeLogoUrl('/brand/logo.svg')).toBe('/brand/logo.svg')
    expect(safeLogoUrl('https://cdn.example/logo.png')).toBe('https://cdn.example/logo.png')
    expect(resolveBranding({primaryColor: 'red; background:url(x)'}).primaryColor).toBeUndefined()
  })
})

describe('brandingCssVars', () => {
  it('maps colors to CSS variables with readable text on primary', () => {
    const vars = brandingCssVars(resolveBranding({primaryColor: '#112233', accentColor: '#fa0'}))
    expect(vars).toEqual({'--color-primary': '#112233', '--color-on-primary': '#ffffff', '--color-accent': '#fa0'})
    expect(contrastOn('#ffee00')).toBe('#111827')
  })
  it('emits nothing for the neutral default', () => {
    expect(brandingCssVars(resolveBranding(null))).toEqual({})
  })
})
