import type {DocVersion} from '../api/index.ts'
import styles from './viewers.module.css'

type Props = {version: DocVersion; rawUrl: string}

/** 文字檢視器。Office 檔先提供下載原檔，之後再加預覽。 */
export function DocumentViewer({version, rawUrl}: Props) {
  if (version.text !== undefined) {
    return (
      <article className={styles.text} aria-label="文件內容">
        {version.text}
      </article>
    )
  }
  return (
    <div className={styles.download} role="status">
      <p>這個格式（{version.fileName}）目前還不能預覽。</p>
      <a href={rawUrl} download={version.fileName}>
        下載原檔
      </a>
    </div>
  )
}
