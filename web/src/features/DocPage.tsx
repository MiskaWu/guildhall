import {getRouteApi, Link, useRouter} from '@tanstack/react-router'
import {useState} from 'react'
import {ApiError, type Page, type Sharing} from '../api/index.ts'
import {isDocId} from '../core/docId.ts'
import {pinnedTarget, pinnedVersion} from '../core/docQuery.ts'
import {initialOf} from '../core/people.ts'
import {placeLabel} from '../core/sources.ts'
import {formatCapturedAt} from '../core/time.ts'
import {documentLink} from '../core/target.mts'
import {safeHttpUrl} from '../core/url.ts'
import {comparePair, hasNewerVersion, newerOpenableCount} from '../core/version.ts'
import {Avatar, Button} from '../ui/index.ts'
import {DocumentViewer} from '../viewers/DocumentViewer.tsx'
import {useApi} from './apiContext.tsx'
import {DocLink} from './DocLink.tsx'
import {DocUnavailable} from './DocUnavailable.tsx'
import {SharerEdit} from './SharerEdit.tsx'
import styles from './features.module.css'
import {lastSearch} from './lastSearch.ts'
import {usePage} from './queries.ts'
import {StatusBanners} from './StatusNotes.tsx'

const route = getRouteApi('/docs/$id')

const place = (s: Sharing) => placeLabel(s.source, s.channel)

/** 「已複製」「兩版並排」這些頁面狀態以「文件＋版本」為範圍：換文件或換版本，內容元件整個重建，狀態不會帶過去。 */
export function DocPage() {
  const {id} = route.useParams()
  const query = route.useSearch()
  return <DocContent key={`${id}:${query.v ?? ''}`} />
}

