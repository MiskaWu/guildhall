import {describe, expect, it} from 'vitest'
import {documentLink} from './target.mts'
import {parseSearchString, stringifySearchObject} from './urlSearch.ts'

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
