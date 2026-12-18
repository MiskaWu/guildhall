import {useMutation, useQuery, useQueryClient} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useState, type FormEvent} from 'react'
import {api, ApiError} from '../api/index.ts'
import type {CaptureResult} from '../api/index.ts'
import {isDocId} from '../core/docId.ts'
import {emptySearch} from '../core/search.ts'
import {sources} from '../core/sources.ts'
import {Button, FileDrop, SelectField, TextField} from '../ui/index.ts'
import {AccessPanel} from './AccessPanel.tsx'
import styles from './features.module.css'
import {useMe} from './queries.ts'

const sourceOptions = sources.map((s) => ({value: s.id, label: s.label}))
const today = () => new Date().toISOString().slice(0, 10)
const maxFile = 8 * 1024 * 1024

type FormState = {
  file: File | null
  group: string
  source: string
  channel: string
  sharedBy: string
  sharedOn: string
  url: string
  title: string
  author: string
  mode: 'new' | 'version'
  newDocId: string
  docId: string
}
const blank = (): FormState => ({file: null, group: '', source: '', channel: '', sharedBy: '', sharedOn: today(), url: '', title: '', author: '', mode: 'new', newDocId: '', docId: ''})

function validate(f: FormState): Partial<Record<keyof FormState, string>> {
  const e: Partial<Record<keyof FormState, string>> = {}
  if (!f.file) e.file = '請選一個檔案'
  else if (f.file.size > maxFile) e.file = '檔案太大，上限 8 MiB'
  if (!f.group) e.group = '請選群組'
  if (!f.source) e.source = '請選來源'
  if (!f.sharedOn) e.sharedOn = '請填分享日期'
  if (f.url && !/^https?:\/\//i.test(f.url)) e.url = '原連結要以 http:// 或 https:// 開頭'
  if (f.mode === 'new' && f.newDocId && !isDocId(f.newDocId)) e.newDocId = '編號只能用英數字與 . _ ~ : -，且要以英數字開頭'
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

  // 「既有文件的新版」要選的文件：目前取自搜尋結果（只含看得到的文件）。
  const docs = useQuery({queryKey: ['search', emptySearch], queryFn: ({signal}) => api.search(emptySearch, signal)})
  const docOptions = (docs.data?.results ?? []).map((r) => ({value: r.doc, label: `${r.matches[0]?.title ?? r.doc}（${r.doc}）`}))
  const groupOptions = (me.data?.groups ?? []).map((g) => ({value: g, label: g}))

  const send = useMutation({
    mutationFn: () => {
      const f = form
      const doc = f.mode === 'version' ? f.docId : f.newDocId
      return api.capture({
        file: f.file as File,
        group: f.group,
        source: f.source,
        sharedOn: f.sharedOn,
        ...(f.channel.trim() ? {channel: f.channel.trim()} : {}),
        ...(f.sharedBy.trim() ? {sharedBy: f.sharedBy.trim()} : {}),
        ...(f.url ? {url: f.url} : {}),
        ...(f.title.trim() ? {title: f.title.trim()} : {}),
        ...(f.author.trim() ? {author: f.author.trim()} : {}),
        ...(doc ? {doc} : {}),
      })
    },
    onSuccess: (res) => {
      setDone(res)
      setForm(blank())
      setFormKey((k) => k + 1)
      setShowErrors(false)
      void qc.invalidateQueries({queryKey: ['search']})
      void qc.invalidateQueries({queryKey: ['page']})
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
        <FileDrop label="檔案（上限 8 MiB）" file={form.file} onChange={set('file')} error={err('file')} />
        <SelectField label="群組" options={groupOptions} value={form.group} onChange={set('group')} error={err('group')} required />
        <SelectField label="來源" options={sourceOptions} value={form.source} onChange={set('source')} error={err('source')} required />
        <TextField label="頻道或資料夾（選填）" value={form.channel} onChange={set('channel')} />
        <TextField label="分享者（選填）" value={form.sharedBy} onChange={set('sharedBy')} hint="不填就用你的名字" />
        <TextField label="分享日期" type="date" value={form.sharedOn} onChange={set('sharedOn')} error={err('sharedOn')} required />
        <TextField label="原連結（選填）" type="url" value={form.url} onChange={set('url')} error={err('url')} />
        <TextField label="標題（選填）" value={form.title} onChange={set('title')} hint="不填就用檔名" />
        <TextField label="文件作者（選填）" value={form.author} onChange={set('author')} />
        <fieldset className={styles.radios}>
          <legend>收成</legend>
          <label>
            <input type="radio" name="mode" checked={form.mode === 'new'} onChange={() => set('mode')('new')} /> 新文件
          </label>
          <label>
            <input type="radio" name="mode" checked={form.mode === 'version'} onChange={() => set('mode')('version')} /> 既有文件的新版
          </label>
        </fieldset>
        {form.mode === 'new' ? (
          <TextField label="文件編號（選填）" value={form.newDocId} onChange={set('newDocId')} error={err('newDocId')} hint="不填由系統指定" />
        ) : (
          <SelectField label="要加新版的文件" options={docOptions} value={form.docId} onChange={set('docId')} error={err('docId')} />
        )}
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
          {done.created ? `已收錄為第 ${done.version} 版。` : `內容和最新版相同，沒有新增版本；這次分享記在第 ${done.version} 版。`}{' '}
          <Link to="/docs/$id" params={{id: done.doc}} search={{v: String(done.version)}}>
            開啟這一版
          </Link>
        </p>
      ) : null}
      {me.data?.admin ? <AccessPanel /> : null}
    </>
  )
}
