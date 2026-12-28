import {useQueryClient} from '@tanstack/react-query'
import {useEffect, useId, useRef, useState, type FormEvent} from 'react'
import {flushSync} from 'react-dom'
import {ApiError, type TrackerDaily, type TrackerMyDaily} from '../../../api/index.ts'
import {trackerContract} from '../../../core/tracker/contract.gen.ts'
import {
  appendText,
  attendanceLabels,
  dailyErrors,
  dailyLabels,
  dailyValues,
  dayText,
  draftOf,
  emptyDaily,
  healthLabels,
  lastPlan,
  mergeDaily,
  refusedDaily,
  sameDaily,
  type DailyClash,
  type DailyDraft,
  type DailyErrors,
} from '../../../core/tracker/daily.ts'
import {dailyWhy} from '../../../core/tracker/whyNot.ts'
import {Button, Form, SelectField, TextArea, type Option} from '../../../ui/index.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {useUnsavedGuard} from '../../unsaved.tsx'
import pages from '../pages.module.css'
import {Tag} from '../parts.tsx'
import {trackerKey, useTrackerPeople} from '../queries.ts'
import styles from './daily.module.css'
import {clock} from './parts.tsx'
import {TicketPicker} from './TicketPicker.tsx'

/** 正在寫的那一份：哪一天的、從存好的哪一份改起、現在的內容。 */
type Editing = {day: string; saved: TrackerDaily | null; draft: DailyDraft}
const startFrom = ({today, mine}: TrackerMyDaily): Editing => ({day: today, saved: mine, draft: draftOf(mine)})

type Props = {now: TrackerMyDaily; past: readonly TrackerDaily[]; refresh: () => Promise<TrackerMyDaily | undefined>}

