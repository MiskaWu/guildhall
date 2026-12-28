import {useMutation} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {useRef, useState, type FormEvent, type KeyboardEvent} from 'react'
import {ApiError, type TrackerAction, type TrackerNeed, type TrackerTicket} from '../../api/index.ts'
import {shouldSubmitOnEnter} from '../../core/ime.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {fieldLabels, needLabels} from '../../core/tracker/labels.ts'
import {hasDraft, replyIn, withReply, type Draft} from '../../core/tracker/ticketDraft.ts'
import {parseTicketId} from '../../core/tracker/ticketId.ts'
import {join, nothingSaid, toSend, trimmed, type Said} from '../../core/tracker/said.ts'
import {differenceSince, hasContent, saidIn, snapshotOf, startPending, valueText, type Pending, type Snapshot} from '../../core/tracker/ticketMerge.ts'
import {latestHandoff, notePrompt, outcomeText, sendsToReview, submitText, turnSentence} from '../../core/tracker/ticketText.ts'
import {lockedInEdit, whyNot} from '../../core/tracker/whyNot.ts'
import {Button, Form} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {useUnsavedGuard} from '../unsaved.tsx'
import {KindTag, ReasonTags} from './parts.tsx'
import {useTrackerFlow} from './queries.ts'
import {ChangeNotice, TicketChangeForm, type ChangeInput} from './TicketChangeForm.tsx'
import {RichInput} from './RichInput.tsx'
import {RichText} from './RichText.tsx'
import {EventTime, TicketBody, TicketFacts, TicketFiles, TicketTimeline, type TimelineView} from './TicketContent.tsx'
import {TicketLinks} from './TicketLinks.tsx'
import {useDraft, useFileIntake, useNameOf, useTicket, useTicketCache, useUploads} from './ticketHooks.ts'
import styles from './ticket.module.css'
import {useReadTicket} from './useReadTicket.ts'

const route = getRouteApi('/tracker/$id')

export function TicketPage() {
  const id = parseTicketId(route.useParams().id)
  return id === null ? <p>找不到這張工單。</p> : <Loader key={id} id={id} />
}

function Loader({id}: {id: number}) {
  const ticket = useTicket(id)
  useReadTicket(ticket.data)
  if (ticket.data) return <TicketView ticket={ticket.data} reload={async () => (await ticket.refetch()).data} />
  if (ticket.isPending) return <p className={styles.muted}>載入中…</p>
  if (ticket.error instanceof ApiError && ticket.error.status === 404) return <p>找不到這張工單。</p>
  return (
    <div role="alert" className={styles.card}>
      <p>打不開這張工單：{ticket.error.message}</p>
      <div>
        <Button onClick={() => void ticket.refetch()}>重試</Button>
      </div>
    </div>
  )
}

type ViewProps = {ticket: TrackerTicket; reload: () => Promise<TrackerTicket | undefined>}
const discard = () => window.confirm('打好的內容會丟掉，確定嗎？')

