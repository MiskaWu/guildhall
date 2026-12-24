// 人員頁的草稿。
import type {components} from '../../api/tracker/schema.gen.ts'
import {roleLabels} from './labels.ts'

type S = components['schemas']
type Person = S['Person']
export type PersonValues = {role: S['Role']; displayName: string; active: boolean}
/** 只記動過的：別人同時改了另一項時，存我的不會把他的改回去。 */
export type PersonDraft = Partial<PersonValues>

/** 契約只給要顯示的名稱與帳號；兩者相同就當成沒有另外取名。 */
export function personValues(p: Person): PersonValues {
  return {role: p.role, displayName: p.name === p.account ? '' : p.name, active: p.active}
}

export function personChanged(p: Person, draft: PersonDraft): boolean {
  const was = personValues(p)
  const now = {...was, ...draft}
  return was.role !== now.role || was.displayName !== now.displayName.trim() || was.active !== now.active
}

/** 改回和現在一樣就等於沒改。 */
export function editPerson(p: Person, draft: PersonDraft, patch: PersonDraft): PersonDraft {
  const was = personValues(p)
  return Object.fromEntries(Object.entries({...draft, ...patch}).filter(([k, v]) => v !== was[k as keyof PersonValues]))
}

/** 別人剛改了這個人的什麼。沒有看得到的差別就是空的。 */
export function personDifference(before: Person, after: Person): string {
  const parts: string[] = []
  if (before.role !== after.role) parts.push(`角色從「${roleLabels[before.role]}」改成「${roleLabels[after.role]}」`)
  if (before.name !== after.name) parts.push(`名稱從「${before.name}」改成「${after.name}」`)
  if (before.active !== after.active) parts.push(after.active ? '取消停用' : '停用了這個人')
  return parts.join('，')
}
