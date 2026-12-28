import {useInfiniteQuery} from '@tanstack/react-query'
import {dayText} from '../../../core/tracker/daily.ts'
import {dailyWhy} from '../../../core/tracker/whyNot.ts'
import {Button} from '../../../ui/index.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {LoadState} from '../LoadState.tsx'
import {trackerKey} from '../queries.ts'
import styles from './daily.module.css'
import {DailyForm} from './DailyForm.tsx'
import {DailyNav, DailyRow} from './parts.tsx'

export function MyDailyPage() {
  const {tracker} = useApi()
  const {subject} = useSession()
  // 換日、別的分頁存過，都靠回到這一頁時重問才知道。
  const list = useInfiniteQuery({
    queryKey: trackerKey(subject, 'daily', 'mine'),
    queryFn: ({pageParam, signal}) => tracker.daily(pageParam, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.next ?? undefined,
    staleTime: 0,
  })
  const now = list.data?.pages[0]
  const past = list.data?.pages.flatMap((p) => p.past) ?? []
  return (
    <>
      <h1>我的日報</h1>
      <DailyNav />
      {now ? (
        <div className={styles.columns}>
          <DailyForm now={now} past={past} refresh={async () => (await list.refetch()).data?.pages[0]} />
          <section className={styles.card} aria-labelledby="past-dailies">
            <h2 id="past-dailies">過去的日報</h2>
            {past.length ? (
              <>
                <p className={styles.quiet}>{dailyWhy.past}</p>
                <ul className={styles.rows}>
                  {past.map((d) => (
                    <li key={d.day}>
                      <DailyRow name={dayText(d.day)} daily={d} note={d.submitted ? null : <span className={styles.quiet}>草稿，沒有提交</span>} />
                    </li>
                  ))}
                </ul>
                {list.hasNextPage ? (
                  <Button className={styles.fit} disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
                    {list.isFetchingNextPage ? '載入中…' : '看更早的'}
                  </Button>
                ) : null}
              </>
            ) : (
              <p className={styles.quiet}>還沒有過去的日報。</p>
            )}
          </section>
        </div>
      ) : (
        <LoadState error={list.error} retry={() => void list.refetch()} />
      )}
    </>
  )
}
