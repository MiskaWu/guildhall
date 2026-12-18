import {Link} from '@tanstack/react-router'
import type {SearchHit} from '../../api/index.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {sourceLabel} from '../../core/sources.ts'
import {splitHighlight} from '../../core/search.ts'
import {Badge} from '../../ui/index.ts'
import styles from '../features.module.css'

export function ResultItem({hit, q}: {hit: SearchHit; q: string}) {
  const {share} = hit
  const behind = share.version < hit.latestVersion
  return (
    <li className={styles.card}>
      <h3>
        <Link to="/docs/$id" params={{id: hit.docId}} search={{v: String(share.version)}}>
          {hit.title}
        </Link>
      </h3>
      <p className={styles.meta}>
        <span>
          分享者：{share.sharedBy}（{sourceLabel(share.source)} #{share.channel}）
        </span>
        <span>分享日期：{share.sharedAt}</span>
        <span>文件作者：{hit.author}</span>
        <span>收錄時間：{formatCapturedAt(share.capturedAt)}</span>
      </p>
      {hit.snippet ? (
        <p className={styles.snippet}>
          {splitHighlight(hit.snippet, q).map((s, i) => (s.hit ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>))}
        </p>
      ) : null}
      <div className={styles.badges}>
        <Badge tone="strong">這次分享的是第 {share.version} 版</Badge>
        {behind ? <Badge tone="warn">目前最新是第 {hit.latestVersion} 版</Badge> : <Badge>就是最新版</Badge>}
      </div>
    </li>
  )
}
