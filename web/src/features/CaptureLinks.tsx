import {useMutation, useQueryClient} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useEffect, useRef, useState, type FormEvent} from 'react'
import {flushSync} from 'react-dom'
import {isUnauthenticated} from '../api/index.ts'
import type {LinkCaptured} from '../api/index.ts'
import {isCaptureDirty, sharingRequest, validateLinks, type CaptureForm} from '../core/capture.ts'
import {linksIn, maxLinks} from '../core/links.ts'
import {Button, Form, TextArea} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import {DocLink} from './DocLink.tsx'
import styles from './features.module.css'
import {GroupField, SharingSentence} from './SharingFields.tsx'
import {useUnsavedGuard} from './unsaved.tsx'

type Row = {url: string; state: 'waiting' | 'working'} | {url: string; state: 'done'; got: LinkCaptured} | {url: string; state: 'failed'; why: string}

type Props = {form: CaptureForm<File>; onChange: (patch: Partial<CaptureForm<File>>) => void}

/** 一次貼多個 Google 文件的連結。伺服器一次收一個，這裡照順序送，每一個各自回報。 */
export function CaptureLinks({form: typed, onChange}: Props) {
  const api = useApi()
  const qc = useQueryClient()
  const [showErrors, setShowErrors] = useState(false)
  const [rows, setRows] = useState<Row[]>([])
  const here = useRef(true)
  useEffect(() => {
    here.current = true
    return () => {
      here.current = false // 離開這一頁就不再送剩下的
    }
  }, [])
  // 連結都在 Google 雲端硬碟上，沒選來源就用它。
  const form = {...typed, source: typed.source || ('drive' as const)}

  const send = useMutation({
    mutationFn: async (urls: string[]) => {
      const sharing = sharingRequest(form)
      const now: Row[] = urls.map((url) => ({url, state: 'waiting'}))
      const put = (i: number, row: Row) => {
        now[i] = row
        setRows([...now])
      }
      setRows([...now])
      try {
        for (const [i, url] of urls.entries()) {
          if (!here.current) return
          put(i, {url, state: 'working'})
          try {
            put(i, {url, state: 'done', got: await api.captureLink({...sharing, url})})
          } catch (e) {
            if (isUnauthenticated(e)) {
              put(i, {url, state: 'waiting'})
              throw e
            }
            put(i, {url, state: 'failed', why: e instanceof Error ? e.message : '未知的錯誤'})
          }
        }
      } finally {
        // 收好的從輸入框拿掉，沒收成的留著，改好共用設定就能再送一次。
        onChange({links: now.filter((r) => r.state !== 'done').map((r) => r.url).join('\n')})
      }
    },
    onSettled: () => void qc.invalidateQueries({queryKey: ['content']}), // 不等重新讀取：收錄這件事已經結束了
  })
  // 整批收好之後，留著的群組、分享者是給下一批用的，不算還沒送出。
  useUnsavedGuard(!!form.links.trim() || send.isPending || (rows.length === 0 && isCaptureDirty(typed)))

  const errors = validateLinks(form)
  const shown = showErrors ? errors : {}
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (send.isPending) return
    if (Object.keys(errors).length) {
      const el = e.currentTarget
      flushSync(() => setShowErrors(true))
      el.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    setShowErrors(false)
    send.mutate(linksIn(form.links))
  }

  return (
    <>
      <Form className={styles.capture} onSubmit={submit} noValidate>
        <TextArea
          label="連結"
          value={form.links}
          onChange={(links) => onChange({links})}
          error={shown.links}
          rows={5}
          disabled={send.isPending}
          required
          placeholder="https://docs.google.com/document/d/…"
          hint={`可以一次貼多個，最多 ${maxLinks} 個。收 Google 文件、試算表、簡報，和雲端硬碟裡的檔案；不用登入就打得開的才收得到。`}
        />
        <SharingSentence form={form} onChange={onChange} errors={shown} />
        <GroupField form={form} onChange={onChange} errors={shown} />
        <p className={`${styles.small} ${styles.muted}`}>收的是現在這一刻的內容。原文件之後被改或刪掉，這裡的副本不會變；要收新的內容，到文件頁按「重新抓取」，或同一個連結再貼一次。</p>
        <div className={styles.row}>
          <Button type="submit" variant="primary" disabled={send.isPending}>
            {send.isPending ? '收錄中…' : '收錄這些連結'}
          </Button>
          <Link to="/docs" className={styles.linkButton}>
            取消
          </Link>
        </div>
      </Form>
      {rows.length ? (
        <>
          <p role="status">{progress(rows, send.isPending)}</p>
          <ul className={styles.linkRows} aria-label="每個連結的結果">
            {rows.map((r) => (
              <li key={r.url} className={`${styles.card} ${styles.linkRow}`}>
                <LinkRow row={r} />
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </>
  )
}

/** busy 和按鈕、離開前的提醒看同一個來源：還沒真的結束，就不說收好了。 */
function progress(rows: Row[], busy: boolean): string {
  const count = (state: Row['state']) => rows.filter((r) => r.state === state).length
  const done = count('done')
  const failed = count('failed')
  if (busy) return `正在收第 ${Math.min(done + failed + 1, rows.length)} 個，共 ${rows.length} 個。`
  const rest = count('waiting')
  return [`收好 ${done} 個`, failed ? `${failed} 個沒有收成，連結留在上面，可以再送一次` : '', rest ? `${rest} 個還沒送` : ''].filter(Boolean).join('；') + '。'
}

function LinkRow({row}: {row: Row}) {
  if (row.state === 'done') {
    const {doc, version, created, title, textOnly} = row.got
    return (
      <>
        <DocLink to={{documentId: doc, versionId: String(version)}} className={styles.tap}>
          {title}
        </DocLink>
        <span className={styles.small}>
          {created ? `已收錄為第 ${version} 版。` : `內容和第 ${version} 版相同，沒有新增版本。`}
          {textOnly ? '原檔太大，只收了文字，沒有圖片。' : ''}
        </span>
      </>
    )
  }
  return (
    <>
      <span className={`${styles.small} ${styles.muted}`}>{row.url}</span>
      {row.state === 'failed' ? <span className={styles.alert}>{row.why}</span> : <span className={styles.small}>{row.state === 'working' ? '抓取中…' : '等待中'}</span>}
    </>
  )
}
