import {useNavigate} from '@tanstack/react-router'
import {emptySearch} from '../core/search.ts'
import styles from './features.module.css'
import {useBranding} from './queries.ts'
import {SearchForm} from './search/SearchForm.tsx'

export function HomePage() {
  const navigate = useNavigate()
  const {data} = useBranding()
  return (
    <div className={styles.hero}>
      <section className={styles.heroHead}>
        {data?.logoUrl ? <img src={data.logoUrl} alt="" className={styles.heroLogo} /> : null}
        <h1>{data?.homeTitle}</h1>
        <p>{data?.homeText}</p>
      </section>
      <SearchForm initial={emptySearch} variant="home" onSubmit={(search) => void navigate({to: '/search', search})} />
    </div>
  )
}
