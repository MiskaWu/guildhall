// 清單上方的四個數字，按了就是篩選。數字是全部工單的，不跟著下面的條件變。
import {useQuery} from '@tanstack/react-query'
import {activeCard, cards, toggleCard} from '../../core/tracker/listTools.ts'
import type {ListQuery} from '../../core/tracker/listQuery.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import styles from './ListCards.module.css'
import {trackerKey} from './queries.ts'

export function ListCards({query, onChange}: {query: ListQuery; onChange: (query: ListQuery) => void}) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const counts = useQuery({queryKey: trackerKey(subject, 'counts'), queryFn: ({signal}) => tracker.counts(signal), staleTime: 0})
  const active = activeCard(query)
  return (
    <section aria-label="全部工單的數字" className={styles.section}>
      <div className={styles.cards}>
        {cards.map(({key, title}) => (
          <button key={key} type="button" aria-pressed={key === active} className={`${styles.card} ${styles[key]}`} onClick={() => onChange(toggleCard(query, key))}>
            <span className={styles.title}>{title}</span>
            {/* 讀不到數字時照樣可以篩選。 */}
            <span className={styles.number}>{counts.data?.[key] ?? (counts.isError ? '—' : '…')}</span>
            <span className={styles.hint} aria-hidden="true">
              {key === active ? '✓ 目前檢視' : '查看工單 →'}
            </span>
          </button>
        ))}
      </div>
      <p className={styles.note}>數字是全部工單的，不受下面的條件影響；同一張單可能算在好幾項裡。</p>
    </section>
  )
}
