import {getRouteApi, Link} from '@tanstack/react-router'
import {overviewTabs} from '../../../core/tracker/overview.ts'
import styles from './overview.module.css'
import {ProgressTab} from './ProgressTab.tsx'
import {QualityTab} from './QualityTab.tsx'

const route = getRouteApi('/tracker/overview')

export function OverviewPage() {
  const tab = route.useSearch().tab ?? 'people'
  return (
    <>
      <h1>團隊總覽</h1>
      <nav className={styles.tabs} aria-label="總覽分頁">
        {overviewTabs.map((t) => (
          <Link key={t.key} to="/tracker/overview" search={{tab: t.key}} className={styles.tab} aria-current={tab === t.key ? 'page' : undefined}>
            {t.title}
          </Link>
        ))}
      </nav>
      {tab === 'quality' ? <QualityTab /> : <ProgressTab />}
    </>
  )
}
