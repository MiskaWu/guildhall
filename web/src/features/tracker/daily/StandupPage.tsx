import {getRouteApi, Link} from '@tanstack/react-router'
import {useEffect, useRef, useState} from 'react'
import type {TrackerTeamDaily} from '../../../api/index.ts'
import {dayText, healthLabels, standupPeople, standupStep, teamParts, type StandupQuery} from '../../../core/tracker/daily.ts'
import {Button} from '../../../ui/index.ts'
import {LoadState} from '../LoadState.tsx'
import {Tag} from '../parts.tsx'
import styles from './daily.module.css'
import {AttendanceTag, DailyContent, DailyNav, DayPicker, HealthTag, useTeamDaily} from './parts.tsx'
import {Left} from './TeamDailyPage.tsx'

const route = getRouteApi('/tracker/daily/standup')

export function StandupPage() {
  const query = route.useSearch()
  const team = useTeamDaily(query.day)
  return (
    <>
      <h1>朝會模式</h1>
      <DailyNav />
      {team.data ? (
        <Standup key={team.data.day} team={team.data} query={query} />
      ) : (
        <>
          <LoadState error={team.error} retry={() => void team.refetch()} />
          {team.error && query.day ? <Link to="/tracker/daily/standup">看今天的</Link> : null}
        </>
      )}
    </>
  )
}

/** 焦點在打字或選東西的地方時，左右鍵是移動游標，不換人。 */
const typingIn = (el: EventTarget | null) => el instanceof Element && !!el.closest('input:not([type="checkbox"]), textarea, select, [contenteditable], [role="combobox"], [role="listbox"]')

function Standup({team: {day, today, people}, query}: {team: TrackerTeamDaily; query: StandupQuery}) {
  const navigate = route.useNavigate()
  const panel = useRef<HTMLElement>(null)
  const list = standupPeople(people, query)
  // 開著的時候有人剛交，順序會變；網址還沒指定是誰時，記住一開始看的那一位，畫面才不會自己跳人。
  const [first] = useState(list[0]?.who.subject)
  const at = Math.max(0, [query.who, first].map((s) => list.findIndex((e) => e.who.subject === s)).find((i) => i >= 0) ?? 0)
  const entry = list[at]
  const go = (patch: StandupQuery) => void navigate({search: {...query, ...patch}, replace: true, resetScroll: false})
  const show = (i: number) => {
    const to = list[i]
    if (to) go({who: to.who.subject})
  }
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const step = standupStep(e, typingIn(e.target))
      if (!step) return
      e.preventDefault() // 不讓頁面跟著左右捲
      show(at + step)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  })
  const {expected, done} = teamParts(people)
  const check = (key: 'skip' | 'only', label: string) => (
    <label className={styles.check}>
      <input type="checkbox" checked={!!query[key]} onChange={(e) => go({[key]: e.target.checked ? '1' : undefined, who: entry?.who.subject})} />
      {label}
    </label>
  )
  return (
    <>
      <div className={styles.bar}>
        <DayPicker day={day} today={today} onPick={(to) => go({day: to, who: undefined})} />
        <span className={styles.checks}>
          {check('skip', '略過還沒交的人')}
          {check('only', '只看卡住與有風險的')}
        </span>
      </div>
      <p className={styles.quiet}>
        {dayText(day)}：{expected} 位要交，已交 {done} 位。
      </p>
      {entry ? (
        <div className={styles.standup}>
          <nav aria-label="這一天的人" className={styles.people}>
            {list.map((e, i) => (
              <button
                key={e.who.subject}
                type="button"
                className={styles.person}
                aria-current={i === at ? 'true' : undefined}
                onClick={() => {
                  show(i)
                  panel.current?.scrollIntoView?.({block: 'nearest'}) // 手機上內容在名單下面
                }}
              >
                <span className={styles.personName}>{e.who.name}</span>
                {e.daily ? <HealthTag health={e.daily.health} /> : <Tag>還沒交</Tag>}
                {e.daily ? <AttendanceTag attendance={e.daily.attendance} /> : null}
              </button>
            ))}
          </nav>
          <section ref={panel} className={styles.card} aria-labelledby="standup-name">
            <div className={styles.steps}>
              <Button disabled={at === 0} onClick={() => show(at - 1)}>
                ← 上一位
              </Button>
              <p role="status">
                第 {at + 1} 位，共 {list.length} 位<span className="sr-only">：{entry.who.name}，{entry.daily ? healthLabels[entry.daily.health] : '還沒交'}</span>
              </p>
              <Button disabled={at === list.length - 1} onClick={() => show(at + 1)}>
                下一位 →
              </Button>
            </div>
            <div className={styles.head}>
              <h2 id="standup-name" className={styles.bigName}>
                {entry.who.name}
              </h2>
              {entry.daily ? (
                <>
                  <HealthTag health={entry.daily.health} />
                  <AttendanceTag attendance={entry.daily.attendance} />
                </>
              ) : (
                <Tag>還沒交</Tag>
              )}
              <Left entry={entry} />
            </div>
            {entry.daily ? <DailyContent daily={entry.daily} /> : <p>{day === today ? '還沒有交今天的日報，可以請本人直接說。' : '這一天沒有交日報。'}</p>}
          </section>
        </div>
      ) : (
        <p className={styles.card}>{query.only && people.some((e) => e.daily) ? '沒有人卡住或有風險。' : query.only || query.skip ? '還沒有人交日報。' : '這一天還沒有人用過 Team Tracker。'}</p>
      )}
      <p className={styles.keys}>也可以用鍵盤的左右鍵換人。</p>
    </>
  )
}
