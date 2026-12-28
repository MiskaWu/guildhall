import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useState, type FormEvent} from 'react'
import {ApiError, type TrackerPerson} from '../../api/index.ts'
import {formatCapturedAt} from '../../core/time.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {roleLabels} from '../../core/tracker/labels.ts'
import {editPerson, personChanged, personDifference, personValues, type PersonDraft, type PersonValues} from '../../core/tracker/people.ts'
import {peopleNotMine, peopleWhy} from '../../core/tracker/whyNot.ts'
import {Button, Form, SelectField, TextField, type Option} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {useUnsavedGuard} from '../unsaved.tsx'
import {LoadState} from './LoadState.tsx'
import pages from './pages.module.css'
import {Tag} from './parts.tsx'
import styles from './PeoplePage.module.css'
import {trackerKey, useTrackerMe, useTrackerPeople} from './queries.ts'

const roles: Option[] = trackerContract.roles.map((r) => ({value: r, label: roleLabels[r]}))

export function PeoplePage() {
  const me = useTrackerMe()
  const people = useTrackerPeople()
  if (!me.data) return <LoadState error={me.error} retry={() => void me.refetch()} />
  if (!me.data.canManagePeople) return <p>{peopleNotMine(people.data ?? [])}</p>
  return <People mySubject={me.data.person.subject} />
}

function People({mySubject}: {mySubject: string}) {
  const people = useTrackerPeople()
  // 還沒存的修改整頁收在一起：離開提醒只能有一個出口。
  const [drafts, setDrafts] = useState<Record<string, PersonDraft>>({})
  useUnsavedGuard(!!people.data?.some((p) => drafts[p.subject] && personChanged(p, drafts[p.subject]!)))
  const setDraft = (subject: string, draft: PersonDraft | null) =>
    setDrafts((all) => {
      const next = {...all}
      if (draft) next[subject] = draft
      else delete next[subject]
      return next
    })
  return (
    <>
      <div>
        <h1>人員</h1>
        <p className={pages.muted}>{peopleWhy.intro}</p>
        <p className={pages.muted}>{peopleWhy.leaving}</p>
      </div>
      {people.data ? (
        <ul className={styles.people}>
          {people.data.map((p) => (
            <li key={p.subject} className={styles.person} aria-label={p.account}>
              <Row
                person={p}
                self={p.subject === mySubject}
                draft={drafts[p.subject] ?? {}}
                onDraft={(d) => setDraft(p.subject, d)}
                reload={async () => (await people.refetch()).data?.find((x) => x.subject === p.subject)}
              />
            </li>
          ))}
        </ul>
      ) : (
        <LoadState error={people.error} retry={() => void people.refetch()} />
      )}
    </>
  )
}

type RowProps = {person: TrackerPerson; self: boolean; draft: PersonDraft; onDraft: (d: PersonDraft | null) => void; reload: () => Promise<TrackerPerson | undefined>}

function Row({person, self, draft, onDraft, reload}: RowProps) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const qc = useQueryClient()
  const [problem, setProblem] = useState<string | null>(null)
  const values: PersonValues = {...personValues(person), ...draft}
  const save = useMutation({
    mutationFn: ({rev}: TrackerPerson) => tracker.setPerson({rev, subject: person.subject, role: values.role, displayName: values.displayName.trim(), active: values.active}),
    onSuccess: (saved) => {
      qc.setQueryData<TrackerPerson[]>(trackerKey(subject, 'people'), (list) => list?.map((p) => (p.subject === saved.subject ? saved : p)))
      onDraft(null)
      void qc.invalidateQueries({queryKey: trackerKey(subject, 'me')})
    },
    async onError(e, seen) {
      if (!(e instanceof ApiError && e.code === 'conflict')) {
        if (e instanceof ApiError && e.status === 403) void qc.invalidateQueries({queryKey: trackerKey(subject, 'me')})
        return setProblem(`沒有儲存：${e.message}`)
      }
      // 只有我動過的欄位會蓋上去，所以看過之後可以直接再存一次。
      const fresh = await reload()
      const theirs = fresh && personDifference(seen, fresh)
      setProblem(`沒有儲存：有人剛改過人員設定${theirs ? `（${theirs}）` : ''}。畫面已經是最新的，你改的還在，請看過再存一次。`)
    },
  })
  const changed = personChanged(person, draft)
  const set = (patch: PersonDraft) => {
    save.reset()
    setProblem(null)
    onDraft(editPerson(person, draft, patch))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!changed || save.isPending) return
    setProblem(null)
    save.mutate(person)
  }
  return (
    <Form onSubmit={submit} className={styles.row}>
      <div className={styles.who}>
        <span className={styles.name}>
          <strong>{person.name}</strong>
          {person.active ? null : <Tag>已停用</Tag>}
        </span>
        <span className={pages.muted}>帳號 {person.account}</span>
        <span className={pages.muted}>
          最近使用 <time dateTime={person.lastSeen}>{formatCapturedAt(person.lastSeen, 'Asia/Taipei')}</time>
        </span>
      </div>
      <SelectField label="角色" options={roles} value={values.role} onChange={(role) => set({role: role as PersonValues['role']})} />
      <TextField label="顯示名稱" value={values.displayName} placeholder={person.account} maxLength={trackerContract.displayNameMax} onChange={(displayName) => set({displayName})} />
      <div className={pages.actions}>
        {self ? null : (
          <Button aria-pressed={!values.active} onClick={() => set({active: !values.active})}>
            {values.active ? '停用' : '取消停用'}
          </Button>
        )}
        <Button type="submit" variant="primary" disabled={!changed || save.isPending}>
          {save.isPending ? '儲存中…' : '儲存'}
        </Button>
      </div>
      {self ? <p className={`${styles.note} ${pages.muted}`}>{peopleWhy.self}</p> : null}
      {changed ? <p className={`${styles.note} ${pages.muted}`}>{person.active && !values.active ? '儲存後這個人就停用了，輪到他的單會改由管理職接手。' : '有修改還沒儲存。'}</p> : null}
      {problem ? (
        <p className={`${styles.note} ${pages.alert}`} role="alert">
          {problem}
        </p>
      ) : null}
      {save.isSuccess && !changed ? (
        <p className={`${styles.note} ${pages.muted}`} role="status">
          已儲存。
        </p>
      ) : null}
    </Form>
  )
}
