import {useQuery} from '@tanstack/react-query'
import {useEffect, useId, useState} from 'react'
import type {TrackerDailyTicket} from '../../../api/index.ts'
import {trackerContract} from '../../../core/tracker/contract.gen.ts'
import {dailyLabels} from '../../../core/tracker/daily.ts'
import {Button, TextField} from '../../../ui/index.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {StateBadge} from '../parts.tsx'
import {trackerKey} from '../queries.ts'
import styles from './daily.module.css'

type Props = {picked: readonly TrackerDailyTicket[]; onChange: (picked: readonly TrackerDailyTicket[]) => void; error?: string | undefined}

/** 連結工單。只是附上連結，不會改到那張單。 */
export function TicketPicker({picked, onChange, error}: Props) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const full = picked.length >= trackerContract.dailyTicketsMax
  return (
    <div className={styles.linked} role="group" aria-labelledby={id}>
      <p id={id} className={styles.label}>
        {dailyLabels.tickets}（選填）
      </p>
      {picked.length ? (
        <ul className={styles.tickets} aria-label="已連結">
          {picked.map((t) => (
            <li key={t.id} className={styles.picked}>
              <span className={styles.ticketTitle}>
                #{t.id} {t.title}
              </span>
              <Button aria-label={`拿掉 #${t.id}`} onClick={() => onChange(picked.filter((x) => x.id !== t.id))}>
                拿掉
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      {error ? (
        <p className={styles.error} role="alert">
          {error}
        </p>
      ) : null}
      {full ? <p className={styles.quiet}>一份日報最多連結 {trackerContract.dailyTicketsMax} 張。</p> : null}
      {open && !full ? <Finder picked={picked} onPick={({id, kind, title, state}) => onChange([...picked, {id, kind, title, state}])} /> : null}
      {full ? null : (
        <Button className={styles.fit} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
          {open ? '選好了' : '＋ 連結工單'}
        </Button>
      )}
    </div>
  )
}

/** 還沒打字時列出我手上的單；打了字就找全部的，結束的也找得到。 */
function Finder({picked, onPick}: {picked: Props['picked']; onPick: (t: TrackerDailyTicket) => void}) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const [typed, setTyped] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const wait = setTimeout(() => setQ(typed.trim()), 300) // 停下來才找，不是每個字都問一次
    return () => clearTimeout(wait)
  }, [typed])
  const home = useQuery({queryKey: trackerKey(subject, 'home'), queryFn: ({signal}) => tracker.home(signal), enabled: !q})
  const found = useQuery({queryKey: trackerKey(subject, 'tickets', {q}, 'pick'), queryFn: ({signal}) => tracker.tickets({q}, undefined, signal), enabled: !!q})
  const {error, isPending} = q ? found : home
  const rows = (q ? found.data?.tickets : home.data && [...home.data.mine, ...home.data.review])?.filter((t) => !picked.some((p) => p.id === t.id)).slice(0, 8)
  return (
    <div className={styles.finder}>
      <TextField
        label="找工單"
        placeholder="編號或標題裡的字"
        maxLength={trackerContract.queryMax}
        value={typed}
        onChange={setTyped}
        onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()} // 在這裡按 Enter 不是要交日報
      />
      <p className={styles.quiet} role="status">
        {error ? `找不了工單：${error.message}` : isPending ? '找工單中…' : rows?.length ? (q ? '找到這些，點一下就連結：' : '你手上的單，點一下就連結：') : q ? '沒有找到別的工單。' : '你手上沒有別的單，可以打字找其他的。'}
      </p>
      {rows?.length ? (
        <ul className={styles.tickets} aria-label="可以連結的工單">
          {rows.map((t) => (
            <li key={t.id}>
              <button type="button" className={styles.ticket} onClick={() => onPick(t)}>
                <span className={styles.ticketTitle}>
                  #{t.id} {t.title}
                </span>
                <StateBadge state={t.state} />
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}
