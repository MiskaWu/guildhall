// 日報畫面用的資料整理。誰看得到、能不能存都由伺服器決定（internal/tracker/daily_port.go 規則 40–49），
// 這裡只管表單的內容、同時修改時怎麼合，以及團隊與朝會怎麼排。
import type {components} from '../../api/tracker/schema.gen.ts'
import {trackerContract} from './contract.gen.ts'

type S = components['schemas']
export type Daily = S['Daily']
export type DailyField = S['DailyField']
export type Attendance = S['Attendance']
export type Health = S['Health']
type Entry = S['TeamDailyEntry']
type LinkedTicket = S['DailyTicket']

export const attendanceLabels: Record<Attendance, string> = {present: '出席', no_meeting: '缺席朝會', leave: '休假'}
export const healthLabels: Record<Health, string> = {normal: '正常', risk: '有風險', blocked: '卡住'}
export const dailyLabels: Record<DailyField, string> = {
  day: '日期',
  attendance: '出勤',
  health: '工作狀況',
  yesterday: '昨日成果',
  plan: '今日計畫',
  blockers: '阻礙',
  helper: '請誰幫忙',
  tickets: '連結的工單',
}

// ---- 日期（YYYY-MM-DD 的日曆日，不碰時區） ----

const utc = (day: string) => new Date(`${day}T00:00:00Z`)

export function isDay(v: unknown): v is string {
  return typeof v === 'string' && /^2\d{3}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(utc(v).getTime()) && utc(v).toISOString().startsWith(v)
}

/** 12 月 28 日（一） */
export function dayText(day: string): string {
  const d = utc(day)
  return `${d.getUTCMonth() + 1} 月 ${d.getUTCDate()} 日（${'日一二三四五六'[d.getUTCDay()]}）`
}

export function shiftDay(day: string, by: number): string {
  const d = utc(day)
  d.setUTCDate(d.getUTCDate() + by)
  return d.toISOString().slice(0, 10)
}

// ---- 填寫 ----

/** 表單上的內容。工作狀況改回「正常」時，寫過的阻礙先留著，改回來就還在；送出時才拿掉。 */
export type DailyDraft = {
  attendance: Attendance
  health: Health
  yesterday: string
  plan: string
  blockers: string
  /** subject；空字串是沒有。 */
  helper: string
  tickets: readonly LinkedTicket[]
}

export const emptyDaily: DailyDraft = {attendance: 'present', health: 'normal', yesterday: '', plan: '', blockers: '', helper: '', tickets: []}

export const draftOf = (d: Daily | null): DailyDraft =>
  d ? {attendance: d.attendance, health: d.health, yesterday: d.yesterday, plan: d.plan, blockers: d.blockers, helper: d.helper?.subject ?? '', tickets: d.tickets} : emptyDaily

const unblank = (s: string) => (s.trim() ? s : '')

/** 真正會送出去的內容。 */
export function dailyValues(d: DailyDraft) {
  const calm = d.health === 'normal'
  return {
    attendance: d.attendance,
    health: d.health,
    yesterday: unblank(d.yesterday),
    plan: unblank(d.plan),
    blockers: calm ? '' : unblank(d.blockers),
    helper: calm ? '' : d.helper,
    tickets: d.tickets.map((t) => t.id),
  }
}

export const sameDaily = (a: DailyDraft, b: DailyDraft): boolean => JSON.stringify(dailyValues(a)) === JSON.stringify(dailyValues(b))

export type DailyErrors = Partial<Record<DailyField, string>>

const invalidText: Partial<Record<DailyField, string>> = {
  helper: '不能請這個人幫忙，可能剛被停用。請換一位。',
  tickets: '有一張工單不能連結，請拿掉再試一次。',
}

/** 後端說缺了或不合規定的欄位，各配一句話。 */
export const refusedDaily = (code: string, fields: readonly DailyField[]): DailyErrors =>
  Object.fromEntries(fields.map((f) => [f, code === 'missing' ? `請填${dailyLabels[f]}` : (invalidText[f] ?? `${dailyLabels[f]}的內容不合規定，請改一下`)]))

const texts = ['yesterday', 'plan', 'blockers'] as const

/** 送出前就看得出來的問題。草稿可以還沒寫完，只看長度。 */
export function dailyErrors(d: DailyDraft, submit: boolean): DailyErrors {
  const v = dailyValues(d)
  const missing: DailyField[] = []
  if (submit) {
    if (v.attendance !== 'leave') missing.push(...(['yesterday', 'plan'] as const).filter((f) => !v[f]))
    if (v.health !== 'normal' && !v.blockers) missing.push('blockers')
  }
  const out = refusedDaily('missing', missing)
  const max = trackerContract.dailyTextMax
  for (const f of texts) {
    const over = [...v[f]].length - max
    if (over > 0) out[f] = `超過 ${max.toLocaleString('en')} 字的上限，請刪掉 ${over} 個字`
  }
  return out
}

