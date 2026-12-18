import {useQueryClient} from '@tanstack/react-query'
import {Link, Outlet} from '@tanstack/react-router'
import {useEffect, useRef} from 'react'
import {ApiError} from '../api/index.ts'
import {brandingCssVars, defaultBranding} from '../core/branding.ts'
import {Button} from '../ui/index.ts'
import styles from './features.module.css'
import {useBranding, useMe} from './queries.ts'

export function Layout() {
  const qc = useQueryClient()
  const me = useMe()
  const brandingQuery = useBranding()
  // 品牌讀不到時用中性預設，不擋住整個畫面。
  const branding = brandingQuery.data ?? defaultBranding

  useEffect(() => {
    const root = document.documentElement
    const vars = brandingCssVars(branding)
    for (const [k, v] of Object.entries(vars)) root.style.setProperty(k, v)
    document.title = branding.name
    return () => {
      for (const k of Object.keys(vars)) root.style.removeProperty(k)
    }
  }, [branding])

  // 換了身分就清掉舊身分的查詢快取（ADR-001）。
  const lastUser = useRef<string | null>(null)
  const userId = me.data?.subject ?? null
  useEffect(() => {
    if (!userId) return
    if (lastUser.current && lastUser.current !== userId) qc.removeQueries({predicate: (q) => q.queryKey[0] !== 'me'})
    lastUser.current = userId
  }, [userId, qc])

  let body
  if (me.isPending) body = <p className={styles.state}>載入中…</p>
  else if (me.error instanceof ApiError && me.error.status === 401) body = <p className={styles.state}>正在前往登入…</p>
  else if (me.error)
    body = (
      <div className={`${styles.state} ${styles.stateError}`} role="alert">
        <p>{me.error.message}</p>
        <Button onClick={() => void me.refetch()}>重試</Button>
      </div>
    )
  else body = <Outlet />

  return (
    <div className={styles.shell}>
      <header className={styles.header}>
        <Link to="/" className={styles.brand}>
          {branding.logoUrl ? <img src={branding.logoUrl} alt="" className={styles.logo} /> : null}
          <span>{branding.name}</span>
        </Link>
        <nav className={styles.nav} aria-label="主選單">
          <Link to="/search">搜尋</Link>
          <Link to="/capture">收錄</Link>
        </nav>
        {me.data ? <span className={styles.user}>{me.data.name}{me.data.admin ? '（管理者）' : ''}</span> : null}
      </header>
      <main className={styles.main}>{body}</main>
    </div>
  )
}
