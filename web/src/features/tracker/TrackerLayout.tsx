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
        {/* 分頁自己捲，右邊的「開單」才一直看得到。要加分頁就加在這一層裡，順序照文件。 */}
        <div className={styles.tabs}>
          <Link to="/tracker" activeOptions={{exact: true, includeSearch: false}} className={styles.tab}>
            我的工作
          </Link>
          <Link to="/tracker/daily" className={styles.tab}>
            我的日報
          </Link>
          <Link to="/tracker/overview" className={styles.tab}>
            團隊總覽
          </Link>
          <Link to="/tracker/list" className={styles.tab}>
            清單
          </Link>
          {me.data?.canManagePeople ? (
            <Link to="/tracker/people" className={styles.tab}>
              人員
            </Link>
          ) : null}
        </div>
        <Link to="/tracker/new" className={styles.add}>
          ＋ 開單
        </Link>
      </nav>
      <Outlet />
    </div>
  )
}
