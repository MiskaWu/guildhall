// 工單裡寫長文字的輸入框：上方一排格式按鈕與預覽，需要的話打 @ 可以標註同事。
// 存的是純文字，按鈕只是幫忙打記號（core/tracker/format.ts），標註另外記位置（core/tracker/said.ts）。
import {useId, useLayoutEffect, useRef, useState, type ComponentProps, type FocusEvent, type KeyboardEvent} from 'react'
import {isImeKey} from '../../core/ime.ts'
import {applyFormat, type Format} from '../../core/tracker/format.ts'
import {asking, canTagMore, findPeople, retype, tag, type Said} from '../../core/tracker/said.ts'
import {tagWhy} from '../../core/tracker/whyNot.ts'
import {TextArea} from '../../ui/index.ts'
import {useTrackerPeople} from './queries.ts'
import {RichText} from './RichText.tsx'
import styles from './rich.module.css'

type Props = Omit<ComponentProps<typeof TextArea>, 'value' | 'onChange' | 'above' | 'below' | 'tucked' | 'ref'> & {
  said: Said
  onSaid: (said: Said) => void
  /** 打 @ 可以標註同事。 */
  tagging?: boolean
}

const upFront: readonly [Format, string][] = [
  ['link', '連結'],
  ['bullets', '清單'],
]
const more: readonly [Format, string][] = [
  ['numbers', '編號清單'],
  ['quote', '引用'],
  ['code', '程式碼'],
]
/** 按按鈕與選人時，焦點留在輸入框。 */
const keepFocus = {onMouseDown: (e: {preventDefault: () => void}) => e.preventDefault()}

