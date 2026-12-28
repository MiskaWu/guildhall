import {useMutation, useQueryClient} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {ApiError} from '../api/index.ts'
import {linkResults} from '../core/connect.ts'
import {formatCapturedAt} from '../core/time.ts'
import {Button} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import styles from './features.module.css'
import {navigateTo} from './navigation.ts'
import {contentKey, useDiscordLinks, useLinkTicket} from './queries.ts'
import {useSession} from './session.tsx'

const route = getRouteApi('/connect/discord')

// 票過期或不對：讀票時是 404，按確認時是 422，對使用者是同一件事。
const isBadTicket = (e: unknown) => e instanceof ApiError && (e.status === 404 || e.status === 422)

/** 把 Discord 帳號連到登入的人。連著誰以伺服器列出來的為準，網址上的 result 只用來挑說明文字。 */
export function ConnectPage() {
  const me = useSession()
  const {ticket, result} = route.useSearch()
  return (
    <div className={styles.capture}>
      <h1>連結 Discord 帳號</h1>
      {!me.discord ? (
        <p>這個網站沒有開放從 Discord 收錄，不需要連結帳號。</p>
      ) : (
        <>
          {result ? (
            <p className={linkResults[result].ok ? styles.success : styles.alert} role={linkResults[result].ok ? 'status' : 'alert'}>
              {linkResults[result].text}
            </p>
          ) : null}
          {ticket ? <Confirm ticket={ticket} /> : null}
          <Linked asking={!!ticket} />
        </>
      )}
    </div>
  )
}

function Confirm({ticket}: {ticket: string}) {
  const api = useApi()
  const me = useSession()
  const asked = useLinkTicket(ticket)
  const start = useMutation({mutationFn: () => api.startLink(ticket), onSuccess: ({location}) => navigateTo(location)})

  if (isBadTicket(asked.error) || isBadTicket(start.error))
    return (
      <p className={styles.alert} role="alert">
        這個連結已經失效，它只有 10 分鐘有效。回 Discord 再按一次收錄，就會拿到新的。
      </p>
    )
  if (!asked.data)
    return asked.error ? (
      <div role="alert" className={styles.alert}>
        <p>{asked.error.message}</p>
        <Button onClick={() => void asked.refetch()}>重試</Button>
      </div>
    ) : (
      <p className={styles.muted}>載入中…</p>
    )
  return (
    <section className={`${styles.card} ${styles.optional}`} aria-label="確認連結">
      <p>
        要把 Discord 帳號 <strong>{asked.data.handle}</strong> 連到你的帳號 <strong>{me.name}</strong> 嗎？
      </p>
      <p>連好之後，{asked.data.handle} 在 Discord 按收錄，就會用你的身分收進這裡，收錄者會寫你的名字。</p>
      <p>
        <strong>只連你自己的 Discord 帳號。</strong>如果這個網址是別人傳給你的，請直接關掉這一頁。
      </p>
      {start.error ? (
        <p className={styles.alert} role="alert">
          {start.error.message}
        </p>
      ) : null}
      <div className={styles.row}>
        <Button variant="primary" disabled={start.isPending || start.isSuccess} onClick={() => start.mutate()}>
          {start.isPending || start.isSuccess ? '前往登入…' : '是我的帳號，連結'}
        </Button>
        <Link to="/docs" className={styles.linkButton}>
          不要連結
        </Link>
      </div>
      <p className={`${styles.small} ${styles.muted}`}>按下去之後會再確認一次你的登入。</p>
    </section>
  )
}

function Linked({asking}: {asking: boolean}) {
  const api = useApi()
  const me = useSession()
  const qc = useQueryClient()
  const navigate = route.useNavigate()
  const links = useDiscordLinks()
  const unlink = useMutation({
    mutationFn: () => api.unlink(),
    onSuccess: async () => {
      await qc.invalidateQueries({queryKey: contentKey(me.subject, 'discord-links')})
      // 網址上的「連好了」已經不是真的，拿掉。
      await navigate({search: (prev) => ({...prev, result: undefined}), replace: true})
    },
  })
  const ask = () => {
    if (window.confirm('確定要取消連結？之後在 Discord 按收錄，要重新連結才收得進來。已經收錄的東西不受影響。')) unlink.mutate()
  }

  if (!links.data)
    return links.error ? (
      <div role="alert" className={styles.alert}>
        <p>讀不到目前的連結：{links.error.message}</p>
        <Button onClick={() => void links.refetch()}>重試</Button>
      </div>
    ) : null
  if (!links.data.length)
    return asking ? null : <p>你還沒有連結 Discord 帳號。在 Discord 對有附件的訊息按收錄，第一次會給你一個連結帳號的按鈕。</p>
  return (
    <section className={`${styles.card} ${styles.optional}`} aria-label="已連結的帳號">
      <h2>已連結的 Discord 帳號</h2>
      <ul className={styles.sideList}>
        {links.data.map((l) => (
          <li key={l.handle + l.linked}>
            <strong>{l.handle}</strong> <span className={`${styles.small} ${styles.muted}`}>{formatCapturedAt(l.linked)} 連結</span>
          </li>
        ))}
      </ul>
      {unlink.error ? (
        <p className={styles.alert} role="alert">
          取消失敗，連結還在：{unlink.error.message}
        </p>
      ) : null}
      <div className={styles.row}>
        <Button disabled={unlink.isPending} onClick={ask}>
          {links.data.length > 1 ? '全部取消連結' : '取消連結'}
        </Button>
      </div>
    </section>
  )
}
