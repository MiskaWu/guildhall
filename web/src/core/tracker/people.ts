// 人員頁的草稿。
import type {components} from '../../api/tracker/schema.gen.ts'

type S = components['schemas']
export type PersonDraft = {role: S['Role']; displayName: string; active: boolean}

/** 契約只給要顯示的名稱與帳號；兩者相同就當成沒有另外取名。 */
export function personDraft(p: S['Person']): PersonDraft {
  return {role: p.role, displayName: p.name === p.account ? '' : p.name, active: p.active}
}

export function personChanged(p: S['Person'], draft: PersonDraft): boolean {
  const was = personDraft(p)
  return was.role !== draft.role || was.displayName !== draft.displayName.trim() || was.active !== draft.active
}
