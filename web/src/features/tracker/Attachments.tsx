// 開單時要附的截圖與影片。工單建立之後才傳得上去，這裡只管挑檔、預覽與每個檔案目前怎樣。
import {useEffect, useState} from 'react'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {fileRules} from '../../core/tracker/whyNot.ts'
import {Button} from '../../ui/index.ts'
import styles from './NewPage.module.css'

export type Pending = {key: number; file: File; state: 'waiting' | 'sending' | 'done' | 'failed'; why?: string}

const stateText = {waiting: '', sending: '上傳中…', done: '已上傳', failed: ''} as const

export function Attachments({files, onAdd, onRemove, locked}: {files: readonly Pending[]; onAdd: (files: File[]) => void; onRemove: (key: number) => void; locked: boolean}) {
  return (
    <div className={styles.attachments}>
      {locked ? null : (
        <label className={styles.drop}>
          <span className={styles.dropButton}>加截圖或影片</span>
          <span className={styles.hint}>可以直接貼上或拖進來，建立後上傳。{fileRules}</span>
          <input
            className="sr-only"
            type="file"
            multiple
            accept={trackerContract.fileTypes.join(',')}
            onChange={(e) => {
              onAdd([...(e.target.files ?? [])])
              e.target.value = '' // 移掉之後可以再選同一個檔
            }}
          />
        </label>
      )}
      {files.length ? (
        <ul className={styles.files} aria-label="附件">
          {files.map((p) => (
            <li key={p.key} className={styles.file}>
              <Preview file={p.file} />
              <span className={styles.fileText}>
                <span className={styles.fileName}>{p.file.name}</span>
                {p.why ? <span className={styles.failed}>{p.why}</span> : <span className={styles.hint}>{stateText[p.state]}</span>}
              </span>
              {p.state === 'done' || p.state === 'sending' ? null : (
                <Button onClick={() => onRemove(p.key)} aria-label={`移除 ${p.file.name}`}>
                  移除
                </Button>
              )}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

/** 網站不允許 blob: 圖片，預覽用 data:。影片只列檔名。 */
function Preview({file}: {file: File}) {
  const [src, setSrc] = useState<string | null>(null)
  const image = file.type.startsWith('image/') && file.size <= trackerContract.fileMaxBytes
  useEffect(() => {
    if (!image) return
    const reader = new FileReader()
    reader.onload = () => setSrc(String(reader.result))
    reader.readAsDataURL(file)
    return () => reader.abort()
  }, [file, image])
  return src ? <img src={src} alt="" className={styles.thumb} /> : null
}
