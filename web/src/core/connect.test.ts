import {describe, expect, it} from 'vitest'
import {parseConnectQuery} from './connect.ts'

describe('連結頁的網址參數', () => {
  it('只收票與契約裡有的結果', () => {
    expect(parseConnectQuery({ticket: 'abc', result: 'linked', foo: '1'})).toEqual({ticket: 'abc', result: 'linked'})
    for (const result of ['toString', '__proto__', 'LINKED', '', 'ok']) expect(parseConnectQuery({result})).toEqual({})
  })
  it('空的或超過契約長度的票當成沒有', () => {
    expect(parseConnectQuery({ticket: ''})).toEqual({})
    expect(parseConnectQuery({ticket: 'a'.repeat(1000)}).ticket).toHaveLength(1000)
    expect(parseConnectQuery({ticket: 'a'.repeat(1001)})).toEqual({})
  })
})
