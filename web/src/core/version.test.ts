import {describe, expect, it} from 'vitest'
import {hasNewerVersion, shareVersionLine} from './version.ts'

describe('hasNewerVersion', () => {
  it('is true only when the pinned version is behind', () => {
    expect(hasNewerVersion(1, 2)).toBe(true)
    expect(hasNewerVersion(2, 2)).toBe(false)
    expect(hasNewerVersion(3, 2)).toBe(false)
  })
})

describe('shareVersionLine', () => {
  it('舊版說之後還有幾版，最新版說目前最新', () => {
    expect(shareVersionLine(1, 2)).toBe('這次分享的是第 1 版，之後還有 1 版')
    expect(shareVersionLine(1, 4)).toBe('這次分享的是第 1 版，之後還有 3 版')
    expect(shareVersionLine(2, 2)).toBe('這次分享的是第 2 版，目前最新')
  })
})
