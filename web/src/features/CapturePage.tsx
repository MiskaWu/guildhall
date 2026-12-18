import {useMutation, useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {useEffect, useState, type FormEvent} from 'react'
import {ApiError} from '../api/index.ts'
import type {CaptureResult} from '../api/index.ts'
import type {Source} from '../core/sources.ts'
import {blankCapture, isCaptureDirty, validateCapture, type CaptureForm} from '../core/capture.ts'
import {isSource, sourceLabels, sourceList} from '../core/sources.ts'
import {Button, FileDrop, SelectField, TextField} from '../ui/index.ts'
import {AccessPanel} from './AccessPanel.tsx'
import {useApi} from './apiContext.tsx'
import {DocLink} from './DocLink.tsx'
import styles from './features.module.css'
import {usePage} from './queries.ts'
import {useSession} from './session.tsx'
import {setUnsaved} from './unsaved.ts'

const route = getRouteApi('/capture')
const sourceOptions = sourceList.map((s) => ({value: s, label: sourceLabels[s]}))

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
  // 畫面顯示群組名稱，送出的是群組 id。
  const groupOptions = me.groups.map((g) => ({value: g.id, label: g.name}))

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
        source: f.source as Source,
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

  const latest = target.data ? Math.max(...target.data.versions) : null
  return (
    <>
      <h1 className={styles.captureTitle}>收錄一次分享</h1>
      {doc ? (
        <p className={styles.success}>
          這次是替「{target.data?.version.title ?? doc}」上傳新版{latest ? `，收錄後成為第 ${latest + 1} 版` : ''}。舊的分享仍然指向它們當時那一版。{' '}
          <Link to="/capture">改成收錄新文件</Link>
        </p>
      ) : null}
      <form key={formKey} className={styles.capture} onSubmit={submit} noValidate>
        <FileDrop label="檔案" hint="Markdown、純文字、CSV、PPTX、XLSX，單檔 8 MiB 以內" file={form.file} onChange={set('file')} error={err('file')} />
        <div className={`${styles.card} ${styles.sentenceCard}`}>
          <div className={styles.sentence}>
            <span>這是</span>
            <TextField label="分享者（選填）" value={form.sharedBy} onChange={set('sharedBy')} placeholder="分享者（不填用你的名字）" size={14} inline />
            <span>在</span>
            <SelectField label="來源" options={sourceOptions} value={form.source} onChange={(v) => set('source')(isSource(v) ? v : '')} error={err('source')} required inline />
            <TextField label="頻道或資料夾（選填）" value={form.channel} onChange={set('channel')} placeholder="頻道或資料夾" size={12} inline />
            <span>於</span>
            <TextField label="分享日期" type="date" value={form.sharedOn} onChange={set('sharedOn')} error={err('sharedOn')} required inline />
            <span>分享的</span>
          </div>
        </div>
        <TextField label="原連結（選填）" type="url" value={form.url} onChange={set('url')} error={err('url')} placeholder="貼上訊息或檔案的連結" />
        <div>
          <SelectField label="誰看得到（群組）" options={groupOptions} value={form.group} onChange={set('group')} error={err('group')} required />
          <p className={`${styles.small} ${styles.muted}`}>只有這個群組的成員搜得到、打得開這次收錄。</p>
        </div>
        <div className={`${styles.card} ${styles.optional}`}>
          <h2>補充資料（選填）</h2>
          <TextField label="標題" value={form.title} onChange={set('title')} hint="不填就用檔名" />
          <TextField label="文件作者" value={form.author} onChange={set('author')} />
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
          <Link to="/" className={styles.linkButton}>
            取消
          </Link>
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
