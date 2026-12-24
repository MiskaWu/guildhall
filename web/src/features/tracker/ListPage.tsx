import {useInfiniteQuery} from '@tanstack/react-query'
import {getRouteApi} from '@tanstack/react-router'
import {useState, type FormEvent} from 'react'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {categoryLabels} from '../../core/tracker/labels.ts'
import {changeQuery, mergePages} from '../../core/tracker/lists.ts'
import type {ListQuery} from '../../core/tracker/listQuery.ts'
import {Button, Form, SelectField, TextField, type Option} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import styles from './ListPage.module.css'
import {LoadState} from './LoadState.tsx'
import pages from './pages.module.css'
import {trackerKey, useTrackerFlow, useTrackerPeople} from './queries.ts'
import {TicketRows} from './TicketRows.tsx'

const route = getRouteApi('/tracker/list')

const categories: Option[] = trackerContract.categories.map((c) => ({value: c, label: categoryLabels[c]}))
const ranks: Option[] = trackerContract.ranks.map((r) => ({value: r, label: `${r} 級`}))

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
  })

  // 打字的兩個欄位按「搜尋」才寫進網址；網址從別處改了（上一頁、清除）就跟著換。
  const typed = {q: query.q ?? '', milestone: query.milestone ?? ''}
  const [draft, setDraft] = useState(typed)
  const [seen, setSeen] = useState(typed)
  if (seen.q !== typed.q || seen.milestone !== typed.milestone) {
    setSeen(typed)
    setDraft(typed)
  }
  const apply = (patch: Partial<Record<keyof ListQuery, string>>) => void navigate({search: changeQuery(query, {...draft, ...patch})})
  const submit = (e: FormEvent) => {
    e.preventDefault()
    apply({})
  }

  const nameOf = (s: string) => people.data?.find((p) => p.subject === s)?.name ?? s
  const stateName = (key: string) => flow.data?.flatMap((k) => k.states).find((s) => s.key === key)?.name ?? key
  const rows = list.data ? mergePages(list.data.pages) : []

  return (
    <>
      <h1>工單清單</h1>
      <Form className={styles.filters} onSubmit={submit} aria-label="篩選條件" role="search">
        <div className={styles.keyword}>
          <TextField label="關鍵字或編號" type="search" value={draft.q} onChange={(q) => setDraft((d) => ({...d, q}))} maxLength={trackerContract.queryMax} />
        </div>
        <SelectField label="類型" options={(flow.data ?? []).map((k) => ({value: k.kind, label: k.name}))} emptyLabel="不限" value={query.kind ?? ''} onChange={(kind) => apply({kind})} />
        <SelectField label="分類" options={categories} emptyLabel="未結束（全部）" value={query.category ?? ''} onChange={(category) => apply({category})} />
        <SelectField label="等級" options={ranks} emptyLabel="不限" value={query.rank ?? ''} onChange={(rank) => apply({rank})} />
        <SelectField label="負責人" options={(people.data ?? []).map((p) => ({value: p.subject, label: p.active ? p.name : `${p.name}（已停用）`}))} emptyLabel="不限" value={query.assignee ?? ''} onChange={(assignee) => apply({assignee})} />
        <TextField label="版本" value={draft.milestone} onChange={(milestone) => setDraft((d) => ({...d, milestone}))} maxLength={trackerContract.maxLength.milestone} />
        <div className={styles.buttons}>
          <Button type="submit" variant="primary">
            搜尋
          </Button>
          {Object.keys(query).length ? <Button onClick={() => void navigate({search: {}})}>清除條件</Button> : null}
          {query.state ? <Button onClick={() => apply({state: ''})}>狀態：{stateName(query.state)} ✕</Button> : null}
          {query.reporter ? <Button onClick={() => apply({reporter: ''})}>開單人：{nameOf(query.reporter)} ✕</Button> : null}
        </div>
      </Form>
      {list.data ? (
        <>
          {rows.length ? <TicketRows rows={rows} label="符合的工單" /> : <p className={pages.muted}>沒有符合條件的工單。</p>}
          {list.isFetchNextPageError ? (
            <p className={pages.alert} role="alert">
              {list.error.message}
            </p>
          ) : null}
          {list.hasNextPage ? (
            <div className={pages.actions}>
              <Button onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage}>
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
