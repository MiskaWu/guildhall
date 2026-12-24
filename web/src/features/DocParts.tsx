import type {ReactNode} from 'react'
import {Link, useRouter} from '@tanstack/react-router'
import type {Page, Sharing} from '../api/index.ts'
import {documentLink, type DocumentTarget} from '../core/target.mts'
import {initialOf} from '../core/people.ts'
import {placeLabel} from '../core/sources.ts'
import {formatCapturedAt} from '../core/time.ts'
import {safeHttpUrl} from '../core/url.ts'
import {newerOpenableCount} from '../core/version.ts'
import {Avatar, CopyLink} from '../ui/index.ts'
import {DocLink} from './DocLink.tsx'
import styles from './features.module.css'
import {lastSearch} from './lastSearch.ts'
import {SharerEdit} from './SharerEdit.tsx'

// 文件頁的零件：一般文件和試算表排法不同，內容是同一套。

export const place = (s: Sharing) => placeLabel(s.source, s.channel)

/** 有上一頁就走上一頁（搜尋條件、捲動位置都還在）；沒有（直接貼網址進來）才帶回最近一次的條件，沒有就是空搜尋。 */
export function BackToSearch() {
  const router = useRouter()
  return (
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
  )
}

export function DocMeta({page: p}: {page: Page}) {
  const groups = [...new Set(p.sharings.map((s) => s.group.name))]
  return (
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
  )
}

export function NewerHint({page: p}: {page: Page}) {
  const latest = Math.max(...p.versions)
  return (
    <p className={`${styles.card} ${styles.hint}`}>
      這不是最新版：之後還有 {newerOpenableCount(p.versions, p.version.n)} 版可以看，最新是第 {latest} 版。{' '}
      <DocLink to={{documentId: p.doc, versionId: String(latest)}} className={styles.tap}>
        看最新版
      </DocLink>
    </p>
  )
}

/** 固定連結永遠打開同一版。 */
export function FixedLink({target}: {target: DocumentTarget}) {
  return (
    <>
      <CopyLink link={location.origin + documentLink(target)} field="固定連結" primary>
        複製固定連結
      </CopyLink>
      <p className={`${styles.small} ${styles.muted}`}>固定連結永遠打開第 {target.versionId} 版，之後改版也不會變。</p>
    </>
  )
}

export function UploadLink({page: p}: {page: Page}): ReactNode {
  return (
    <Link to="/capture" search={{doc: p.doc}} className={styles.tap}>
      上傳新版
    </Link>
  )
}

/** 每一次分享：誰、在哪、什麼時候，連到它那一版。pinned 是正在看的版本。 */
export function SharingList({page: p, pinned}: {page: Page; pinned: number | null}) {
  return (
    <ul className={styles.sideList}>
      {p.sharings.map((s) => {
        const orig = safeHttpUrl(s.url)
        return (
          <li key={s.id} className={styles.sideItem}>
            <DocLink
              to={{documentId: p.doc, versionId: String(s.version)}}
              className={styles.sideLink}
              aria-current={s.version === pinned ? 'page' : undefined}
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
  )
}
