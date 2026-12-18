import {describe, expect, it} from 'vitest'
import {hasNewerVersion} from './version.ts'

describe('hasNewerVersion', () => {
  it('is true only when the pinned version is behind', () => {
    expect(hasNewerVersion(1, 2)).toBe(true)
    expect(hasNewerVersion(2, 2)).toBe(false)
    expect(hasNewerVersion(3, 2)).toBe(false)
  })
})
