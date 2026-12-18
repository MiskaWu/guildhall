import styles from './components.module.css'

/** 圓形頭像，放名字的第一個字。名字另外會被讀出來，所以這個圈本身對輔助工具隱藏。 */
export function Avatar({initial, size = 36}: {initial: string; size?: number}) {
  return (
    <span className={styles.avatar} aria-hidden="true" style={{width: size, height: size, fontSize: Math.round(size * 0.4)}}>
      {initial}
    </span>
  )
}
