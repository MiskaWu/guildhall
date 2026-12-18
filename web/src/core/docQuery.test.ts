import {describe, expect, it} from 'vitest'
import {parseDocQuery, pinnedLink, pinnedVersion} from './docQuery.ts'

describe('parseDocQuery', () => {
  it('keeps valid page anchors with a pinned version', () => {
    expect(parseDocQuery({v: 2, page: 3})).toEqual({v: '2', page: '3'})
  })
  it('normalizes cell anchors', () => {
    expect(parseDocQuery({v: '1', sheet: 's1', cell: 'b27'})).toEqual({v: '1', sheet: 's1', cell: 'B27'})
  })
  it('drops anchors without a version, and invalid ones', () => {
    expect(parseDocQuery({page: 3})).toEqual({})
    expect(parseDocQuery({v: '1', page: '0'})).toEqual({v: '1'})
    expect(parseDocQuery({v: '1', sheet: 's', cell: 'A2:B3'})).toEqual({v: '1'})
  })
})

describe('釘住版本的 v 有給卻不合法：不當成沒給', () => {
  it.each(['1)', '01', '1.0', '', 'one', '0', '-1', ' 1', '99999999999999999999'])('v=%j 是不合法的，原樣留著（網址不被改寫），定位被丟掉', (v) => {
    const q = parseDocQuery({v, page: '3'})
    expect(q).toEqual({v})
    expect(pinnedVersion(q)).toBe('invalid')
  })
  it('沒給 v 才是最新版；合法的 v 是數字', () => {
    expect(pinnedVersion(parseDocQuery({}))).toBeNull()
    expect(pinnedVersion(parseDocQuery({v: '12'}))).toBe(12)
    expect(pinnedVersion(parseDocQuery({v: 2}))).toBe(2)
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
