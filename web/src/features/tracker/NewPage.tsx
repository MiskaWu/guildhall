import {useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link, useNavigate} from '@tanstack/react-router'
import {useEffect, useRef, useState, type ClipboardEvent, type DragEvent, type FormEvent} from 'react'
import {flushSync} from 'react-dom'
import {ApiError, isUnauthenticated, type TrackerField, type TrackerFlowKind} from '../../api/index.ts'
import {fieldLabels} from '../../core/tracker/labels.ts'
import {createBody, createErrors, hasContent, missingFields, requestNamer, requiredFields, type Draft} from '../../core/tracker/newTicket.ts'
import {createNote, createUnsure, fileProblem, seatClash, type ReviewCase} from '../../core/tracker/whyNot.ts'
import {Button, Form} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {useUnsavedGuard} from '../unsaved.tsx'
import {Attachments, type Pending} from './Attachments.tsx'
import {LoadState} from './LoadState.tsx'
import styles from './NewPage.module.css'
import pages from './pages.module.css'
import {FieldInput} from './parts.tsx'
import {trackerKey, useTrackerFlow} from './queries.ts'

const route = getRouteApi('/tracker/new')

const wide: readonly TrackerField[] = ['title', 'body', 'steps', 'actual', 'expected', 'acceptance']

export function NewPage() {
  const flow = useTrackerFlow()
  return (
    <>
      <h1>開單</h1>
      {flow.data ? <NewTicket kinds={flow.data} /> : <LoadState error={flow.error} retry={() => void flow.refetch()} />}
    </>
  )
}

