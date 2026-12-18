import {describe, expect, it} from 'vitest'
import {statusNotes} from './status.ts'

const kinds = (missing: boolean, restored: boolean) => statusNotes({missing, restored}).map((n) => n.kind)

describe('statusNotes', () => {
  it('兩個旗標各自獨立，可以同時成立', () => {
    expect(kinds(true, false)).toEqual(['missing'])
    expect(kinds(false, true)).toEqual(['restored'])
    expect(kinds(true, true)).toEqual(['missing', 'restored'])
  })
  it('兩個都沒有才是正常', () => {
    expect(kinds(false, false)).toEqual(['ok'])
    expect(statusNotes({missing: false, restored: false})[0]!.label).toBe('正常')
  })
})
