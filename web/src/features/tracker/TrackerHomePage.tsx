import {useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import type {TrackerHome} from '../../api/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {LoadState} from './LoadState.tsx'
import pages from './pages.module.css'
import {trackerKey} from './queries.ts'
import {TicketRows} from './TicketRows.tsx'

const sections: {key: keyof TrackerHome; title: string}[] = [
  {key: 'mine', title: '輪到我處理'},
  {key: 'review', title: '等我驗收'},
  {key: 'waiting', title: '等別人'},
]

export function TrackerHomePage() {
  const {tracker} = useApi()
  const {subject} = useSession()
  // 回到首頁就要看到現在的狀況。
  const home = useQuery({queryKey: trackerKey(subject, 'home'), queryFn: ({signal}) => tracker.home(signal), staleTime: 0})
  return (
    <>
      <h1>首頁</h1>
      {home.data ? (
        sections.map(({key, title}) => (
          <section key={key} className={pages.section} aria-label={title}>
            <h2>
              {title} <span className={pages.muted}>{home.data[key].length}</span>
            </h2>
            {home.data[key].length ? <TicketRows rows={home.data[key]} label={`${title}的工單`} /> : <p className={pages.muted}>現在沒有事。</p>}
          </section>
        ))
      ) : (
        <LoadState error={home.error} retry={() => void home.refetch()} />
      )}
      <div className={pages.actions}>
        <Link to="/tracker/list" className={pages.tap}>
          看全部工單
        </Link>
      </div>
    </>
  )
}
