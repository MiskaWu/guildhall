import {describe, expect, it} from 'vitest'
import {initialOf} from './people.ts'

describe('initialOf', () => {
  it('取第一個字', () => {
    expect(initialOf('小明')).toBe('小')
    expect(initialOf('  alice')).toBe('a')
    expect(initialOf('😀笑')).toBe('😀')
    expect(initialOf('')).toBe('?')
  })
})
