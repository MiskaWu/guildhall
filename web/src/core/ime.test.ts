import {describe, expect, it} from 'vitest'
import {shouldSubmitOnEnter} from './ime.ts'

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
