// 工單內頁裡只負責顯示的部分：內容、欄位、附件、歷程。
import {useMutation} from '@tanstack/react-query'
import {useRef} from 'react'
import {ApiError, type TrackerEvent, type TrackerField, type TrackerFile, type TrackerState, type TrackerTicket} from '../../api/index.ts'
import {initialOf} from '../../core/people.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {fieldLabels} from '../../core/tracker/labels.ts'
import {valuesOf, valueText} from '../../core/tracker/ticketMerge.ts'
import {categoryFinder, eventSentence, eventTag, filesByEvent, isReviewEvent, splitLinks} from '../../core/tracker/ticketText.ts'
import {fileRules, fileWhy} from '../../core/tracker/whyNot.ts'
import {Avatar, Button} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {PersonName, RankBadge, StateBadge, Tag} from './parts.tsx'
import styles from './ticket.module.css'
import {useTicketCache, type Upload} from './ticketHooks.ts'

export const EventTime = ({at}: {at: string}) => <time dateTime={at}>{formatCapturedAt(at, 'Asia/Taipei')}</time>

/** 純文字，保留換行，網址可以點。 */
export function PlainText({text}: {text: string}) {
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
/** Bug 的三段各有一個顏色，一眼分得出來；其他的照一般文字。 */
const partClass: Partial<Record<(typeof longFields)[number], string>> = {steps: styles.steps, actual: styles.actual, expected: styles.expected}

export function TicketBody({ticket}: {ticket: TrackerTicket}) {
  const filled = longFields.filter((f) => ticket[f])
  return (
    <section className={styles.card} aria-label="內容">
      {filled.length ? null : <p className={styles.muted}>沒有寫說明。</p>}
      {filled.map((f) => (
        <div key={f} className={partClass[f] ? `${styles.part} ${partClass[f]}` : styles.text}>
          <h2>{fieldLabels[f]}</h2>
          <PlainText text={ticket[f]} />
        </div>
      ))}
    </section>
  )
}

/** 另外擺在上面的，不進「更多資訊」。 */
const upFront: readonly TrackerField[] = ['title', 'assignee', 'reviewer', 'rank', 'priority', 'due', ...longFields]

/** 上面是誰在處理、多急；其他有值的、和我能改但還沒填的，收進「更多資訊」。 */
export function TicketFacts({ticket}: {ticket: TrackerTicket}) {
  const values = valuesOf(ticket)
  const rest = trackerContract.fields.filter((f) => !upFront.includes(f) && (values[f] || ticket.editable.includes(f)))
  const value = (f: TrackerField) => (values[f] ? valueText(f, values[f]) : <span className={styles.muted}>未填</span>)
  return (
    <aside className={`${styles.card} ${styles.facts}`} aria-label="欄位">
      <h2>工單資訊</h2>
      <dl className={styles.seats}>
        <div>
          <dt>狀態</dt>
          <dd>
            <StateBadge state={ticket.state} />
          </dd>
        </div>
        <div>
          <dt>{fieldLabels.assignee}</dt>
          <dd>
            <PersonName who={ticket.assignee} />
          </dd>
        </div>
        <div>
          <dt>{fieldLabels.reviewer}</dt>
          <dd>
            <PersonName who={ticket.reviewer} />
          </dd>
        </div>
      </dl>
      <dl className={styles.urgency}>
        {ticket.rank || ticket.editable.includes('rank') ? (
          <div>
            <dt>{fieldLabels.rank}</dt>
            <dd>{ticket.rank ? <RankBadge rank={ticket.rank} /> : value('rank')}</dd>
          </div>
        ) : null}
        <div>
          <dt>{fieldLabels.priority}</dt>
          <dd className={ticket.priority === 'high' ? styles.high : undefined}>{value('priority')}</dd>
        </div>
        <div>
          <dt>{fieldLabels.due}</dt>
          <dd>{value('due')}</dd>
        </div>
      </dl>
      <details className={styles.more}>
        <summary>更多資訊</summary>
        <dl className={styles.rest}>
          {rest.map((f) => (
            <div key={f}>
              <dt>{fieldLabels[f]}</dt>
              <dd>{value(f)}</dd>
            </div>
          ))}
          <div>
            <dt>更新</dt>
            <dd>
              <EventTime at={ticket.updated} />
            </dd>
          </div>
          {ticket.closed ? (
            <div>
              <dt>結束</dt>
              <dd>
                <EventTime at={ticket.closed} />
              </dd>
            </div>
          ) : null}
        </dl>
      </details>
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
      <div className={styles.fileHead}>
        <h2 ref={heading} tabIndex={-1}>
          附件 <span className={styles.count}>{ticket.files.length}</span>
        </h2>
        {open ? (
          <>
            <details className={styles.rules}>
              <summary>怎麼加、收哪些檔案</summary>
              <p className={styles.muted}>截圖可以直接在這一頁貼上，檔案也可以拖進來。{fileRules}</p>
            </details>
            <Button onClick={() => input.current?.click()}>加附件</Button>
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
          </>
        ) : null}
      </div>
      {open ? null : <p className={styles.muted}>{fileWhy.closed}</p>}
      {open && ticket.files.some((f) => !f.removable) ? <p className={styles.muted}>{fileWhy.notYours}</p> : null}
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

export type TimelineView = 'all' | 'review'
type TimelineProps = {ticket: TrackerTicket; /** 這個類型的所有狀態。 */ states: readonly TrackerState[]; view: TimelineView; onView: (view: TimelineView) => void}

/** 最新的在最上面，緊接在回覆框下方。單子長了以後，可以只看送驗與驗收那幾筆。 */
export function TicketTimeline({ticket, states, view, onView}: TimelineProps) {
  const categoryOf = categoryFinder([...states, ...ticket.actions.map((a) => a.to), ticket.state])
  const files = filesByEvent(ticket.events, ticket.files)
  const reviews = ticket.events.filter((e) => isReviewEvent(e, categoryOf))
  const shown = view === 'all' ? ticket.events : reviews
  return (
    <>
      <div className={styles.views} role="group" aria-label="歷程要看哪些">
        {([
          ['all', '全部', ticket.events.length],
          ['review', '送驗與驗收', reviews.length],
        ] as const).map(([key, name, count]) => (
          <button key={key} type="button" className={styles.view} aria-pressed={view === key} onClick={() => onView(key)}>
            {name}（{count}）
          </button>
        ))}
      </div>
      {shown.length ? null : <p className={styles.muted}>還沒有送驗或驗收的紀錄。</p>}
      <ol className={styles.timeline} aria-label="歷程，新的在前">
        {shown.toReversed().map((e) => {
          const file = files.get(e.id)
          const tag = eventTag(e, categoryOf)
          return (
            <li key={e.id}>
              <Avatar initial={initialOf(e.actor.name)} size={32} />
              <div className={styles.entry}>
                <p className={styles.entryHead}>
                  <strong>{e.actor.name}</strong> <Tag tone={tag.category && `state-${tag.category}`}>{tag.text}</Tag>{' '}
                  <span className={styles.when}>
                    <EventTime at={e.at} />
                  </span>
                </p>
                {e.kind === 'commented' ? null : <p className={styles.muted}>{eventSentence(e)}</p>}
                {e.note && e.kind !== 'file_added' && e.kind !== 'file_removed' ? <PlainText text={e.note} /> : null}
                {e.changes.length ? <Changes event={e} /> : null}
                {file ? <Media file={file} /> : null}
                {e.kind === 'file_added' && !file ? <p className={styles.muted}>這個附件已經移除。</p> : null}
              </div>
            </li>
          )
        })}
      </ol>
    </>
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
