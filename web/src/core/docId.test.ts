import {describe, expect, it} from 'vitest'
import {isDocId} from './docId.ts'

describe('isDocId', () => {
  it('accepts the contract format', () => {
    for (const id of ['hero', 'A', 'a.b_c~d:e-f', 'x'.repeat(200)]) expect(isDocId(id)).toBe(true)
  })
  it('rejects everything else', () => {
    for (const id of ['', '.', '..', '.hidden', '-a', 'a/b', 'a b', 'x'.repeat(201), '中文']) expect(isDocId(id)).toBe(false)
  })
})
