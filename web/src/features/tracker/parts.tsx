// 工單各頁共用的小元件。用法（參數）是任務 4 和 5 的共同基礎，外觀可以改。
import type {TrackerField, TrackerState, TrackerTurn, TrackerWho} from '../../api/index.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {fieldLabels, priorityLabels, turnName} from '../../core/tracker/labels.ts'
import {barredReviewer, reviewerHint, type ReviewCase} from '../../core/tracker/whyNot.ts'
import {Badge, SelectField, TextArea, TextField, type BadgeTone, type Option} from '../../ui/index.ts'
import {useTrackerPeople} from './queries.ts'
import styles from './tracker.module.css'

const stateTone: Record<TrackerState['category'], BadgeTone> = {todo: 'plain', doing: 'strong', review: 'strong', returned: 'warn', closed: 'ok'}

export function StateBadge({state}: {state: TrackerState}) {
  return <Badge tone={stateTone[state.category]}>{state.name}</Badge>
}

/** 沒有等級就不顯示。 */
export function RankBadge({rank}: {rank: string}) {
  return rank ? <Badge tone={rank === 'V' || rank === 'S' ? 'bad' : 'plain'}>{rank} 級</Badge> : null
}

export function PersonName({who}: {who: TrackerWho | null}) {
  return who ? <span>{who.name}</span> : <span className={styles.nobody}>未指定</span>
}

/** 「輪到誰」；已結束的單沒有。 */
export function TurnText({turn}: {turn: TrackerTurn | null}) {
  return turn ? <span>輪到{turnName(turn)}</span> : null
}

type Common = {value: string; onChange: (value: string) => void; error?: string | null; required?: boolean; inline?: boolean}

/** 選一個人，值是 subject，空字串是不指定。只列在職的；現在的值是停用的人時也列出來，才看得到是誰。 */
export function PersonSelect({label, ...common}: Common & {label: string}) {
  const people = useTrackerPeople()
  const options: Option[] = (people.data ?? [])
    .filter((p) => p.subject === common.value || p.active)
    .map((p) => ({value: p.subject, label: p.active ? p.name : `${p.name}（已停用）`}))
  return <SelectField label={label} options={options} emptyLabel="未指定" {...common} />
}

/** 選驗收人：角色符合、但這次不能驗收的人也列出來，不能選，並寫出為什麼。 */
function ReviewerSelect({label, review, ...common}: Common & {label: string; review: ReviewCase}) {
  const people = useTrackerPeople()
  const listed = (people.data ?? []).filter((p) => p.subject === common.value || (p.active && review.roles.includes(p.role)))
  const options: Option[] = listed.map((p) => {
    const why = barredReviewer(p.subject, review)
    return {value: p.subject, label: why ? `${p.name}（${why}）` : p.active ? p.name : `${p.name}（已停用）`, disabled: !!why}
  })
  const others = listed.filter((p) => p.active && !barredReviewer(p.subject, review)).length
  const hint = people.data ? reviewerHint(review, {others, meListed: listed.some((p) => p.subject === review.me)}) : null
  return <SelectField label={label} options={options} emptyLabel="未指定" hint={hint} {...common} />
}

const ranks: Option[] = trackerContract.ranks.map((r) => ({value: r, label: `${r} 級`}))
const priorities: Option[] = trackerContract.priorities.map((p) => ({value: p, label: priorityLabels[p]}))
const longText: readonly TrackerField[] = ['body', 'steps', 'actual', 'expected', 'acceptance']

/**
 * 單一欄位的輸入元件：給欄位代碼，標籤、長度上限與用選的還是用打的都決定好了。
 * 值一律是字串，空字串是清掉；期限是 YYYY-MM-DD，人員是 subject。review 只有驗收人用得到。
 */
export function FieldInput({field, label = fieldLabels[field], review, ...common}: Common & {field: TrackerField; label?: string; review: ReviewCase}) {
  if (field === 'assignee') return <PersonSelect label={label} {...common} />
  if (field === 'reviewer') return <ReviewerSelect label={label} review={review} {...common} />
  if (field === 'rank') return <SelectField label={label} options={ranks} emptyLabel="未定" {...common} />
  if (field === 'priority') return <SelectField label={label} options={priorities} emptyLabel="未定" {...common} />
  if (field === 'due') return <TextField label={label} type="date" {...common} />
  const maxLength = trackerContract.maxLength[field]
  if (longText.includes(field)) {
    const {value, onChange, error, required} = common
    return <TextArea label={label} maxLength={maxLength} rows={field === 'body' ? 6 : 3} value={value} onChange={onChange} error={error} required={required} />
  }
  return <TextField label={label} maxLength={maxLength} {...common} />
}
