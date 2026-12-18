import {describe, expect, it} from 'vitest'
import {parseDocQuery, pinnedLink} from './docQuery.ts'

describe('parseDocQuery', () => {
  it('keeps valid page anchors with a pinned version', () => {
    expect(parseDocQuery({v: 2, page: 3})).toEqual({v: '2', page: '3'})
  })
  it('normalizes cell anchors', () => {
    expect(parseDocQuery({v: '1', sheet: 's1', cell: 'b27'})).toEqual({v: '1', sheet: 's1', cell: 'B27'})
  })
  it('drops anchors without a version, and invalid ones', () => {
    expect(parseDocQuery({page: 3})).toEqual({})
    expect(parseDocQuery({v: '0'})).toEqual({})
    expect(parseDocQuery({v: '1', page: '0'})).toEqual({v: '1'})
    expect(parseDocQuery({v: '1', sheet: 's', cell: 'A2:B3'})).toEqual({v: '1'})
  })
})

describe('pinnedLink', () => {
  it('turns "latest" into an explicit version', () => {
    expect(pinnedLink('hero', 2, {})).toBe('/docs/hero?v=2')
  })
  it('keeps the anchor only when it belongs to the same version', () => {
    expect(pinnedLink('hero', 2, {v: '2', page: '3'})).toBe('/docs/hero?v=2&page=3')
    expect(pinnedLink('hero', 1, {v: '2', page: '3'})).toBe('/docs/hero?v=1')
  })
})
