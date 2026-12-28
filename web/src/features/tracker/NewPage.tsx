import {useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link, useNavigate} from '@tanstack/react-router'
import {useEffect, useId, useRef, useState, type ClipboardEvent, type DragEvent, type FormEvent, type ReactNode} from 'react'
import {flushSync} from 'react-dom'
import {ApiError, isUnauthenticated, type TrackerField, type TrackerFlowKind, type TrackerKind} from '../../api/index.ts'
import {fieldLabels} from '../../core/tracker/labels.ts'
import {createBody, createErrors, createSections, hasContent, keepForNext, missingFields, nextDraft, requestNamer, requiredFields, type Draft} from '../../core/tracker/newTicket.ts'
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

/** 名稱來自流程檔；這一句是幫人選對類型的。 */
const kindHints: Record<TrackerKind, string> = {
  bug: '有功能異常，需要修正',
  task: '有一項工作，需要安排執行',
  improvement: '功能可以使用，希望調整或改善',
}

const placeholders: Partial<Record<TrackerField, string>> = {
  title: '用一句話說明問題或需求',
  steps: '依序寫下操作步驟與發生問題的條件',
  actual: '實際看到什麼？',
  expected: '預期應該如何？',
  acceptance: '如何確認這項工作已完成？',
}
const bodyPlaceholder: Record<TrackerKind, string> = {bug: '還有什麼要補充的？', task: '說明這項工作的內容與目標', improvement: '說明現在的情況，和希望怎麼改'}

type Errors = Partial<Record<TrackerField, string>>
/** 收起來的兩塊。 */
type Folded = 'extra' | 'more'

export function NewPage() {
  const flow = useTrackerFlow()
  return (
    <>
      <div>
        <h1>開單</h1>
        <p className={pages.muted}>選擇類型、說明內容，再確認指派。標「必填」的填好就能建立，其他可以之後再補。</p>
      </div>
      {flow.data ? <NewTicket kinds={flow.data} /> : <LoadState error={flow.error} retry={() => void flow.refetch()} />}
    </>
  )
}

