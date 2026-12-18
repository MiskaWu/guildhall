import {describe, expect, it} from 'vitest'
import {documentLink} from './target.mts'
import {parseSearchString, searchRules, stringifySearchObject, strictly} from './urlSearch.ts'

const defined = (o: object) => Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined))

describe('網址參數的規則：一頁一張表', () => {
  it('搜尋頁：不在契約列舉裡的來源、不合法的日期與未知參數不會出現', () => {
    expect(searchRules.search({source: 'chat', foo: '1', q: '升星'})).toEqual({q: '升星'})
    expect(searchRules.search({source: 'nas', from: '2026/11/01', to: '2026-12-31'})).toEqual({source: 'nas', to: '2026-12-31'})
  })
  it('各頁只看自己的參數：搜尋頁之後要用 page 分頁，不會被文件頁「沒有 v 就丟掉定位」的規則影響', () => {
    expect(searchRules.doc({page: '3'})).toEqual({})
    expect(searchRules.search({page: '3'})).toEqual({}) // 搜尋頁現在還沒有 page；有了就在搜尋頁自己的表加，不會碰到文件頁
    expect(searchRules.doc({v: '2', page: '3'})).toEqual({v: '2', page: '3'})
  })
  it('收錄頁的 doc 要是合法編號', () => {
    expect(searchRules.capture({doc: 'hero'})).toEqual({doc: 'hero'})
    expect(searchRules.capture({doc: 'bad id'})).toEqual({})
  })
  it('strictly：規則沒收下的參數被明確蓋成 undefined，原始值漏不進頁面', () => {
    const parse = strictly(searchRules.search)
    const out = parse({source: 'chat', foo: '1', q: '升星'})
    expect(defined(out)).toEqual({q: '升星'})
    expect(out).toHaveProperty('source', undefined)
    expect(out).toHaveProperty('foo', undefined)
  })
})

describe('plain query strings', () => {
  it('keeps values as plain strings', () => {
    expect(parseSearchString('?v=1&page=3&q=8+%E6%9E%9A')).toEqual({v: '1', page: '3', q: '8 枚'})
    expect(parseSearchString('?v=')).toEqual({v: ''})
    expect(parseSearchString('')).toEqual({})
  })
  it('does not JSON-quote numbers or numeric-looking strings', () => {
    expect(stringifySearchObject({v: '1'})).toBe('?v=1')
    expect(stringifySearchObject({v: 1, q: '8 枚'})).toBe('?v=1&q=8+%E6%9E%9A')
  })
  it('drops undefined and null, but keeps empty strings (?v= must not silently become "latest")', () => {
    expect(stringifySearchObject({b: undefined, c: null})).toBe('')
    expect(stringifySearchObject({v: ''})).toBe('?v=')
  })
  it('round-trips and matches the form documentLink produces', () => {
    const link = documentLink({documentId: 'hero', versionId: '1', anchor: {kind: 'page', page: 3}})
    const query = link.slice(link.indexOf('?'))
    expect(stringifySearchObject(parseSearchString(query))).toBe(query)
  })
})
