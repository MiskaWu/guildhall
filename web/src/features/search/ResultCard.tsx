import {Link} from '@tanstack/react-router'
import type {Result} from '../../api/index.ts'
import {splitHighlight} from '../../core/search.ts'
import {sourceLabel} from '../../core/sources.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {Badge} from '../../ui/index.ts'
import styles from '../features.module.css'
import {StatusNotes} from '../StatusNotes.tsx'

/** 一份文件一張卡，底下是符合條件的每一次分享。 */
export function ResultCard({result, q}: {result: Result; q: string}) {
  return (
    <li className={styles.card}>
      <h3>
        <Link to="/docs/$id" params={{id: result.doc}}>
          {result.matches[0]?.title ?? result.doc}
        </Link>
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
              <Link to="/docs/$id" params={{id: result.doc}} search={{v: String(m.sharing.version)}}>
                {m.title}
              </Link>
              <Badge tone="strong">這次分享的是第 {m.sharing.version} 版</Badge>
              {m.sharing.version < result.latest ? <Badge tone="warn">之後有新版（目前最新是第 {result.latest} 版）</Badge> : <Badge>就是最新版</Badge>}
            </div>
          </li>
        ))}
      </ul>
    </li>
  )
}
