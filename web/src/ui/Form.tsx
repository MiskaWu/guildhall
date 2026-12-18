import type {FormHTMLAttributes, KeyboardEvent} from 'react'
import {shouldBlockEscape, shouldSubmitOnEnter} from '../core/ime.ts'

/**
 * 所有表單都用這個：中文輸入法組字中，Enter 是選字、不送出；Escape 是取消組字、不能順便清空欄位。
 * 防護是預設就有的，個別表單不用（也不該）自己接線。
 */
export function Form({onKeyDown, ...rest}: FormHTMLAttributes<HTMLFormElement>) {
  const guard = (e: KeyboardEvent<HTMLFormElement>) => {
    onKeyDown?.(e)
    if (!(e.target instanceof HTMLInputElement)) return
    const k = e.nativeEvent
    if ((e.key === 'Enter' && !shouldSubmitOnEnter(k)) || shouldBlockEscape(k)) e.preventDefault()
  }
  return <form {...rest} onKeyDown={guard} />
}
