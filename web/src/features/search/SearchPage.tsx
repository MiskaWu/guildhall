import {getRouteApi, useNavigate} from '@tanstack/react-router'
import {withDefaults} from '../../core/search.ts'
import {Button} from '../../ui/index.ts'
import styles from '../features.module.css'
import {useSearch} from '../queries.ts'
import {ResultCard} from './ResultCard.tsx'
import {SearchForm} from './SearchForm.tsx'

const route = getRouteApi('/search')

export function SearchPage() {
  const raw = route.useSearch()
  const navigate = useNavigate()
  const query = withDefaults(raw)
  const result = useSearch(query)
  const list = result.data?.results ?? []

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
        {result.data && list.length === 0 ? <p className={styles.state}>沒有符合的分享紀錄。</p> : null}
        {list.length > 0 ? (
          <>
            <p role="status">共 {list.length} 份文件{result.data?.truncated ? '（符合的超過 100 份，只顯示前 100 份，請加上條件縮小範圍）' : ''}</p>
            <ul className={styles.results}>
              {list.map((r) => (
                <ResultCard key={r.doc} result={r} q={query.q} />
              ))}
            </ul>
          </>
        ) : null}
      </section>
    </>
  )
}
