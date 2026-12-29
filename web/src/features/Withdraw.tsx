import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useEffect, useId, useRef, useState} from 'react'
import {flushSync} from 'react-dom'
import {ApiError} from '../api/index.ts'
import {Button, CopyLink} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import {BackToSearch} from './DocParts.tsx'
import styles from './features.module.css'
import {forgetDocs} from './queries.ts'
import {useSession} from './session.tsx'

// 管理者撤下與恢復一份文件。能不能撤下由伺服器決定，這裡只決定要不要顯示按鈕。
// 撤下的文件對所有人（包含管理者）都和不存在一樣，所以「這份已經撤下」只存在按下去的這一頁的記憶體裡：
// 不進網址、不進瀏覽器的儲存，重新整理或別人打開，看到的就是 DocUnavailable。

/**
 * 送出撤下（false）或恢復（true）；文件頁與收錄頁的面板共用。
 * 成功後讀過的文件內容一律丟掉，回上一頁或搜尋結果才不會又看到；回應回來時人已經走到別頁也一樣。
 */
export function useSetAccess(doc: string, onDone: (allowed: boolean) => void) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, boolean>({
    mutationFn: (allowed) => api.setAccess(doc, allowed),
    // 預設在斷線時會先擱著、連上了自己送出去；撤下不能在人已經離開之後才發生，所以斷線就是失敗。
    networkMode: 'always',
    onSuccess: (_, allowed) => {
      // 撤下時畫面要先換掉：還在畫面上的內容，清掉只會馬上再去要一次。
      if (!allowed) flushSync(() => onDone(false))
      forgetDocs(qc)
      if (allowed) onDone(true)
    },
  })
}

/** 回應沒回來、或伺服器自己出錯：它可能已經做了，不能說成功，也不能說沒做。 */
const isUnsure = (e: Error) => !(e instanceof ApiError) || e.status === 0 || e.status >= 500

/** 沒有成功時怎麼說。同一個動作送兩次結果一樣，所以不確定時請人再按一次。 */
export function accessFailure(allowed: boolean, e: Error): string {
  const did = allowed ? '恢復' : '撤下'
  if (isUnsure(e)) return `不確定有沒有${did}：${e.message}；重複按不會出錯。`
  if (e instanceof ApiError && e.status === 403) return `沒有${did}：你現在沒有管理者權限。${allowed ? '' : '原本看得到的人都還看得到。'}`
  return `沒有${did}：${e.message}。`
}

export type Withdraw = ReturnType<typeof useWithdraw>

/** 以文件為範圍，在版本之上呼叫（見 DocPage）：撤下的是整份，換一版看，問到一半、失敗的說明都還在。 */
export function useWithdraw(doc: string) {
  const {admin} = useSession()
  const [step, setStep] = useState<'open' | 'asking' | 'gone'>('open')
  const [title, setTitle] = useState('')
  const opener = useRef<HTMLElement>(null)
  const revoke = useSetAccess(doc, () => setStep('gone'))
  const restore = useSetAccess(doc, () => {
    revoke.reset()
    setStep('open')
  })
  return {
    doc,
    title,
    revoke,
    restore,
    asking: step === 'asking',
    gone: step === 'gone',
    /** 按過、不確定有沒有成功。管理者看得到每一份沒撤下的文件，所以這時再讀到 404 就是撤下了。 */
    unsure: admin && step === 'asking' && !!revoke.error && isUnsure(revoke.error),
    ask: (what: string, from: HTMLElement) => {
      opener.current = from
      setTitle(what)
      setStep('asking')
    },
    cancel: () => {
      revoke.reset()
      setStep('open')
      opener.current?.focus()
    },
  }
}

export function WithdrawButton({withdraw, title, className = ''}: {withdraw: Withdraw; title: string; className?: string}) {
  if (!useSession().admin) return null
  return (
    <Button
      className={`${styles.danger} ${className}`}
      aria-expanded={withdraw.asking}
      disabled={withdraw.revoke.isPending}
      onClick={(e) => (withdraw.asking ? withdraw.cancel() : withdraw.ask(title, e.currentTarget))}
    >
      撤下
    </Button>
  )
}

/** 先問一次，寫明後果；沒有成功時留在原地說明，可以再按。 */
export function WithdrawAsk({withdraw}: {withdraw: Withdraw}) {
  const {revoke, title, cancel} = withdraw
  const id = useId()
  if (!withdraw.asking) return null
  return (
    <div
      role="group"
      aria-labelledby={id}
      aria-describedby={`${id}-what`}
      className={`${styles.card} ${styles.withdraw}`}
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || revoke.isPending) return
        e.preventDefault()
        cancel()
      }}
    >
      <h2 id={id}>要撤下「{title}」嗎？</h2>
      <ul id={`${id}-what`}>
        <li>整份文件、每一版都會撤下。所有人（包含管理者）都看不到，搜尋也不會出現標題。</li>
        <li>原檔會保留，之後可以恢復。</li>
      </ul>
      {revoke.error ? (
        <p className={styles.alert} role="alert">
          {accessFailure(false, revoke.error)}
        </p>
      ) : null}
      <div className={styles.row}>
        <Button className={styles.dangerFill} disabled={revoke.isPending} onClick={() => revoke.mutate(false)}>
          {revoke.isPending ? '撤下中…' : '確定撤下'}
        </Button>
        <Button autoFocus disabled={revoke.isPending} onClick={cancel}>
          取消
        </Button>
      </div>
    </div>
  )
}

/** 剛撤下的那個人看到的畫面。 */
export function Withdrawn({withdraw}: {withdraw: Withdraw}) {
  const {doc, title, restore} = withdraw
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), []) // 剛才那顆按鈕不見了
  return (
    <>
      <div>
        <BackToSearch />
      </div>
      <section className={styles.unavailable} aria-label="已撤下的文件">
        <h1 ref={heading} tabIndex={-1} className={styles.unavailableText}>
          「{title}」已經撤下
        </h1>
        <p>所有人（包含你）都看不到這份文件了，搜尋也不會出現。原檔還留著，恢復之後，原本看得到的人就又看得到。</p>
        <CopyLink link={doc} field="文件編號">
          複製編號
        </CopyLink>
        <p className={`${styles.small} ${styles.muted}`}>離開或重新整理這一頁之後，這裡只會寫「找不到」。到時候要恢復，請到收錄頁的「授權管理」輸入這個編號。</p>
        {restore.error ? (
          <p className={styles.alert} role="alert">
            {accessFailure(true, restore.error)}
          </p>
        ) : null}
        <div className={styles.row}>
          <Button disabled={restore.isPending} onClick={() => restore.mutate(true)}>
            {restore.isPending ? '恢復中…' : '恢復'}
          </Button>
        </div>
      </section>
    </>
  )
}
