// 首頁、清單與通知要顯示的資料整理。畫面只管排版。
import type {components} from '../../api/tracker/schema.gen.ts'
import {fieldLabels} from './labels.ts'
import type {ListQuery} from './listQuery.ts'

type S = components['schemas']

/** YYYY-MM-DD，使用者自己時區的今天。 */
export function localDate(now: Date): string {
  const two = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`
}

/** 期限那一欄的字；overdue 是真的要注意的事。已結束的單不算過期。 */
export function dueText(due: string | null, category: S['Category'], today: string): {text: string; overdue: boolean} {
  if (!due) return {text: '沒有期限', overdue: false}
  const overdue = category !== 'closed' && due < today
  return {text: overdue ? `期限 ${due}（已過期）` : `期限 ${due}`, overdue}
}

/** 把各頁接起來；翻頁中間有單被更新時同一張可能出現兩次，只留第一次。 */
export function mergePages<T extends {id: number}>(pages: readonly {tickets: readonly T[]}[]): T[] {
  const seen = new Set<number>()
  return pages.flatMap((p) => p.tickets).filter((t) => !seen.has(t.id) && !!seen.add(t.id))
}

/** 改一個條件；空字串是拿掉。 */
export function changeQuery(query: ListQuery, patch: Partial<Record<keyof ListQuery, string>>): ListQuery {
  const next = {...query, ...patch}
  return Object.fromEntries(Object.entries(next).filter(([, v]) => v !== undefined && String(v).trim() !== '')) as ListQuery
}

const noticeVerb: Record<S['Notice']['reason'], string> = {turn: '輪到你了', comment: '有新留言', watch: '有進度'}

/** 通知的第二行：誰做了什麼。 */
export function noticeText({reason, event}: Pick<S['Notice'], 'reason' | 'event'>): string {
  const did: Record<S['Event']['kind'], string> = {
    created: '開了這張單',
    commented: '留言',
    moved: event.action ? `按了「${event.action}」` : '改了狀態',
    edited: event.changes.length ? `修改了${event.changes.map((c) => fieldLabels[c.field]).join('、')}` : '修改了內容',
    file_added: '加了附件',
    file_removed: '移除了附件',
  }
  return `${noticeVerb[reason]}：${event.actor.name} ${did[event.kind]}`
}

export const unreadBadge = (n: number): string => (n > 99 ? '99+' : String(n))