function DocContent() {
  const api = useApi()
  const router = useRouter()
  const {id} = route.useParams()
  const query = route.useSearch()
  // v 有給卻不合法：不發請求，和「找不到」同一個畫面（見 core/docQuery.ts）。
  const pin = pinnedVersion(query)
  const page = usePage(id, typeof pin === 'number' ? pin : null, pin !== 'invalid')
  const [copied, setCopied] = useState(false)
  const [compare, setCompare] = useState(false)

  const p = page.data
  const latest = p ? Math.max(...p.versions) : 0
  // 並排看哪兩版只用可開版本清單算，不假設版本號連續（中間版本可能分享給了別組）。
  const pair = p ? comparePair(p.versions, p.version.n) : null
  const showCompare = compare && !!pair
  const leftPage = usePage(id, pair?.[0] ?? null, showCompare)
  const rightPage = usePage(id, pair?.[1] ?? null, showCompare)

  if (!isDocId(id)) return <p className={`${styles.state} ${styles.stateError}`} role="alert">文件編號的格式不對。</p>
  if (pin === 'invalid') return <DocUnavailable />
  if (page.isPending) return <p className={styles.state}>載入中…</p>
  if (page.error instanceof ApiError && page.error.status === 404) return <DocUnavailable />
  if (page.error || !p)
    return (
      <div className={`${styles.state} ${styles.stateError}`} role="alert">
        <p>{page.error?.message}</p>
        <Button onClick={() => void page.refetch()}>重試</Button>
      </div>
    )
  const current = p.version.n
  const link = location.origin + documentLink(pinnedTarget(p.doc, current, query))
  // 這一版是誰在哪裡分享的：頁面資料裡所有分享中，釘在這一版的那幾次。
  const here = p.sharings.filter((s) => s.version === current)
  const first = here[0]
  const groups = [...new Set(p.sharings.map((s) => s.group.name))]
  const original = first ? safeHttpUrl(first.url) : null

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
      <div>
        {/* 有上一頁就走上一頁（搜尋條件、捲動位置都還在）；沒有（直接貼網址進來）才帶回最近一次的條件，沒有就是空搜尋。 */}
        <Link
          to="/search"
          search={lastSearch()}
          className={`${styles.lnk} ${styles.tap}`}
          onClick={(e) => {
            if (!router.history.canGoBack()) return
            e.preventDefault()
            router.history.back()
          }}
        >
          ← 回搜尋
        </Link>
      </div>
      {first ? (
        <div className={`${styles.card} ${styles.context}`}>
          <Avatar initial={initialOf(first.sharedBy)} />
          <p className={styles.small}>
            這一版是 <strong>{first.sharedBy}</strong> 在 {place(first)}，<span className={styles.mono}>{first.sharedOn}</span> 分享的
            {here.length > 1 ? `（另有 ${here.length - 1} 次分享）` : ''}
          </p>
        </div>
      ) : null}

      <div className={styles.cols}>
        <article className={styles.article}>
          <h1>{p.version.title}</h1>
          <p className={styles.docMeta}>
            <span>作者 {p.version.author || '未標示'}</span>
            <span>
              收錄 <span className={styles.mono}>{formatCapturedAt(p.version.captured)}</span>
            </span>
            {groups.length ? <span>群組 {groups.join('、')}</span> : null}
            <span>
              文件編號 <span className={styles.mono}>{p.doc}</span>
            </span>
          </p>

          <div className={styles.versionRow} role="group" aria-label="版本">
            {p.versions.map((n) => (
              <DocLink
                key={n}
                to={{documentId: p.doc, versionId: String(n)}}
                className={`${styles.linkButton} ${n === current && !showCompare ? styles.linkButtonOn : ''}`}
                aria-current={n === current && !showCompare ? 'page' : undefined}
              >
                第 {n} 版{n === latest ? '（最新）' : ''}
              </DocLink>
            ))}
            {pair ? (
              <Button aria-pressed={showCompare} className={showCompare ? styles.linkButtonOn : ''} onClick={() => setCompare((c) => !c)}>
                兩版並排
              </Button>
            ) : null}
          </div>

          <StatusBanners status={p} originalUrl={original} />

          {hasNewerVersion(current, latest) && !showCompare ? (
            <p className={`${styles.card} ${styles.hint}`}>
              這不是最新版：之後還有 {newerOpenableCount(p.versions, current)} 版可以看，最新是第 {latest} 版。{' '}
              <DocLink to={{documentId: p.doc, versionId: String(latest)}} className={styles.tap}>
                看最新版
              </DocLink>
            </p>
          ) : null}

          {showCompare ? (
            <ComparePanes api={api} left={leftPage.data} right={rightPage.data} error={leftPage.error?.message ?? rightPage.error?.message} />
          ) : (
            <>
              {query.page || query.cell ? (
                <p className={`${styles.small} ${styles.muted}`}>
                  定位：{query.page ? `第 ${query.page} 頁` : `工作表 ${query.sheet} 的 ${query.cell}`}（文字檢視器還不能跳到定位）
                </p>
              ) : null}
              <DocumentViewer version={p.version} rawUrl={api.rawUrl(p.doc, current)} />
              <div className={styles.permalink}>
                <Button variant="primary" onClick={() => void copy()}>
                  複製固定連結
                </Button>
                <input readOnly value={link} aria-label="固定連結" onFocus={(e) => e.currentTarget.select()} />
                <span role="status" className={styles.small}>
                  {copied ? '已複製' : ''}
                </span>
              </div>
              <p className={`${styles.small} ${styles.muted}`}>固定連結永遠打開第 {current} 版，之後改版也不會變。</p>
            </>
          )}
          <div className={styles.row}>
            <a href={api.rawUrl(p.doc, current)} download={p.version.name} className={styles.tap}>
              下載原檔
            </a>
            <Link to="/capture" search={{doc: p.doc}} className={styles.tap}>
              上傳新版
            </Link>
          </div>
        </article>

        <aside className={styles.aside}>
          <h2>這份文件被分享過的地方</h2>
          <ul className={styles.sideList}>
            {p.sharings.map((s) => {
              const orig = safeHttpUrl(s.url)
              return (
                <li key={s.id} className={styles.sideItem}>
                  <DocLink
                    to={{documentId: p.doc, versionId: String(s.version)}}
                    className={styles.sideLink}
                    aria-current={s.version === current && !showCompare ? 'page' : undefined}
                  >
                    <Avatar initial={initialOf(s.sharedBy)} size={28} />
                    <span className={styles.sideText}>
                      <span>
                        <strong>{s.sharedBy}</strong> · 第 {s.version} 版
                      </span>
                      <span className={`${styles.small} ${styles.muted}`}>
                        {place(s)} · {s.sharedOn}
                      </span>
                      <span className={`${styles.small} ${styles.muted}`}>由 {s.recordedBy.name} 收錄</span>
                    </span>
                  </DocLink>
                  <div className={styles.sideActions}>
                    {orig ? (
                      <a href={orig} target="_blank" rel="noreferrer noopener" className={styles.tap}>
                        原連結
                      </a>
                    ) : null}
                    <SharerEdit doc={p.doc} sharing={s} />
                  </div>
                </li>
              )
            })}
          </ul>
        </aside>
      </div>
    </>
  )
}

function ComparePanes({api, left, right, error}: {api: ReturnType<typeof useApi>; left?: Page; right?: Page; error?: string}) {
  if (error)
    return (
      <p className={`${styles.state} ${styles.stateError}`} role="alert">
        {error}
      </p>
    )
  if (!left || !right) return <p className={styles.state}>載入中…</p>
  const pane = (pg: Page, tag: string) => (
    <section aria-label={`${tag}第 ${pg.version.n} 版`}>
      <p className={styles.paneLabel}>
        {tag}第 {pg.version.n} 版 · {formatCapturedAt(pg.version.captured)}
      </p>
      <DocumentViewer version={pg.version} rawUrl={api.rawUrl(pg.doc, pg.version.n)} />
    </section>
  )
  return (
    <div className={styles.compare}>
      {pane(left, '較早 · ')}
      {pane(right, '最新 · ')}
    </div>
  )
}
