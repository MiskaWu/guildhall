import {describe, expect, it} from 'vitest'
import {compactSearch, dateRangeError, emptySearch, parseSearch, queryError, searchToParams, splitHighlight} from './search.ts'

describe('parseSearch', () => {
  it('drops empty values and invalid dates, accepts numbers from the router', () => {
    expect(parseSearch({q: ' 升星 ', sharedBy: '', from: '2026/11/01', to: '2026-12-31', channel: 8})).toEqual({
      q: '升星',
      channel: '8',
      to: '2026-12-31',
    })
  })
  it('keeps only sources from the contract enum', () => {
    expect(parseSearch({source: 'nas'})).toEqual({source: 'nas'})
    expect(parseSearch({source: 'chat'})).toEqual({})
  })
  it('ignores non-text junk', () => {
    expect(parseSearch({q: {a: 1}, source: ['x'], to: null})).toEqual({})
  })
})

describe('searchToParams', () => {
  it('omits empty fields', () => {
    expect(searchToParams({...emptySearch, q: '碎片', sharedBy: '小明'}).toString()).toBe('q=%E7%A2%8E%E7%89%87&sharedBy=%E5%B0%8F%E6%98%8E')
    expect(compactSearch(emptySearch)).toEqual({})
  })
})

describe('dateRangeError', () => {
  it('rejects a reversed range only', () => {
    expect(dateRangeError({from: '2026-12-02', to: '2026-11-18'})).not.toBeNull()
    expect(dateRangeError({from: '2026-11-18', to: '2026-11-18'})).toBeNull()
    expect(dateRangeError({from: '', to: '2026-11-18'})).toBeNull()
  })
})

describe('splitHighlight', () => {
  it('marks hits case-insensitively and escapes regex characters', () => {
    expect(splitHighlight('HERO_07 需要 8 枚碎片', 'hero_07 8')).toEqual([
      {text: 'HERO_07', hit: true},
      {text: ' 需要 ', hit: false},
      {text: '8', hit: true},
      {text: ' 枚碎片', hit: false},
    ])
    expect(splitHighlight('a (b) c', '(b')).toEqual([
      {text: 'a ', hit: false},
      {text: '(b', hit: true},
      {text: ') c', hit: false},
    ])
    expect(splitHighlight('x', '')).toEqual([{text: 'x', hit: false}])
  })
})

describe('關鍵字長度（契約 q 的 maxLength 是 200）', () => {
  it('200 字可以，201 字擋下', () => {
    expect(queryError({q: '字'.repeat(200)})).toBeNull()
    expect(queryError({q: '字'.repeat(201)})).toMatch('200')
  })
})
