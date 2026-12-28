// 開單表單的草稿。能填哪些、哪些必填，一律照後端給的 createFields 與 createNeeds。
import type {components} from '../../api/tracker/schema.gen.ts'
import {askFor, fieldLabels} from './labels.ts'

type S = components['schemas']
type Field = S['Field']
export type Draft = Partial<Record<Field, string>>

/** 標題一定要填，其他照 createNeeds。note 不是開單的欄位。 */
export function requiredFields(createNeeds: readonly S['Need'][]): Field[] {
  return ['title', ...createNeeds.filter((n): n is Exclude<S['Need'], 'note'> => n !== 'note')]
}

export function missingFields(draft: Draft, createNeeds: readonly S['Need'][]): Field[] {
  return requiredFields(createNeeds).filter((f) => !draft[f]?.trim())
}

/** 缺的與不合規定的欄位，各配一句話。不是欄位的（note、不認得的）略過。 */
export function createErrors(missing: readonly string[] = [], invalid: readonly string[] = []): Partial<Record<Field, string>> {
  const known = (f: string): f is Field => Object.hasOwn(fieldLabels, f)
  return Object.fromEntries([
    ...missing.filter(known).map((f) => [f, askFor(f)]),
    ...invalid.filter(known).map((f) => [f, `${fieldLabels[f]}不合規定`]),
  ])
}

/** 只送這個類型能填、而且有填的欄位。換類型時打過的字留在草稿裡，但不會送出去。 */
export function createBody(draft: Draft, createFields: readonly Field[]): S['Fields'] {
  return Object.fromEntries(createFields.flatMap((f) => (draft[f]?.trim() ? [[f, draft[f]]] : [])))
}

/** 有沒有打了還沒送出的內容。kept 是上一張留下來的，沒動過就不算。 */
export const hasContent = (draft: Draft, kept: Draft = {}): boolean => (Object.keys(draft) as Field[]).some((f) => !!draft[f]?.trim() && draft[f] !== kept[f])

const content: readonly Field[] = ['title', 'body', 'steps', 'actual', 'expected', 'acceptance']
const seats: readonly Field[] = ['assignee', 'reviewer']

/** 表單怎麼排：先問最少的。必填的一律露在外面，不能收進「選填」裡。 */
export function createSections({createFields, createNeeds}: Pick<S['FlowKind'], 'createFields' | 'createNeeds'>): Record<'main' | 'extra' | 'seats' | 'more', Field[]> {
  const required = requiredFields(createNeeds)
  const key: Field = createFields.includes('steps') ? 'steps' : 'body'
  const text = createFields.filter((f) => content.includes(f))
  const rest = createFields.filter((f) => !content.includes(f))
  const upFront = (f: Field) => f === key || required.includes(f)
  const outside = (f: Field) => seats.includes(f) || required.includes(f)
  return {main: text.filter(upFront), extra: text.filter((f) => !upFront(f)), seats: rest.filter(outside), more: rest.filter((f) => !outside(f))}
}

const kept: readonly Field[] = ['project', 'milestone', 'assignee', 'reviewer']

/** 連續開好幾張時，下一張沿用的部分。 */
export const keepForNext = (sent: Draft): Draft => Object.fromEntries(kept.flatMap((f) => (sent[f]?.trim() ? [[f, sent[f]]] : [])))

/** 開好一張、接著寫下一張：送出去的清掉，沿用的留著；等回應時又打的字也留著。 */
export const nextDraft = (now: Draft, sent: Draft): Draft =>
  Object.fromEntries((Object.keys(now) as Field[]).flatMap((f) => (kept.includes(f) || now[f] !== sent[f] ? [[f, now[f]]] : [])))

/** 替開單的請求取名：內容沒變就用同一個名字，伺服器收到第二次也只會有一張單。 */
export function requestNamer(): (body: unknown) => string {
  let last = {body: '', key: ''}
  return (body) => {
    const text = JSON.stringify(body)
    if (text !== last.body) last = {body: text, key: Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')}
    return last.key
  }
}
