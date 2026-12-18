import {useMutation, useQueryClient} from '@tanstack/react-query'
import {Link, Outlet, useRouterState} from '@tanstack/react-router'
import {Fragment, useEffect, useState} from 'react'
import {brandingCssVars, defaultBranding} from '../core/branding.ts'
import {loginUrl} from '../core/auth.ts'
import {Button} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import {onUnauthenticated} from './authEvents.ts'
import styles from './features.module.css'
import {navigateTo} from './navigation.ts'
import {useBranding, useMe} from './queries.ts'
import {SessionContext} from './session.tsx'
import {hasUnsaved} from './unsaved.ts'

export function Layout() {
  const qc = useQueryClient()
  const api = useApi()
  const me = useMe()
  const brandingQuery = useBranding()
  const href = useRouterState({select: (s) => s.location.href})
  const [expired, setExpired] = useState(false)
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

  // 任何請求回 401：沒有未送出的內容就直接去登入；有的話留在原地，由使用者決定。
  useEffect(() => onUnauthenticated(() => setExpired(true)), [])
  useEffect(() => {
    if (expired && !hasUnsaved()) navigateTo(loginUrl({next: href}))
  }, [expired, href])

  // 換了身分：內容的快取以身分分開（見 queries.ts），這裡再把別人的清掉；畫面用 key 整個重建。
  const subject = me.data?.subject
  useEffect(() => {
    if (subject) qc.removeQueries({predicate: (q) => q.queryKey[0] === 'content' && q.queryKey[1] !== subject})
  }, [subject, qc])

  const logout = useMutation({
    mutationFn: () => api.logout(),
    onSuccess: () => {
      qc.clear()
      navigateTo('/')
    },
  })

  let body
  if (me.isPending) body = <p className={styles.state}>載入中…</p>
  else if (!me.data && expired) body = <p className={styles.state}>正在前往登入…</p>
  else if (!me.data)
    body = (
      <div className={`${styles.state} ${styles.stateError}`} role="alert">
        <p>{me.error?.message}</p>
        <Button onClick={() => void me.refetch()}>重試</Button>
      </div>
    )
  else
    body = (
      <SessionContext.Provider value={me.data}>
        <Fragment key={me.data.subject}>
          {expired ? (
            <div className={`${styles.state} ${styles.stateError}`} role="alert">
              <p>登入已失效。{hasUnsaved() ? '這一頁還有沒送出的內容，離開前請先留意。' : '正在前往登入…'}</p>
              <Button onClick={() => navigateTo(loginUrl({next: href}))}>前往登入</Button>
            </div>
          ) : null}
          <Outlet />
        </Fragment>
      </SessionContext.Provider>
    )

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
        {me.data ? (
          <div className={styles.user}>
            <span>
              {me.data.name}
              {me.data.admin ? '（管理者）' : ''}
            </span>{' '}
            <a href={loginUrl({next: href, prompt: 'login'})}>換帳號</a>{' '}
            <Button onClick={() => logout.mutate()} disabled={logout.isPending}>
              登出
            </Button>
          </div>
        ) : null}
      </header>
      <main className={styles.main}>
        {logout.error ? (
          <p className={styles.alert} role="alert">
            登出失敗：{logout.error.message}
          </p>
        ) : null}
        {body}
      </main>
    </div>
  )
}
