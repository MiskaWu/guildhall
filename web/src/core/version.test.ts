import {describe, expect, it} from 'vitest'
import {comparePair, hasNewerVersion, newerOpenableCount, previousOpenable, shareVersionLine} from './version.ts'

describe('hasNewerVersion', () => {
  it('is true only when the pinned version is behind', () => {
    expect(hasNewerVersion(1, 2)).toBe(true)
    expect(hasNewerVersion(2, 2)).toBe(false)
    expect(hasNewerVersion(3, 2)).toBe(false)
  })
})

describe('可開版本有空號時', () => {
  it('上一個可開的版本：不是 n−1', () => {
    expect(previousOpenable([1, 3], 3)).toBe(1)
    expect(previousOpenable([1, 3], 1)).toBeNull()
    expect(previousOpenable([2, 5, 9], 9)).toBe(5)
    expect(previousOpenable([], 1)).toBeNull()
  })
  it('之後還有幾版：只算看得到的', () => {
    expect(newerOpenableCount([1, 3], 1)).toBe(1) // 第 2 版看不到，不算
    expect(newerOpenableCount([1, 2, 3, 4], 1)).toBe(3)
    expect(newerOpenableCount([1, 3], 3)).toBe(0)
  })
  it('兩版並排：不會去請求看不到的第 2 版', () => {
    expect(comparePair([1, 3], 3)).toEqual([1, 3])
    expect(comparePair([1, 3], 1)).toEqual([1, 3])
    expect(comparePair([1, 2, 3], 3)).toEqual([2, 3])
    expect(comparePair([3], 3)).toBeNull()
    expect(comparePair([], 1)).toBeNull()
  })
})

describe('shareVersionLine', () => {
  it('舊版說之後有新版與最新是第幾版，不說還有幾版；最新版說目前最新', () => {
    expect(shareVersionLine(1, 3)).toBe('這次分享的是第 1 版，之後有新版（最新是第 3 版）')
    expect(shareVersionLine(2, 2)).toBe('這次分享的是第 2 版，目前最新')
  })
})
