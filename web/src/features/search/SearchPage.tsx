import {getRouteApi, useNavigate} from '@tanstack/react-router'
import {withDefaults} from '../../core/search.ts'
import {Button} from '../../ui/index.ts'
import styles from '../features.module.css'
import {useSearch} from '../queries.ts'
import {ResultItem} from './ResultItem.tsx'
import {SearchForm} from './SearchForm.tsx'

const route = getRouteApi('/search')

export function SearchPage() {
  const raw = route.useSearch()
  const navigate = useNavigate()
  const query = withDefaults(raw)
  const result = useSearch(query)

  return (
    <>
      <h1>搜尋</h1>
      {/* key 讓網址改變（上一頁、換條件）時表單跟著重設。 */}
      <SearchForm key={JSON.stringify(raw)} initial={query} full onSubmit={(search) => void navigate({to: '/search', search})} />
      <section aria-busy={result.isFetching} aria-label="搜尋結果">
        {result.isPending ? <p className={styles.state}>搜尋中…</p> : null}
        {result.error ? (
          <div className={`${styles.state} ${styles.stateError}`} role="alert">
            <p>{result.error.message}</p>
            <Button onClick={() => void result.refetch()}>重試</Button>
          </div>
        ) : null}
        {result.data && result.data.items.length === 0 ? <p className={styles.state}>沒有符合的分享紀錄。</p> : null}
        {result.data && result.data.items.length > 0 ? (
          <>
            <p role="status">共 {result.data.items.length} 筆分享紀錄</p>
            <ul className={styles.results}>
              {result.data.items.map((hit) => (
                <ResultItem key={hit.share.id} hit={hit} q={query.q} />
              ))}
            </ul>
          </>
        ) : null}
      </section>
    </>
  )
}
