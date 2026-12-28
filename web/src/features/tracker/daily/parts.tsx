// 日報三頁共用的小元件：標籤、三頁之間的連結、選日期、一份日報的內容。
import {useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {useId, useState, type ReactNode} from 'react'
import type {TrackerDaily} from '../../../api/index.ts'
import {attendanceLabels, dailyLabels, dailyLine, healthLabels, isDay, shiftDay, type Attendance, type Health} from '../../../core/tracker/daily.ts'
import {formatCapturedAt} from '../../../core/time.ts'
import {dailyWhy} from '../../../core/tracker/whyNot.ts'
import {Button, TextField} from '../../../ui/index.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {KindTag, StateBadge, Tag} from '../parts.tsx'
import {trackerKey} from '../queries.ts'
import styles from './daily.module.css'

/** 大家某一天的日報。開著的時候每分鐘看一次有沒有人剛交。 */
export const useTeamDaily = (day: string | undefined) => {
  const {tracker} = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: trackerKey(subject, 'daily', 'team', day ?? ''), queryFn: ({signal}) => tracker.teamDaily(day, signal), staleTime: 0, refetchInterval: 60_000})
}

export const HealthTag = ({health}: {health: Health}) => <Tag tone={`health-${health}`}>{healthLabels[health]}</Tag>
/** 出席是平常的事，不另外標。 */
export const AttendanceTag = ({attendance}: {attendance: Attendance}) => (attendance === 'present' ? null : <Tag>{attendanceLabels[attendance]}</Tag>)

/** 同一天的只寫幾點幾分。 */
export function clock(iso: string, day: string): string {
  const at = formatCapturedAt(iso, 'Asia/Taipei')
  return at.startsWith(day) ? at.slice(-5) : at
}

export function DailyNav() {
  return (
    <nav className={styles.nav} aria-label="日報">
      <Link to="/tracker/daily" activeOptions={{exact: true}} className={styles.navLink}>
        填寫
      </Link>
      <Link to="/tracker/daily/team" className={styles.navLink}>
        團隊日報
      </Link>
      <Link to="/tracker/daily/standup" className={styles.navLink}>
        朝會模式
      </Link>
    </nav>
  )
}

/** 換日期。打到一半的年份不算數，要是今天或更早的日期才換。 */
export function DayPicker({day, today, onPick}: {day: string; today: string; onPick: (day: string | undefined) => void}) {
  const [typed, setTyped] = useState(day)
  const [seen, setSeen] = useState(day)
  if (seen !== day) {
    setSeen(day)
    setTyped(day)
  }
  const pick = (to: string) => onPick(to === today ? undefined : to)
  return (
    <div className={styles.picker}>
      <Button onClick={() => pick(shiftDay(day, -1))} aria-label="前一天">
        ‹
      </Button>
      <TextField
        label="日期"
        type="date"
        value={typed}
        max={today}
        error={isDay(typed) && typed > today ? dailyWhy.future : null}
        onChange={(v) => {
          setTyped(v)
          if (isDay(v) && v <= today) pick(v)
        }}
      />
      {day < today ? (
        <>
          <Button onClick={() => pick(shiftDay(day, 1))} aria-label="後一天">
            ›
          </Button>
          <Button onClick={() => pick(today)}>回到今天</Button>
        </>
      ) : null}
    </div>
  )
}

const Part = ({title, tone, children}: {title: string; tone?: 'trouble'; children: ReactNode}) => (
  <section className={tone ? styles.trouble : styles.part}>
    <h4>{title}</h4>
    <div className={styles.text}>{children}</div>
  </section>
)

/** 一份日報的內容。有阻礙的先講阻礙。 */
export function DailyContent({daily}: {daily: TrackerDaily}) {
  const {yesterday, plan, blockers, helper, tickets, submitted, updated, day, attendance} = daily
  return (
    <div className={styles.content}>
      {blockers ? (
        <Part title={dailyLabels.blockers} tone="trouble">
          {blockers}
          {helper ? <p className={styles.helper}>想請{helper.name}幫忙</p> : null}
        </Part>
      ) : null}
      {yesterday ? <Part title={dailyLabels.yesterday}>{yesterday}</Part> : null}
      {plan ? <Part title={dailyLabels.plan}>{plan}</Part> : null}
      {!yesterday && !plan ? <p className={styles.quiet}>{attendance === 'leave' ? '休假，沒有寫內容。' : '沒有寫內容。'}</p> : null}
      {tickets.length ? (
        <section className={styles.part}>
          <h4>{dailyLabels.tickets}</h4>
          <ul className={styles.tickets}>
            {tickets.map((t) => (
              <li key={t.id}>
                <Link to="/tracker/$id" params={{id: String(t.id)}} className={styles.ticket}>
                  <KindTag kind={t.kind} />
                  <span className={styles.ticketTitle}>
                    #{t.id} {t.title}
                  </span>
                  <StateBadge state={t.state} />
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      <p className={styles.quiet}>{submitted ? `${clock(submitted, day)} 提交${updated === submitted ? '' : `，${clock(updated, day)} 最後修改`}` : '草稿，沒有提交；只有你看得到。'}</p>
    </div>
  )
}

/** 收成一行的日報，點了才展開。name 是這一列在講誰或哪一天。 */
export function DailyRow({name, daily, note}: {name: string; daily: TrackerDaily; note?: ReactNode}) {
  const id = useId()
  return (
    <details className={styles.row}>
      <summary aria-labelledby={id}>
        <span id={id} className={styles.rowHead}>
          <b>{name}</b>
          <HealthTag health={daily.health} />
          <AttendanceTag attendance={daily.attendance} />
          {note}
        </span>
        <span className={styles.line}>{dailyLine(daily)}</span>
      </summary>
      <DailyContent daily={daily} />
    </details>
  )
}