function NewTicket({kinds}: {kinds: TrackerFlowKind[]}) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const ids = useId()
  // 類型只放在畫面上：寫回網址會算成離開這一頁，打到一半就被問要不要走。
  const [kindKey, setKindKey] = useState<string | undefined>(route.useSearch().kind)
  const kind = kinds.find((k) => k.kind === kindKey)
  const [draft, setDraft] = useState<Draft>({})
  const [files, setFiles] = useState<Pending[]>([])
  /** 後端退回來的；缺必填的另外照現在的草稿算，補好就不見。 */
  const [refused, setRefused] = useState<Errors>({})
  const [showMissing, setShowMissing] = useState(false)
  const [unfolded, setUnfolded] = useState<Record<Folded, boolean>>({extra: false, more: false})
  const [problem, setProblem] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  /** 有值就是工單已經開好，剩下的是附件。 */
  const [created, setCreated] = useState<number | null>(null)
  /** 建立後留在這一頁，接著寫下一張。 */
  const [again, setAgain] = useState(false)
  /** 連續開單時，剛開好的那一張，和上一張沿用下來的內容。 */
  const [justCreated, setJustCreated] = useState<number | null>(null)
  const [kept, setKept] = useState<Draft>({})
  const page = useRef<HTMLDivElement>(null)
  const nextKey = useRef(1)
  const [nameRequest, setNameRequest] = useState(requestNamer)
  const sending = useRef(false)
  const here = useRef(true)
  useEffect(() => {
    here.current = true
    return () => {
      here.current = false
    }
  }, [])
  const unsent = files.some((f) => f.state !== 'done')
  const missing = kind ? missingFields(draft, kind.createNeeds) : []
  const canPick = (f: TrackerField) => !!kind?.createFields.includes(f)
  const clash = canPick('assignee') && canPick('reviewer') ? seatClash({assignee: draft.assignee ?? '', reviewer: draft.reviewer ?? ''}, true) : null
  useUnsavedGuard(created === null ? hasContent(draft, kept) || files.length > 0 : unsent)

  const open = (id: number) => navigate({to: '/tracker/$id', params: {id: String(id)}, ignoreBlocker: true})

  /** 單開好了、附件也都上去了：去看那張單，或留下來寫下一張。 */
  const finish = async (id: number, sent: Draft, sentFiles: readonly Pending[]) => {
    if (!again) return void (await open(id))
    flushSync(() => {
      setCreated(null)
      setJustCreated(id)
      setKept(keepForNext(sent))
      setDraft((now) => nextDraft(now, sent))
      setFiles((now) => now.filter((p) => !sentFiles.some((x) => x.key === p.key)))
      setRefused({})
      setShowMissing(false)
      setUnfolded({extra: false, more: false})
      setNameRequest(() => requestNamer()) // 下一張就算寫得一模一樣，也是另一張單
    })
    page.current?.querySelector<HTMLElement>('[data-title] input')?.focus()
  }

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
    if (here.current && now.every((p) => p.state === 'done')) await finish(id, draft, now)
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

  /** 有問題的欄位一次全部標出來，收起來的先打開，再把焦點移到第一個。 */
  const showErrors = (form: HTMLFormElement, kind: TrackerFlowKind, bad: Errors) => {
    const {extra, more} = createSections(kind)
    flushSync(() => {
      setRefused(bad)
      setShowMissing(true)
      setUnfolded((now) => ({extra: now.extra || extra.some((f) => bad[f]), more: now.more || more.some((f) => bad[f])}))
    })
    form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!kind || created !== null) return
    const form = e.currentTarget
    setProblem(null)
    if (missing.length || clash) return showErrors(form, kind, {})
    setRefused({})
    setJustCreated(null) // 上一張的消息收起來，才分得出這次有沒有成功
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
          if (Object.keys(bad).length) showErrors(form, kind, bad)
        }
        return
      }
      void qc.invalidateQueries({queryKey: trackerKey(subject)})
      if (!here.current) return
      if (!files.length) return finish(id, draft, files)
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
      <div className={`${styles.form} ${styles.card}`}>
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

  const review: ReviewCase = {me: subject, assignee: draft.assignee ?? '', sender: '', roles: kind?.reviewerRoles ?? []}
  const required = kind ? requiredFields(kind.createNeeds) : []
  const errors: Errors = {...refused, ...(showMissing ? createErrors(missing) : {}), ...(clash ? {[clash.field]: clash.why} : {})}
  const note = kind && createNote(kind)
  const sections = kind && createSections(kind)
  const inputs = (fields: readonly TrackerField[]) => (
    <div className={styles.fields}>
      {fields.map((field) => (
        <div key={field} className={wide.includes(field) ? styles.wide : styles.narrow} data-title={field === 'title' ? '' : undefined}>
          <FieldInput
            field={field}
            label={required.includes(field) ? `${fieldLabels[field]}（必填）` : fieldLabels[field]}
            placeholder={field === 'body' && kind ? bodyPlaceholder[kind.kind] : placeholders[field]}
            review={review}
            required={required.includes(field)}
            value={draft[field] ?? ''}
            onChange={(value) => setDraft((d) => ({...d, [field]: value}))}
            error={errors[field] ?? null}
          />
        </div>
      ))}
    </div>
  )
  const fold = (which: Folded, title: string) => {
    const fields = sections?.[which] ?? []
    const filled = fields.filter((f) => draft[f]?.trim())
    return fields.length ? (
      <Fold
        title={title}
        about={filled.length ? `已填：${filled.map((f) => fieldLabels[f]).join('、')}` : fields.map((f) => fieldLabels[f]).join('、')}
        open={unfolded[which]}
        onToggle={(isOpen) => setUnfolded((now) => (now[which] === isOpen ? now : {...now, [which]: isOpen}))}
      >
        {inputs(fields)}
      </Fold>
    ) : null
  }

  return (
    <div ref={page} className={styles.form} onPaste={kind ? paste : undefined} onDragOver={kind ? drag : undefined} onDrop={kind ? drag : undefined}>
      <section className={styles.card} aria-labelledby={`${ids}-kind`}>
        <h2 id={`${ids}-kind`}>1. 選擇類型</h2>
        <div className={styles.kinds} role="group" aria-label="類型">
          {kinds.map((k) => (
            <button
              key={k.kind}
              type="button"
              aria-pressed={k.kind === kindKey}
              aria-labelledby={`${ids}-${k.kind}`}
              aria-describedby={`${ids}-${k.kind}-hint`}
              className={styles.kind}
              style={{background: `var(--kind-${k.kind})`, color: `var(--kind-${k.kind}-text)`, ['--line' as string]: `var(--kind-${k.kind}-line)`, ['--bar' as string]: `var(--kind-${k.kind}-bar)`}}
              onClick={() => {
                setKindKey(k.kind)
                setRefused({})
                setShowMissing(false)
                setProblem(null)
              }}
            >
              <span id={`${ids}-${k.kind}`} className={styles.kindName}>
                {k.name}
              </span>
              <span id={`${ids}-${k.kind}-hint`} className={styles.kindHint}>
                {kindHints[k.kind]}
              </span>
            </button>
          ))}
        </div>
      </section>
      {kind && sections ? (
        <Form className={styles.steps} onSubmit={submit} noValidate>
          <section className={styles.card} aria-labelledby={`${ids}-content`}>
            <h2 id={`${ids}-content`}>2. 說明內容</h2>
            <p role="status" className={justCreated === null ? 'sr-only' : styles.created}>
              {justCreated === null ? null : (
                <>
                  已建立
                  <Link to="/tracker/$id" params={{id: String(justCreated)}} className={styles.createdLink}>
                    #{justCreated}
                  </Link>
                  <span>可以接著寫下一張。</span>
                </>
              )}
            </p>
            {inputs(sections.main)}
            {attachments}
            {fold('extra', '補充內容（選填）')}
          </section>
          <section className={styles.card} aria-labelledby={`${ids}-people`}>
            <h2 id={`${ids}-people`}>3. 指派與確認</h2>
            {note ? <p className={styles.note}>{note}</p> : null}
            {sections.seats.length ? inputs(sections.seats) : null}
            {fold('more', '更多設定（選填）')}
          </section>
          {problem ? (
            <p className={pages.alert} role="alert">
              {problem}
            </p>
          ) : null}
          <div className={styles.end}>
            <label className={styles.again}>
              <input type="checkbox" checked={again} onChange={(e) => setAgain(e.target.checked)} />
              <span className={styles.box} aria-hidden="true" />
              建立後繼續新增
            </label>
            <p role="status" className={styles.left}>
              {showMissing && missing.length ? `還有 ${missing.length} 個必填欄位需要確認` : null}
            </p>
            <Link to="/tracker" className={styles.cancel}>
              取消
            </Link>
            <Button type="submit" variant="primary" disabled={busy}>
              {busy ? '建立中…' : `建立${/^\w/.test(kind.name) ? ' ' : ''}${kind.name}`}
            </Button>
          </div>
        </Form>
      ) : (
        <p className={pages.muted}>先選要開哪一種單。</p>
      )}
    </div>
  )
}

type FoldProps = {title: string; about: string; open: boolean; onToggle: (open: boolean) => void; children: ReactNode}

/** 選填的收在這裡。收起來時寫出裡面有什麼、填了哪些，沿用上一張的內容才不會沒注意到。 */
function Fold({title, about, open, onToggle, children}: FoldProps) {
  return (
    <details className={styles.fold} open={open} onToggle={(e) => onToggle(e.currentTarget.open)}>
      <summary className={styles.foldTitle}>
        {title}
        {open ? null : <span className={styles.hint}>{about}</span>}
      </summary>
      {children}
    </details>
  )
}
