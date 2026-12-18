import {useState, type FormEvent, type KeyboardEvent} from 'react'
import {compactSearch, dateRangeError, type SearchQuery} from '../../core/search.ts'
import {shouldSubmitOnEnter} from '../../core/ime.ts'
import {sources} from '../../core/sources.ts'
import {Button, SelectField, TextField} from '../../ui/index.ts'
import styles from '../features.module.css'

type Props = {initial: SearchQuery; onSubmit: (q: Partial<SearchQuery>) => void; full?: boolean}

const sourceOptions = sources.map((s) => ({value: s.id, label: s.label}))

export function SearchForm({initial, onSubmit, full = false}: Props) {
  const [q, setQ] = useState(initial)
  const set = (key: keyof SearchQuery) => (value: string) => setQ((prev) => ({...prev, [key]: value}))
  const rangeError = dateRangeError(q)

  // 組字中按 Enter 是在選字，不是送出（isComposing 或 keyCode 229）。
  const guardEnter = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key === 'Enter' && e.target instanceof HTMLInputElement && !shouldSubmitOnEnter(e.nativeEvent)) e.preventDefault()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (rangeError) return
    onSubmit(compactSearch(q))
  }

  return (
    <form className={styles.form} role="search" onSubmit={submit} onKeyDown={guardEnter}>
      <div className={styles.row}>
        <TextField label="關鍵字" type="search" value={q.q} onChange={set('q')} placeholder="例如：升星 碎片" autoComplete="off" />
        <Button type="submit" variant="primary" disabled={!!rangeError}>
          搜尋
        </Button>
      </div>
      {full ? (
        <>
          <div className={styles.filters}>
            <TextField label="分享者" value={q.sharedBy} onChange={set('sharedBy')} />
            <SelectField label="來源" options={sourceOptions} value={q.source} onChange={set('source')} emptyLabel="不限" />
            <TextField label="頻道" value={q.channel} onChange={set('channel')} />
            <TextField label="分享日期（起）" type="date" value={q.from} onChange={set('from')} />
            <TextField label="分享日期（迄）" type="date" value={q.to} onChange={set('to')} />
          </div>
          {rangeError ? (
            <p className={styles.alert} role="alert">
              {rangeError}
            </p>
          ) : null}
        </>
      ) : null}
    </form>
  )
}
