import {getRouteApi, useNavigate} from '@tanstack/react-router'
import {useEffect} from 'react'
import {withDefaults} from '../../core/search.ts'
import {Badge, Button} from '../../ui/index.ts'
import styles from '../features.module.css'
import {rememberSearch} from '../lastSearch.ts'
import {useSearch} from '../queries.ts'
import {SearchForm} from './SearchForm.tsx'
import {ShareRow} from './ShareRow.tsx'

const route = getRouteApi('/search')

export function SearchPage() {
  const raw = route.useSearch()
  const navigate = useNavigate()
  const query = withDefaults(raw)
  const rawKey = JSON.stringify(raw)
  useEffect(() => rememberSearch(JSON.parse(rawKey) as typeof raw), [rawKey])
  const result = useSearch(query)
  const list = result.data?.results ?? []
  const shares = list.flatMap((r) => r.matches.map((m) => ({result: r, match: m})))
  const summary = query.q ? `「${query.q}」：` : ''

  return (
    <>
      <h1 className="sr-only">搜尋</h1>
      {/* key 讓網址改變（上一頁、換條件）時表單跟著重設。 */}
      <SearchForm key={JSON.stringify(raw)} initial={query} variant="page" onSubmit={(search) => void navigate({to: '/search', search})} />
      <section aria-busy={result.isFetching} aria-label="搜尋結果" className={styles.main} style={{padding: 0}}>
        {result.isPending ? <p className={styles.state}>搜尋中…</p> : null}
        {result.error ? (
          <div className={`${styles.state} ${styles.stateError}`} role="alert">
            <p>{result.error.message}</p>
            <Button onClick={() => void result.refetch()}>重試</Button>
          </div>
        ) : null}
        {result.data && list.length === 0 ? <p className={styles.state}>沒有符合的分享紀錄。</p> : null}
        {list.length > 0 ? (
          <>
            <p role="status" className={`${styles.summary}`}>
              <strong>{summary}</strong>有 {shares.length} 次分享符合，共 {list.length} 份文件
              {result.data?.truncated ? '（符合的超過 100 份，只顯示前 100 份，請加上條件縮小範圍）' : ''}
            </p>
            <ol className={styles.shares}>
              {shares.map(({result: r, match}, i) => (
                <ShareRow key={`${r.doc}:${i}`} result={r} match={match} q={query.q} />
              ))}
            </ol>
            <p className={styles.legend}>
              狀態：<Badge tone="ok">正常</Badge>
              <Badge tone="bad">來源失效</Badge>
              <Badge tone="warn">已恢復待確認</Badge>
            </p>
          </>
        ) : null}
      </section>
    </>
  )
}
