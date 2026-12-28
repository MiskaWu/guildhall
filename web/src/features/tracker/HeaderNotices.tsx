// 頁首的未讀數與通知清單。它在 SessionContext 外面，身分要自己問 useMe。
import {useMutation, useQuery, useQueryClient} from '@tanstack/react-query'
import {useNavigate, useRouter} from '@tanstack/react-router'
import {useEffect, useId, useRef, useState, type MouseEvent} from 'react'
import type {TrackerNotice} from '../../api/index.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {dayText} from '../../core/tracker/daily.ts'
import {noticeText, noticeVerb, unreadBadge} from '../../core/tracker/lists.ts'
import {groupNotices, groupSize, type NoticeGroup} from '../../core/tracker/listTools.ts'
import {Button} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useMe} from '../queries.ts'
import styles from './HeaderNotices.module.css'
import {LoadState} from './LoadState.tsx'
import {trackerKey} from './queries.ts'
import {useMarkTicketRead} from './useReadTicket.ts'

/** 一則通知點了去哪、怎麼寫：說的是一份日報，或一張工單。 */
function about(n: TrackerNotice) {
  if (n.daily) {
    const {author, day, at} = n.daily
    return {to: {to: '/tracker/daily/standup', search: {day, who: author.subject}} as const, title: `${author.name}的日報，${dayText(day)}`, what: `${noticeVerb[n.reason]}：${author.name} 遇到阻礙`, at}
  }
  return {to: {to: '/tracker/$id', params: {id: String(n.ticket)}} as const, title: `#${n.ticket} ${n.title}`, what: n.event ? noticeText({reason: n.reason, event: n.event}) : '', at: n.event?.at ?? ''}
}

export function HeaderNotices() {
  const me = useMe()
  return me.data ? <Notices key={me.data.subject} subject={me.data.subject} /> : null
}

function Notices({subject}: {subject: string}) {
  const {tracker} = useApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const router = useRouter()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const toggle = useRef<HTMLButtonElement>(null)
  const panelId = useId()
  // 和其他頁面共用同一份「我」；分頁開著時每分鐘看一次有沒有新通知。
  const mine = useQuery({queryKey: trackerKey(subject, 'me'), queryFn: ({signal}) => tracker.me(signal), refetchInterval: 60_000})
  const list = useQuery({queryKey: trackerKey(subject, 'notices'), queryFn: ({signal}) => tracker.notices(signal), enabled: open, staleTime: 0})
  const read = useMutation({
    mutationFn: (ids: {from?: number; upTo: number}) => tracker.readNotices(ids),
    onSettled: () => Promise.all(['me', 'notices', 'home'].map((what) => qc.invalidateQueries({queryKey: trackerKey(subject, what)}))),
  })
  const readTicket = useMarkTicketRead(subject)
  const unread = mine.data?.unread ?? 0

  useEffect(() => {
    if (!open) return
    const onPointer = (e: PointerEvent) => {
      if (e.target instanceof Node && !root.current?.contains(e.target)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      setOpen(false)
      toggle.current?.focus()
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  // 真的到了那一頁才標已讀：被「還有沒送出的內容」攔下來時，通知要留著。
  const go = async (e: MouseEvent, {latest, unread, upTo}: NoticeGroup) => {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey) return // 開新分頁照瀏覽器的做法
    e.preventDefault()
    const {to} = about(latest)
    await navigate(to)
    if (router.state.location.pathname !== router.buildLocation(to).pathname) return
    setOpen(false)
    if (!unread) return
    if (latest.ticket === null) return read.mutate({from: latest.id, upTo: latest.id}) // 日報：只有這一則
    const id = latest.ticket
    // 內頁自己也會標；但人可能本來就在那張單上，畫面還是舊的，所以這裡標一次，並讓那張單重新讀。
    readTicket.mutate({id, upTo})
    void qc.invalidateQueries({queryKey: trackerKey(subject, 'ticket', id)})
  }

  const notices = list.data?.notices ?? []
  return (
    <div className={styles.notices} ref={root}>
      <button
        ref={toggle}
        type="button"
        className={styles.toggle}
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        aria-label={unread ? `通知，${unread} 則未讀` : '通知'}
        onClick={() => setOpen((v) => !v)}
      >
        <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10 21a2 2 0 0 0 4 0" />
        </svg>
        {unread ? (
          <span className={styles.count} aria-hidden="true">
            {unreadBadge(unread)}
          </span>
        ) : null}
      </button>
      {open ? (
        <div id={panelId} className={styles.panel} role="region" aria-label="通知清單">
          {list.data ? (
            notices.length ? (
              <>
                {notices.some((n) => !n.read) ? (
                  <Button onClick={() => read.mutate({upTo: Math.max(...notices.map((n) => n.id))})} disabled={read.isPending}>
                    全部標成已讀
                  </Button>
                ) : null}
                <ul className={styles.list}>
                  {groupNotices(notices).map((g) => {
                    const {to, title, what, at} = about(g.latest)
                    return (
                      <li key={g.latest.id}>
                        <a href={router.buildLocation(to).href} className={g.unread ? `${styles.item} ${styles.unread}` : styles.item} onClick={(e) => void go(e, g)}>
                          <span className={styles.title}>
                            {g.unread ? <span className={styles.dot}>未讀</span> : null} {title}
                          </span>
                          <span className={styles.what}>{what}</span>
                          <span className={styles.what}>
                            {formatCapturedAt(at, 'Asia/Taipei')}
                            {groupSize(g) ? <b className={styles.size}>{groupSize(g)}</b> : null}
                          </span>
                        </a>
                      </li>
                    )
                  })}
                </ul>
              </>
            ) : (
              <p className={styles.what}>現在沒有通知。</p>
            )
          ) : (
            <LoadState error={list.error} retry={() => void list.refetch()} />
          )}
        </div>
      ) : null}
    </div>
  )
}
