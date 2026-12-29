import {getRouteApi} from '@tanstack/react-router'
import {useState} from 'react'
import {ApiError, type Page} from '../api/index.ts'
import {isDocId} from '../core/docId.ts'
import {pinnedTarget, pinnedVersion} from '../core/docQuery.ts'
import {initialOf} from '../core/people.ts'
import {isSpreadsheet} from '../core/sheet.ts'
import {isDeck} from '../core/slides.ts'
import {formatCapturedAt} from '../core/time.ts'
import {safeHttpUrl} from '../core/url.ts'
import {comparePair, hasNewerVersion} from '../core/version.ts'
import {Avatar, Button} from '../ui/index.ts'
import {DocumentViewer} from '../viewers/DocumentViewer.tsx'
import {useApi} from './apiContext.tsx'
import {DocLink} from './DocLink.tsx'
import {BackToSearch, DocMeta, FixedLink, NewerHint, place, SharingList, UploadLink} from './DocParts.tsx'
import {DocUnavailable} from './DocUnavailable.tsx'
import styles from './features.module.css'
import {useDeck, usePage, useSheets} from './queries.ts'
import {RefetchButton, RefetchNote, useRefetch, type Refetch} from './Refetch.tsx'
import {SheetComparePage} from './SheetComparePage.tsx'
import {SheetPage} from './SheetPage.tsx'
import {SlidesPage} from './SlidesPage.tsx'
import {StatusBanners} from './StatusNotes.tsx'
import {useWithdraw, WithdrawAsk, WithdrawButton, Withdrawn, type Withdraw} from './Withdraw.tsx'

const route = getRouteApi('/docs/$id')

export function DocPage() {
  const {id} = route.useParams()
  return <DocVersions key={id} />
}

/**
 * 「已複製」「兩版並排」這些頁面狀態以「文件＋版本＋定位」為範圍：換了其中一個，內容元件整個重建，狀態不會帶過去。
 * 重新抓取與撤下以文件為範圍：抓到新的內容會換到新的那一版，結果要跟著過去；撤下的是整份，不是一版。
 */
function DocVersions() {
  const {id} = route.useParams()
  const query = route.useSearch()
  const refetch = useRefetch(id)
  const withdraw = useWithdraw(id)
  if (withdraw.gone) return <Withdrawn withdraw={withdraw} />
  return <DocContent key={[id, query.v, query.page, query.sheet, query.cell].join(':')} refetch={refetch} withdraw={withdraw} />
}

function DocContent({refetch, withdraw}: {refetch: Refetch; withdraw: Withdraw}) {
  const api = useApi()
  const {id} = route.useParams()
  const query = route.useSearch()
  // v 有給卻不合法：不發請求，和「找不到」同一個畫面（見 core/docQuery.ts）。
  const pin = pinnedVersion(query)
  const page = usePage(id, typeof pin === 'number' ? pin : null, pin !== 'invalid')
  const [compare, setCompare] = useState(false)

  const p = page.data
  // 並排看哪兩版只用可開版本清單算，不假設版本號連續（中間版本可能分享給了別組）。
  const pair = p ? comparePair(p.versions, p.version.n) : null
  const showCompare = compare && !!pair
  // 試算表占滿整頁，兩版並排比的是表格。讀不出表格（404）就照一般文件顯示文字、比文字。
  const table = !!p && isSpreadsheet(p.version.name)
  const sheets = useSheets(id, p?.version.n ?? 0, table)
  const before = useSheets(id, pair?.[0] ?? 0, table && showCompare)
  const after = useSheets(id, pair?.[1] ?? 0, table && showCompare)
  const compareText = showCompare && (!table || isMissing(before.error) || isMissing(after.error))
  const leftPage = usePage(id, pair?.[0] ?? null, compareText)
  const rightPage = usePage(id, pair?.[1] ?? null, compareText)
  // 簡報也一樣；畫面還沒好、或沒有畫面的時候，SlidesPage 自己會改列文字。
  const isSlides = !!p && isDeck(p.version.name)
  const deck = useDeck(id, p?.version.n ?? 0, isSlides)

  if (!isDocId(id)) return <p className={`${styles.state} ${styles.stateError}`} role="alert">文件編號的格式不對。</p>
  if (pin === 'invalid') return <DocUnavailable />
  if (page.isPending) return <p className={styles.state}>載入中…</p>
  if (isMissing(page.error)) return withdraw.unsure ? <Withdrawn withdraw={withdraw} /> : <DocUnavailable />
  if (page.error || !p) return <Failed message={page.error?.message} onRetry={() => void page.refetch()} />

  const current = p.version.n
  const latest = Math.max(...p.versions)
  const target = pinnedTarget(p.doc, current, query)
  const toCompare = pair ? () => setCompare((c) => !c) : undefined

  if (showCompare && !compareText) return <SheetComparePage page={p} pair={pair} before={before} after={after} onClose={() => setCompare(false)} />
  if (table && !showCompare && !isMissing(sheets.error)) {
    if (sheets.isPending) return <p className={styles.state}>讀取表格中…</p>
    if (!sheets.data) return <Failed message={sheets.error?.message} onRetry={() => void sheets.refetch()} />
    return <SheetPage page={p} book={sheets.data} target={target} refetch={refetch} withdraw={withdraw} onCompare={toCompare} />
  }

  if (isSlides && !showCompare && !isMissing(deck.error)) {
    if (deck.isPending) return <p className={styles.state}>讀取簡報中…</p>
    if (!deck.data) return <Failed message={deck.error?.message} onRetry={() => void deck.refetch()} />
    return <SlidesPage page={p} deck={deck.data} target={target} refetch={refetch} withdraw={withdraw} onCompare={toCompare} />
  }

  // 這一版是誰在哪裡分享的：頁面資料裡所有分享中，釘在這一版的那幾次。
  const here = p.sharings.filter((s) => s.version === current)
  const first = here[0]

  return (
    <>
      <div>
        <BackToSearch />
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
          <DocMeta page={p} />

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
            {toCompare ? (
              <Button aria-pressed={showCompare} className={showCompare ? styles.linkButtonOn : ''} onClick={toCompare}>
                兩版並排
              </Button>
            ) : null}
            {p.refetchable ? <RefetchButton refetch={refetch} version={current} /> : null}
            <WithdrawButton withdraw={withdraw} title={p.version.title} />
          </div>
          <RefetchNote refetch={refetch} version={current} />
          <WithdrawAsk withdraw={withdraw} />

          <StatusBanners status={p} originalUrl={first ? safeHttpUrl(first.url) : null} />

          {hasNewerVersion(current, latest) && !showCompare ? <NewerHint page={p} /> : null}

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
              <FixedLink target={target} />
            </>
          )}
          <div className={styles.row}>
            <a href={api.rawUrl(p.doc, current)} download={p.version.name} className={styles.tap}>
              下載原檔
            </a>
            <UploadLink page={p} />
          </div>
        </article>

        <aside className={styles.aside}>
          <h2>這份文件被分享過的地方</h2>
          <SharingList page={p} pinned={showCompare ? null : current} />
        </aside>
      </div>
    </>
  )
}

const isMissing = (error: Error | null) => error instanceof ApiError && error.status === 404

function Failed({message, onRetry}: {message?: string; onRetry: () => void}) {
  return (
    <div className={`${styles.state} ${styles.stateError}`} role="alert">
      <p>{message}</p>
      <Button onClick={onRetry}>重試</Button>
    </div>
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
