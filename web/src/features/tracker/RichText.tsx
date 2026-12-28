// 顯示有簡單格式的文字。解讀在 core/tracker/markup.ts；這裡只把資料組成元件，內容永遠是文字，不會變成 HTML。
import {Fragment, memo} from 'react'
import type {TrackerEvent} from '../../api/index.ts'
import {parseMarkup, type Block, type Inline, type Mark} from '../../core/tracker/markup.ts'
import {fromWire} from '../../core/tracker/said.ts'
import styles from './rich.module.css'

type Props = {text: string; /** 歷程上的標註。 */ mentions?: TrackerEvent['mentions']; /** 還沒送出的標註，預覽用。 */ marks?: readonly Mark[]}

/** 歷程可能很長，而回覆框每打一個字整頁都會重畫，所以內容沒變就不重新解讀。 */
export const RichText = memo(function RichText({text, mentions = none, marks}: Props) {
  return <div className={styles.text}>{parseMarkup(text, marks ?? fromWire(text, mentions)).map(block)}</div>
})
const none: TrackerEvent['mentions'] = []

function block(b: Block, i: number) {
  if (b.kind === 'text') return <Fragment key={i}>{b.children.map(inline)}</Fragment>
  if (b.kind === 'quote')
    return (
      <blockquote key={i} className={styles.quote}>
        {b.children.map(block)}
      </blockquote>
    )
  const List = b.ordered ? 'ol' : 'ul'
  return (
    <List key={i} className={styles.list}>
      {b.items.map((item, j) => (
        <li key={j} style={{marginLeft: `${item.level * 1.4}em`}}>
          <span className={b.ordered ? styles.marker : styles.dot}>{item.marker}</span>
          <div>{item.children.map(inline)}</div>
        </li>
      ))}
    </List>
  )
}

function inline(x: Inline, i: number) {
  switch (x.kind) {
    case 'text':
      return <Fragment key={i}>{x.text}</Fragment>
    case 'code':
      return <code key={i}>{x.text}</code>
    case 'bold':
      return <strong key={i}>{x.children.map(inline)}</strong>
    case 'mention':
      return (
        <span key={i} className={styles.mention}>
          @{x.person.name}
        </span>
      )
    case 'link':
      return (
        // 文字可以和網址不同，所以把真正的網址放在提示裡。
        <a key={i} href={x.href} title={x.text === x.href ? undefined : x.href} target="_blank" rel="noopener noreferrer">
          {x.text}
        </a>
      )
  }
}
