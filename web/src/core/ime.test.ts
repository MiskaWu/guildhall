import {describe, expect, it} from 'vitest'
import {isImeKey, shouldBlockEscape, shouldSubmitOnEnter} from './ime.ts'

describe('shouldSubmitOnEnter', () => {
  it('submits on a plain Enter', () => {
    expect(shouldSubmitOnEnter({key: 'Enter', isComposing: false, keyCode: 13})).toBe(true)
  })
  it('does not submit while composing, including the keyCode 229 case', () => {
    expect(shouldSubmitOnEnter({key: 'Enter', isComposing: true, keyCode: 13})).toBe(false)
    expect(shouldSubmitOnEnter({key: 'Enter', isComposing: false, keyCode: 229})).toBe(false)
  })
  it('ignores other keys', () => {
    expect(shouldSubmitOnEnter({key: 'a', isComposing: false})).toBe(false)
  })
})

describe('shouldBlockEscape', () => {
  it('blocks Escape only while the IME is active', () => {
    expect(shouldBlockEscape({key: 'Escape', isComposing: true, keyCode: 27})).toBe(true)
    expect(shouldBlockEscape({key: 'Escape', isComposing: false, keyCode: 229})).toBe(true)
    expect(shouldBlockEscape({key: 'Escape', isComposing: false, keyCode: 27})).toBe(false)
    expect(shouldBlockEscape({key: 'a', isComposing: true})).toBe(false)
  })
  it('isImeKey covers both signals', () => {
    expect(isImeKey({key: 'x', isComposing: true})).toBe(true)
    expect(isImeKey({key: 'x', isComposing: false, keyCode: 229})).toBe(true)
    expect(isImeKey({key: 'x', isComposing: false, keyCode: 65})).toBe(false)
  })
})
