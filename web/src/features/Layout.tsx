import {useMutation, useQueryClient} from '@tanstack/react-query'
import {Link, Outlet, useNavigate, useRouterState} from '@tanstack/react-router'
import {Fragment, useEffect, useLayoutEffect, useState} from 'react'
import {brandingCssVars, defaultBranding} from '../core/branding.ts'
import {emptySearch} from '../core/search.ts'
import {loginUrl} from '../core/auth.ts'
import {initialOf} from '../core/people.ts'
import {Button} from '../ui/index.ts'
import {AccountMenu} from './AccountMenu.tsx'
import {useApi} from './apiContext.tsx'
import {onUnauthenticated} from './authEvents.ts'
import styles from './features.module.css'
import {navigateTo} from './navigation.ts'
import {useBranding, useMe, useVersion} from './queries.ts'
import {SearchForm} from './search/SearchForm.tsx'
import {SessionContext} from './session.tsx'
import {HeaderNotices} from './tracker/HeaderNotices.tsx'
import {UnsavedProvider, useHasUnsaved} from './unsaved.tsx'

export function Layout() {
  return (
    <UnsavedProvider>
      <LayoutInner />
    </UnsavedProvider>
  )
}

function LayoutInner() {
  const qc = useQueryClient()
  const api = useApi()
  const me = useMe()
  const brandingQuery = useBranding()
  const version = useVersion()
  const href = useRouterState({select: (s) => s.location.href})
  const pathname = useRouterState({select: (s) => s.location.pathname})
  const navigate = useNavigate()
  const inTracker = pathname === '/tracker' || pathname.startsWith('/tracker/')
  // 文件首頁與搜尋頁自己有搜尋表單，工單頁找的不是文件；其他頁面在標頭放一列關鍵字。
  const headerSearch = !!me.data && pathname !== '/' && pathname !== '/docs' && pathname !== '/search' && !inTracker
  // 最近一次收到 401 的時間；之後 me 又問成功（dataUpdatedAt 比它新），就不算失效了。
  const [expiredAt, setExpiredAt] = useState<number | null>(null)
  const expired = expiredAt !== null && me.dataUpdatedAt <= expiredAt
  const unsaved = useHasUnsaved()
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

  // 工單區有自己的一套顏色（ui/area-tracker.css）。畫之前就換好，進出工單才不會閃一下。
  const trackerLook = inTracker && !!me.data?.tracker
  useLayoutEffect(() => {
    if (!trackerLook) return
    document.documentElement.dataset.area = 'tracker'
    return () => void delete document.documentElement.dataset.area
  }, [trackerLook])

  // 任何請求回 401：沒有未送出的內容就直接去登入；有的話留在原地，由使用者決定。
  useEffect(() => onUnauthenticated(() => setExpiredAt(Date.now())), [])
  useEffect(() => {
    if (expired && !unsaved) navigateTo(loginUrl({next: href}))
  }, [expired, unsaved, href])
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
              <p>登入已失效。{unsaved ? '這一頁還有沒送出的內容，離開前請先留意。' : '正在前往登入…'}</p>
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
        <div className={`${styles.bar} ${me.data?.tracker ? styles.barWithAreas : ''}`}>
          <Link to="/" className={styles.brand}>
            {branding.logoUrl ? <img src={branding.logoUrl} alt="" className={styles.logo} /> : <span className={styles.mark} aria-hidden="true">{initialOf(branding.name)}</span>}
            <span className={styles.brandName}>{branding.name}</span>
          </Link>
          {me.data?.tracker ? (
            <nav className={styles.areas} aria-label="功能">
              <Link to="/tracker" className={`${styles.area} ${inTracker ? styles.areaOn : ''}`}>
                Team Tracker
              </Link>
              <Link to="/docs" className={`${styles.area} ${inTracker ? '' : styles.areaOn}`}>
                文件
              </Link>
            </nav>
          ) : null}
          {headerSearch ? (
            <div className={styles.headerSearch}>
              <SearchForm initial={emptySearch} variant="bar" onSubmit={(search) => void navigate({to: '/search', search})} />
            </div>
          ) : null}
          {me.data ? (
            <div className={styles.actions}>
              <Link to="/capture" className={`${styles.linkButton} ${pathname === '/capture' ? styles.linkButtonOn : ''}`}>
                收錄
              </Link>
              {me.data.tracker ? <HeaderNotices /> : null}
              <AccountMenu me={me.data} switchHref={loginUrl({next: href, prompt: 'login'})} onLogout={() => logout.mutate()} loggingOut={logout.isPending} />
            </div>
          ) : null}
        </div>
      </header>
      <main className={styles.main}>
        {logout.error ? (
          <p className={styles.alert} role="alert">
            登出失敗：{logout.error.message}
          </p>
        ) : null}
        {body}
      </main>
      {version.data ? (
        <footer className={styles.footer}>
          <small data-testid="build-version">
            {branding.name} {version.data}
          </small>
        </footer>
      ) : null}
    </div>
  )
}
