// 工單假資料的共用部分：人與狀態。清單類的回應在 fakeLists.ts，單張工單的在 fakeTicket.ts。
// 和 ../fake.ts 一樣只放固定的回應，不實作規則。人和內容都是編的。
import type {TrackerPerson, TrackerState, TrackerWho} from './types.ts'

const person = (subject: string, name: string, role: TrackerPerson['role'], active = true): TrackerPerson => ({rev: 1, subject, name, account: subject, role, active, lastSeen: active ? '2026-12-23T03:00:00Z' : '2026-09-01T03:00:00Z'})

/** demo 是假資料的登入者（見 ../fake.ts 的 me）。 */
export const people: TrackerPerson[] = [person('demo', '示範使用者', 'pm'), person('amy', '示範QA', 'qa'), person('ben', '示範工程師', 'member'), person('old', '示範離職者', 'member', false)]

export const who = (subject: string): TrackerWho => ({subject, name: people.find((p) => p.subject === subject)!.name})

export const states = {
  triage: {key: 'triage', name: '待 QA 認證', category: 'todo'},
  fixing: {key: 'fixing', name: '修正中', category: 'doing'},
  verify: {key: 'verify', name: '待複驗', category: 'review'},
  failed: {key: 'failed', name: '複驗未過', category: 'returned'},
  bugDone: {key: 'done', name: '已結案', category: 'closed'},
  todo: {key: 'todo', name: '待處理', category: 'todo'},
  doing: {key: 'doing', name: '處理中', category: 'doing'},
} as const satisfies Record<string, TrackerState>
