import {keepPreviousData, useInfiniteQuery} from '@tanstack/react-query'
import {getRouteApi} from '@tanstack/react-router'
import {useId, useState, type FormEvent} from 'react'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {categoryLabels} from '../../core/tracker/labels.ts'
import {changeQuery, mergePages} from '../../core/tracker/lists.ts'
import type {ListQuery} from '../../core/tracker/listQuery.ts'
import {scopeLabels, sortOptions, usualOrder} from '../../core/tracker/listTools.ts'
import {nobody} from '../../core/tracker/overview.ts'
import {Button, Form, SelectField, TextField, type Option} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {ListCards} from './ListCards.tsx'
import styles from './ListPage.module.css'
import {LoadState} from './LoadState.tsx'
import pages from './pages.module.css'
import {trackerKey, useTrackerFlow, useTrackerPeople} from './queries.ts'
import {TicketRows} from './TicketRows.tsx'

const route = getRouteApi('/tracker/list')

const categories: Option[] = trackerContract.categories.map((c) => ({value: c, label: categoryLabels[c]}))
const ranks: Option[] = trackerContract.ranks.map((r) => ({value: r, label: `${r} 級`}))

/** 收在「更多條件」裡的條件。 */
const tucked = ['category', 'rank', 'assignee', 'milestone'] as const satisfies readonly (keyof ListQuery)[]

