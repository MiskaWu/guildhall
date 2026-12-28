// 改工單的表單：按動作時要補的欄位，和「編輯」，是同一個表單。
import {useMutation} from '@tanstack/react-query'
import {useEffect, useRef, useState, type FormEvent} from 'react'
import {flushSync} from 'react-dom'
import {ApiError, type TrackerActInput, type TrackerField, type TrackerFields, type TrackerNeed, type TrackerRole, type TrackerTicket} from '../../api/index.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {askFor, fieldLabels, needLabels} from '../../core/tracker/labels.ts'
import {differenceSince, fieldsToSend, lockedFields, mustShowFirst, saidIn, setField, stillMissing, valuesOf, valueText, type Pending, type Snapshot} from '../../core/tracker/ticketMerge.ts'
import {toSend} from '../../core/tracker/said.ts'
import {seatClash, type ReviewCase} from '../../core/tracker/whyNot.ts'
import {Button, Form} from '../../ui/index.ts'
import {useSession} from '../session.tsx'
import {FieldInput} from './parts.tsx'
import {RichInput} from './RichInput.tsx'
import styles from './ticket.module.css'
import {useNameOf} from './ticketHooks.ts'

export type ChangeInput = {rev: number; fields: TrackerFields; note: string; mentions?: TrackerActInput['mentions']}

type Props = {
  ticket: TrackerTicket
  pending: Pending
  onChange: (change: (p: Pending) => Pending) => void
  /** 名稱，給輔助工具與標題。 */
  title: string
  /** 標題下面的說明，一行一句。 */
  hint?: readonly string[]
  fields: readonly TrackerField[]
  needs: readonly TrackerNeed[]
  noteLabel: string
  /** 說明那一格空著時的提示。 */
  notePlaceholder?: string
  /** 說明裡可以標註同事；改內容的原因不行（契約沒有）。 */
  tagging?: boolean
  /** 送出前的一句話：照現在選的人，按下去會怎樣。 */
  outcome?: (people: {assignee: string; assigneeChanged: boolean; reviewer: string; canPick: boolean}) => string
  submitLabel: string
  reviewerRoles?: readonly TrackerRole[]
  /** 這個動作會把單子送去驗收：按的人就是送驗的人，不能同時當驗收人。 */
  sending?: boolean
  /** 剛按出來的才搶焦點；重新開頁時還原的草稿不搶。 */
  autoFocus: boolean
  send: (input: ChangeInput) => Promise<TrackerTicket>
  onDone: (t: TrackerTicket) => void
  /** 重新讀這張單，讀不到就是 undefined。 */
  reload: () => Promise<TrackerTicket | undefined>
  /** 伺服器說還缺這些。 */
  onMissing?: (needs: TrackerNeed[]) => void
  onCancel: () => void
}

type Errors = Partial<Record<TrackerField | 'note', string>>

const emptyMessage = (n: TrackerNeed | 'title', noteLabel = '') => (n === 'note' ? `請寫${noteLabel}` : askFor(n))

