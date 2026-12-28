// 關聯工單（規則 38、39）：兩張單互相看得到，在哪一邊加、移除都一樣。
import {keepPreviousData, useMutation, useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useEffect, useRef, useState} from 'react'
import {ApiError, type TrackerTicket} from '../../api/index.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {linkWhy} from '../../core/tracker/whyNot.ts'
import {Button, Form, TextField} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {KindTag, StateBadge} from './parts.tsx'
import {trackerKey} from './queries.ts'
import styles from './ticket.module.css'
import {useTicketCache} from './ticketHooks.ts'

/** 一次列這麼多張；找不到想要的就多打幾個字。 */
const listed = 8

type Props = {ticket: TrackerTicket; /** 做完一件事之後說一聲。 */ onSaid: (message: string) => void}

export function TicketLinks({ticket, onSaid}: Props) {
  const {tracker} = useApi()
  const cache = useTicketCache(ticket.id)
  const heading = useRef<HTMLHeadingElement>(null)
  const [adding, setAdding] = useState(false)
  const closed = ticket.state.category === 'closed'
  const can = ticket.editable.length > 0
  const full = ticket.links.length >= trackerContract.linksMax

  const change = useMutation({
    mutationFn: ({other, add}: {other: number; add: boolean}) => (add ? tracker.link(ticket.id, other) : tracker.unlink(ticket.id, other)),
    async onSuccess(t, {other, add}) {
      await cache.replace(t)
      onSaid(add ? `已關聯工單 #${other}` : `已移除和工單 #${other} 的關聯`)
      if (!add) heading.current?.focus() // 剛才那顆按鈕不見了
    },
    onError: (e) => {
      if (e instanceof ApiError && e.status >= 400 && e.status < 500) cache.reread()
    },
  })
  const refused = change.error && (change.error instanceof ApiError && change.error.status === 404 ? linkWhy.gone : change.error instanceof ApiError && change.error.code === 'full' && full ? linkWhy.full : change.error.message)

  if (closed && !ticket.links.length) return null
  return (
    <section className={styles.card} aria-label="關聯工單">
      <div className={styles.fileHead}>
        <h2 ref={heading} tabIndex={-1}>
          關聯工單 <span className={styles.count}>{ticket.links.length}</span>
        </h2>
        {can ? (
          <Button aria-expanded={adding} onClick={() => setAdding(!adding)}>
            {adding ? '收起來' : '加關聯'}
          </Button>
        ) : (
          <p className={styles.muted}>{closed ? linkWhy.closed : linkWhy.notYours}</p>
        )}
      </div>
      {can && adding ? full ? <p className={styles.muted}>{linkWhy.full}</p> : <Finder ticket={ticket} busy={change.isPending} onPick={(other) => change.mutate({other, add: true})} /> : null}
      {refused ? (
        <p className={styles.alert} role="alert">
          {change.variables?.add ? '沒有加上' : '沒有移除'}：{refused}
        </p>
      ) : null}
      {ticket.links.length ? (
        <ul className={styles.links} aria-label="關聯工單清單">
          {ticket.links.map((l) => (
            <li key={l.id}>
              <Link to="/tracker/$id" params={{id: String(l.id)}} className={styles.linkName}>
                <span className={styles.muted}>#{l.id}</span> {l.title}
              </Link>
              <StateBadge state={l.state} />
              {can ? (
                <Button aria-label={`移除關聯工單 #${l.id}`} disabled={change.isPending} onClick={() => change.mutate({other: l.id, add: false})}>
                  移除
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

/** 用編號或標題找一張單。已經結束的只有用編號找得到，和清單頁的搜尋一樣。 */
function Finder({ticket, busy, onPick}: {ticket: TrackerTicket; busy: boolean; onPick: (id: number) => void}) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const box = useRef<HTMLDivElement>(null)
  const [typed, setTyped] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const t = setTimeout(() => setQ(typed.trim()), 250) // 打字中不要每個字都問
    return () => clearTimeout(t)
  }, [typed])
  useEffect(() => box.current?.querySelector('input')?.focus(), [])
  const search = useQuery({
    queryKey: trackerKey(subject, 'link-search', q),
    queryFn: ({signal}) => tracker.tickets({q}, undefined, signal),
    enabled: q !== '',
    placeholderData: keepPreviousData,
  })
  const others = q ? (search.data?.tickets ?? []).filter((t) => t.id !== ticket.id) : []
  const linked = (id: number) => ticket.links.some((l) => l.id === id)
  const choices = others.filter((t) => !linked(t.id))
  const status = !q ? '' : search.isPending ? '找尋中…' : !others.length ? linkWhy.notFound : others.length > listed ? `列出前 ${listed} 張，找不到的話多打幾個字。` : ''
  const pick = (id: number) => {
    onPick(id)
    setTyped('')
    setQ('')
    box.current?.querySelector('input')?.focus()
  }
  return (
    <div ref={box}>
      <Form
        className={styles.finder}
        aria-label="加關聯工單"
        onSubmit={(e) => {
          e.preventDefault()
          // 只剩一張可以選時，按 Enter 就是它；還在等結果時不算。
          if (choices.length === 1 && typed.trim() === q && !search.isFetching && !busy) pick(choices[0]!.id)
        }}
      >
        <TextField label="用編號或標題找" value={typed} onChange={setTyped} maxLength={trackerContract.queryMax} autoComplete="off" placeholder="例如 12，或標題裡的幾個字" />
        {search.error ? (
          <p className={styles.alert} role="alert">
            沒有找成：{search.error.message}
          </p>
        ) : (
          <p role="status" className={status ? styles.muted : 'sr-only'}>
            {status}
          </p>
        )}
        {others.length ? (
          <ul className={styles.links} aria-label="找到的工單">
            {others.slice(0, listed).map((t) => (
              <li key={t.id}>
                <KindTag kind={t.kind} />
                <span className={styles.linkName}>
                  <span className={styles.muted}>#{t.id}</span> {t.title}
                </span>
                <StateBadge state={t.state} />
                {linked(t.id) ? (
                  <span className={styles.muted}>已經關聯</span>
                ) : (
                  <Button aria-label={`關聯工單 #${t.id}`} disabled={busy} onClick={() => pick(t.id)}>
                    關聯
                  </Button>
                )}
              </li>
            ))}
          </ul>
        ) : null}
      </Form>
    </div>
  )
}
