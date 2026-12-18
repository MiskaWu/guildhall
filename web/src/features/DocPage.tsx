import {getRouteApi, Link} from '@tanstack/react-router'
import {useState} from 'react'
import {api} from '../api/index.ts'
import {pinnedLink} from '../core/docQuery.ts'
import {isDocId} from '../core/docId.ts'
import {sourceLabel} from '../core/sources.ts'
import {formatCapturedAt} from '../core/time.ts'
import {Badge, Button} from '../ui/index.ts'
import {DocumentViewer} from '../viewers/DocumentViewer.tsx'
import styles from './features.module.css'
import {usePage} from './queries.ts'
import {StatusNotes} from './StatusNotes.tsx'

const route = getRouteApi('/docs/$id')

export function DocPage() {
  const {id} = route.useParams()
  const query = route.useSearch()
  const page = usePage(id, query.v ? Number(query.v) : null)
  const [copied, setCopied] = useState(false)

  if (!isDocId(id)) return <p className={`${styles.state} ${styles.stateError}`} role="alert">文件編號的格式不對。</p>
  if (page.isPending) return <p className={styles.state}>載入中…</p>
  if (page.error)
    return (
      <div className={`${styles.state} ${styles.stateError}`} role="alert">
        <p>{page.error.message}</p>
        <Button onClick={() => void page.refetch()}>重試</Button>
      </div>
    )
  const p = page.data
  const current = p.version.n
  const latest = Math.max(...p.versions)
  const link = location.origin + pinnedLink(p.doc, current, query)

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
          <h1>{p.version.title}</h1>
          <p className={styles.meta}>
            <span>文件作者：{p.version.author || '未標示'}</span>
            <span>文件編號：{p.doc}</span>
            <span>收錄時間：{formatCapturedAt(p.version.captured)}</span>
          </p>
        </div>
        <div>{query.v ? <Badge tone="strong">固定在第 {current} 版</Badge> : <Badge tone="warn">目前最新版（第 {current} 版）</Badge>}</div>
      </div>
      <StatusNotes status={p} />

      <nav className={styles.versions} aria-label="版本">
        {p.versions.map((n) => (
          <Link key={n} to="/docs/$id" params={{id: p.doc}} search={{v: String(n)}} aria-current={n === current ? 'page' : undefined}>
            第 {n} 版{n === latest ? '（最新）' : ''}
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

      <DocumentViewer version={p.version} rawUrl={api.rawUrl(p.doc, current)} />
      <p>
        <a href={api.rawUrl(p.doc, current)} download={p.version.name}>
          下載原檔
        </a>
      </p>

      <h2 style={{marginTop: 24}}>分享紀錄</h2>
      <ul className={styles.shares}>
        {p.sharings.map((s, i) => (
          <li key={i} data-current={s.version === current ? '' : undefined}>
            <strong>第 {s.version} 版</strong> {s.sharedBy} 在 {sourceLabel(s.source)}
            {s.channel ? ` #${s.channel}` : ''} 分享（{s.sharedOn}）
            <span className={styles.meta}>
              <span>群組：{s.group}</span>
              <span>收錄時間：{formatCapturedAt(s.recorded)}</span>
              {/^https?:\/\//i.test(s.url) ? (
                <a href={s.url} target="_blank" rel="noreferrer noopener">
                  原連結
                </a>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
    </>
  )
}
