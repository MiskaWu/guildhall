import {formatCapturedAt} from '../core/time.ts'
import {statusNotes, type Status, type StatusKind} from '../core/status.ts'
import {Badge, type BadgeTone} from '../ui/index.ts'
import styles from './features.module.css'

const tone: Record<StatusKind, BadgeTone> = {ok: 'ok', missing: 'bad', restored: 'warn'}

/** 搜尋結果裡的小標籤：每個成立的狀態一個，兩個旗標都沒有就是「正常」。 */
export function StatusChips({status}: {status: Pick<Status, 'missing' | 'restored'>}) {
  return (
    <span className={styles.row} aria-label="文件狀態">
      {statusNotes(status).map((n) => (
        <Badge key={n.kind} tone={tone[n.kind]}>
          {n.label}
        </Badge>
      ))}
    </span>
  )
}

/** 文件頁上的說明：每個狀態一張，各自一句話；正常時可以附上原連結。 */
export function StatusBanners({status, originalUrl}: {status: Status; originalUrl?: string | null}) {
  const notes = statusNotes(status)
  return (
    <div className={styles.versionRow} style={{flexDirection: 'column', alignItems: 'stretch'}} aria-label="文件狀態">
      {notes.map((n) => (
        <div key={n.kind} role="status" data-kind={n.kind} className={`${styles.card} ${styles.notice} ${styles['notice' + n.kind]}`}>
          <Badge tone={tone[n.kind]}>{n.label}</Badge>
          <p>{n.detail}</p>
          {n.kind === 'ok' && originalUrl ? (
            <a href={originalUrl} target="_blank" rel="noreferrer noopener" className={`${styles.small} ${styles.tap}`}>
              開啟原連結
            </a>
          ) : null}
        </div>
      ))}
      {status.checked ? <p className={`${styles.muted} ${styles.small}`}>最後確認：{formatCapturedAt(status.checked)}</p> : null}
    </div>
  )
}
