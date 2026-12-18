import {describe, expect, it} from 'vitest'
import {statusNotes} from './status.ts'

describe('statusNotes', () => {
  it('keeps the two flags independent', () => {
    expect(statusNotes({missing: false, restored: false})).toEqual([])
    expect(statusNotes({missing: true, restored: false}).map((n) => n.kind)).toEqual(['missing'])
    expect(statusNotes({missing: false, restored: true}).map((n) => n.kind)).toEqual(['restored'])
    expect(statusNotes({missing: true, restored: true}).map((n) => n.kind)).toEqual(['missing', 'restored'])
  })
  it('gives each flag its own wording', () => {
    const [a, b] = statusNotes({missing: true, restored: true})
    expect(a!.label).not.toBe(b!.label)
  })
})
