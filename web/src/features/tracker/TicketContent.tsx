// 工單內頁裡只負責顯示的部分：內容、欄位、附件、歷程。
import {useMutation} from '@tanstack/react-query'
import {useRef} from 'react'
import {ApiError, type TrackerEvent, type TrackerField, type TrackerFile, type TrackerTicket} from '../../api/index.ts'
import {initialOf} from '../../core/people.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {isOverdue} from '../../core/tracker/due.ts'
import {fieldLabels} from '../../core/tracker/labels.ts'
import {valuesOf, valueText} from '../../core/tracker/ticketMerge.ts'
import {eventSentence, filesByEvent, splitLinks} from '../../core/tracker/ticketText.ts'
import {fileRules, fileWhy} from '../../core/tracker/whyNot.ts'
import {Avatar, Button} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {PersonName} from './parts.tsx'
import styles from './ticket.module.css'
import {useTicketCache, type Upload} from './ticketHooks.ts'

const time = (iso: string) => <time dateTime={iso}>{formatCapturedAt(iso, 'Asia/Taipei')}</time>

/** 純文字，保留換行，網址可以點。 */
function PlainText({text}: {text: string}) {
  return (
    <p className={styles.prewrap}>
      {splitLinks(text).map((p, i) =>
        p.link ? (
          <a key={i} href={p.text} target="_blank" rel="noopener noreferrer">
            {p.text}
          </a>
        ) : (
          p.text
        ),
      )}
    </p>
  )
}

const longFields = ['body', 'steps', 'actual', 'expected', 'acceptance'] as const

export function TicketBody({ticket}: {ticket: TrackerTicket}) {
  const filled = longFields.filter((f) => ticket[f])
  return (
    <section className={styles.card} aria-label="內容">
      {filled.length ? null : <p className={styles.muted}>沒有寫說明。</p>}
      {filled.map((f) => (
        <div key={f}>
          <h2 className={styles.label}>{fieldLabels[f]}</h2>
          <PlainText text={ticket[f]} />
        </div>
      ))}
    </section>
  )
}

const always: readonly TrackerField[] = ['priority', 'due', 'assignee', 'reviewer']
const people = ['assignee', 'reviewer'] as const

/** 有值的、我能改的，和每張單都該看得到的欄位才列出來；沒有的欄位不佔位子。 */
export function TicketFacts({ticket}: {ticket: TrackerTicket}) {
  const values = valuesOf(ticket)
  const overdue = !ticket.closed && isOverdue(ticket.due, new Date())
  const rest = trackerContract.fields.filter(
    (f) => f !== 'title' && !longFields.some((x) => x === f) && !people.some((x) => x === f) && (values[f] || always.includes(f) || ticket.editable.includes(f)),
  )
  return (
    <aside className={`${styles.card} ${styles.facts}`} aria-label="欄位">
      <dl>
        {people.map((f) => (
          <div key={f}>
            <dt>{fieldLabels[f]}</dt>
            <dd>
              <PersonName who={ticket[f]} />
            </dd>
          </div>
        ))}
        <div>
          <dt>回報者</dt>
          <dd>{ticket.reporter.name}</dd>
        </div>
        {rest.map((f) => (
          <div key={f}>
            <dt>{fieldLabels[f]}</dt>
            <dd className={values[f] ? undefined : styles.muted}>
              {values[f] ? valueText(f, values[f]) : '未填'}
              {f === 'due' && overdue ? <strong className={styles.alert}>（已過期）</strong> : null}
            </dd>
          </div>
        ))}
        <div>
          <dt>開單</dt>
          <dd>{time(ticket.created)}</dd>
        </div>
        <div>
          <dt>更新</dt>
          <dd>{time(ticket.updated)}</dd>
        </div>
        {ticket.closed ? (
          <div>
            <dt>結束</dt>
            <dd>{time(ticket.closed)}</dd>
          </div>
        ) : null}
      </dl>
    </aside>
  )
}

function Media({file}: {file: TrackerFile}) {
  const {tracker} = useApi()
  const src = tracker.fileUrl(file.id)
  if (file.type.startsWith('video/')) return <video className={styles.media} src={src} controls preload="metadata" aria-label={file.name} />
  return (
    <a href={src} target="_blank" rel="noopener noreferrer" className={styles.mediaLink}>
      <img className={styles.media} src={src} alt={file.name} loading="lazy" />
    </a>
  )
}

const sizeText = (bytes: number) => (bytes < 1024 * 1024 ? `${Math.max(1, Math.round(bytes / 1024))} KiB` : `${(bytes / 1024 / 1024).toFixed(1)} MiB`)

type FilesProps = {ticket: TrackerTicket; uploads: Upload[]; onAdd: (files: File[]) => void; onRetry: (u: Upload) => void; onDrop: (key: number) => void}

