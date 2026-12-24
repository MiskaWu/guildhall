import {useState} from 'react'
import {Button} from './Button.tsx'
import styles from './components.module.css'

type Props = {
  link: string
  /** 按鈕上的字。 */
  children: string
  /** 給了就一直顯示連結的欄位，這是它的名稱；沒給的話，複製不了時才顯示，讓人自己複製。 */
  field?: string
  primary?: boolean
}

/** 複製一個連結。用的地方換了連結就要換 key，「已複製」才不會留在別的連結上。 */
export function CopyLink({link, children, field, primary}: Props) {
  const [state, setState] = useState<'copied' | 'refused' | null>(null)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      setState('copied')
    } catch {
      setState('refused') // 沒有剪貼簿權限
    }
  }
  return (
    <div className={styles.copy}>
      <Button variant={primary ? 'primary' : 'plain'} onClick={() => void copy()}>
        {children}
      </Button>
      {field || state === 'refused' ? <input readOnly value={link} aria-label={field ?? '連結'} onFocus={(e) => e.currentTarget.select()} /> : null}
      <span role="status">{state === 'copied' ? '已複製' : ''}</span>
    </div>
  )
}
