// 還沒送出的留言與修改，暫存在瀏覽器，依登入者與工單分開。儲存空間可能不能用或是滿的，讀寫都可以失敗。
import {trackerContract} from './contract.gen.ts'
import type {Field} from './labels.ts'
import {parseTags, type Said, type Tagged} from './said.ts'
import {hasContent, type Pending, type Snapshot, type Values} from './ticketMerge.ts'

export type Draft = {
  comment: string
  /** comment 裡哪幾段是標註。 */
  tags?: readonly Tagged[]
  /** 正在填的動作；key 是動作代碼，name 是當時按鈕上的字。 */
  act: (Pending & {key: string; name: string}) | null
  edit: Pending | null
}

export const emptyDraft: Draft = {comment: '', tags: [], act: null, edit: null}

export const replyIn = ({comment, tags = []}: Draft): Said => ({text: comment, tags})
export const withReply = (d: Draft, {text, tags}: Said): Draft => ({...d, comment: text, tags})

export const hasDraft = (d: Draft): boolean => d.comment.trim() !== '' || (d.act !== null && hasContent(d.act)) || (d.edit !== null && hasContent(d.edit))

const keyOf = (subject: string, id: number) => `guildhall:ticket:${JSON.stringify([subject, id])}`

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
/** 光是取得 localStorage 就可能丟出錯誤，所以傳函式。 */
type Open = () => Store

/** 沒有打過字的部分不存。回傳有沒有存成功。 */
export function writeDraft(open: Open, subject: string, id: number, d: Draft): boolean {
  try {
    const store = open()
    const act = d.act && hasContent(d.act) ? d.act : null
    const edit = d.edit && hasContent(d.edit) ? d.edit : null
    if (hasDraft(d)) store.setItem(keyOf(subject, id), JSON.stringify({comment: d.comment, tags: d.tags, act, edit}))
    else store.removeItem(keyOf(subject, id))
    return true
  } catch {
    return false
  }
}

/** 讀不到、讀到壞的或舊格式，就當成沒有。 */
export function readDraft(open: Open, subject: string, id: number): Draft {
  try {
    const raw = open().getItem(keyOf(subject, id))
    const d = record(raw === null ? null : JSON.parse(raw))
    if (!d) return emptyDraft
    const act = record(d.act)
    const pending = act && parsePending(act)
    return {
      ...{comment: text(d.comment), tags: parseTags(d.tags, text(d.comment))},
      act: pending && text(act.key) ? {...pending, key: text(act.key), name: text(act.name)} : null,
      edit: parsePending(record(d.edit)),
    }
  } catch {
    return emptyDraft
  }
}

const text = (v: unknown): string => (typeof v === 'string' ? v : '')
const record = (v: unknown): Record<string, unknown> | null => (typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : null)

function parsePending(v: Record<string, unknown> | null): Pending | null {
  const base = parseSnapshot(record(v?.base))
  if (!v || !base) return null
  const mine = record(v.mine) ?? {}
  const kept = trackerContract.fields.filter((f) => typeof mine[f] === 'string').map((f): [Field, string] => [f, mine[f] as string])
  // 看過的版本不沿用：隔一陣子回來，工單變過就再給他看一次。
  return {base, seen: base.rev, mine: Object.fromEntries(kept), note: text(v.note), tags: parseTags(v.tags, text(v.note))}
}

function parseSnapshot(v: Record<string, unknown> | null): Snapshot | null {
  const values = record(v?.values)
  if (!v || !values || typeof v.rev !== 'number') return null
  return {rev: v.rev, state: text(v.state), values: Object.fromEntries(trackerContract.fields.map((f) => [f, text(values[f])])) as Values}
}
