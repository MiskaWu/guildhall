import {describe, expect, it} from 'vitest'
import {blankCapture, isCaptureDirty, validateLinks} from './capture.ts'
import {isLinkReason, linkReasons, linksIn, maxLinks} from './links.ts'

const doc = 'https://docs.google.com/document/d/1AbC/edit?tab=t.0#heading=h.1'

describe('linksIn', () => {
  it('從一段話裡找出連結，照順序，重複的只留一個', () => {
    expect(linksIn(`升星規格：${doc}，還有機率表 https://docs.google.com/spreadsheets/d/2/edit#gid=0。\n${doc}`)).toEqual([doc, 'https://docs.google.com/spreadsheets/d/2/edit#gid=0'])
  })
  it('緊接的中文與收尾標點不算在內', () => {
    expect(linksIn(`<${doc}> [規格](${doc}) (${doc}). ${doc}這份`)).toEqual([doc])
  })
  it('沒有連結就是空的', () => {
    for (const s of ['', ' \n', 'docs.google.com/document/d/1', 'ftp://x/y']) expect(linksIn(s)).toEqual([])
  })
})

describe('validateLinks', () => {
  const ok = {...blankCapture<{size: number}>(new Date(2026, 11, 23)), links: doc, group: 'planning', source: 'drive' as const}
  it('連結和分享資料齊了就能送，不需要檔案', () => {
    expect(validateLinks(ok)).toEqual({})
  })
  it('缺的都標出來；有字但沒有連結時說清楚', () => {
    expect(Object.keys(validateLinks(blankCapture(new Date(2026, 11, 23)))).sort()).toEqual(['group', 'links', 'source'])
    expect(validateLinks({...ok, links: '升星規格'}).links).toMatch(/沒有 http/)
  })
  it('一次有上限', () => {
    const many = (n: number) => Array.from({length: n}, (_, i) => `https://docs.google.com/document/d/${i}`).join('\n')
    expect(validateLinks({...ok, links: many(maxLinks)}).links).toBeUndefined()
    expect(validateLinks({...ok, links: many(maxLinks + 1)}).links).toMatch(/最多 30 個連結，現在有 31 個/)
  })
  it('貼了連結就算還沒送出', () => {
    expect(isCaptureDirty({...blankCapture(), links: doc})).toBe(true)
  })
})

it('原因的說明是中文；只認契約列的代碼', () => {
  for (const [code, text] of Object.entries(linkReasons)) {
    expect(isLinkReason(code)).toBe(true)
    expect(text).toMatch(/[\u4e00-\u9fff]/)
  }
  for (const code of ['toString', 'http_422', undefined, 3]) expect(isLinkReason(code)).toBe(false)
})
