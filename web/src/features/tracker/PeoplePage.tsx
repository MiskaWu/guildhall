import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useState, type FormEvent} from 'react'
import type {TrackerPerson} from '../../api/index.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {roleLabels} from '../../core/tracker/labels.ts'
import {personChanged, personDraft, type PersonDraft} from '../../core/tracker/people.ts'
import {Badge, Button, Form, SelectField, TextField, type Option} from '../../ui/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {useUnsavedGuard} from '../unsaved.tsx'
import {LoadState} from './LoadState.tsx'
import pages from './pages.module.css'
import styles from './PeoplePage.module.css'
import {trackerKey, useTrackerMe, useTrackerPeople} from './queries.ts'

const roles: Option[] = trackerContract.roles.map((r) => ({value: r, label: roleLabels[r]}))

export function PeoplePage() {
  const me = useTrackerMe()
  if (!me.data) return <LoadState error={me.error} retry={() => void me.refetch()} />
  if (!me.data.canManagePeople) return <p>只有管理者能設定人員。</p>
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
      <h1>人員</h1>
      <p className={pages.muted}>登入過的人才會出現在這裡。停用的人不能再用 Team Tracker，也不能被指派。</p>
      {people.data ? (
        <ul className={styles.people}>
          {people.data.map((p) => (
            <li key={p.subject} className={styles.person} aria-label={p.account}>
              <Row person={p} self={p.subject === mySubject} draft={drafts[p.subject] ?? personDraft(p)} onDraft={(d) => setDraft(p.subject, d)} />
            </li>
          ))}
        </ul>
      ) : (
        <LoadState error={people.error} retry={() => void people.refetch()} />
      )}
    </>
  )
}

type RowProps = {person: TrackerPerson; self: boolean; draft: PersonDraft; onDraft: (d: PersonDraft | null) => void}

function Row({person, self, draft, onDraft}: RowProps) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: (d: PersonDraft) => tracker.setPerson({subject: person.subject, role: d.role, displayName: d.displayName.trim(), active: d.active}),
    onSuccess: (saved) => {
      qc.setQueryData<TrackerPerson[]>(trackerKey(subject, 'people'), (list) => list?.map((p) => (p.subject === saved.subject ? saved : p)))
      onDraft(null)
      void qc.invalidateQueries({queryKey: trackerKey(subject, 'me')})
    },
  })
  const changed = personChanged(person, draft)
  const set = (patch: Partial<PersonDraft>) => {
    save.reset()
    onDraft({...draft, ...patch})
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (changed && !save.isPending) save.mutate(draft)
  }
  return (
    <Form onSubmit={submit} className={styles.row}>
      <div className={styles.who}>
        <strong>{person.name}</strong>
        <span className={pages.muted}>帳號 {person.account}</span>
        {person.active ? null : <Badge>已停用</Badge>}
      </div>
      <SelectField label="角色" options={roles} value={draft.role} onChange={(role) => set({role: role as PersonDraft['role']})} />
      <TextField label="顯示名稱" value={draft.displayName} placeholder={person.account} maxLength={trackerContract.displayNameMax} onChange={(displayName) => set({displayName})} />
      <div className={pages.actions}>
        <Button aria-pressed={!draft.active} disabled={self} onClick={() => set({active: !draft.active})}>
          {self ? '不能停用自己' : draft.active ? '停用' : '取消停用'}
        </Button>
        <Button type="submit" variant="primary" disabled={!changed || save.isPending}>
          {save.isPending ? '儲存中…' : '儲存'}
        </Button>
      </div>
      {changed ? <p className={`${styles.note} ${pages.muted}`}>{draft.active ? '有修改還沒儲存。' : '儲存後這個人就停用了。'}</p> : null}
      {save.error ? (
        <p className={`${styles.note} ${pages.alert}`} role="alert">
          儲存失敗：{save.error.message}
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
