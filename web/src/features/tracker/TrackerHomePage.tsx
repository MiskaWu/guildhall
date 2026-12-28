import {useQuery} from '@tanstack/react-query'
import {getRouteApi, Link} from '@tanstack/react-router'
import {useRef, useState, type KeyboardEvent} from 'react'
import type {TrackerHome, TrackerHomeRow} from '../../api/index.ts'
import type {HomeTab} from '../../core/tracker/listQuery.ts'
import {firstTab, homeTabs, kindCounts, unreadCount} from '../../core/tracker/lists.ts'
import {SelectField} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {DailyStatus} from './daily/DailyStatus.tsx'
import {HomeRows} from './HomeRows.tsx'
import {LoadState} from './LoadState.tsx'
import {trackerKey, useTrackerFlow} from './queries.ts'
import styles from './TrackerHomePage.module.css'

const route = getRouteApi('/tracker/')

export function TrackerHomePage() {
  const {tracker} = useApi()
  const {subject} = useSession()
  // 回到首頁就要看到現在的狀況。
  const home = useQuery({queryKey: trackerKey(subject, 'home'), queryFn: ({signal}) => tracker.home(signal), staleTime: 0})
  return (
    <>
      <h1>我的工作</h1>
      <DailyStatus />
      {home.data ? <Work home={home.data} /> : <LoadState error={home.error} retry={() => void home.refetch()} />}
      <Entries />
    </>
  )
}

function Work({home}: {home: TrackerHome}) {
  const navigate = route.useNavigate()
  const list = useRef<HTMLDivElement>(null)
  const first = firstTab(home)
  const current = route.useSearch().tab ?? first
  // 開著的分頁寫在網址上，從工單按上一頁才回得來；換分頁不留在瀏覽紀錄裡。
  const open = (tab: HomeTab) => void navigate({search: tab === first ? {} : {tab}, replace: true, resetScroll: false})
  const onKeyDown = (e: KeyboardEvent) => {
    const at = homeTabs.findIndex((t) => t.key === current)
    const to = {ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: homeTabs.length - 1}[e.key]
    if (to === undefined) return
    e.preventDefault()
    const index = (to + homeTabs.length) % homeTabs.length
    open(homeTabs[index]!.key)
    list.current?.querySelectorAll<HTMLElement>('[role="tab"]')[index]?.focus()
  }
  return (
    <>
      <div ref={list} role="tablist" aria-label="我的工作" className={styles.tabs} onKeyDown={onKeyDown}>
        {homeTabs.map(({key, title}) => (
          <button
            key={key}
            type="button"
            role="tab"
            id={`tab-${key}`}
            aria-selected={key === current}
            aria-controls={key === current ? 'tab-panel' : undefined}
            tabIndex={key === current ? 0 : -1}
            className={styles.tab}
            onClick={() => open(key)}
          >
            {title}{' '}
            <span className={styles.count}>
              共 <b>{home[key].length}</b> 筆
            </span>{' '}
            <UnreadCount n={unreadCount(home[key])} />
          </button>
        ))}
      </div>
      <div role="tabpanel" id="tab-panel" aria-labelledby={`tab-${current}`} className={styles.panel}>
        <Panel key={current} rows={home[current]} label={`${homeTabs.find((t) => t.key === current)!.title}的工單`} />
      </div>
    </>
  )
}

const UnreadCount = ({n}: {n: number}) => (
  <span className={n ? `${styles.unreadCount} ${styles.some}` : styles.unreadCount}>
    未讀 <b>{n}</b>
  </span>
)

function Panel({rows, label}: {rows: readonly TrackerHomeRow[]; label: string}) {
  const flow = useTrackerFlow().data
  const [picked, setPicked] = useState('')
  if (!rows.length) return <p className={styles.empty}>現在沒有事。</p>
  const counts = kindCounts(rows)
  const kind = counts.some((c) => c.kind === picked) ? picked : '' // 選的那一種可能剛好做完了
  const nameOf = (k: TrackerHomeRow['kind']) => flow?.find((f) => f.kind === k)?.name
  return (
    <>
      {flow && counts.length > 1 ? (
        <div className={styles.filter}>
          <span className={styles.filterName} aria-hidden="true">
            工單類型
          </span>
          <SelectField
            inline
            label="工單類型"
            options={counts.map((c) => ({value: c.kind, label: `${nameOf(c.kind) ?? c.kind}（${c.count}）`}))}
            emptyLabel={`全部類型（${rows.length}）`}
            value={kind}
            onChange={setPicked}
          />
        </div>
      ) : null}
      <HomeRows rows={kind ? rows.filter((t) => t.kind === kind) : rows} label={label} />
    </>
  )
}

const tone = (name: string) => ({background: `var(--${name})`, borderColor: `var(--${name}-line)`, borderLeftColor: `var(--${name}-bar)`, color: `var(--${name}-text)`})

function Entries() {
  return (
    <nav className={styles.entries} aria-label="快速入口">
      <Link to="/tracker/new" search={{kind: 'bug'}} className={styles.entry} style={tone('kind-bug')}>
        <span className={styles.entryTitle}>回報問題</span>
        <span aria-hidden="true">→</span>
        <span className={styles.entryText}>遇到功能異常？記下問題、貼上截圖。</span>
      </Link>
      <Link to="/tracker/new" className={styles.entry} style={tone('kind-task')}>
        <span className={styles.entryTitle}>提出工作或改善</span>
        <span aria-hidden="true">→</span>
        <span className={styles.entryText}>安排一項工作，或提出希望改善的內容。</span>
      </Link>
      <Link to="/tracker/list" className={styles.entry} style={{background: 'var(--color-tint)', borderColor: 'var(--color-border)', borderLeftColor: 'var(--color-link)', color: 'var(--color-link)'}}>
        <span className={styles.entryTitle}>看全部工單</span>
        <span aria-hidden="true">→</span>
        <span className={styles.entryText}>搜尋、篩選所有工單。</span>
      </Link>
    </nav>
  )
}