function NewTicket({kinds}: {kinds: TrackerFlowKind[]}) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  // 類型只放在畫面上：寫回網址會算成離開這一頁，打到一半就被問要不要走。
  const [kindKey, setKindKey] = useState<string | undefined>(route.useSearch().kind)
  const kind = kinds.find((k) => k.kind === kindKey)
  const [draft, setDraft] = useState<Draft>({})
  const [files, setFiles] = useState<Pending[]>([])
  const [errors, setErrors] = useState<Partial<Record<TrackerField, string>>>({})
  const [problem, setProblem] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  /** 有值就是工單已經開好，剩下的是附件。 */
  const [created, setCreated] = useState<number | null>(null)
  const nextKey = useRef(1)
  const [nameRequest] = useState(requestNamer)
  const sending = useRef(false)
  const here = useRef(true)
  useEffect(() => {
    here.current = true
    return () => {
      here.current = false
    }
  }, [])
  const unsent = files.some((f) => f.state !== 'done')
  const canPick = (f: TrackerField) => !!kind?.createFields.includes(f)
  const clash = canPick('assignee') && canPick('reviewer') ? seatClash({assignee: draft.assignee ?? '', reviewer: draft.reviewer ?? ''}, true) : null
  useUnsavedGuard(created === null ? hasContent(draft) || files.length > 0 : unsent)

  const open = (id: number) => navigate({to: '/tracker/$id', params: {id: String(id)}, ignoreBlocker: true})

  const addFiles = (more: File[]) => {
    if (!more.length || created !== null) return
    setFiles((now) => [
      ...now,
      ...more.map((file): Pending => {
        const why = fileProblem(file)
        return {key: nextKey.current++, file, state: why ? 'failed' : 'waiting', ...(why ? {why} : {})}
      }),
    ])
  }

  /** 一個一個傳；傳成功的不再重傳。全部成功才離開這一頁。 */
  const upload = async (id: number, list: Pending[]) => {
    const now = [...list]
    const put = (i: number, p: Pending) => {
      now[i] = p
      setFiles([...now])
    }
    for (const [i, p] of now.entries()) {
      if (p.state === 'done') continue
      if (!here.current) return
      const why = fileProblem(p.file)
      if (why) {
        put(i, {...p, state: 'failed', why})
        continue
      }
      put(i, {key: p.key, file: p.file, state: 'sending'})
      try {
        await tracker.addFile(id, p.file)
        put(i, {key: p.key, file: p.file, state: 'done'})
      } catch (e) {
        put(i, {key: p.key, file: p.file, state: 'failed', why: e instanceof Error ? e.message : '未知的錯誤'})
        if (isUnauthenticated(e)) break
      }
    }
    void qc.invalidateQueries({queryKey: trackerKey(subject)})
    if (here.current && now.every((p) => p.state === 'done')) await open(id)
  }

  const run = async (work: () => Promise<void>) => {
    if (sending.current) return // 連按兩下不能開出兩張單
    sending.current = true
    setBusy(true)
    try {
      await work()
    } finally {
      sending.current = false
      setBusy(false)
    }
  }

  const showErrors = (form: HTMLFormElement, next: Partial<Record<TrackerField, string>>) => {
    flushSync(() => setErrors(next))
    form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!kind || created !== null) return
    const form = e.currentTarget
    setProblem(null)
    const missing = missingFields(draft, kind.createNeeds)
    if (missing.length || clash) return showErrors(form, createErrors(missing))
    setErrors({})
    void run(async () => {
      let id: number
      try {
        const body = {kind: kind.kind, fields: createBody(draft, kind.createFields)}
        id = (await tracker.create({...body, key: nameRequest(body)})).id
      } catch (err) {
        if (!here.current) return
        const unsure = !(err instanceof ApiError) || err.status === 0 || err.status >= 500
        setProblem(unsure ? createUnsure : `開單失敗：${err.message}`)
        if (err instanceof ApiError) {
          const bad = {...createErrors(err.missing, err.invalid), ...(err.code === 'self_review' ? {reviewer: err.message} : {})}
          if (Object.keys(bad).length) showErrors(form, bad)
        }
        return
      }
      void qc.invalidateQueries({queryKey: trackerKey(subject)})
      if (!here.current) return
      if (!files.length) return void (await open(id))
      flushSync(() => setCreated(id))
      await upload(id, files)
    })
  }

  const paste = (e: ClipboardEvent) => {
    const pasted = [...e.clipboardData.files]
    if (!pasted.length) return // 貼文字照常
    e.preventDefault()
    addFiles(pasted)
  }
  const drag = (e: DragEvent) => {
    if (!e.dataTransfer.types.includes('Files')) return
    e.preventDefault() // 不攔的話瀏覽器會直接打開那個檔案
    if (e.type === 'drop') addFiles([...e.dataTransfer.files])
  }

  const attachments = (
    <Attachments files={files} onAdd={addFiles} onRemove={(key) => setFiles((now) => now.filter((p) => p.key !== key))} locked={created !== null} />
  )

  if (created !== null)
    return (
      <div className={styles.form}>
        <p className={styles.created} role="status">
          工單 #{created} 已經開好了。{busy ? '正在上傳附件…' : unsent ? '有附件還沒傳上去，可以再試一次，不用重新開單。' : ''}
        </p>
        {attachments}
        <div className={pages.actions}>
          {unsent ? (
            <Button variant="primary" disabled={busy} onClick={() => void run(() => upload(created, files))}>
              重試上傳
            </Button>
          ) : null}
          <Link to="/tracker/$id" params={{id: String(created)}} className={pages.tap}>
            前往工單 #{created}
          </Link>
        </div>
      </div>
    )

  const required = kind ? requiredFields(kind.createNeeds) : []
  const review: ReviewCase = {me: subject, assignee: draft.assignee ?? '', sender: '', roles: kind?.reviewerRoles ?? []}
  const note = kind && createNote(kind)
  return (
    <div className={styles.form} onPaste={kind ? paste : undefined} onDragOver={kind ? drag : undefined} onDrop={kind ? drag : undefined}>
      <div className={pages.actions} role="group" aria-label="類型">
        {kinds.map((k) => (
          <button
            key={k.kind}
            type="button"
            aria-pressed={k.kind === kindKey}
            className={k.kind === kindKey ? `${styles.kind} ${styles.kindOn}` : styles.kind}
            onClick={() => {
              setKindKey(k.kind)
              setErrors({})
              setProblem(null)
            }}
          >
            {k.name}
          </button>
        ))}
      </div>
      {kind ? (
        <Form className={styles.fields} onSubmit={submit} noValidate>
          {note ? <p className={`${styles.wide} ${pages.muted}`}>{note}</p> : null}
          {kind.createFields.map((field) => (
            <div key={field} className={wide.includes(field) ? styles.wide : styles.narrow}>
              <FieldInput
                field={field}
                label={required.includes(field) ? `${fieldLabels[field]}（必填）` : fieldLabels[field]}
                review={review}
                required={required.includes(field)}
                value={draft[field] ?? ''}
                onChange={(value) => setDraft((d) => ({...d, [field]: value}))}
                error={(clash?.field === field ? clash.why : errors[field]) ?? null}
              />
            </div>
          ))}
          <div className={styles.wide}>{attachments}</div>
          {problem ? (
            <p className={`${styles.wide} ${pages.alert}`} role="alert">
              {problem}
            </p>
          ) : null}
          <div className={`${styles.wide} ${pages.actions}`}>
            <Button type="submit" variant="primary" disabled={busy}>
              {busy ? '開單中…' : '開單'}
            </Button>
            <Link to="/tracker" className={pages.tap}>
              取消
            </Link>
          </div>
        </Form>
      ) : (
        <p className={pages.muted}>先選要開哪一種單。</p>
      )}
    </div>
  )
}
