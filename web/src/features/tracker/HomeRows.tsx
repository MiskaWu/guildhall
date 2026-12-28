// 首頁的工單列：這是什麼、我現在要做什麼、為什麼要先做、什麼時候到期。電腦上是三欄，手機上變卡片，順序不變。
import type {TrackerHomeRow} from '../../api/index.ts'
import {isLate} from '../../core/tracker/lists.ts'
import {handoffTitle, nextStep} from '../../core/tracker/rowText.ts'
import {KindTag, RankBadge, ReasonTags, StateBadge} from './parts.tsx'
import {rowFrame, TicketLink} from './TicketRows.tsx'
import rowsStyles from './TicketRows.module.css'
import styles from './TrackerHomePage.module.css'

export function HomeRows({rows, label}: {rows: readonly TrackerHomeRow[]; label: string}) {
  const now = new Date()
  return (
    <div className={rowsStyles.card}>
      <div className={`${styles.columns} ${styles.head}`} aria-hidden="true">
        <span>工單</span>
        <span>目前需要做什麼</span>
        <span>優先原因／期限</span>
      </div>
      <ul className={rowsStyles.rows} aria-label={label}>
        {rows.map((t) => (
          <li key={t.id} {...rowFrame(t, now, styles.columns)}>
            <div className={styles.cell}>
              <span className={rowsStyles.marks}>
                <KindTag kind={t.kind} />
                <RankBadge rank={t.rank} />
                {t.unread ? (
                  <span className={styles.unread}>
                    <span aria-hidden="true">● </span>未讀
                  </span>
                ) : null}
              </span>
              <TicketLink row={t} />
            </div>
            <div className={styles.cell}>
              <StateBadge state={t.state} />
              <span className={rowsStyles.text}>{nextStep(t)}</span>
              {t.handoff ? (
                <p className={styles.handoff}>
                  <b>{handoffTitle(t)}：</b>
                  {t.handoff}
                </p>
              ) : null}
            </div>
            <div className={styles.cell}>
              <ReasonTags row={t} none={<span className={styles.quiet}>依排程處理</span>} />
              <span className={isLate(t, now) ? rowsStyles.late : styles.quiet}>{t.due ? `期限 ${t.due}` : '沒有期限'}</span>
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}
