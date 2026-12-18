import {Link, useNavigate} from '@tanstack/react-router'
import styles from './features.module.css'
import {useBranding} from './queries.ts'
import {SearchForm} from './search/SearchForm.tsx'
import {emptySearch} from '../core/search.ts'

export function HomePage() {
  const navigate = useNavigate()
  const {data} = useBranding()
  return (
    <div className={styles.hero}>
      <h1>{data?.homeTitle}</h1>
      <p>{data?.homeText}</p>
      <SearchForm initial={emptySearch} onSubmit={(search) => void navigate({to: '/search', search})} />
      <p>
        <Link to="/search">進階搜尋</Link> · <Link to="/capture">收錄文件</Link>
      </p>
    </div>
  )
}
