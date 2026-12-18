import {useState, type FormEvent} from 'react'
import {compactSearch, dateRangeError, queryError, type SearchQuery} from '../../core/search.ts'
import {isSource, sourceLabels, sourceList} from '../../core/sources.ts'
import {Button, Form, SelectField, TextField} from '../../ui/index.ts'
import styles from '../features.module.css'

// home：首頁的大表單；page：搜尋頁頂端；bar：其他頁面標頭裡只有關鍵字的一列。
type Props = {initial: SearchQuery; onSubmit: (q: Partial<SearchQuery>) => void; variant: 'home' | 'page' | 'bar'}

const sourceOptions = sourceList.map((s) => ({value: s, label: sourceLabels[s]}))

export function SearchForm({initial, onSubmit, variant}: Props) {
  const [q, setQ] = useState(initial)
  // 欄位的值由網址決定：網址變了（上一頁、換條件）就跟著換。不用 key 重建表單，否則送出後焦點會掉到頁面最上面。
  const initialKey = JSON.stringify(initial)
  const [seen, setSeen] = useState(initialKey)
  if (seen !== initialKey) {
    setSeen(initialKey)
    setQ(initial)
  }
  const [moreOpen, setMoreOpen] = useState(!!initial.channel)
  const set = (key: keyof SearchQuery) => (value: string) => setQ((prev) => ({...prev, [key]: value}))
  const rangeError = dateRangeError(q)
  const qError = queryError(q)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (rangeError || qError) return
    onSubmit(compactSearch(q))
  }

  if (variant === 'bar') {
    return (
      <Form className={styles.barForm} role="search" onSubmit={submit}>
        <TextField label="關鍵字" type="search" value={q.q} onChange={set('q')} placeholder="搜尋文件" autoComplete="off" error={qError} inline />
        <Button type="submit">搜尋</Button>
      </Form>
    )
  }

  return (
    <Form className={`${styles.card} ${styles.form}`} role="search" onSubmit={submit}>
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
        <TextField label="關鍵字" type="search" value={q.q} onChange={set('q')} placeholder="內容裡的字，例如：升星 碎片" autoComplete="off" error={qError} inline />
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
    </Form>
  )
}