export function DailyForm({now, past, refresh}: Props) {
  const {tracker} = useApi()
  const {subject} = useSession()
  const qc = useQueryClient()
  const ids = useId()
  const form = useRef<HTMLDivElement>(null)
  const [editing, setEditing] = useState(() => startFrom(now))
  const {day, saved, draft} = editing
  const [tried, setTried] = useState<'draft' | 'submit' | null>(null)
  const [refused, setRefused] = useState<DailyErrors>({})
  const [problem, setProblem] = useState<string | null>(null)
  /** 別的分頁存過：兩邊都改了的地方。空的是已經自動合好。 */
  const [clashes, setClashes] = useState<readonly DailyClash[] | null>(null)
  const [done, setDone] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)
  const here = useRef(true)
  useEffect(() => {
    here.current = true
    return () => {
      here.current = false
    }
  }, [])

  const dirty = !sameDaily(draft, draftOf(saved))
  const dayOver = now.today > day
  const newer = now.today === day && (now.mine?.rev ?? 0) > (saved?.rev ?? 0)
  // 沒有動過的表單直接跟上最新的；有動過的不碰，換日由下面的說明接手，別的分頁存過的在送出時處理。
  if (!dirty && !busy && (dayOver || newer)) {
    setEditing(startFrom(now))
    setDone(null)
    setClashes(null)
    setTried(null)
  }
  useUnsavedGuard(dirty)

  const change = (patch: Partial<DailyDraft>) => {
    setEditing((e) => ({...e, draft: {...e.draft, ...patch}}))
    setRefused((r) => Object.fromEntries(Object.entries(r).filter(([f]) => !(f in patch))))
    setDone(null)
  }
  const focusFirst = () => form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()

  const keep = (next: TrackerDaily, submit: boolean) => {
    setEditing((e) => ({...e, saved: next}))
    setTried(null)
    setClashes(null)
    setDone(!submit ? '草稿存好了，只有你看得到。' : saved?.submitted ? '更新好了。' : '提交好了，大家看得到了。')
    void qc.invalidateQueries({queryKey: trackerKey(subject, 'daily')})
  }

  const refusedBy = async (e: unknown, sent: DailyDraft, submit: boolean) => {
    const code = e instanceof ApiError ? e.code : ''
    if (code === 'not_today' || code === 'conflict') {
      const latest = await refresh()
      if (!here.current) return
      if (latest && latest.today > day) return // 換日的說明會出現
      const theirs = latest?.mine
      if (code === 'conflict' && theirs) {
        // 上一次其實存成功、只是沒收到回應：內容一樣就是存好了。
        if (sameDaily(sent, draftOf(theirs)) && (!submit || theirs.submitted)) return keep(theirs, submit)
        setEditing((now) => ({...now, saved: theirs, draft: mergeDaily(draftOf(saved), now.draft, theirs).draft}))
        setClashes(mergeDaily(draftOf(saved), sent, theirs).clashes)
        return
      }
    }
    const unsure = !(e instanceof ApiError) || e.status === 0 || e.status >= 500
    setProblem(unsure ? dailyWhy.unsure : e.message)
    if (e instanceof ApiError && e.daily.length) {
      flushSync(() => setRefused(refusedDaily(e.code, e.daily)))
      focusFirst()
    }
  }

  const save = async (submit: boolean) => {
    if (sending.current) return // 連按兩下只送一次
    setProblem(null)
    setDone(null)
    if (Object.keys(dailyErrors(draft, submit)).length) {
      flushSync(() => setTried(submit ? 'submit' : 'draft'))
      return focusFirst()
    }
    if (!dirty && !submit) return setDone(saved ? '草稿已經存好了，沒有新的修改。' : '還沒有寫內容，不用存。')
    if (!dirty && saved?.submitted) return setDone('已經是最新的，沒有新的修改。')
    sending.current = true
    setBusy(true)
    setRefused({})
    setClashes(null)
    try {
      const next = await tracker.saveDaily({day, rev: saved?.rev ?? 0, submit, ...dailyValues(draft)})
      if (here.current) keep(next, submit)
      else void qc.invalidateQueries({queryKey: trackerKey(subject, 'daily')})
    } catch (e) {
      if (here.current) await refusedBy(e, draft, submit)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }

  const previous = lastPlan(past)
  const bring = (yesterday: string) => {
    flushSync(() => {
      change({yesterday})
      setAsking(false)
    })
    form.current?.querySelector<HTMLElement>('[data-yesterday] textarea')?.focus()
  }

  const errors: DailyErrors = {...refused, ...(tried ? dailyErrors(draft, tried === 'submit') : {})}
  const must = draft.attendance === 'leave' ? '' : '（必填）'
  const max = trackerContract.dailyTextMax
  const text = (field: 'yesterday' | 'plan' | 'blockers', label: string, placeholder: string) => (
    <TextArea
      label={label}
      rows={4}
      maxLength={max}
      placeholder={placeholder}
      value={draft[field]}
      onChange={(v) => change({[field]: v})}
      required={label.endsWith('（必填）')}
      error={errors[field] ?? null}
      {...(draft[field].length >= max ? {hint: `已經到 ${max.toLocaleString('en')} 字的上限，多的字不會收進來。`} : {})}
    />
  )
  const stage = saved?.submitted ? '已提交' : saved ? '草稿' : '還沒寫'

  return (
    <div ref={form}>
      <Form
        className={styles.card}
        aria-labelledby={`${ids}-title`}
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault()
          void save(true)
        }}
      >
        <div className={styles.head}>
          <h2 id={`${ids}-title`}>{dayText(day)}的日報</h2>
          <Tag>{stage}</Tag>
          {saved?.submitted ? (
            <span className={styles.quiet}>
              {clock(saved.submitted, day)} 提交{saved.updated === saved.submitted ? '' : `，${clock(saved.updated, day)} 最後修改`}
            </span>
          ) : null}
        </div>

        {dayOver ? (
          <div className={styles.notice} role="alert">
            <p>
              <b>現在是 {dayText(now.today)}了。</b>
              {dailyWhy.notToday}
            </p>
            <Button
              onClick={() => {
                const merged = now.mine ? mergeDaily(emptyDaily, draft, now.mine) : null
                setEditing({day: now.today, saved: now.mine, draft: merged?.draft ?? draft})
                setClashes(merged?.clashes ?? null)
                setProblem(null)
                setTried(null)
              }}
            >
              改成 {dayText(now.today)}的日報
            </Button>
          </div>
        ) : null}

        <Choice label={dailyLabels.attendance} options={trackerContract.attendances} names={attendanceLabels} value={draft.attendance} onChange={(attendance) => change({attendance})} />
        <div data-yesterday="" className={styles.stack}>
          {text('yesterday', dailyLabels.yesterday + must, '昨天完成了什麼？')}
          {asking && previous ? (
            <div className={styles.notice} role="group" aria-label="帶入前次計畫">
              <p>「{dailyLabels.yesterday}」已經有字了。{dayText(previous.day)}的計畫要放在哪裡？</p>
              <div className={pages.actions}>
                <Button onClick={() => bring(appendText(draft.yesterday, previous.plan))}>接在後面</Button>
                <Button onClick={() => bring(previous.plan)}>換掉現在的字</Button>
                <Button onClick={() => setAsking(false)}>取消</Button>
              </div>
            </div>
          ) : previous ? (
            <div className={pages.actions}>
              <Button onClick={() => (draft.yesterday.trim() ? setAsking(true) : bring(previous.plan))}>帶入前次計畫</Button>
              <span className={styles.quiet}>{dayText(previous.day)}寫的計畫</span>
            </div>
          ) : null}
        </div>
        {text('plan', dailyLabels.plan + must, '今天打算做什麼？')}
        <Choice label={dailyLabels.health} options={trackerContract.healths} names={healthLabels} tone value={draft.health} onChange={(health) => change({health})} />
        {draft.health === 'normal' ? null : (
          <div className={styles.stack}>
            {text('blockers', `${dailyLabels.blockers}（必填）`, '卡在哪裡？需要什麼才能繼續？')}
            <HelperSelect value={draft.helper} saved={saved} error={errors.helper} onChange={(helper) => change({helper})} />
          </div>
        )}
        <TicketPicker picked={draft.tickets} onChange={(tickets) => change({tickets})} error={errors.tickets} />

        {clashes ? (
          <div className={styles.notice} role="alert">
            <p>
              <b>{dailyWhy.conflict}</b>
              {clashes.length ? '下面這些地方兩邊寫得不一樣，表單上留的是你現在寫的。看過之後再按一次，就會照表單存。' : '那邊改的已經合進表單，看過之後再按一次就好。'}
            </p>
            {clashes.length ? (
              <>
                <dl className={styles.clashes}>
                  {clashes.map((c) => (
                    <div key={c.label}>
                      <dt>{c.label}，存好的是：</dt>
                      <dd>{c.saved}</dd>
                    </div>
                  ))}
                </dl>
                <Button
                  onClick={() => {
                    setEditing((e) => ({...e, draft: draftOf(e.saved)}))
                    setClashes(null)
                    setTried(null)
                  }}
                >
                  改用存好的那一份
                </Button>
              </>
            ) : null}
          </div>
        ) : null}
        {problem ? (
          <p className={pages.alert} role="alert">
            {problem}
          </p>
        ) : null}
        <div className={styles.end}>
          <p role="status" className={styles.said}>
            {busy ? '儲存中…' : (done ?? (saved?.submitted ? (dirty ? '有還沒更新的修改。' : dailyWhy.noWayBack) : dailyWhy.draft))}
          </p>
          {saved?.submitted ? null : (
            <Button disabled={busy || dayOver} onClick={() => void save(false)}>
              儲存草稿
            </Button>
          )}
          <Button type="submit" variant="primary" disabled={busy || dayOver}>
            {saved?.submitted ? '更新日報' : '正式提交'}
          </Button>
        </div>
      </Form>
    </div>
  )
}