function TicketView({ticket, reload}: ViewProps) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const cache = useTicketCache(ticket.id)
  const flow = useTrackerFlow()
  const kind = flow.data?.find((k) => k.kind === ticket.kind)
  const root = useRef<HTMLElement>(null)
  const {draft, stored, update} = useDraft(ticket.id)
  const [said, setSaid] = useState('') // 做完一件事之後說一聲
  const [opened, setOpened] = useState(false) // 這次造訪有按開過表單
  const [view, setView] = useState<TimelineView>('all')
  const [extra, setExtra] = useState<{key: string; needs: TrackerNeed[]} | null>(null)
  const [refused, setRefused] = useState<{base: Snapshot; message: string; conflict: boolean} | null>(null)
  const files = useUploads(ticket.id, (f) => {
    setSaid(`已加上附件 ${f.name}`)
    setView('all')
  })
  const closed = ticket.state.category === 'closed'
  const dragging = useFileIntake((list) => (closed ? setSaid('這張單已經結束，不能再加附件。') : files.add(list)))
  useUnsavedGuard((hasDraft(draft) && !stored) || files.uploads.length > 0)

  const focusOn = (selector: string) => root.current?.querySelector<HTMLElement>(selector)?.focus()
  const setAct = (change: (p: Pending) => Pending) => update((d) => (d.act ? {...d, act: {...d.act, ...change(d.act)}} : d))
  const setEdit = (change: (p: Pending) => Pending) => update((d) => (d.edit ? {...d, edit: change(d.edit)} : d))

  const needsOf = (a: TrackerAction) => [...new Set([...a.needs, ...(extra?.key === a.key ? extra.needs : [])])]
  const act = draft.act
  const acting = act && ticket.actions.find((a) => a.key === act.key)
  const move = acting && {from: ticket.state.category, action: acting}
  const handoff = latestHandoff(ticket)

  const done = async (t: TrackerTicket, message: string) => {
    await cache.replace(t)
    setRefused(null)
    setExtra(null)
    setSaid(message)
    focusOn('[data-turn]') // 剛才按的按鈕多半不見了
  }

  const openAct = (a: TrackerAction) => {
    setOpened(true)
    setRefused(null)
    // 換一個動作時，已經打好的說明帶過去。
    update((d) => ({...d, act: {...startPending(ticket, d.act?.note, d.act?.tags), key: a.key, name: a.name}}))
  }
  const closeAct = () => {
    if (!act || (hasContent(act) && !discard())) return
    update((d) => ({...d, act: null}))
    focusOn(`[data-action="${act.key}"]`)
  }

  // 什麼都不缺的動作，按下就送。
  const direct = useMutation({
    mutationFn: (a: TrackerAction) => tracker.act(ticket.id, a.key, {rev: ticket.rev}),
    onMutate: () => {
      setRefused(null)
      return snapshotOf(ticket)
    },
    onSuccess: (t, a) => done(t, `已按「${a.name}」`),
    async onError(e, a, base) {
      if (e instanceof ApiError && e.code === 'missing') {
        setExtra({key: a.key, needs: e.missing})
        return openAct(a)
      }
      const conflict = e instanceof ApiError && e.code === 'conflict'
      if (e instanceof ApiError && (e.status === 409 || e.status === 403)) await reload()
      if (base) setRefused({base, message: e.message, conflict})
    },
  })

  const press = (a: TrackerAction) => {
    if (act?.key === a.key) closeAct()
    else if (needsOf(a).length) openAct(a)
    else if (!direct.isPending) direct.mutate(a)
  }

  const canEdit = ticket.editable.length > 0
  const toggleEdit = () => {
    if (!draft.edit) {
      setOpened(true)
      return update((d) => ({...d, edit: startPending(ticket)}))
    }
    if (hasContent(draft.edit) && !discard()) return
    update((d) => ({...d, edit: null}))
    focusOn('[data-edit]')
  }

  const keepAsReply = (said: Said, clear: Partial<Draft>) => {
    update((d) => withReply({...d, ...clear}, join(replyIn(d), said)))
    focusOn('[data-reply] textarea')
  }

  const refusedDifference = refused?.conflict && differenceSince(refused.base, ticket)
  return (
    <article ref={root} className={styles.ticket}>
      <header className={styles.top}>
        <p className={styles.eyebrow}>
          <span>工單 #{ticket.id}</span>
          <KindTag kind={ticket.kind} />
        </p>
        <h1>{ticket.title}</h1>
        <p className={`${styles.muted} ${styles.spaced}`}>
          <span>回報：{ticket.reporter.name}</span>
          <span>
            開單：
            <EventTime at={ticket.created} />
          </span>
        </p>
        <div className={styles.tools}>
          <Link to="/tracker" className={styles.back}>
            返回我的工作
          </Link>
          {canEdit ? (
            <Button data-edit aria-expanded={!!draft.edit} onClick={toggleEdit}>
              編輯
            </Button>
          ) : null}
        </div>
      </header>

      <section className={[styles.turn, closed ? styles.over : ticket.state.category === 'returned' ? styles.returned : ticket.turn?.mine ? styles.mine : ''].join(' ')} aria-label="現在輪到誰">
        <ReasonTags row={ticket} />
        <div className={styles.turnRow}>
          <p data-turn tabIndex={-1} className={styles.sentence}>
            {turnSentence(ticket)}
          </p>
          <div className={styles.row}>
            {ticket.actions.map((a, i) => (
              <Button
                key={a.key}
                data-action={a.key}
                variant={i === 0 && ticket.turn?.mine ? 'primary' : 'plain'}
                aria-expanded={needsOf(a).length ? act?.key === a.key : undefined}
                disabled={direct.isPending}
                onClick={() => press(a)}
              >
                {a.name}
              </Button>
            ))}
            <Button onClick={() => focusOn('[data-reply] textarea')}>回覆</Button>
          </div>
        </div>
        {whyNot(ticket, subject).map((line) => (
          <p key={line} className={styles.muted}>
            {line}
          </p>
        ))}
        {handoff ? (
          <div className={styles.handoff}>
            <div className={styles.handoffHead}>
              <h2>{handoff.title}</h2>
              <p className={`${styles.muted} ${styles.spaced}`}>
                {ticket.fixedVersion ? <span>修正版本 {ticket.fixedVersion}</span> : null}
                <span>{handoff.event.actor.name}</span>
                <EventTime at={handoff.event.at} />
              </p>
            </div>
            <div className={styles.handoffNote}>
              <RichText text={handoff.event.note} mentions={handoff.event.mentions} />
            </div>
          </div>
        ) : null}
        <p role="status" className={said ? styles.said : 'sr-only'}>
          {said}
        </p>
        {refusedDifference ? <ChangeNotice base={refused.base} ticket={ticket} seen /> : null}
        {refused && !refusedDifference ? (
          <p className={styles.alert} role="alert">
            沒有送出：{refused.message}
          </p>
        ) : null}
        {act && acting && move ? (
          <TicketChangeForm
            key={act.key}
            ticket={ticket}
            pending={act}
            onChange={setAct}
            title={acting.name}
            outcome={(people) => outcomeText(move, people)}
            fields={[]}
            needs={needsOf(acting)}
            noteLabel={needLabels.note}
            notePlaceholder={notePrompt(move)}
            submitLabel={submitText(move)}
            reviewerRoles={kind?.reviewerRoles}
            sending={sendsToReview(move)}
            autoFocus={opened}
            tagging
            send={(input: ChangeInput) => tracker.act(ticket.id, acting.key, input)}
            onDone={(t) => {
              update((d) => ({...d, act: null}))
              void done(t, `已按「${acting.name}」`)
            }}
            reload={reload}
            onMissing={(needs) => setExtra({key: acting.key, needs})}
            onCancel={closeAct}
          />
        ) : null}
        {act && !acting && hasContent(act) ? (
          <Leftover title={`現在不能做「${act.name}」了，你打的內容還沒送出。`} ticket={ticket} pending={act} onKeep={(said) => keepAsReply(said, {act: null})} onDiscard={() => update((d) => ({...d, act: null}))} />
        ) : null}
      </section>

      <div className={styles.columns}>
        <div className={styles.content}>
          {draft.edit && canEdit ? (
            <div className={styles.card}>
              <TicketChangeForm
                ticket={ticket}
                pending={draft.edit}
                onChange={setEdit}
                title="編輯工單"
                hint={lockedInEdit(ticket)}
                fields={ticket.editable}
                needs={['note']}
                noteLabel="為什麼改"
                submitLabel="儲存修改"
                reviewerRoles={kind?.reviewerRoles}
                autoFocus={opened}
                send={(input) => tracker.edit(ticket.id, input)}
                onDone={(t) => {
                  update((d) => ({...d, edit: null}))
                  void done(t, '已儲存修改')
                }}
                reload={reload}
                onCancel={toggleEdit}
              />
            </div>
          ) : (
            <TicketBody ticket={ticket} />
          )}
          {draft.edit && !canEdit && hasContent(draft.edit) ? (
            <Leftover title="這張單現在不能編輯了，你改的內容還沒送出。" ticket={ticket} pending={draft.edit} onKeep={(said) => keepAsReply(said, {edit: null})} onDiscard={() => update((d) => ({...d, edit: null}))} />
          ) : null}
          <TicketFiles ticket={ticket} uploads={files.uploads} onAdd={files.add} onRetry={files.retry} onDrop={files.drop} />
          <TicketLinks ticket={ticket} onSaid={setSaid} />
        </div>
        <TicketFacts ticket={ticket} />
        <section className={`${styles.card} ${styles.talk}`} aria-label="討論與歷程">
          <h2>討論與歷程</h2>
          <Reply
            id={ticket.id}
            closed={closed}
            said={replyIn(draft)}
            onChange={(change) => update((d) => withReply(d, change(replyIn(d))))}
            onSent={() => {
              setSaid('已送出回覆')
              setView('all')
            }}
          />
          <TicketTimeline ticket={ticket} states={kind?.states ?? []} view={view} onView={setView} />
        </section>
      </div>
      {dragging ? (
        <div className={styles.dropHint} aria-hidden="true">
          {closed ? '這張單已經結束，不能加附件' : '放開就加到這張單'}
        </div>
      ) : null}
    </article>
  )
}

