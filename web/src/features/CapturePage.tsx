import {useMutation, useQuery, useQueryClient} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useState, type FormEvent} from 'react'
import {api, ApiError} from '../api/index.ts'
import type {CaptureResult} from '../api/index.ts'
import {emptySearch} from '../core/search.ts'
import {sources} from '../core/sources.ts'
import {Button, FileDrop, SelectField, TextField} from '../ui/index.ts'
import styles from './features.module.css'
import {useMe} from './queries.ts'

const sourceOptions = sources.map((s) => ({value: s.id, label: s.label}))
const today = () => new Date().toISOString().slice(0, 10)

type FormState = {
  file: File | null
  source: string
  channel: string
  sharedBy: string
  sharedAt: string
  originalUrl: string
  groupId: string
  mode: 'new' | 'version'
  docId: string
}
const blank: FormState = {file: null, source: '', channel: '', sharedBy: '', sharedAt: today(), originalUrl: '', groupId: '', mode: 'new', docId: ''}

function validate(f: FormState): Partial<Record<keyof FormState, string>> {
  const e: Partial<Record<keyof FormState, string>> = {}
  if (!f.file) e.file = '請選一個檔案'
  if (!f.source) e.source = '請選來源'
  if (!f.channel.trim()) e.channel = '請填頻道或資料夾'
  if (!f.sharedBy.trim()) e.sharedBy = '請填分享者'
  if (!f.sharedAt) e.sharedAt = '請填分享日期'
  if (!f.groupId) e.groupId = '請選群組'
  if (f.originalUrl && !/^https?:\/\//i.test(f.originalUrl)) e.originalUrl = '原連結要以 http:// 或 https:// 開頭'
  if (f.mode === 'version' && !f.docId) e.docId = '請選要加新版的文件'
  return e
}

export function CapturePage() {
  const me = useMe()
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(blank)
  const [formKey, setFormKey] = useState(0)
  const [showErrors, setShowErrors] = useState(false)
  const [done, setDone] = useState<CaptureResult | null>(null)
  const set = <K extends keyof FormState>(key: K) => (value: FormState[K]) => setForm((p) => ({...p, [key]: value}))

  // 「既有文件的新版」要選的文件清單：目前從搜尋結果取得，等契約有文件列表再換。
  const docs = useQuery({queryKey: ['search', emptySearch], queryFn: ({signal}) => api.search(emptySearch, signal)})
  const docOptions = [...new Map((docs.data?.items ?? []).map((h) => [h.docId, {value: h.docId, label: h.title}])).values()]
  const groupOptions = (me.data?.groups ?? []).map((g) => ({value: g.id, label: g.name}))

  const send = useMutation({
    mutationFn: () => {
      const f = form
      return api.capture({
        file: f.file as File,
        source: f.source,
        channel: f.channel.trim(),
        sharedBy: f.sharedBy.trim(),
        sharedAt: f.sharedAt,
        originalUrl: f.originalUrl || undefined,
        groupId: f.groupId,
        target: f.mode === 'new' ? {kind: 'new'} : {kind: 'version', docId: f.docId},
      })
    },
    onSuccess: (res) => {
      setDone(res)
      setForm({...blank, sharedAt: today()})
      setFormKey((k) => k + 1)
      setShowErrors(false)
      void qc.invalidateQueries({queryKey: ['search']})
      void qc.invalidateQueries({queryKey: ['doc']})
    },
  })

  const errors = validate(form)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setDone(null)
    if (Object.keys(errors).length) {
      setShowErrors(true)
      return
    }
    send.mutate()
  }
  const err = (k: keyof FormState) => (showErrors ? (errors[k] ?? null) : null)

  return (
    <>
      <h1>收錄文件</h1>
      <form key={formKey} className={styles.capture} onSubmit={submit} noValidate>
        <FileDrop label="檔案" file={form.file} onChange={set('file')} error={err('file')} />
        <SelectField label="來源" options={sourceOptions} value={form.source} onChange={set('source')} error={err('source')} required />
        <TextField label="頻道或資料夾" value={form.channel} onChange={set('channel')} error={err('channel')} required />
        <TextField label="分享者" value={form.sharedBy} onChange={set('sharedBy')} error={err('sharedBy')} required />
        <TextField label="分享日期" type="date" value={form.sharedAt} onChange={set('sharedAt')} error={err('sharedAt')} required />
        <TextField label="原連結（選填）" type="url" value={form.originalUrl} onChange={set('originalUrl')} error={err('originalUrl')} />
        <SelectField label="群組" options={groupOptions} value={form.groupId} onChange={set('groupId')} error={err('groupId')} required />
        <fieldset className={styles.radios}>
          <legend>收成</legend>
          <label>
            <input type="radio" name="mode" checked={form.mode === 'new'} onChange={() => set('mode')('new')} /> 新文件
          </label>
          <label>
            <input type="radio" name="mode" checked={form.mode === 'version'} onChange={() => set('mode')('version')} /> 既有文件的新版
          </label>
        </fieldset>
        {form.mode === 'version' ? (
          <SelectField label="要加新版的文件" options={docOptions} value={form.docId} onChange={set('docId')} error={err('docId')} />
        ) : null}
        {send.error ? (
          <p className={styles.alert} role="alert">
            收錄失敗：{send.error instanceof ApiError ? send.error.message : '未知的錯誤'}
          </p>
        ) : null}
        <div>
          <Button type="submit" variant="primary" disabled={send.isPending}>
            {send.isPending ? '送出中…' : '送出收錄'}
          </Button>
        </div>
      </form>
      {done ? (
        <p className={styles.success} role="status">
          已收錄為第 {done.version} 版。
          <Link to="/docs/$id" params={{id: done.docId}} search={{v: String(done.version)}}>
            開啟這一版
          </Link>
        </p>
      ) : null}
    </>
  )
}
