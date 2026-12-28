import {Link} from '@tanstack/react-router'
import styles from './features.module.css'

/**
 * 文件不存在、被撤下、沒有權限，或網址上的版本號不合法：畫面上一模一樣，只有這一句話，
 * 別人不能從這頁猜出文件存不存在；也沒有「申請權限」。
 */
export function DocUnavailable() {
  return (
    <div className={styles.unavailable}>
      <p role="alert" className={styles.unavailableText}>
        找不到，或你沒有權限查看
      </p>
      <div className={styles.row}>
        <Link to="/search" className={styles.linkButton}>
          搜尋其他文件
        </Link>
        <Link to="/docs" className={styles.linkButton}>
          回文件首頁
        </Link>
      </div>
    </div>
  )
}
