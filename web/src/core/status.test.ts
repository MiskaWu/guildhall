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
    expect(statusNotes({missing: false, restored: false})[0]!.label).toBe('收錄副本')
  })
})

describe('「收錄副本」只說系統確實知道的事', () => {
  it('不暗示檢查過原連結：系統從來不檢查原連結還開不開得了', () => {
    const ok = statusNotes({missing: false, restored: false})[0]!
    expect(ok.label + ok.detail).not.toMatch(/還能開|能開|檢查|確認|正常|有效/)
    expect(ok.detail).toContain('收錄時')
    expect(ok.detail).toContain('不會跟著變')
  })
})
