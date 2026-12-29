import {useState} from 'react'
import {isImeKey} from '../core/ime.ts'
import styles from './sheet.module.css'

type Props = {
  label: string
  /** 正在找的字；空的就不顯示有幾個。 */
  query: string
  total: number
  /** 停在第幾個，從 0 算起；-1 是還沒停在任何一個。 */
  at: number
  onFind: (text: string) => void
  onGo: (at: number) => void
}

/** 在這份文件裡找字。組字中不找；Enter 下一個，Shift+Enter 上一個。 */
export function FindBox({label, query, total, at, onFind, onGo}: Props) {
  const [text, setText] = useState('') // 欄位裡的字；組字中還沒拿去找
  return (
    <div role="search" className={styles.find}>
      <input
        type="search"
        aria-label={label}
        placeholder={label}
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          if (!(e.nativeEvent as InputEvent).isComposing) onFind(e.target.value)
        }}
        onCompositionEnd={(e) => onFind(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter' || isImeKey(e.nativeEvent)) return
          e.preventDefault()
          onGo(at + (e.shiftKey ? -1 : 1))
        }}
      />
      {query.trim() ? (
        <>
          <output>{!total ? '沒有' : at < 0 ? `${total} 個` : `${at + 1}/${total}`}</output>
          <button type="button" disabled={!total} onClick={() => onGo(at + 1)}>
            下一個
          </button>
        </>
      ) : null}
    </div>
  )
}
