import {useRouter} from '@tanstack/react-router'
import {useRef, useState} from 'react'
import type {Page, Workbook} from '../api/index.ts'
import {documentLink, type DocumentTarget} from '../core/target.mts'
import {safeHttpUrl} from '../core/url.ts'
import {hasNewerVersion} from '../core/version.ts'
import {Button, SelectField} from '../ui/index.ts'
import {SheetViewer} from '../viewers/SheetViewer.tsx'
import {useApi} from './apiContext.tsx'
import {BackToSearch, DocMeta, FixedLink, NewerHint, place, SharingList, UploadLink} from './DocParts.tsx'
import styles from './features.module.css'
import {hasRefetchNote, RefetchButton, RefetchNote, type Refetch} from './Refetch.tsx'
import {StatusBanners} from './StatusNotes.tsx'
import {WithdrawAsk, WithdrawButton, type Withdraw} from './Withdraw.tsx'

type Props = {page: Page; book: Workbook; target: DocumentTarget; refetch: Refetch; withdraw: Withdraw; onCompare?: () => void}

/** 試算表的文件頁：表格占滿頁首以下的整個視窗，其他的收在「分享紀錄」裡。 */
export function SheetPage({page: p, book, target, refetch, withdraw, onCompare}: Props) {
  const api = useApi()
  const router = useRouter()
  const [showSharings, setShowSharings] = useState(false)
  const toggle = useRef<HTMLButtonElement>(null)
  const current = p.version.n
  const versionId = String(current)
  const latest = Math.max(...p.versions)
  const first = p.sharings.find((s) => s.version === current)
  const versionName = (n: number) => `第 ${n} 版${n === latest ? '（最新）' : ''}`
  const start = target.anchor?.kind === 'cell' ? {sheet: target.anchor.sheetId, cell: target.anchor.cell} : undefined
  const close = () => {
    setShowSharings(false)
    toggle.current?.focus()
  }

  return (
    <section
      className={styles.wide}
      aria-label="文件內容"
      onKeyDown={(e) => {
        if (e.key === 'Escape' && showSharings && !e.defaultPrevented) close()
      }}
    >
      <div className={styles.wideHead}>
        <BackToSearch />
        <h1>{p.version.title}</h1>
        <p className={`${styles.small} ${styles.muted}`}>
          {p.versions.length > 1 ? '' : versionName(current)}
          {p.versions.length > 1 || !first ? '' : ' · '}
          {first ? `${first.sharedBy} 在 ${place(first)} 分享，${first.sharedOn}` : ''}
        </p>
        <div className={styles.wideActions}>
          {p.versions.length > 1 ? (
            <SelectField
              inline
              label="版本"
              options={[...p.versions].reverse().map((n) => ({value: String(n), label: versionName(n)}))}
              value={versionId}
              onChange={(n) => {
                if (n && n !== versionId) router.history.push(documentLink({documentId: p.doc, versionId: n}))
              }}
            />
          ) : null}
          {p.refetchable ? <RefetchButton refetch={refetch} version={current} /> : null}
          <Button ref={toggle} aria-expanded={showSharings} className={showSharings ? styles.linkButtonOn : ''} onClick={() => setShowSharings((on) => !on)}>
            分享紀錄 {p.sharings.length}
          </Button>
          <a href={api.rawUrl(p.doc, current)} download={p.version.name} className={`${styles.linkButton} ${styles.wideOnly}`}>
            下載原檔
          </a>
          <WithdrawButton withdraw={withdraw} title={p.version.title} className={styles.wideOnly} />
        </div>
      </div>
      {p.missing || p.restored || hasNewerVersion(current, latest) || hasRefetchNote(refetch, current) || withdraw.asking ? (
        <div className={styles.wideNotes}>
          <RefetchNote refetch={refetch} version={current} />
          <WithdrawAsk withdraw={withdraw} />
          {p.missing || p.restored ? <StatusBanners status={p} /> : null}
          {hasNewerVersion(current, latest) ? <NewerHint page={p} /> : null}
        </div>
      ) : null}
      <SheetViewer
        book={book}
        start={start}
        linkTo={(sheetId, cell) => location.origin + documentLink({documentId: p.doc, versionId, anchor: {kind: 'cell', sheetId, cell}})}
        onPick={() => setShowSharings(false)}
        aside={
          showSharings ? (
            <>
              <div className={styles.wideAside}>
                <h2>這份文件被分享過的地方</h2>
                <Button onClick={close}>關閉</Button>
              </div>
              <SharingList page={p} pinned={current} />
              {p.missing || p.restored ? null : <StatusBanners status={p} originalUrl={first ? safeHttpUrl(first.url) : null} />}
              <DocMeta page={p} />
              <FixedLink target={{documentId: p.doc, versionId}} />
              <div className={styles.row}>
                {onCompare ? <Button onClick={onCompare}>兩版並排（比文字）</Button> : null}
                <UploadLink page={p} />
                {/* 手機的頁首放不下，改放這裡 */}
                <a href={api.rawUrl(p.doc, current)} download={p.version.name} className={`${styles.tap} ${styles.narrowOnly}`}>
                  下載原檔
                </a>
                <WithdrawButton withdraw={withdraw} title={p.version.title} className={styles.narrowOnly} />
              </div>
            </>
          ) : null
        }
      />
    </section>
  )
}