export function TicketFiles({ticket, uploads, onAdd, onRetry, onDrop}: FilesProps) {
  const {tracker} = useApi()
  const cache = useTicketCache(ticket.id)
  const input = useRef<HTMLInputElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const remove = useMutation({
    mutationFn: (f: TrackerFile) => tracker.removeFile(f.id),
    async onSuccess(_, f) {
      await cache.patch((t) => ({...t, files: t.files.filter((x) => x.id !== f.id)}))
      heading.current?.focus() // 剛才那顆按鈕不見了
    },
    onError: (e) => {
      if (e instanceof ApiError && (e.status === 403 || e.status === 404)) cache.reread()
    },
  })
  const open = ticket.state.category !== 'closed' // 已結束的單連附件也不能加（規則 13）
  if (!open && !ticket.files.length && !uploads.length) return null
  return (
    <section className={styles.card} aria-label="附件">
      <div className={styles.head}>
        <h2 ref={heading} tabIndex={-1}>
          附件{ticket.files.length ? `（${ticket.files.length}）` : ''}
        </h2>
        {open ? <Button onClick={() => input.current?.click()}>加附件</Button> : null}
      </div>
      {open ? (
        <>
          <input
            ref={input}
            type="file"
            multiple
            hidden
            aria-label="選擇附件"
            accept={trackerContract.fileTypes.join(',')}
            onChange={(e) => {
              onAdd([...(e.target.files ?? [])])
              e.target.value = '' // 同一個檔案可以再選一次
            }}
          />
          <p className={styles.muted}>截圖可以直接在這一頁貼上，檔案也可以拖進來。{fileRules}</p>
          {ticket.files.some((f) => !f.removable) ? <p className={styles.muted}>{fileWhy.notYours}</p> : null}
        </>
      ) : (
        <p className={styles.muted}>{fileWhy.closed}</p>
      )}
      {uploads.length ? (
        <ul className={styles.uploads} aria-label="上傳中的附件">
          {uploads.map((u) => (
            <li key={u.key}>
              <span className={styles.fileName}>{u.file.name}</span>
              {u.error ? (
                <>
                  <span className={styles.alert} role="alert">
                    沒有加上：{u.error.message}
                  </span>
                  {u.error.retry ? <Button onClick={() => onRetry(u)}>再試一次</Button> : null}
                  <Button onClick={() => onDrop(u.key)}>知道了</Button>
                </>
              ) : (
                <span role="status">上傳中…</span>
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {remove.error ? (
        <p className={styles.alert} role="alert">
          沒有移除：{remove.error.message}
        </p>
      ) : null}
      {ticket.files.length ? (
        <ul className={styles.files} aria-label="附件清單">
          {ticket.files.map((f) => (
            <li key={f.id}>
              <a href={tracker.fileUrl(f.id)} target="_blank" rel="noopener noreferrer" className={styles.fileName}>
                {f.name}
              </a>
              <span className={styles.muted}>
                {sizeText(f.size)}，{f.addedBy.name}
              </span>
              {f.removable ? (
                <Button
                  aria-label={`移除附件 ${f.name}`}
                  disabled={remove.isPending}
                  onClick={() => {
                    if (window.confirm(`移除「${f.name}」？移除後大家都打不開。`)) remove.mutate(f)
                  }}
                >
                  移除
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

/** 最新的在最上面，緊接在回覆框下方。 */
export function TicketTimeline({ticket}: {ticket: TrackerTicket}) {
  const files = filesByEvent(ticket.events, ticket.files)
  return (
    <ol className={styles.timeline} aria-label="歷程，新的在前">
      {ticket.events.toReversed().map((e) => {
        const file = files.get(e.id)
        return (
          <li key={e.id}>
            <Avatar initial={initialOf(e.actor.name)} size={32} />
            <div className={styles.entry}>
              <p>
                <strong>{e.actor.name}</strong> {eventSentence(e)} <span className={styles.muted}>{time(e.at)}</span>
              </p>
              {e.note && e.kind !== 'file_added' && e.kind !== 'file_removed' ? <PlainText text={e.note} /> : null}
              {e.changes.length ? <Changes event={e} /> : null}
              {file ? <Media file={file} /> : null}
              {e.kind === 'file_added' && !file ? <p className={styles.muted}>這個附件已經移除。</p> : null}
            </div>
          </li>
        )
      })}
    </ol>
  )
}

const isLong = (s: string) => s.length > 60 || s.includes('\n')

function Changes({event}: {event: TrackerEvent}) {
  return (
    <ul className={styles.changes}>
      {event.changes.map((c) => (
        <li key={c.field}>
          {isLong(c.before) || isLong(c.after) ? (
            <details>
              <summary>{fieldLabels[c.field]}：看修改前後</summary>
              <p className={styles.label}>修改前</p>
              <blockquote className={styles.quote}>{valueText(c.field, c.before)}</blockquote>
              <p className={styles.label}>修改後</p>
              <blockquote className={styles.quote}>{valueText(c.field, c.after)}</blockquote>
            </details>
          ) : (
            `${fieldLabels[c.field]}：${valueText(c.field, c.before)} 改成 ${valueText(c.field, c.after)}`
          )}
        </li>
      ))}
    </ul>
  )
}
