// 工單清單的篩選條件存在網址上，可以分享。欄位名稱同契約的查詢參數；不認得的值當成沒給。
import type {operations} from '../../api/tracker/schema.gen.ts'
import {trackerContract} from './contract.gen.ts'

type Params = NonNullable<operations['trackerTickets']['parameters']['query']>
export type ListQuery = Omit<Params, 'after'>

const text = (v: unknown, max: number): string | undefined => (typeof v === 'string' && v.trim() && v.length <= max ? v.trim() : undefined)
const oneOf = <T extends string>(list: readonly T[], v: unknown): T | undefined => list.find((x) => x === v)

/** 只留下有內容的條件。 */
export function parseListQuery(raw: Record<string, unknown>): ListQuery {
  const all: ListQuery = {
    q: text(raw.q, trackerContract.queryMax),
    kind: oneOf(trackerContract.kinds, raw.kind),
    category: oneOf(trackerContract.categories, raw.category),
    state: text(raw.state, 40),
    rank: oneOf(trackerContract.ranks, raw.rank),
    assignee: text(raw.assignee, 200),
    holder: text(raw.holder, 200),
    reporter: text(raw.reporter, 200),
    milestone: text(raw.milestone, trackerContract.maxLength.milestone),
    scope: oneOf(trackerContract.scopes, raw.scope),
    sort: oneOf(trackerContract.sorts, raw.sort),
  }
  return Object.fromEntries(Object.entries(all).filter(([, v]) => v !== undefined))
}

/** 首頁：?tab= 是開著的分頁，沒寫就由畫面決定先開哪個。 */
const tabs = ['mine', 'review', 'waiting'] as const
export type HomeTab = (typeof tabs)[number]
export function parseHomeQuery(raw: Record<string, unknown>): {tab?: HomeTab} {
  const tab = oneOf(tabs, raw.tab)
  return tab ? {tab} : {}
}

/** 開單頁：?kind= 是先選好的類型。 */
export function parseNewQuery(raw: Record<string, unknown>): {kind?: (typeof trackerContract.kinds)[number]} {
  const kind = oneOf(trackerContract.kinds, raw.kind)
  return kind ? {kind} : {}
}