type ReplyProps = {id: number; closed: boolean; said: Said; onChange: (change: (said: Said) => Said) => void; onSent: () => void}

function Reply({id, closed, said, onChange, onSent}: ReplyProps) {
  const {tracker} = useApi()
  const cache = useTicketCache(id)
  const box = useRef<HTMLDivElement>(null)
  const [error, setError] = useState<string | null>(null)
  const send = useMutation({
    mutationFn: (sent: Said) => tracker.comment(id, toSend(sent)),
    async onSuccess(e, sent) {
      onChange((now) => (now.text === sent.text ? nothingSaid : now)) // 等回應時又打的字不能清掉
      await cache.patch((t) => (t.events.some((x) => x.id === e.id) ? t : {...t, events: [...t.events, e]}))
      onSent()
    },
  })
  const submit = () => {
    if (send.isPending) return
    const {text} = trimmed(said)
    const problem = !text ? '請先寫內容' : text.length > trackerContract.commentMax ? `太長了，最多 ${trackerContract.commentMax} 個字` : null
    setError(problem)
    if (problem) box.current?.querySelector('textarea')?.focus()
    else send.mutate(said)
  }
  return (
    <div ref={box} data-reply>
      <Form
        className={styles.reply}
        aria-label="回覆"
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault()
          submit()
        }}
      >
        <RichInput
          label="回覆"
          rows={3}
          tagging
          said={said}
          onSaid={(next) => {
            setError(null)
            onChange(() => next)
          }}
          error={error}
          hint="回覆不會改變工單的狀態。"
          placeholder={closed ? '寫下想說的，輸入 @ 標註同事' : '補充進度或提出問題。輸入 @ 標註同事，也可以直接貼上截圖'}
          onKeyDown={(e: KeyboardEvent) => {
            if ((e.ctrlKey || e.metaKey) && shouldSubmitOnEnter(e.nativeEvent)) submit()
          }}
        />
        {send.error ? (
          <p className={styles.alert} role="alert">
            沒有送出：{send.error.message}。你寫的還在。
          </p>
        ) : null}
        <div className={styles.row}>
          <Button type="submit" variant="primary" disabled={send.isPending}>
            {send.isPending ? '送出中…' : '送出回覆'}
          </Button>
        </div>
      </Form>
    </div>
  )
}

type LeftoverProps = {title: string; ticket: TrackerTicket; pending: Pending; onKeep: (said: Said) => void; onDiscard: () => void}

/** 打好的內容已經沒有地方可以送了：讓人拿去回覆，或丟掉，不能默默不見。 */
function Leftover({title, ticket, pending, onKeep, onDiscard}: LeftoverProps) {
  const nameOf = useNameOf(ticket)
  const fields = trackerContract.fields.flatMap((f) => (pending.mine[f] === undefined ? [] : [`${fieldLabels[f]}：${valueText(f, pending.mine[f], nameOf)}`]))
  const said = join(trimmed(saidIn(pending)), {text: fields.join('\n'), tags: []})
  return (
    <div className={styles.notice} role="alert">
      <p>{title}</p>
      <blockquote className={styles.quote}>{said.text}</blockquote>
      <div className={styles.row}>
        <Button onClick={() => onKeep(said)}>放進回覆框</Button>
        <Button onClick={onDiscard}>丟掉</Button>
      </div>
    </div>
  )
}
