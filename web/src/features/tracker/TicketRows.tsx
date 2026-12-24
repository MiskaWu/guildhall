// 首頁與清單共用的工單列。整列是一個連結。
import {Link} from '@tanstack/react-router'
import type {TrackerRow} from '../../api/index.ts'
import {dueText, localDate} from '../../core/tracker/lists.ts'
import {RankBadge, StateBadge, TurnText} from './parts.tsx'
import styles from './TicketRows.module.css'

export function TicketRows({rows, label}: {rows: readonly TrackerRow[]; label: string}) {
  const today = localDate(new Date())
  return (
    <ul className={styles.rows} aria-label={label}>
      {rows.map((t) => {
        const due = dueText(t.due, t.state.category, today)
        return (
          <li key={t.id}>
            <Link to="/tracker/$id" params={{id: String(t.id)}} className={styles.row}>
              <span className={styles.head}>
                <span className={styles.number}>#{t.id}</span>
                <span className={styles.title}>{t.title}</span>
              </span>
              <span className={styles.meta}>
                <StateBadge state={t.state} />
                <RankBadge rank={t.rank} />
                <TurnText turn={t.turn} />
                <span className={due.overdue ? styles.overdue : undefined}>{due.text}</span>
              </span>
            </Link>
          </li>
        )
      })}
    </ul>
  )
}
