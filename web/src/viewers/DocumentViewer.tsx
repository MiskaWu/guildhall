import type {Version} from '../api/index.ts'
import {isSpreadsheet} from '../core/sheet.ts'
import styles from './viewers.module.css'

// 這些副檔名直接當文字顯示；其他（簡報…）先提供下載原檔，之後再加預覽。
const textFile = /\.(md|markdown|txt|csv|json|log)$/i

type Props = {version: Version; rawUrl: string}

/** 文件的文字。試算表平常是表格（SheetViewer），兩版並排、或讀不出表格時才到這裡，一格一行。 */
export function DocumentViewer({version, rawUrl}: Props) {
  if (textFile.test(version.name)) {
    return (
      <article className={styles.text} aria-label="文件內容">
        {version.text}
      </article>
    )
  }
  const sheet = isSpreadsheet(version.name)
  return (
    <div className={styles.download} role="status">
      <p>{sheet ? '這裡把試算表寫成文字，一格一行。' : `這個格式（${version.name}）目前還不能預覽。`}</p>
      <a href={rawUrl} download={version.name}>
        下載原檔
      </a>
      {version.text ? (
        <details className={styles.extracted} open={sheet}>
          <summary>搜尋用的擷取文字</summary>
          <pre>{version.text}</pre>
        </details>
      ) : null}
    </div>
  )
}
