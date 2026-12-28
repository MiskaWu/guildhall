import {useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import type {ReactNode} from 'react'
import {categoryLabels} from '../../../core/tracker/labels.ts'
import {rankKeys, severeSentence, share, weekName} from '../../../core/tracker/overview.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {LoadState} from '../LoadState.tsx'
import {RankBadge, StateBadge} from '../parts.tsx'
import {trackerKey} from '../queries.ts'
import styles from './overview.module.css'

/** 一條長條。長度只是輔助，名稱與數字都寫在旁邊。 */
function Bar({value, max, second = false}: {value: number; max: number; second?: boolean}) {
  return (
    <span className={styles.track} aria-hidden="true">
      <span className={second ? styles.fill2 : styles.fill} style={{width: `${share(value, max)}%`}} />
    </span>
  )
}

function Section({title, how, children}: {title: string; how: string; children: ReactNode}) {
  return (
    <section className={styles.card} aria-label={title}>
      <h2>{title}</h2>
      <p className={styles.lead}>{how}</p>
      {children}
    </section>
  )
}

export function QualityTab() {
  const {tracker} = useApi()
  const {subject} = useSession()
  const quality = useQuery({queryKey: trackerKey(subject, 'overview', 'quality'), queryFn: ({signal}) => tracker.qualityOverview(signal)})
  if (!quality.data) return <LoadState error={quality.error} retry={() => void quality.refetch()} />
  const {ranks, stays, weeks, sentBack} = quality.data
  const mostRank = Math.max(...rankKeys.map((r) => ranks[r]))
  const longest = Math.max(...stays.map((s) => s.median))
  const busiest = Math.max(...weeks.flatMap((w) => [w.opened, w.closed]))
  return (
    <>
      <p className={styles.lead}>統計範圍：只有 Bug。</p>
      <p className={styles.headline}>{severeSentence(ranks)}</p>
      <div className={styles.cards}>
        <Section title="未結案的等級分布" how="現在還沒結案的 Bug，一個等級一條。">
          <ul className={styles.bars}>
            {rankKeys.map((r) => (
              <li key={r}>
                <span className={styles.label}>{r === 'none' ? '未定' : <RankBadge rank={r} />}</span>
                <Bar value={ranks[r]} max={mostRank} />
                {ranks[r] && r !== 'none' ? (
                  <Link to="/tracker/list" search={{kind: 'bug', rank: r}} className={styles.count} aria-label={`${r} 級 ${ranks[r]} 張`}>
                    {ranks[r]} 張
                  </Link>
                ) : (
                  <span className={styles.count}>{ranks[r]} 張</span>
                )}
              </li>
            ))}
          </ul>
        </Section>
        <Section title="停在各分類多久" how="現在停在這個分類的 Bug，已經在目前狀態待了幾天。長條是中間值：有一半的單不超過這個天數。">
          <ul className={styles.stays}>
            {stays.map((s) => (
              <li key={s.category}>
                <span className={styles.label}>{categoryLabels[s.category]}</span>
                <Bar value={s.median} max={longest} />
                <span className={styles.figure}>{s.count ? `中間值 ${s.median} 天・最久 ${s.worst} 天・${s.count} 張` : '沒有單'}</span>
              </li>
            ))}
          </ul>
        </Section>
        <Section title="近四週新開與結案" how="週一到週日（台北時間），含本週。結案算的是現在仍結案、最後一次在那一週結案的 Bug（含不處理）；重開的不算。">
          <ul className={styles.weeks}>
            {weeks.map((w) => (
              <li key={w.start}>
                <span className={styles.label}>{weekName(w.start)}</span>
                <span className={styles.pair}>
                  <Bar value={w.opened} max={busiest} />
                  <span className={styles.figure}>新開 {w.opened}</span>
                  <Bar value={w.closed} max={busiest} second />
                  <span className={styles.figure}>結案 {w.closed}</span>
                </span>
              </li>
            ))}
          </ul>
        </Section>
        <Section title="退回次數多的 Bug" how="進到「退回」分類的次數，含重開；已結案的也列。最多十張。">
          {sentBack.length ? (
            <ol className={styles.back}>
              {sentBack.map((b) => (
                <li key={b.id}>
                  <Link to="/tracker/$id" params={{id: String(b.id)}} className={styles.ticket}>
                    <span className={styles.ticketTitle}>
                      #{b.id} {b.title}
                    </span>
                  </Link>
                  <StateBadge state={b.state} />
                  <span className={styles.figure}>退回 {b.times} 次</span>
                </li>
              ))}
            </ol>
          ) : (
            <p className={styles.empty}>還沒有 Bug 被退回過。</p>
          )}
        </Section>
      </div>
    </>
  )
}
