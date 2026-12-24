import {Link, Outlet} from '@tanstack/react-router'
import {useSession} from '../session.tsx'
import {useTrackerMe} from './queries.ts'
import styles from './tracker.module.css'

/** 工單每一頁的外框。網站沒開 Team Tracker、或這個人不能用時，和不存在的頁面一樣。 */
export function TrackerLayout() {
  return useSession().tracker ? <Inside /> : <p>找不到這個頁面。</p>
}

function Inside() {
  const me = useTrackerMe()
  return (
    <div className={styles.page}>
      <nav className={styles.nav} aria-label="Team Tracker">
        <Link to="/tracker" activeOptions={{exact: true}} className={styles.tab}>
          首頁
        </Link>
        <Link to="/tracker/list" className={styles.tab}>
          清單
        </Link>
        <Link to="/tracker/new" className={styles.tab}>
          開單
        </Link>
        {me.data?.canManagePeople ? (
          <Link to="/tracker/people" className={styles.tab}>
            人員
          </Link>
        ) : null}
      </nav>
      <Outlet />
    </div>
  )
}
