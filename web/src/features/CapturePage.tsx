import {useMutation, useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {useState, type FormEvent} from 'react'
import {flushSync} from 'react-dom'
import {ApiError} from '../api/index.ts'
import type {CaptureResult} from '../api/index.ts'
import {blankCapture, captureRequest, isCaptureDirty, validateCapture, type CaptureForm} from '../core/capture.ts'
import {Button, FileDrop, Form, TextField} from '../ui/index.ts'
import {AccessPanel} from './AccessPanel.tsx'
import {useApi} from './apiContext.tsx'
import {CaptureLinks} from './CaptureLinks.tsx'
import {DocLink} from './DocLink.tsx'
import styles from './features.module.css'
import {usePage} from './queries.ts'
import {useSession} from './session.tsx'
import {GroupField, SharingSentence} from './SharingFields.tsx'
import {useUnsavedGuard} from './unsaved.tsx'

const route = getRouteApi('/capture')

export function CapturePage() {
  const me = useSession()
  const {doc} = route.useSearch()
  const target = usePage(doc ?? '', null) // 只為了顯示要加新版的是哪一份
  // 兩種收法共用一份表單，切換時已經填的不會不見。
  const [form, setForm] = useState<CaptureForm<File>>(() => blankCapture<File>())
  const [mode, setMode] = useState<'links' | 'file'>('links')
  const change = (patch: Partial<CaptureForm<File>>) => setForm((p) => ({...p, ...patch}))
  return (
    <>
      <h1 className={styles.captureTitle}>收錄一次分享</h1>
      {doc ? (
        <p className={styles.success}>
          這次是替「{target.data?.version.title ?? doc}」上傳新版。舊的分享仍然指向它們當時那一版。{' '}
          <Link to="/capture" className={styles.tap}>
            改成收錄新文件
          </Link>
        </p>
      ) : (
        <div className={styles.row} role="group" aria-label="要收什麼">
          {(['links', 'file'] as const).map((m) => (
            <button key={m} type="button" aria-pressed={mode === m} className={mode === m ? `${styles.linkButton} ${styles.linkButtonOn}` : styles.linkButton} onClick={() => setMode(m)}>
              {m === 'links' ? '貼連結' : '上傳檔案'}
            </button>
          ))}
        </div>
      )}
      {doc || mode === 'file' ? <CaptureFile doc={doc} form={form} onChange={change} /> : <CaptureLinks form={form} onChange={change} />}
      {me.admin ? <AccessPanel /> : null}
    </>
  )
}

type Props = {doc?: string; form: CaptureForm<File>; onChange: (patch: Partial<CaptureForm<File>>) => void}

function CaptureFile({doc, form, onChange}: Props) {
  const api = useApi()
  const qc = useQueryClient()
  const [formKey, setFormKey] = useState(0)
  const [showErrors, setShowErrors] = useState(false)
  const [done, setDone] = useState<CaptureResult | null>(null)
  const set = <K extends keyof CaptureForm<File>>(key: K) => (value: CaptureForm<File>[K]) => onChange({[key]: value} as Partial<CaptureForm<File>>)

  // 有填過東西就不讓人無聲地離開：站內導覽、關閉分頁、整頁導向都走同一個出口（見 unsaved.tsx）。
  useUnsavedGuard(isCaptureDirty(form))

  const send = useMutation({
    // 送出的就是驗證過的那一份（captureRequest），不另外拼一次。
    mutationFn: () => api.capture({...captureRequest(form, doc), file: form.file as File}),
    onSuccess: (res) => {
      setDone(res)
      onChange({...blankCapture<File>(), links: form.links})
      setFormKey((k) => k + 1)
      setShowErrors(false)
      void qc.invalidateQueries({queryKey: ['content']})
    },
  })

  const errors = validateCapture(form)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setDone(null)
    if (Object.keys(errors).length) {
      const form = e.currentTarget
      flushSync(() => setShowErrors(true))
      // 第一個有問題的欄位拿到焦點，輔助工具才會讀出它的錯誤。
      form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    send.mutate()
  }
  const shown = showErrors ? errors : {}

  return (
    <>
      <Form key={formKey} className={styles.capture} onSubmit={submit} noValidate>
        <FileDrop label="檔案" hint="Markdown、純文字、CSV、PPTX、XLSX，單檔 8 MiB 以內" file={form.file} onChange={set('file')} error={shown.file} />
        <SharingSentence form={form} onChange={onChange} errors={shown} />
        <TextField label="原連結（選填）" type="url" value={form.url} onChange={set('url')} error={shown.url} placeholder="貼上訊息或檔案的連結" />
        <GroupField form={form} onChange={onChange} errors={shown} />
        <div className={`${styles.card} ${styles.optional}`}>
          <h2>補充資料（選填）</h2>
          <TextField label="標題" value={form.title} onChange={set('title')} error={shown.title} hint="不填就用檔名" />
          <TextField label="文件作者" value={form.author} onChange={set('author')} error={shown.author} />
        </div>
        {send.error ? (
          <p className={styles.alert} role="alert">
            收錄失敗：{send.error instanceof ApiError ? send.error.message : '未知的錯誤'}
          </p>
        ) : null}
        <div className={styles.row}>
          <Button type="submit" variant="primary" disabled={send.isPending}>
            {send.isPending ? '送出中…' : '送出收錄'}
          </Button>
          <Link to="/docs" className={styles.linkButton}>
            取消
          </Link>
        </div>
      </Form>
      {done ? (
        <p className={styles.success} role="status">
          {done.created ? `已收錄為第 ${done.version} 版。` : `內容和最新版相同，沒有新增版本；這次分享記在第 ${done.version} 版。`}{' '}
          <DocLink to={{documentId: done.doc, versionId: String(done.version)}}>開啟這一版</DocLink>
        </p>
      ) : null}
    </>
  )
}
