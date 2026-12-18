import {describe, expect, it} from 'vitest'
import {documentLink} from './target.mts'
import {parseSearchString, stringifySearchObject} from './urlSearch.ts'

describe('網址參數的唯一關口', () => {
  it('不在契約列舉裡的來源與未知參數不會出現', () => {
    expect(parseSearchString('?source=chat&foo=1&q=%E5%8D%87%E6%98%9F')).toEqual({q: '升星'})
    expect(parseSearchString('?source=nas&from=2026%2F11%2F01&to=2026-12-31')).toEqual({source: 'nas', to: '2026-12-31'})
  })
  it('沒有固定版本的定位被丟掉；收錄頁的 doc 要是合法編號', () => {
    expect(parseSearchString('?page=3')).toEqual({})
    expect(parseSearchString('?v=2&page=3')).toEqual({v: '2', page: '3'})
    expect(parseSearchString('?doc=hero')).toEqual({doc: 'hero'})
    expect(parseSearchString('?doc=bad%20id')).toEqual({})
  })
})

describe('plain query strings', () => {
  it('keeps values as plain strings', () => {
    expect(parseSearchString('?v=1&page=3&q=8+%E6%9E%9A')).toEqual({v: '1', page: '3', q: '8 枚'})
    expect(parseSearchString('')).toEqual({})
  })
  it('does not JSON-quote numbers or numeric-looking strings', () => {
    expect(stringifySearchObject({v: '1'})).toBe('?v=1')
    expect(stringifySearchObject({v: 1, q: '8 枚'})).toBe('?v=1&q=8+%E6%9E%9A')
  })
  it('drops empty values', () => {
    expect(stringifySearchObject({a: '', b: undefined, c: null})).toBe('')
  })
  it('round-trips and matches the form documentLink produces', () => {
    const link = documentLink({documentId: 'hero', versionId: '1', anchor: {kind: 'page', page: 3}})
    const query = link.slice(link.indexOf('?'))
    expect(stringifySearchObject(parseSearchString(query))).toBe(query)
  })
})