/** 上一份有寫「今日計畫」的日報；past 是新的在前。 */
export const lastPlan = (past: readonly Daily[]): Daily | null => past.find((d) => d.plan.trim()) ?? null

export const appendText = (now: string, more: string): string => (now.trim() ? `${now.trimEnd()}\n${more}` : more)

// ---- 兩個分頁同時改同一份 ----

/** 工作狀況、阻礙、找誰幫忙是同一件事，要一起取哪一邊，不能各取一半。 */
const parts: readonly (readonly (keyof DailyDraft)[])[] = [['attendance'], ['health', 'blockers', 'helper'], ['yesterday'], ['plan'], ['tickets']]

/** 兩邊都改了、而且不一樣的地方，和存好的那一份寫什麼。 */
export type DailyClash = {label: string; saved: string}

/** 我沒動過的地方用存好的；我動過的留我的，兩邊都動過就列出來給人看。 */
export function mergeDaily(before: DailyDraft, mine: DailyDraft, saved: Daily): {draft: DailyDraft; clashes: DailyClash[]} {
  const theirs = draftOf(saved)
  const draft = {...mine}
  const clashes: DailyClash[] = []
  const pick = (d: DailyDraft, part: readonly (keyof DailyDraft)[]) => {
    const v = dailyValues(d)
    return JSON.stringify(part.map((f) => v[f]))
  }
  for (const part of parts) {
    const theirsNow = pick(theirs, part)
    if (pick(mine, part) === theirsNow) continue
    if (pick(mine, part) === pick(before, part)) Object.assign(draft, Object.fromEntries(part.map((f) => [f, theirs[f]])))
    else if (theirsNow !== pick(before, part)) clashes.push({label: dailyLabels[part[0]!], saved: savedText(saved, part[0]!)})
  }
  return {draft, clashes}
}

function savedText(d: Daily, part: keyof DailyDraft): string {
  switch (part) {
    case 'attendance':
      return attendanceLabels[d.attendance]
    case 'health':
      return [healthLabels[d.health], d.blockers, d.helper ? `請${d.helper.name}幫忙` : ''].filter(Boolean).join('；')
    case 'tickets':
      return d.tickets.map((t) => `#${t.id}`).join('、') || '沒有連結工單'
    case 'yesterday':
    case 'plan':
      return d[part] || '（空白）'
    default:
      return ''
  }
}

// ---- 團隊與朝會 ----

const troubled = (e: Entry) => !!e.daily && e.daily.health !== 'normal'

/** 伺服器已經排好：卡住、有風險、正常、還沒交。 */
export function teamParts(people: readonly Entry[]) {
  const expected = people.filter((e) => e.expected)
  return {
    expected: expected.length,
    done: expected.filter((e) => e.daily).length,
    waiting: people.filter((e) => !e.daily),
    trouble: people.filter(troubled),
    others: people.filter((e) => e.daily && !troubled(e)),
  }
}

/** 收成一行時寫什麼：先看今天要做什麼。 */
export function dailyLine(d: Daily): string {
  const first = (d.plan || d.yesterday).trim().split('\n')[0]!
  return first || (d.attendance === 'leave' ? '今天休假' : '')
}

export const standupPeople = (people: readonly Entry[], {skip, only}: StandupQuery): Entry[] => people.filter((e) => (only ? troubled(e) : !skip || !!e.daily))

/** 左右鍵要往哪邊走；0 是這個按鍵不歸我們管。typing 是焦點正在打字或選東西的地方。 */
export function standupStep(e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey' | 'isComposing' | 'defaultPrevented'>, typing: boolean): -1 | 0 | 1 {
  if (typing || e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return 0
  return e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
}

// ---- 網址 ----

export type TeamQuery = {day?: string}
export type StandupQuery = TeamQuery & {
  /** 現在看的人。 */
  who?: string
  /** 略過還沒交的人。 */
  skip?: '1'
  /** 只看有風險與卡住的。 */
  only?: '1'
}

export const parseTeamQuery = (raw: Record<string, unknown>): TeamQuery => (isDay(raw.day) ? {day: raw.day} : {})

export function parseStandupQuery(raw: Record<string, unknown>): StandupQuery {
  const {who, skip, only} = raw
  return {
    ...parseTeamQuery(raw),
    ...(typeof who === 'string' && who && who.length <= 200 ? {who} : {}),
    ...(skip === '1' ? {skip} : {}),
    ...(only === '1' ? {only} : {}),
  }
}
