import {afterEach, describe, expect, it} from 'vitest'
import {contract} from './contract.gen.ts'
import {captureRequest, blankCapture, isCaptureDirty, localToday, maxFileBytes, validateCapture} from './capture.ts'

const ok = {...blankCapture<{size: number}>(new Date(2026, 11, 18)), file: {size: 10}, group: 'planning', source: 'nas' as const}

describe('localToday', () => {
  const tz = process.env.TZ
  afterEach(() => {
    if (tz === undefined) delete process.env.TZ
    else process.env.TZ = tz
  })
  it('uses the local calendar day, not UTC', () => {
    process.env.TZ = 'Asia/Taipei'
    const now = new Date('2026-12-17T20:30:00Z') // 台北 12/18 04:30
    expect(now.toISOString().slice(0, 10)).toBe('2026-12-17')
    expect(localToday(now)).toBe('2026-12-18')
  })
  it('pads month and day', () => {
    expect(localToday(new Date(2026, 0, 5, 23, 59))).toBe('2026-01-05')
  })
})

describe('validateCapture', () => {
  it('accepts a complete form', () => {
    expect(validateCapture(ok)).toEqual({})
  })
  it('names every missing required field', () => {
    expect(Object.keys(validateCapture(blankCapture(new Date(2026, 11, 18)))).sort()).toEqual(['file', 'group', 'source'])
  })
  it('refuses empty and oversized files', () => {
    expect(validateCapture({...ok, file: {size: 0}}).file).toMatch(/空/)
    expect(validateCapture({...ok, file: {size: maxFileBytes}}).file).toBeUndefined()
    expect(validateCapture({...ok, file: {size: maxFileBytes + 1}}).file).toMatch(/太大/)
  })
  it('allows only http(s) original links', () => {
    expect(validateCapture({...ok, url: 'https://example.invalid/x'}).url).toBeUndefined()
    for (const url of ['javascript:alert(1)', 'nas://x', 'example.invalid']) expect(validateCapture({...ok, url}).url).toBeDefined()
  })
  it('needs a date', () => {
    expect(validateCapture({...ok, sharedOn: ''}).sharedOn).toBeDefined()
  })
})

describe('isCaptureDirty', () => {
  it('ignores the default date and whitespace', () => {
    expect(isCaptureDirty(blankCapture())).toBe(false)
    expect(isCaptureDirty({...blankCapture(), channel: '  '})).toBe(false)
    expect(isCaptureDirty({...blankCapture(), channel: 'x'})).toBe(true)
    expect(isCaptureDirty({...blankCapture(), file: {size: 1}})).toBe(true)
  })
})

describe('契約的限制（從 openapi.yaml 產生，前端不另外手抄）', () => {
  const ok = {...blankCapture<{size: number}>(new Date(2026, 11, 18)), file: {size: 10}, group: 'planning', source: 'discord' as const}
  it('https:foo 這種「看起來像網址」的字串，前端也要擋（契約的 pattern 是 ^https?://）', () => {
    expect(validateCapture({...ok, url: 'https:foo'}).url).toBeTruthy()
    expect(validateCapture({...ok, url: 'https://example.invalid/a'}).url).toBeUndefined()
  })
  it('各文字欄位的長度上限與契約一致：剛好是上限可以，多一個字就擋', () => {
    const cases = [
      ['title', contract.capture.titleMax],
      ['author', contract.capture.authorMax],
      ['channel', contract.capture.channelMax],
      ['sharedBy', contract.capture.sharedByMax],
    ] as const
    for (const [key, max] of cases) {
      expect(validateCapture({...ok, [key]: '字'.repeat(max)})[key]).toBeUndefined()
      expect(validateCapture({...ok, [key]: '字'.repeat(max + 1)})[key]).toMatch(String(max))
    }
    const base = 'https://x.invalid/'
    expect(validateCapture({...ok, url: base + 'a'.repeat(contract.capture.urlMax - base.length)}).url).toBeUndefined()
    expect(validateCapture({...ok, url: base + 'a'.repeat(contract.capture.urlMax - base.length + 1)}).url).toMatch(String(contract.capture.urlMax))
  })
  it('檔案上限就是契約的 8 MiB，訊息也從它算出來', () => {
    expect(contract.fileMaxBytes).toBe(8 * 1024 * 1024)
    expect(validateCapture({...ok, file: {size: contract.fileMaxBytes + 1}}).file).toContain('8 MiB')
  })
})

describe('captureRequest：驗的和送的是同一份', () => {
  const ok = {...blankCapture<{size: number}>(new Date(2026, 11, 18)), file: {size: 10}, group: 'planning', source: 'nas' as const}
  it('所有文字欄去掉頭尾空白，頻道去掉開頭的 #，空的不送', () => {
    const req = captureRequest({...ok, channel: ' #玩法設計 ', sharedBy: ' 小芳 ', url: ' https://example.invalid/a ', title: ' 標題 ', author: '   '}, 'hero')
    expect(req).toEqual({group: 'planning', source: 'nas', sharedOn: '2026-12-18', channel: '玩法設計', sharedBy: '小芳', url: 'https://example.invalid/a', title: '標題', doc: 'hero'})
  })
  it('前後有空白的網址：驗證通過，而且送出的也是去掉空白的那個（以前驗 trim 過的、送沒 trim 的，被伺服器 422）', () => {
    const f = {...ok, url: ' https://example.invalid/a '}
    expect(validateCapture(f).url).toBeUndefined()
    expect(captureRequest(f).url).toBe('https://example.invalid/a')
  })
  it('驗證看的是請求本文：只有空白的選填欄位不算有填，不會被擋也不會送', () => {
    const f = {...ok, url: '   ', title: '  '}
    expect(validateCapture(f)).toEqual({})
    expect(captureRequest(f)).not.toHaveProperty('url')
  })
  it('長度也是算整理後的：頭尾的空白不算在上限裡', () => {
    expect(validateCapture({...ok, title: ' ' + '字'.repeat(contract.capture.titleMax) + ' '}).title).toBeUndefined()
  })
})
