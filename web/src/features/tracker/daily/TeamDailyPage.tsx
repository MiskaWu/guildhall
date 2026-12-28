import {getRouteApi, Link} from '@tanstack/react-router'
import type {TrackerTeamDaily, TrackerTeamEntry} from '../../../api/index.ts'
import {dayText, teamParts} from '../../../core/tracker/daily.ts'
import {Tag} from '../parts.tsx'
import {LoadState} from '../LoadState.tsx'
import styles from './daily.module.css'
import {AttendanceTag, DailyContent, DailyNav, DailyRow, DayPicker, HealthTag, useTeamDaily} from './parts.tsx'

const route = getRouteApi('/tracker/daily/team')

export function TeamDailyPage() {
  const {day} = route.useSearch()
  const navigate = route.useNavigate()
  const team = useTeamDaily(day)
  return (
    <>
      <h1>團隊日報</h1>
      <DailyNav />
      {team.data ? (
        <Team team={team.data} onPick={(to) => void navigate({search: to ? {day: to} : {}, replace: true, resetScroll: false})} />
      ) : (
        <>
          <LoadState error={team.error} retry={() => void team.refetch()} />
          {team.error && day ? <Link to="/tracker/daily/team">看今天的</Link> : null}
        </>
      )}
    </>
  )
}

/** 停用的人不算在該交的人裡，但那天真的交過就還看得到。 */
export const Left = ({entry}: {entry: TrackerTeamEntry}) => (entry.expected ? null : <Tag>已停用</Tag>)

function Team({team: {day, today, people}, onPick}: {team: TrackerTeamDaily; onPick: (day: string | undefined) => void}) {
  const {expected, done, waiting, trouble, others} = teamParts(people)
  return (
    <>
      <div className={styles.bar}>
        <DayPicker day={day} today={today} onPick={onPick} />
        <Link to="/tracker/daily/standup" search={day === today ? {} : {day}} className={styles.go}>
          用朝會模式看
        </Link>
      </div>
      <section className={styles.card} aria-label="交了幾位">
        <p className={styles.sum}>
          {dayText(day)}：{expected ? `${expected} 位要交，已交 ${done} 位。` : '這一天還沒有人用過 Team Tracker。'}
        </p>
        {waiting.length ? (
          <p>
            {day === today ? '還沒交' : '沒有交'}（{waiting.length} 位）：{waiting.map((e) => e.who.name).join('、')}
          </p>
        ) : null}
      </section>
      {trouble.length ? (
        <section aria-labelledby="team-trouble" className={styles.stack}>
          <h2 id="team-trouble">卡住與有風險（{trouble.length} 位）</h2>
          {trouble.map((e) => (
            <article key={e.who.subject} className={styles.card} aria-label={e.who.name}>
              <div className={styles.head}>
                <h3>{e.who.name}</h3>
                <HealthTag health={e.daily!.health} />
                <AttendanceTag attendance={e.daily!.attendance} />
                <Left entry={e} />
              </div>
              <DailyContent daily={e.daily!} />
            </article>
          ))}
        </section>
      ) : null}
      {others.length ? (
        <section className={styles.card} aria-labelledby="team-others">
          <h2 id="team-others">正常（{others.length} 位）</h2>
          <ul className={styles.rows}>
            {others.map((e) => (
              <li key={e.who.subject}>
                <DailyRow name={e.who.name} daily={e.daily!} note={<Left entry={e} />} />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </>
  )
}
