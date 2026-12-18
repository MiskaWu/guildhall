import {formatCapturedAt} from '../core/time.ts'
import {statusNotes, type Status} from '../core/status.ts'
import {Badge} from '../ui/index.ts'
import styles from './features.module.css'

/** 兩個旗標各自一條說明；最後確認時間另外列。 */
export function StatusNotes({status}: {status: Status}) {
  const notes = statusNotes(status)
  if (!notes.length && !status.checked) return null
  return (
    <ul className={styles.notes} aria-label="文件狀態">
      {notes.map((n) => (
        <li key={n.kind} data-kind={n.kind}>
          <Badge tone="warn">{n.label}</Badge> <span>{n.detail}</span>
        </li>
      ))}
      {status.checked ? <li className={styles.meta}>最後確認：{formatCapturedAt(status.checked)}</li> : null}
    </ul>
  )
}
