import type {Version} from '../api/index.ts'
import {isSpreadsheet} from '../core/sheet.ts'
import {isDeck} from '../core/slides.ts'
import styles from './viewers.module.css'

// 這些副檔名直接當文字顯示；其他的提供下載原檔。
const textFile = /\.(md|markdown|txt|csv|json|log)$/i

type Props = {version: Version; rawUrl: string}

/** 文件的文字。試算表與簡報平常有自己的樣子（SheetViewer、SlidesViewer），兩版並排、或讀不出來時才到這裡。 */
export function DocumentViewer({version, rawUrl}: Props) {
  if (textFile.test(version.name)) {
    return (
      <article className={styles.text} aria-label="文件內容">
        {version.text}
      </article>
    )
  }
  const written = isSpreadsheet(version.name) ? '這裡把試算表寫成文字，一格一行。' : isDeck(version.name) ? '這裡把簡報寫成文字，照放映的順序。' : null
  return (
    <div className={styles.download} role="status">
      <p>{written ?? `這個格式（${version.name}）目前還不能預覽。`}</p>
      <a href={rawUrl} download={version.name}>
        下載原檔
      </a>
      {version.text ? (
        <details className={styles.extracted} open={!!written}>
          <summary>搜尋用的擷取文字</summary>
          <pre>{version.text}</pre>
        </details>
      ) : null}
    </div>
  )
}
