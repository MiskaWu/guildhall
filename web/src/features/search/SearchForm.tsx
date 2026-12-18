import {useState, type FormEvent, type KeyboardEvent} from 'react'
import {shouldBlockEscape, shouldSubmitOnEnter} from '../../core/ime.ts'
import {compactSearch, dateRangeError, type SearchQuery} from '../../core/search.ts'
import {isSource, sourceLabels, sourceList} from '../../core/sources.ts'
import {Button, SelectField, TextField} from '../../ui/index.ts'
import styles from '../features.module.css'

// home：首頁的大表單；page：搜尋頁頂端；bar：其他頁面標頭裡只有關鍵字的一列。
type Props = {initial: SearchQuery; onSubmit: (q: Partial<SearchQuery>) => void; variant: 'home' | 'page' | 'bar'}

const sourceOptions = sourceList.map((s) => ({value: s, label: sourceLabels[s]}))

export function SearchForm({initial, onSubmit, variant}: Props) {
  const [q, setQ] = useState(initial)
  const [moreOpen, setMoreOpen] = useState(!!initial.channel)
  const set = (key: keyof SearchQuery) => (value: string) => setQ((prev) => ({...prev, [key]: value}))
  const rangeError = dateRangeError(q)

  // 組字中：Enter 是選字、不送出；Escape 是取消組字、不能順便清空欄位。
  const guardIme = (e: KeyboardEvent<HTMLFormElement>) => {
    if (!(e.target instanceof HTMLInputElement)) return
    const k = e.nativeEvent
    if ((e.key === 'Enter' && !shouldSubmitOnEnter(k)) || shouldBlockEscape(k)) e.preventDefault()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (rangeError) return
    onSubmit(compactSearch(q))
  }

  if (variant === 'bar') {
    return (
      <form className={styles.barForm} role="search" onSubmit={submit} onKeyDown={guardIme}>
        <TextField label="關鍵字" type="search" value={q.q} onChange={set('q')} placeholder="搜尋文件" autoComplete="off" inline />
        <Button type="submit">搜尋</Button>
      </form>
    )
  }

  return (
    <form className={`${styles.card} ${styles.form}`} role="search" onSubmit={submit} onKeyDown={guardIme}>
      {variant === 'home' ? <p className={styles.formTitle}>你記得什麼？</p> : null}
      <div className={styles.sentence}>
        <TextField label="誰分享的" value={q.sharedBy} onChange={set('sharedBy')} placeholder="誰都可以" size={9} inline />
        <span>在</span>
        <SelectField
          label="在哪裡"
          options={sourceOptions}
          value={isSource(q.source) ? q.source : ''}
          onChange={(v) => setQ((prev) => ({...prev, source: isSource(v) ? v : ''}))}
          emptyLabel="任何地方"
          inline
        />
        <span className={styles.range}>
          <span>從</span>
          <TextField label="分享日期（起）" type="date" value={q.from} onChange={set('from')} inline />
          <span>到</span>
          <TextField label="分享日期（迄）" type="date" value={q.to} onChange={set('to')} inline />
        </span>
        <span>分享的</span>
      </div>
      {rangeError ? (
        <p className={styles.alert} role="alert">
          {rangeError}
        </p>
      ) : null}
      <div className={styles.keywordRow}>
        <TextField label="關鍵字" type="search" value={q.q} onChange={set('q')} placeholder="內容裡的字，例如：升星 碎片" autoComplete="off" inline />
        <Button type="submit" variant="primary" disabled={!!rangeError}>
          找
        </Button>
      </div>
      <div className={styles.more}>
        <Button aria-expanded={moreOpen} onClick={() => setMoreOpen((o) => !o)}>
          {moreOpen ? '收起篩選' : '更多篩選'}
        </Button>
        {moreOpen ? <TextField label="頻道或資料夾" value={q.channel} onChange={set('channel')} placeholder="例如：玩法設計" /> : null}
      </div>
    </form>
  )
}