export function ListPage() {
  const {tracker} = useApi()
  const {subject} = useSession()
  const navigate = route.useNavigate()
  // 路由器把沒收下的參數蓋成 undefined，拿掉才是乾淨的條件。
  const query: ListQuery = changeQuery(route.useSearch(), {})
  const flow = useTrackerFlow()
  const people = useTrackerPeople()
  const list = useInfiniteQuery({
    queryKey: trackerKey(subject, 'tickets', query),
    queryFn: ({pageParam, signal}) => tracker.tickets(query, pageParam, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.next ?? undefined,
    // 換條件或排序時先留著原來的列，剛按的欄位標題才不會消失、鍵盤的焦點也還在。
    placeholderData: keepPreviousData,
  })

  // 打字的兩個欄位按「搜尋」才寫進網址；網址從別處改了（上一頁、清除）就跟著換。
  const typed = {q: query.q ?? '', milestone: query.milestone ?? ''}
  const [draft, setDraft] = useState(typed)
  const [seen, setSeen] = useState(typed)
  if (seen.q !== typed.q || seen.milestone !== typed.milestone) {
    setSeen(typed)
    setDraft(typed)
  }
  const [more, setMore] = useState(false)
  const moreId = useId()
  const apply = (patch: Partial<Record<keyof ListQuery, string>>) => void navigate({search: changeQuery(query, {...draft, ...patch})})
  const submit = (e: FormEvent) => {
    e.preventDefault()
    apply({})
  }

  const nameOf = (s: string) => people.data?.find((p) => p.subject === s)?.name ?? s
  const stateName = (key: string) => flow.data?.flatMap((k) => k.states).find((s) => s.key === key)?.name ?? key
  const kindName = (key: string) => flow.data?.find((k) => k.kind === key)?.name ?? key
  const rows = list.data ? mergePages(list.data.pages) : []

  /** 正在用的條件，一個一顆，點掉就是拿掉。收在「更多條件」裡的也列在這裡，收起來也看得到。 */
  const shown: Record<Exclude<keyof ListQuery, 'sort'>, (value: string) => string> = {
    scope: (v) => scopeLabels[v as keyof typeof scopeLabels],
    q: (v) => `關鍵字：${v}`,
    kind: (v) => `類型：${kindName(v)}`,
    category: (v) => `分類：${categoryLabels[v as keyof typeof categoryLabels]}`,
    state: (v) => `狀態：${stateName(v)}`,
    rank: (v) => `等級：${v} 級`,
    assignee: (v) => `負責人：${nameOf(v)}`,
    holder: (v) => (v === nobody ? '還沒指定給人' : `在 ${nameOf(v)} 手上`),
    reporter: (v) => `開單人：${nameOf(v)}`,
    milestone: (v) => `版本：${v}`,
  }
  const chips = (Object.keys(shown) as (keyof typeof shown)[]).flatMap((key) => (query[key] ? [{key, text: shown[key](query[key])}] : []))
  const hidden = tucked.filter((key) => query[key]).length

  return (
    <>
      <h1>工單清單</h1>
      <ListCards query={query} onChange={(next) => void navigate({search: next})} />
      <Form className={styles.filters} onSubmit={submit} aria-label="篩選條件" role="search">
        <div className={styles.main}>
          <div className={styles.kind}>
            <SelectField label="類型" options={(flow.data ?? []).map((k) => ({value: k.kind, label: k.name}))} emptyLabel="全部類型" value={query.kind ?? ''} onChange={(kind) => apply({kind})} />
          </div>
          <div className={styles.keyword}>
            <TextField label="關鍵字或編號" type="search" placeholder="搜尋標題、說明或編號" value={draft.q} onChange={(q) => setDraft((d) => ({...d, q}))} maxLength={trackerContract.queryMax} />
          </div>
          <Button type="submit" variant="primary">
            搜尋
          </Button>
          <Button aria-expanded={more} aria-controls={moreId} onClick={() => setMore((v) => !v)}>
            更多條件{hidden ? `（${hidden}）` : ''} <span aria-hidden="true">{more ? '▴' : '▾'}</span>
          </Button>
        </div>
        <div id={moreId} className={styles.more} hidden={!more}>
          <SelectField label="分類" options={categories} emptyLabel="未結束（全部）" value={query.category ?? ''} onChange={(category) => apply({category, ...(category === 'closed' ? {scope: ''} : {})})} />
          <SelectField label="等級" options={ranks} emptyLabel="不限" value={query.rank ?? ''} onChange={(rank) => apply({rank})} />
          <SelectField label="負責人" options={(people.data ?? []).map((p) => ({value: p.subject, label: p.active ? p.name : `${p.name}（已停用）`}))} emptyLabel="不限" value={query.assignee ?? ''} onChange={(assignee) => apply({assignee})} />
          <TextField label="版本" value={draft.milestone} onChange={(milestone) => setDraft((d) => ({...d, milestone}))} maxLength={trackerContract.maxLength.milestone} hint="打完按搜尋" />
        </div>
        {chips.length ? (
          <div className={styles.chips} role="group" aria-label="正在用的條件">
            {chips.map(({key, text}) => (
              <button key={key} type="button" className={styles.chip} aria-label={`${text}，點一下拿掉`} onClick={() => apply({[key]: ''})}>
                <span className={styles.chipText}>{text}</span>
                <span aria-hidden="true">✕</span>
              </button>
            ))}
            <button type="button" className={styles.clear} onClick={() => void navigate({search: changeQuery({sort: query.sort}, {})})}>
              清除條件
            </button>
          </div>
        ) : null}
      </Form>
      {list.data ? (
        <>
          {rows.length ? (
            <>
              <div className={styles.sort}>
                <SelectField label="排序" options={sortOptions} emptyLabel={usualOrder} value={query.sort ?? ''} onChange={(sort) => apply({sort})} />
              </div>
              <div className={list.isPlaceholderData ? styles.stale : undefined} aria-busy={list.isPlaceholderData}>
                <TicketRows rows={rows} label="符合的工單" sort={query.sort} onSort={(sort) => apply({sort})} />
              </div>
            </>
          ) : (
            <p className={styles.empty}>沒有符合條件的工單。</p>
          )}
          {list.isFetchNextPageError ? (
            <p className={pages.alert} role="alert">
              {list.error.message}
            </p>
          ) : null}
          {list.hasNextPage ? (
            <div className={pages.actions}>
              <Button onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage || list.isPlaceholderData}>
                {list.isFetchingNextPage ? '載入中…' : '載入更多'}
              </Button>
            </div>
          ) : null}
        </>
      ) : (
        <LoadState error={list.error} retry={() => void list.refetch()} />
      )}
    </>
  )
}
