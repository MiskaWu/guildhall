import {useMutation, useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {useEffect, useState, type FormEvent} from 'react'
import {ApiError} from '../api/index.ts'
import type {CaptureResult} from '../api/index.ts'
import {blankCapture, isCaptureDirty, validateCapture, type CaptureForm} from '../core/capture.ts'
import {sources} from '../core/sources.ts'
import {Button, FileDrop, SelectField, TextField} from '../ui/index.ts'
import {AccessPanel} from './AccessPanel.tsx'
import {useApi} from './apiContext.tsx'
import {DocLink} from './DocLink.tsx'
import styles from './features.module.css'
import {usePage} from './queries.ts'
import {useSession} from './session.tsx'
import {setUnsaved} from './unsaved.ts'

const route = getRouteApi('/capture')
const sourceOptions = sources.map((s) => ({value: s.id, label: s.label}))

export function CapturePage() {
  const api = useApi()
  const me = useSession()
  const qc = useQueryClient()
  const {doc} = route.useSearch()
  const target = usePage(doc ?? '', null) // 只為了顯示要加新版的是哪一份
  const [form, setForm] = useState<CaptureForm<File>>(() => blankCapture<File>())
  const [formKey, setFormKey] = useState(0)
  const [showErrors, setShowErrors] = useState(false)
  const [done, setDone] = useState<CaptureResult | null>(null)
  const set = <K extends keyof CaptureForm<File>>(key: K) => (value: CaptureForm<File>[K]) => setForm((p) => ({...p, [key]: value}))
  const groupOptions = me.groups.map((g) => ({value: g, label: g}))

  // 有填過東西就不讓人無聲地離開（關閉分頁、整頁導向登入時瀏覽器會提示）。
  const dirty = isCaptureDirty(form)
  useEffect(() => {
    setUnsaved('capture', dirty)
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
      setUnsaved('capture', false)
    }
  }, [dirty])

  const send = useMutation({
    mutationFn: () => {
      const f = form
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
        ...(doc ? {doc} : {}), // 新文件不送 doc，編號由伺服器指定
      })
    },
    onSuccess: (res) => {
      setDone(res)
      setForm(blankCapture<File>())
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
      setShowErrors(true)
      return
    }
    send.mutate()
  }
  const err = (k: keyof CaptureForm<File>) => (showErrors ? (errors[k] ?? null) : null)

  return (
    <>
      <h1>收錄文件</h1>
      {doc ? (
        <p className={styles.success}>
          這次是替「{target.data?.version.title ?? doc}」上傳新版。<Link to="/capture">改成收錄新文件</Link>
        </p>
      ) : null}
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
          <DocLink to={{documentId: done.doc, versionId: String(done.version)}}>開啟這一版</DocLink>
        </p>
      ) : null}
      {me.admin ? <AccessPanel /> : null}
    </>
  )
}