export function TicketChangeForm({ticket, pending, onChange, title, hint, fields, needs, noteLabel, notePlaceholder, tagging, outcome, submitLabel, reviewerRoles, sending, autoFocus, send, onDone, reload, onMissing, onCancel}: Props) {
  const {subject: me} = useSession()
  const nameOf = useNameOf(ticket)
  const form = useRef<HTMLDivElement>(null)
  const [showMissing, setShowMissing] = useState(false)
  const [refused, setRefused] = useState<{message: string | null; fields: Errors}>({message: null, fields: {}})
  const stored = valuesOf(ticket)
  // 驗收人原本是我、而我正要送驗：這一欄要另外選，畫面上就是還沒選。
  const now = sending && stored.reviewer === me ? {...stored, reviewer: ''} : stored
  const needed = needs.filter((n) => n !== 'note')
  const allowed = [...new Set([...ticket.editable, ...needed])]
  const locked = lockedFields(pending, allowed)
  const shown = trackerContract.fields.filter((f) => fields.includes(f) || needed.some((n) => n === f) || (pending.mine[f] !== undefined && allowed.includes(f)))
  const noteRequired = needs.includes('note')

  const errors: Errors = {...refused.fields}
  if (showMissing) for (const n of stillMissing(pending, needs, now)) errors[n] = emptyMessage(n, noteLabel)
  const titleGone = pending.mine.title !== undefined && !pending.mine.title.trim()
  if (showMissing && titleGone) errors.title = emptyMessage('title')

  const picked = {assignee: pending.mine.assignee ?? now.assignee, reviewer: pending.mine.reviewer ?? now.reviewer}
  const review: ReviewCase = {me, assignee: picked.assignee, sender: sending ? me : (ticket.sender?.subject ?? ''), roles: reviewerRoles ?? trackerContract.roles}
  const clash = seatClash(picked, shown.includes('reviewer'))
  if (clash) errors[clash.field] = clash.why
  // 兩個人選成同一位時還不能送，不能說會交給他。
  const seat = (subject: string) => (subject ? nameOf(subject) : '')
  const result = outcome?.({assignee: seat(picked.assignee), assigneeChanged: picked.assignee !== stored.assignee, reviewer: clash ? '' : seat(picked.reviewer), canPick: shown.includes('reviewer')})

  const [grabFocus] = useState(autoFocus) // 只在剛打開時搶一次
  useEffect(() => {
    if (grabFocus) form.current?.querySelector<HTMLElement>('input, textarea, [role="combobox"]')?.focus()
  }, [grabFocus])

  // 第一個有問題的欄位拿到焦點，輔助工具才會讀出它的錯誤。
  const focusError = () => form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()

  const save = useMutation({
    mutationFn: send,
    onSuccess: onDone,
    async onError(e) {
      const code = e instanceof ApiError ? e.code : ''
      const details = e instanceof ApiError ? e : {missing: [], invalid: []}
      if (code === 'missing') onMissing?.(details.missing)
      const bad: Errors = Object.fromEntries(details.invalid.map((f) => [f, f === 'assignee' || f === 'reviewer' ? '不能選這個人，請換一位' : '這個內容不合規定']))
      if (code === 'self_review') bad[shown.includes('reviewer') ? 'reviewer' : 'assignee'] = e.message
      flushSync(() => {
        setShowMissing(code === 'missing')
        setRefused({message: e.message, fields: bad})
      })
      focusError()
      if (code === 'conflict' || code === 'unavailable_action' || code === 'forbidden') {
        const fresh = await reload()
        if (fresh) onChange((p) => ({...p, seen: fresh.rev}))
      }
    },
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (save.isPending) return
    if (mustShowFirst(pending, ticket)) return onChange((p) => ({...p, seen: ticket.rev}))
    flushSync(() => {
      setRefused({message: null, fields: {}})
      setShowMissing(true)
    })
    if (titleGone || clash || stillMissing(pending, needs, now).length) return focusError()
    const {text: note, mentions} = toSend(tagging ? saidIn(pending) : {text: pending.note, tags: []})
    const input = {rev: ticket.rev, fields: fieldsToSend(pending, ticket, allowed), note, ...(mentions ? {mentions} : {})}
    if (!needed.length && fields.length && !Object.keys(input.fields).length) return setRefused({message: '還沒有改任何欄位。', fields: {}})
    save.mutate(input)
  }

  const difference = differenceSince(pending.base, ticket, pending.mine)
  return (
    <div ref={form}>
      <Form className={styles.changeForm} aria-label={title} onSubmit={submit} noValidate>
        <div>
          <h2>{title}</h2>
          {hint?.map((line) => (
            <p key={line} className={styles.muted}>
              {line}
            </p>
          ))}
        </div>
        {difference ? (
          <ChangeNotice base={pending.base} ticket={ticket} mine={pending.mine} seen={pending.seen === ticket.rev} onTake={(f) => onChange((p) => setField(p, now, f, now[f]))} />
        ) : null}
        {locked.length ? (
          <div className={styles.notice} role="alert">
            <p>這些欄位現在不能改了，不會送出：</p>
            <ul>
              {locked.map((f) => (
                <li key={f} className={styles.prewrap}>
                  {fieldLabels[f]}（你打的是：{pending.mine[f]}）
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {shown.length ? (
          <div className={styles.inputs}>
            {shown.map((f) => (
              <div key={f} className={f === 'title' || valueIsLong(f) ? styles.wide : undefined}>
                <FieldInput
                  field={f}
                  review={review}
                  required={f === 'title' || needed.some((n) => n === f)}
                  value={pending.mine[f] ?? now[f]}
                  onChange={(v) => onChange((p) => setField(p, now, f, v))}
                  error={errors[f]}
                />
              </div>
            ))}
          </div>
        ) : null}
        <RichInput
          label={noteRequired ? noteLabel : `${noteLabel}（選填）`}
          rows={3}
          maxLength={trackerContract.noteMax}
          required={noteRequired}
          placeholder={notePlaceholder}
          tagging={tagging}
          said={saidIn(pending)}
          onSaid={({text, tags}) => onChange((p) => ({...p, note: text, tags}))}
          error={errors.note}
        />
        {refused.message && !(difference && save.error instanceof ApiError && save.error.code === 'conflict') ? (
          <p className={styles.alert} role="alert">
            沒有送出：{refused.message}
            {Object.keys(refused.fields).length ? `（${Object.keys(refused.fields).map((f) => needLabels[f as TrackerNeed] ?? fieldLabels[f as TrackerField]).join('、')}）` : ''}
          </p>
        ) : null}
        {result ? (
          <p className={styles.outcome} aria-live="polite">
            {result}
          </p>
        ) : null}
        <div className={styles.row}>
          <Button type="submit" variant="primary" disabled={save.isPending}>
            {save.isPending ? '送出中…' : submitLabel}
          </Button>
          <Button onClick={onCancel}>取消</Button>
        </div>
      </Form>
    </div>
  )
}

const valueIsLong = (f: TrackerField) => f === 'body' || f === 'steps' || f === 'actual' || f === 'expected' || f === 'acceptance'

type NoticeProps = {base: Snapshot; ticket: TrackerTicket; mine?: Pending['mine']; /** 送出時才知道變了：把焦點移過來。 */ seen: boolean; onTake?: (f: TrackerField) => void}

/** 使用者開始做之後，這張單變了什麼。 */
export function ChangeNotice({base, ticket, mine, seen, onTake}: NoticeProps) {
  const box = useRef<HTMLDivElement>(null)
  const nameOf = useNameOf(ticket)
  useEffect(() => {
    if (seen) box.current?.focus()
  }, [seen, ticket.rev])
  const difference = differenceSince(base, ticket, mine)
  if (!difference) return null
  const last = ticket.events.findLast((e) => e.kind === 'edited' || e.kind === 'moved')
  return (
    <div ref={box} className={styles.notice} role="alert" tabIndex={-1}>
      <p>
        <strong>{last ? `${last.actor.name} ` : ''}剛改過這張單。</strong>
        {mine ? '你打的字都還在，看過下面的差別再送出。' : '這次沒有送出，看過下面的差別再按一次。'}
      </p>
      <ul>
        {difference.state ? (
          <li>
            狀態：{difference.state.before} 改成 {difference.state.after}
          </li>
        ) : null}
        {difference.fields.map((c) => (
          <li key={c.field}>
            {fieldLabels[c.field]}
            {c.mine !== undefined ? <strong>（你也改了這一欄，送出會用你的）</strong> : null}：
            {valueIsLong(c.field) ? (
              <blockquote className={styles.quote}>{valueText(c.field, c.after)}</blockquote>
            ) : (
              `${valueText(c.field, c.before, nameOf)} 改成 ${valueText(c.field, c.after, nameOf)}`
            )}
            {c.mine !== undefined && onTake ? <Button onClick={() => onTake(c.field)}>{fieldLabels[c.field]}改用對方的</Button> : null}
          </li>
        ))}
      </ul>
    </div>
  )
}
