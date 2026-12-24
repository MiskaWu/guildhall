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

export const hasContent = (draft: Draft): boolean => Object.values(draft).some((v) => !!v?.trim())

/** 替開單的請求取名：內容沒變就用同一個名字，伺服器收到第二次也只會有一張單。 */
export function requestNamer(): (body: unknown) => string {
  let last = {body: '', key: ''}
  return (body) => {
    const text = JSON.stringify(body)
    if (text !== last.body) last = {body: text, key: Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')}
    return last.key
  }
}
