import {useEffect, useRef} from 'react'
import type {Page, Workbook} from '../api/index.ts'
import {Button} from '../ui/index.ts'
import {SheetCompare} from '../viewers/SheetCompare.tsx'
import styles from './features.module.css'

type Query = {data?: Workbook; error: Error | null; refetch: () => unknown}
type Props = {page: Page; pair: readonly [earlier: number, latest: number]; before: Query; after: Query; onClose: () => void}

/** 試算表的兩版並排：頁首一行，其他都給表格。 */
export function SheetComparePage({page: p, pair, before, after, onClose}: Props) {
  const back = useRef<HTMLButtonElement>(null)
  useEffect(() => back.current?.focus({preventScroll: true}), []) // 剛才按的「兩版並排」已經不在畫面上
  const failed = [before, after].filter((q) => !q.data && q.error)
  const [old, now] = [`第 ${pair[0]} 版`, `第 ${pair[1]} 版`]
  return (
    <section className={styles.wide} aria-label="兩版並排">
      <div className={`${styles.wideHead} ${styles.wideLine}`}>
        <Button ref={back} onClick={onClose}>
          回到表格
        </Button>
        <h1>{p.version.title}</h1>
        <p className={`${styles.small} ${styles.muted}`}>
          {old} → {now}
          <span className={styles.wideOnly}>（最新）</span>
        </p>
      </div>
      {failed.length ? (
        <div className={`${styles.state} ${styles.stateError}`} role="alert">
          <p>{failed[0]!.error!.message}</p>
          <Button onClick={() => failed.forEach((q) => void q.refetch())}>重試</Button>
        </div>
      ) : before.data && after.data ? (
        <SheetCompare before={before.data} after={after.data} names={[old, `${now}（最新）`]} />
      ) : (
        <p className={styles.state}>讀取表格中…</p>
      )}
    </section>
  )
}
