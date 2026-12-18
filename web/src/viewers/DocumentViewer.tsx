import type {Version} from '../api/index.ts'
import styles from './viewers.module.css'

// 這些副檔名直接當文字顯示；其他（Office、PDF…）先提供下載原檔，之後再加預覽。
const textFile = /\.(md|markdown|txt|csv|json|log)$/i

type Props = {version: Version; rawUrl: string}

export function DocumentViewer({version, rawUrl}: Props) {
  if (textFile.test(version.name)) {
    return (
      <article className={styles.text} aria-label="文件內容">
        {version.text}
      </article>
    )
  }
  return (
    <div className={styles.download} role="status">
      <p>這個格式（{version.name}）目前還不能預覽。</p>
      <a href={rawUrl} download={version.name}>
        下載原檔
      </a>
      {version.text ? (
        <details className={styles.extracted}>
          <summary>搜尋用的擷取文字</summary>
          <pre>{version.text}</pre>
        </details>
      ) : null}
    </div>
  )
}
