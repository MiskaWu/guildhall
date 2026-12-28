// 還沒送出的修改，以及別人同時改了同一張單時怎麼合在一起。
//
// 表單記住「開始改的時候看到的內容」（base）。工單變了就拿 base 和現在的比：不管是送出被擋（409）、
// 還是畫面自己在背景更新，都是同一個比法，所以不會有「背景更新過就默默蓋掉別人」的路。
import type {components} from '../../api/tracker/schema.gen.ts'
import {trackerContract} from './contract.gen.ts'
import {priorityLabels, type Field, type Need} from './labels.ts'
import type {Said, Tagged} from './said.ts'

type S = components['schemas']
type Ticket = S['Ticket']

/** 欄位的值一律是字串，空字串是沒有；期限是 YYYY-MM-DD，人員是 subject。 */
export type Values = Record<Field, string>
export type Snapshot = {rev: number; state: string; values: Values}
export type Pending = {
  base: Snapshot
  /** 使用者看過的版本。送出時不是現在這一版，就先給他看差在哪。 */
  seen: number
  /** 只有動過、而且和現在不同的欄位。 */
  mine: Partial<Values>
  note: string
  /** note 裡哪幾段是標註。 */
  tags?: readonly Tagged[]
}

export function valuesOf(t: Ticket): Values {
  const {title, body, steps, actual, expected, acceptance, rank, priority, project, milestone, foundVersion, fixedVersion} = t
  return {
    ...{title, body, steps, actual, expected, acceptance, rank, priority, project, milestone, foundVersion, fixedVersion},
    due: t.due ?? '',
    assignee: t.assignee?.subject ?? '',
    reviewer: t.reviewer?.subject ?? '',
  }
}

export const snapshotOf = (t: Ticket): Snapshot => ({rev: t.rev, state: t.state.name, values: valuesOf(t)})

export const startPending = (t: Ticket, note = '', tags: readonly Tagged[] = []): Pending => ({base: snapshotOf(t), seen: t.rev, mine: {}, note, tags})

export const saidIn = ({note, tags = []}: Pending): Said => ({text: note, tags})

export const hasContent = (p: Pending): boolean => p.note.trim() !== '' || Object.keys(p.mine).length > 0

/** 改回和現在一樣就等於沒改。 */
export function setField(p: Pending, now: Values, field: Field, value: string): Pending {
  const mine = {...p.mine}
  if (value === now[field]) delete mine[field]
  else mine[field] = value
  return {...p, mine}
}

export type FieldChange = {field: Field; before: string; after: string; /** 這一欄我也改了，而且和現在的不同。 */ mine?: string}
export type Difference = {state: {before: string; after: string} | null; fields: FieldChange[]}

/** 從 base 到現在變了什麼；沒有看得到的差別就是 null。 */
export function differenceSince(base: Snapshot, t: Ticket, mine: Partial<Values> = {}): Difference | null {
  if (base.rev === t.rev) return null
  const now = valuesOf(t)
  const fields = trackerContract.fields
    .filter((f) => base.values[f] !== now[f])
    .map((f): FieldChange => ({field: f, before: base.values[f], after: now[f], ...(mine[f] !== undefined && mine[f] !== now[f] ? {mine: mine[f]} : {})}))
  const state = base.state === t.state.name ? null : {before: base.state, after: t.state.name}
  return state || fields.length ? {state, fields} : null
}

/** 有差別而使用者還沒看過：先給他看，不送。 */
export const mustShowFirst = (p: Pending, t: Ticket): boolean => p.seen !== t.rev && differenceSince(p.base, t, p.mine) !== null

/** 實際要送的欄位：和現在不同、而且現在還能改的。清掉的期限與人員是 null。 */
export function fieldsToSend(p: Pending, t: Ticket, allowed: readonly Field[]): S['Fields'] {
  const now = valuesOf(t)
  const changed = trackerContract.fields.filter((f) => allowed.includes(f) && p.mine[f] !== undefined && p.mine[f] !== now[f])
  return Object.fromEntries(changed.map((f) => [f, p.mine[f] === '' && (f === 'due' || f === 'assignee' || f === 'reviewer') ? null : p.mine[f]]))
}

/** 打了字、但現在已經不能改的欄位。內容要留給使用者看，不能默默不見。 */
export const lockedFields = (p: Pending, allowed: readonly Field[]): Field[] => trackerContract.fields.filter((f) => p.mine[f] !== undefined && !allowed.includes(f))

/** 還沒填的必填。 */
export const stillMissing = (p: Pending, needs: readonly Need[], now: Values): Need[] => needs.filter((n) => !(n === 'note' ? p.note : (p.mine[n] ?? now[n])).trim())

/** 給人看的值。人員的 subject 由呼叫端換成名字；歷程裡的人員本來就是名字。 */
export function valueText(field: Field, value: string, nameOf: (subject: string) => string = (s) => s): string {
  if (value === '') return '空白'
  if (field === 'rank') return `${value} 級`
  if (field === 'priority') return Object.hasOwn(priorityLabels, value) ? priorityLabels[value as keyof typeof priorityLabels] : value
  if (field === 'assignee' || field === 'reviewer') return nameOf(value)
  return value
}
