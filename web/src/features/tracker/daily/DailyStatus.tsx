import {useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {trackerKey} from '../queries.ts'
import styles from './daily.module.css'
import {clock} from './parts.tsx'

/** 「我的工作」最上面那一行：今天的日報交了沒。讀不到就不顯示，不擋其他內容。 */
export function DailyStatus() {
  const {tracker} = useApi()
  const {subject} = useSession()
  const {data} = useQuery({queryKey: trackerKey(subject, 'daily', 'status'), queryFn: ({signal}) => tracker.daily(undefined, signal), staleTime: 0})
  if (!data) return null
  const {mine} = data
  const [said, link] = mine?.submitted
    ? [`今天的日報已在 ${clock(mine.submitted, mine.day)} 提交。`, '看日報']
    : mine
      ? ['今天的日報還是草稿，還沒提交。', '繼續填寫']
      : ['今天的日報還沒寫。', '填寫日報']
  return (
    <p className={styles.status}>
      <span>{said}</span>
      <Link to="/tracker/daily" className={mine?.submitted ? styles.statusLink : styles.statusAction}>
        {link}
      </Link>
    </p>
  )
}
