import {getRouteApi, Link} from '@tanstack/react-router'
import {useState} from 'react'
import {api} from '../api/index.ts'
import {pinnedLink} from '../core/docQuery.ts'
import {sourceLabel} from '../core/sources.ts'
import {formatCapturedAt} from '../core/time.ts'
import {Badge, Button} from '../ui/index.ts'
import {DocumentViewer} from '../viewers/DocumentViewer.tsx'
import styles from './features.module.css'
import {useDoc, useVersion} from './queries.ts'

const route = getRouteApi('/docs/$id')

function Failure({message, onRetry}: {message: string; onRetry: () => void}) {
  return (
    <div className={`${styles.state} ${styles.stateError}`} role="alert">
      <p>{message}</p>
      <Button onClick={onRetry}>重試</Button>
    </div>
  )
}

export function DocPage() {
  const {id} = route.useParams()
  const query = route.useSearch()
  const doc = useDoc(id)
  const n = doc.data ? (query.v ? Number(query.v) : doc.data.latestVersion) : null
  const version = useVersion(id, n)
  const [copied, setCopied] = useState(false)

  if (doc.isPending) return <p className={styles.state}>載入中…</p>
  if (doc.error) return <Failure message={doc.error.message} onRetry={() => void doc.refetch()} />
  const d = doc.data
  const current = n as number
  const link = location.origin + pinnedLink(d.id, current, query)

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      setCopied(true)
    } catch {
      setCopied(false) // 沒有剪貼簿權限時，欄位裡的連結可以手動複製。
    }
  }

  return (
    <>
      <div className={styles.docHead}>
        <div>
          <h1>{d.title}</h1>
          <p className={styles.meta}>
            <span>文件作者：{d.author}</span>
            <span>最新是第 {d.latestVersion} 版</span>
          </p>
        </div>
        <div>
          {query.v ? <Badge tone="strong">固定在第 {current} 版</Badge> : <Badge tone="warn">目前最新版（第 {current} 版）</Badge>}
        </div>
      </div>

      <nav className={styles.versions} aria-label="版本">
        {d.versions.map((v) => (
          <Link key={v.n} to="/docs/$id" params={{id: d.id}} search={{v: String(v.n)}} aria-current={v.n === current ? 'page' : undefined}>
            第 {v.n} 版
          </Link>
        ))}
      </nav>

      <div className={styles.permalink}>
        <input readOnly value={link} aria-label="固定連結" onFocus={(e) => e.currentTarget.select()} />
        <Button onClick={() => void copy()}>複製固定連結</Button>
        <span role="status">{copied ? '已複製' : ''}</span>
      </div>

      {query.page || query.cell ? (
        <p className={styles.meta}>定位：{query.page ? `第 ${query.page} 頁` : `工作表 ${query.sheet} 的 ${query.cell}`}（文字檢視器還不能跳到定位）</p>
      ) : null}

      {version.isPending ? <p className={styles.state}>載入這一版…</p> : null}
      {version.error ? <Failure message={version.error.message} onRetry={() => void version.refetch()} /> : null}
      {version.data ? <DocumentViewer version={version.data} rawUrl={api.rawUrl(d.id, current)} /> : null}

      <h2 style={{marginTop: 24}}>分享紀錄</h2>
      <ul className={styles.shares}>
        {d.shares.map((s) => (
          <li key={s.id} data-current={s.version === current ? '' : undefined}>
            <strong>第 {s.version} 版</strong> {s.sharedBy} 在 {sourceLabel(s.source)} #{s.channel} 分享（{s.sharedAt}）
            <span className={styles.meta}>
              <span>收錄時間：{formatCapturedAt(s.capturedAt)}</span>
              {s.originalUrl ? (
                <a href={s.originalUrl} target="_blank" rel="noreferrer noopener">
                  原連結
                </a>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
      <a href={api.rawUrl(d.id, current)} download>
        下載原檔
      </a>
    </>
  )
}
