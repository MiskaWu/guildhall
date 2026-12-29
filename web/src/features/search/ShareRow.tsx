import type {Result, Sharing} from '../../api/index.ts'
import {initialOf, otherRecorder} from '../../core/people.ts'
import {splitHighlight} from '../../core/search.ts'
import {placeLabel} from '../../core/sources.ts'
import type {DocumentTarget} from '../../core/target.mts'
import {formatCapturedAt} from '../../core/time.ts'
import {shareVersionLine} from '../../core/version.ts'
import {Avatar} from '../../ui/index.ts'
import {DocLink} from '../DocLink.tsx'
import styles from '../features.module.css'
import {StatusChips} from '../StatusNotes.tsx'

type Match = Result['matches'][number]

const anchorOf = (m: Match): DocumentTarget['anchor'] =>
  m.cell ? {kind: 'cell', sheetId: m.sheet, cell: m.cell} : m.page ? {kind: 'page', page: m.page} : undefined

/** 一次分享一列：誰、在哪、什麼時候分享的，下面是那一版的文件。標題連到那次分享釘住的版本；在試算表或簡報裡找到的，直接停在那一格、那一張。 */
export function ShareRow({result, match, q}: {result: Result; match: Match; q: string}) {
  const s: Sharing = match.sharing
  const recorder = otherRecorder(s)
  return (
    <li className={styles.share}>
      <Avatar initial={initialOf(s.sharedBy)} size={40} />
      <div className={styles.shareBody}>
        <p className={styles.small}>
          <strong>{s.sharedBy}</strong>{' '}
          <span className={styles.muted}>
            分享到 {placeLabel(s.source, s.channel)} · <span className={styles.mono}>{s.sharedOn}</span>
            {recorder ? `（${recorder} 收錄）` : ''}
          </span>
        </p>
        <div className={`${styles.card} ${styles.shareCard}`}>
          <div className={styles.shareHead}>
            <h3 className={styles.shareTitle}>
              <DocLink to={{documentId: result.doc, versionId: String(s.version), anchor: anchorOf(match)}}>{match.title || result.doc}</DocLink>
            </h3>
            <StatusChips status={result} />
          </div>
          {match.snippet ? (
            <p className={`${styles.small} ${styles.snippet}`}>
              {splitHighlight(match.snippet, q).map((seg, j) => (seg.hit ? <mark key={j}>{seg.text}</mark> : <span key={j}>{seg.text}</span>))}
            </p>
          ) : null}
          <p className={styles.verLine}>{shareVersionLine(s.version, result.latest)}</p>
          <p className={`${styles.small} ${styles.muted}`}>
            作者 {match.author || '未標示'} · 收錄 <span className={styles.mono}>{formatCapturedAt(s.recorded)}</span> · 群組 {s.group.name}
          </p>
        </div>
      </div>
    </li>
  )
}
