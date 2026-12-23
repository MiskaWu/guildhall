import {describe, expect, it} from 'vitest'
import {canCorrectSharer, initialOf, otherRecorder} from './people.ts'

describe('initialOf', () => {
  it('取第一個字', () => {
    expect(initialOf('小明')).toBe('小')
    expect(initialOf('  alice')).toBe('a')
    expect(initialOf('😀笑')).toBe('😀')
    expect(initialOf('')).toBe('?')
  })
})

describe('canCorrectSharer', () => {
  it('收錄的人和管理者可以；只是被填成分享者的人不行', () => {
    const s = {sharedBy: 'bob', recordedBy: {subject: 'u-alice', name: 'alice'}}
    expect(canCorrectSharer({subject: 'u-alice', admin: false}, s)).toBe(true)
    expect(canCorrectSharer({subject: 'u-dave', admin: true}, s)).toBe(true)
    expect(canCorrectSharer({subject: 'u-bob', admin: false}, s)).toBe(false)
  })
})

describe('otherRecorder', () => {
  const s = (sharedBy: string, name: string) => ({sharedBy, recordedBy: {name}})
  it('收錄者和分享者不同才回傳收錄者', () => {
    expect(otherRecorder(s('小芳', '上傳者乙'))).toBe('上傳者乙')
    expect(otherRecorder(s('小芳', '小芳'))).toBeNull()
    expect(otherRecorder(s(' 小芳 ', '小芳'))).toBeNull()
  })
  it('冒名的情形：分享者填成別人，收錄者仍是真正上傳的人', () => {
    expect(otherRecorder(s('Alice', 'Bob'))).toBe('Bob')
  })
})
