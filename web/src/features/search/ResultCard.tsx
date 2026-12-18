import type {Result} from '../../api/index.ts'
import {splitHighlight} from '../../core/search.ts'
import {sourceLabel} from '../../core/sources.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {hasNewerVersion} from '../../core/version.ts'
import {Badge} from '../../ui/index.ts'
import {DocLink} from '../DocLink.tsx'
import styles from '../features.module.css'
import {StatusNotes} from '../StatusNotes.tsx'

/** 一份文件一張卡，底下是符合條件的每一次分享。每個連結都指向那次分享釘住的版本。 */
export function ResultCard({result, q}: {result: Result; q: string}) {
  const first = result.matches[0]
  return (
    <li className={styles.card}>
      <h3>
        {first ? (
          <DocLink to={{documentId: result.doc, versionId: String(first.sharing.version)}}>{first.title}</DocLink>
        ) : (
          result.doc
        )}
      </h3>
      <p className={styles.meta}>
        <span>文件編號：{result.doc}</span>
        <span>最新是第 {result.latest} 版</span>
      </p>
      <StatusNotes status={result} />
      <ul className={styles.matches}>
        {result.matches.map((m, i) => (
          <li key={i}>
            <p className={styles.meta}>
              <span>
                分享者：{m.sharing.sharedBy}（{sourceLabel(m.sharing.source)}
                {m.sharing.channel ? ` #${m.sharing.channel}` : ''}）
              </span>
              <span>分享日期：{m.sharing.sharedOn}</span>
              <span>文件作者：{m.author || '未標示'}</span>
              <span>收錄時間：{formatCapturedAt(m.sharing.recorded)}</span>
            </p>
            {m.snippet ? (
              <p className={styles.snippet}>
                {splitHighlight(m.snippet, q).map((s, j) => (s.hit ? <mark key={j}>{s.text}</mark> : <span key={j}>{s.text}</span>))}
              </p>
            ) : null}
            <div className={styles.badges}>
              <DocLink to={{documentId: result.doc, versionId: String(m.sharing.version)}}>開啟第 {m.sharing.version} 版</DocLink>
              <Badge tone="strong">這次分享的是第 {m.sharing.version} 版</Badge>
              {hasNewerVersion(m.sharing.version, result.latest) ? (
                <Badge tone="warn">之後有新版（目前最新是第 {result.latest} 版）</Badge>
              ) : (
                <Badge>就是最新版</Badge>
              )}
            </div>
          </li>
        ))}
      </ul>
    </li>
  )
}