type ChoiceProps<T extends string> = {label: string; options: readonly T[]; names: Record<T, string>; value: T; onChange: (v: T) => void; tone?: boolean}

/** 三選一，全部攤開來選。tone 是選中時照工作狀況上色。 */
function Choice<T extends string>({label, options, names, value, onChange, tone}: ChoiceProps<T>) {
  const name = useId()
  return (
    <fieldset className={styles.choice}>
      <legend className={styles.label}>{label}</legend>
      {options.map((o) => (
        <label key={o} className={styles.option} style={tone && o === value ? {background: `var(--health-${o})`, color: `var(--health-${o}-text)`, borderColor: `var(--health-${o}-line)`} : undefined}>
          <input type="radio" name={name} value={o} checked={o === value} onChange={() => onChange(o)} />
          {names[o]}
        </label>
      ))}
    </fieldset>
  )
}

type HelperProps = {value: string; saved: TrackerDaily | null; error: string | undefined; onChange: (subject: string) => void}

/** 找誰幫忙：在職的同事，不含自己。已經找過的人後來停用了，也還看得到是誰。 */
function HelperSelect({value, saved, error, onChange}: HelperProps) {
  const {subject} = useSession()
  const people = useTrackerPeople().data
  const options: Option[] = (people ?? []).filter((p) => p.subject !== subject && (p.active || p.subject === value)).map((p) => ({value: p.subject, label: p.active ? p.name : `${p.name}（已停用）`}))
  const asked = !!saved?.submitted && saved.helper?.subject === value
  const hint = people && !options.length ? dailyWhy.nobodyToAsk : !value ? null : asked ? dailyWhy.notifiedOnce : dailyWhy.helper
  return <SelectField label={`${dailyLabels.helper}（選填）`} options={options} emptyLabel="不用" value={value} onChange={onChange} error={error ?? null} hint={hint} />
}
