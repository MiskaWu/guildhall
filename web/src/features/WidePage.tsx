import {useRouter} from '@tanstack/react-router'
import {useRef, useState, type ReactNode} from 'react'
import type {Page} from '../api/index.ts'
import {documentLink, type DocumentTarget} from '../core/target.mts'
import {safeHttpUrl} from '../core/url.ts'
import {hasNewerVersion} from '../core/version.ts'
import {Button, SelectField} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import {BackToSearch, DocMeta, FixedLink, NewerHint, place, SharingList, UploadLink} from './DocParts.tsx'
import styles from './features.module.css'
import {hasRefetchNote, RefetchButton, RefetchNote, type Refetch} from './Refetch.tsx'
import {StatusBanners} from './StatusNotes.tsx'
import {WithdrawAsk, WithdrawButton, type Withdraw} from './Withdraw.tsx'

export type WideProps = {page: Page; target: DocumentTarget; refetch: Refetch; withdraw: Withdraw; onCompare?: () => void}

type Props = WideProps & {
  /** 「兩版並排」那顆按鈕怎麼寫；比的不是看到的樣子時要說清楚。 */
  compareLabel?: string
  /** 內容；aside 是打開的分享紀錄（沒打開是 null），close 把它收起來。 */
  children: (side: {aside: ReactNode; close: () => void}) => ReactNode
}

/** 試算表與簡報的文件頁：內容占滿頁首以下的整個視窗，其他的收在「分享紀錄」裡。 */
export function WidePage({page: p, target, refetch, withdraw, onCompare, compareLabel = '兩版並排', children}: Props) {
  const api = useApi()
  const router = useRouter()
  const [showSharings, setShowSharings] = useState(false)
  const toggle = useRef<HTMLButtonElement>(null)
  const current = p.version.n
  const versionId = String(current)
  const latest = Math.max(...p.versions)
  const first = p.sharings.find((s) => s.version === current)
  const versionName = (n: number) => `第 ${n} 版${n === latest ? '（最新）' : ''}`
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
      {children({
        aside: showSharings ? (
          <>
            <div className={styles.wideAside}>
              <h2>這份文件被分享過的地方</h2>
              <Button onClick={close}>關閉</Button>
            </div>
            <SharingList page={p} pinned={current} />
            {p.missing || p.restored ? null : <StatusBanners status={p} originalUrl={first ? safeHttpUrl(first.url) : null} />}
            <DocMeta page={p} />
            <FixedLink target={{documentId: target.documentId, versionId}} />
            <div className={styles.row}>
              {onCompare ? <Button onClick={onCompare}>{compareLabel}</Button> : null}
              <UploadLink page={p} />
              {/* 手機的頁首放不下，改放這裡 */}
              <a href={api.rawUrl(p.doc, current)} download={p.version.name} className={`${styles.tap} ${styles.narrowOnly}`}>
                下載原檔
              </a>
              <WithdrawButton withdraw={withdraw} title={p.version.title} className={styles.narrowOnly} />
            </div>
          </>
        ) : null,
        close: () => setShowSharings(false),
      })}
    </section>
  )
}