export function RichInput({said, onSaid, tagging = false, error, maxLength, onKeyDown, ...input}: Props) {
  const box = useRef<HTMLTextAreaElement>(null)
  const ids = useId()
  const people = useTrackerPeople()
  const [previewing, setPreviewing] = useState(false)
  const [unfolded, setUnfolded] = useState(false)
  const [notice, setNotice] = useState('')
  /** 游標在哪；不在這一格、或選了一段字時是 null。 */
  const [caret, setCaret] = useState<number | null>(null)
  const [picked, setPicked] = useState(0)
  /** 按 Esc 收起來的是哪一個 @。 */
  const [closed, setClosed] = useState<number | null>(null)
  const last = useRef<{from: number; to: number} | null>(null)
  const place = useRef<{from: number; to: number} | null>(null)

  // 有錯要改、或已經送出清空了，就不該還停在預覽。
  const preview = previewing && !error && said.text.trim() !== ''
  if (previewing && !preview) setPreviewing(false)

  // 由程式改的內容畫出來之後，才能把游標放到對的地方。
  useLayoutEffect(() => {
    const range = place.current
    if (!range) return
    place.current = null
    box.current?.focus()
    box.current?.setSelectionRange(range.from, range.to)
  })

  const follow = (el: HTMLTextAreaElement) => {
    const [from, to] = [el.selectionStart, el.selectionEnd]
    last.current = {from, to}
    setCaret(from === to ? from : null)
  }
  const put = (next: Said, from: number, to = from) => {
    place.current = last.current = {from, to}
    setCaret(from === to ? from : null)
    onSaid(next)
  }

  const format = (kind: Format) => {
    const end = said.text.length
    const {from, to} = last.current ?? {from: end, to: end}
    const next = applyFormat(kind, said, {from: Math.min(from, end), to: Math.min(to, end)})
    setPreviewing(false)
    setUnfolded(false)
    if (maxLength !== undefined && next.said.text.length > maxLength) return setNotice(`最多 ${maxLength} 個字，已經放不下格式的記號了。`)
    setNotice('')
    put(next.said, next.select.from, next.select.to)
  }

  const asked = tagging && caret !== null && !preview ? asking(said, caret) : null
  const found = asked && asked.at !== closed ? findPeople(people.data ?? [], asked.query) : []
  const full = !canTagMore(said)
  const open = found.length > 0
  const active = Math.min(picked, found.length - 1)
  const choose = (i: number) => {
    if (!asked || full) return
    const next = tag(said, asked, found[i]!)
    put(next.said, next.caret)
  }

  const keys = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const plain = !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey
    if (open && plain && !isImeKey(e.nativeEvent)) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        return setPicked((active + (e.key === 'ArrowDown' ? 1 : found.length - 1)) % found.length)
      }
      if ((e.key === 'Enter' || e.key === 'Tab') && !full) {
        e.preventDefault()
        return choose(active)
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        return setClosed(asked!.at)
      }
    }
    onKeyDown?.(e)
  }

  const optionId = (i: number) => `${ids}-person-${i}`
  const tools = (
    <div className={styles.tools} role="group" aria-label="文字格式">
      <button type="button" className={styles.tool} aria-label="粗體" title="粗體" {...keepFocus} onClick={() => format('bold')}>
        <strong>B</strong>
      </button>
      {upFront.map(([kind, name]) => (
        <button key={kind} type="button" className={styles.tool} {...keepFocus} onClick={() => format(kind)}>
          {name}
        </button>
      ))}
      <div
        className={styles.more}
        onKeyDown={(e) => {
          if (e.key !== 'Escape' || !unfolded) return
          e.stopPropagation()
          setUnfolded(false)
        }}
        onBlur={(e: FocusEvent<HTMLDivElement>) => {
          if (!e.currentTarget.contains(e.relatedTarget)) setUnfolded(false)
        }}
      >
        <button type="button" className={styles.tool} aria-expanded={unfolded} onClick={() => setUnfolded(!unfolded)}>
          更多格式
        </button>
        {unfolded ? (
          <div className={styles.moreList}>
            {more.map(([kind, name]) => (
              <button key={kind} type="button" className={styles.tool} {...keepFocus} onClick={() => format(kind)}>
                {name}
              </button>
            ))}
          </div>
        ) : null}
      </div>
      <button
        type="button"
        className={styles.tool}
        aria-pressed={preview}
        onClick={() => {
          setNotice(said.text.trim() ? '' : '還沒有內容可以預覽。')
          setPreviewing(!preview)
        }}
      >
        預覽
      </button>
    </div>
  )
  const below = (
    <>
      {preview ? (
        <div className={styles.preview} role="region" aria-label="預覽">
          <RichText text={said.text} marks={said.tags.map((t) => ({...t, person: {subject: t.subject, name: said.text.slice(t.at + 1, t.at + t.length)}}))} />
        </div>
      ) : null}
      {/* 一頁有好幾格，不用 role="status"，免得和頁面自己的狀態訊息混在一起。 */}
      <p aria-live="polite" className={notice ? styles.notice : 'sr-only'}>
        {notice || (open ? (full ? tagWhy.full : `有 ${found.length} 位可以標註，用上下鍵選，按 Enter 放進去。`) : '')}
      </p>
      {open ? (
        <div className={styles.anchor}>
          {full ? (
            <p className={styles.people}>{tagWhy.full}</p>
          ) : (
            <ul id={`${ids}-people`} role="listbox" aria-label="可以標註的同事" className={styles.people}>
              {found.map((p, i) => (
                <li
                  key={p.subject}
                  id={optionId(i)}
                  role="option"
                  aria-selected={i === active}
                  className={styles.person}
                  ref={i === active ? (el) => el?.scrollIntoView?.({block: 'nearest'}) : undefined}
                  {...keepFocus}
                  onClick={() => choose(i)}
                >
                  {p.name}
                  {p.account === p.name ? null : <span className={styles.account}>{p.account}</span>}
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}
    </>
  )

  return (
    <TextArea
      {...input}
      ref={box}
      error={error}
      maxLength={maxLength}
      value={said.text}
      tucked={preview}
      above={tools}
      below={below}
      aria-autocomplete={tagging ? 'list' : undefined}
      aria-controls={open && !full ? `${ids}-people` : undefined}
      aria-activedescendant={open && !full ? optionId(active) : undefined}
      onChange={(text, el) => {
        const next = retype(said, text, el.selectionEnd)
        follow(el)
        setNotice('')
        setPicked(0)
        if (!asking(next, el.selectionEnd)) setClosed(null)
        onSaid(next)
      }}
      onSelect={(e) => follow(e.currentTarget)}
      onFocus={() => setPreviewing(false)}
      onBlur={() => setCaret(null)}
      onKeyDown={keys}
    />
  )
}
