import {afterEach, describe, expect, it} from 'vitest'
import {blankCapture, isCaptureDirty, localToday, maxFileBytes, validateCapture} from './capture.ts'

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
