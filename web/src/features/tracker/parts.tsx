// 工單各頁共用的小元件。用法（參數）是任務 4 和 5 的共同基礎，外觀可以改。
import type {ReactNode} from 'react'
import type {TrackerField, TrackerKind, TrackerRow, TrackerState, TrackerWho} from '../../api/index.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {fieldLabels, priorityLabels} from '../../core/tracker/labels.ts'
import type {Health} from '../../core/tracker/daily.ts'
import {reasons} from '../../core/tracker/rowText.ts'
import {barredReviewer, reviewerHint, type ReviewCase} from '../../core/tracker/whyNot.ts'
import {SelectField, TextField, type Option} from '../../ui/index.ts'
import {useTrackerFlow, useTrackerPeople} from './queries.ts'
import {RichInput} from './RichInput.tsx'
import styles from './tracker.module.css'

export type TagTone = `state-${TrackerState['category']}` | `kind-${TrackerKind}` | `reason-${'late' | 'severe' | 'today'}` | `health-${Health}`

/** 有底色的小標籤。顏色照 ui/area-tracker.css 的同名變數（底、字、框），沒給就是中性的灰。 */
export function Tag({tone, children}: {tone?: TagTone; children: ReactNode}) {
  const style = tone ? {background: `var(--${tone})`, color: `var(--${tone}-text)`, borderColor: `var(--${tone}-line)`} : undefined
  return (
    <span className={styles.tag} style={style}>
      {children}
    </span>
  )
}

export function StateBadge({state}: {state: TrackerState}) {
  return <Tag tone={`state-${state.category}`}>{state.name}</Tag>
}

/** 類型的名稱來自流程檔；還沒讀到就先不顯示。 */
export function KindTag({kind}: {kind: TrackerKind}) {
  const name = useTrackerFlow().data?.find((k) => k.kind === kind)?.name
  return name ? <Tag tone={`kind-${kind}`}>{name}</Tag> : null
}

/** 等級是實心的小方塊，只寫字母；輔助工具讀得到「級」。沒有等級就不顯示。 */
export function RankBadge({rank}: {rank: string}) {
  if (!rank) return null
  const v = `--rank-${rank.toLowerCase()}`
  return (
    <span className={styles.rank} style={{background: `var(${v})`, color: `var(${v}-text)`, borderColor: `var(${v}-line)`}}>
      {rank}
      <span className="sr-only"> 級</span>
    </span>
  )
}

/** 為什麼要先做這張。沒有特別原因時，none 給什麼就寫什麼。 */
export function ReasonTags({row, none = null}: {row: Pick<TrackerRow, 'due' | 'rank' | 'priority' | 'state'>; none?: ReactNode}) {
  const why = reasons(row, new Date())
  if (!why.length) return none
  return (
    <span className={styles.tags}>
      {why.map((r) => (
        <Tag key={r.text} tone={`reason-${r.tone}`}>
          {r.text}
        </Tag>
      ))}
    </span>
  )
}

export function PersonName({who}: {who: TrackerWho | null}) {
  return who ? <span>{who.name}</span> : <span className={styles.nobody}>未指定</span>
}

type Common = {value: string; onChange: (value: string) => void; error?: string | null; required?: boolean; inline?: boolean}
/** 打字的欄位還空著時，格子裡的提示。 */
type Typed = {placeholder?: string}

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
export function FieldInput({field, label = fieldLabels[field], review, placeholder, ...common}: Common & Typed & {field: TrackerField; label?: string; review: ReviewCase}) {
  if (field === 'assignee') return <PersonSelect label={label} {...common} />
  if (field === 'reviewer') return <ReviewerSelect label={label} review={review} {...common} />
  if (field === 'rank') return <SelectField label={label} options={ranks} emptyLabel="未定" {...common} />
  if (field === 'priority') return <SelectField label={label} options={priorities} emptyLabel="未定" {...common} />
  if (field === 'due') return <TextField label={label} type="date" {...common} />
  const maxLength = trackerContract.maxLength[field]
  if (longText.includes(field)) {
    const {value, onChange, error, required} = common
    return <RichInput label={label} maxLength={maxLength} rows={field === 'body' ? 6 : 3} said={{text: value, tags: []}} onSaid={(s) => onChange(s.text)} error={error} required={required} placeholder={placeholder} />
  }
  return <TextField label={label} maxLength={maxLength} placeholder={placeholder} {...common} />
}
