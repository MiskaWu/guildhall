// 首頁、清單與通知要顯示的資料整理。畫面只管排版。
import type {components} from '../../api/tracker/schema.gen.ts'
import {isOverdue} from './due.ts'
import {fieldLabels} from './labels.ts'
import type {HomeTab, ListQuery} from './listQuery.ts'

type S = components['schemas']

type Row = S['TicketRow']

/** 期限真的過了、還要注意的單；已結束的不算。 */
export const isLate = ({due, state}: Pick<Row, 'due' | 'state'>, now: Date): boolean => state.category !== 'closed' && isOverdue(due, now)

/** 首頁的三個分頁，順序就是畫面上的順序。 */
export const homeTabs = [
  {key: 'mine', title: '輪到我處理'},
  {key: 'review', title: '等我驗收'},
  {key: 'waiting', title: '等別人'},
] as const satisfies readonly {key: HomeTab; title: string}[]

/** 網址沒指定時先開哪個分頁：手上沒有事、但有單等我驗收，就直接開驗收。 */
export const firstTab = (home: Record<HomeTab, readonly unknown[]>): HomeTab => (!home.mine.length && home.review.length ? 'review' : 'mine')

/** 這個分頁有幾張單還有沒讀的通知。 */
export const unreadCount = (rows: readonly Pick<S['HomeRow'], 'unread'>[]): number => rows.filter((t) => t.unread).length

/** 這些單各種類型有幾張，照第一次出現的順序。 */
export function kindCounts(rows: readonly Pick<Row, 'kind'>[]): {kind: Row['kind']; count: number}[] {
  const counts = new Map<Row['kind'], number>()
  for (const {kind} of rows) counts.set(kind, (counts.get(kind) ?? 0) + 1)
  return [...counts].map(([kind, count]) => ({kind, count}))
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

export const noticeVerb: Record<S['Notice']['reason'], string> = {turn: '輪到你了', comment: '有新留言', watch: '有進度', mention: '有人提到你', help: '請你幫忙'}

/** 通知的第二行：誰做了什麼。 */
export function noticeText({reason, event}: {reason: S['Notice']['reason']; event: S['Event']}): string {
  const did: Record<S['Event']['kind'], string> = {
    created: '開了這張單',
    commented: '留言',
    moved: event.action ? `按了「${event.action}」` : '改了狀態',
    edited: event.changes.length ? `修改了${event.changes.map((c) => fieldLabels[c.field]).join('、')}` : '修改了內容',
    file_added: '加了附件',
    file_removed: '移除了附件',
    linked: '關聯了工單',
    unlinked: '移除了關聯工單',
  }
  return `${noticeVerb[reason]}：${event.actor.name} ${did[event.kind]}`
}

export const unreadBadge = (n: number): string => (n > 99 ? '99+' : String(n))
