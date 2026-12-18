import {describe, expect, it} from 'vitest'
import {safeHttpUrl, safeLogoUrl, safeSitePath} from './url.ts'

describe('safeHttpUrl', () => {
  it('allows only http and https', () => {
    expect(safeHttpUrl('https://example.invalid/a?b=1')).toBe('https://example.invalid/a?b=1')
    expect(safeHttpUrl(' http://example.invalid ')).toBe('http://example.invalid')
    for (const bad of ['javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'nas://share/x', '//evil.example', '/relative', '', null, undefined]) {
      expect(safeHttpUrl(bad)).toBeUndefined()
    }
  })
})

describe('safeSitePath / safeLogoUrl', () => {
  it('keeps same-origin paths and refuses protocol-relative or backslash tricks', () => {
    expect(safeSitePath('/brand/logo.svg')).toBe('/brand/logo.svg')
    for (const bad of ['//evil.example/x', '/\\evil.example', 'brand/logo.svg', '']) expect(safeSitePath(bad)).toBeUndefined()
    expect(safeLogoUrl('/brand/logo.svg')).toBe('/brand/logo.svg')
    for (const external of ['https://cdn.example/logo.png', 'http://cdn.example/logo.png', '//cdn.example/logo.png', 'data:image/svg+xml,x', '/\\cdn.example/x']) expect(safeLogoUrl(external)).toBeUndefined()
    expect(safeLogoUrl('javascript:alert(1)')).toBeUndefined()
  })
})
