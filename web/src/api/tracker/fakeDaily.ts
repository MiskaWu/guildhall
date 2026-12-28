// 日報的假資料（任務 9）。和其他假資料一樣不實作規則，只有我存的那一份會記住。人和內容都是編的。
import {wait} from '../wait.ts'
import {dailyError} from './errors.ts'
import {people, states, who} from './fakeData.ts'
import type {TrackerApi, TrackerDaily, TrackerTeamEntry, TrackerWho} from './types.ts'

export const fakeToday = '2026-12-24'

const daily = (day: string, over: Partial<TrackerDaily> = {}): TrackerDaily => ({
  day,
  rev: 1,
  attendance: 'present',
  health: 'normal',
  yesterday: '整理測試清單',
  plan: '跑完整輪測試',
  blockers: '',
  helper: null,
  tickets: [],
  submitted: `${day}T01:50:00Z`,
  updated: `${day}T01:50:00Z`,
  ...over,
})
const ticket = {id: 102, kind: 'task', title: '示範工單：整理測試清單', state: states.doing} as const

const past: TrackerDaily[] = [
  daily('2026-12-23', {yesterday: '補上缺的測試資料\n確認三個回報', plan: '整理測試清單\n約時間對版本內容', tickets: [ticket]}),
  daily('2026-12-22', {attendance: 'leave', yesterday: '', plan: ''}),
  daily('2026-12-21', {health: 'risk', blockers: '測試機只剩一台，可能排不到。', helper: who('ben'), updated: '2026-12-21T06:20:00Z'}),
  daily('2026-12-18', {submitted: null, yesterday: '寫到一半', plan: ''}),
]
const older = [daily('2026-12-17'), daily('2026-12-16')]

const extra = (subject: string, name: string): TrackerWho => ({subject, name})
const team: TrackerTeamEntry[] = [
  {who: who('ben'), expected: true, daily: daily(fakeToday, {health: 'blocked', yesterday: '修正返回鍵的問題', plan: '找出第二關全黑的原因', blockers: '第二關的問題在我的機器上重現不出來，需要有人提供當時的操作步驟。', helper: who('demo'), tickets: [{id: 101, kind: 'bug', title: '示範工單：按下返回鍵後畫面全黑', state: states.verify}]})},
  {who: extra('cat', '示範美術'), expected: true, daily: daily(fakeToday, {health: 'risk', yesterday: '設定頁的圖示', plan: '主選單的圖示', blockers: '尺寸還沒定案，可能要重畫。', updated: `${fakeToday}T03:10:00Z`})},
  {who: who('amy'), expected: true, daily: daily(fakeToday, {yesterday: '複驗兩個問題', plan: '跑完整輪測試\n整理結果'})},
  {who: extra('dan', '示範企劃'), expected: true, daily: daily(fakeToday, {attendance: 'no_meeting', yesterday: '寫第三關的規格', plan: '外出討論，下午回來'})},
  {who: extra('fay', '示範音效'), expected: true, daily: daily(fakeToday, {attendance: 'leave', yesterday: '', plan: ''})},
  {who: who('old'), expected: false, daily: daily(fakeToday, {yesterday: '交接文件', plan: '交接完成'})},
  {who: extra('gil', '示範製作人'), expected: true, daily: null},
]

export function createFakeDaily(delayMs: number): Pick<TrackerApi, 'daily' | 'saveDaily' | 'teamDaily'> {
  let mine: TrackerDaily | null = null
  return {
    async daily(before, signal) {
      await wait(delayMs, signal)
      return before ? {today: fakeToday, mine, past: older, next: null} : {today: fakeToday, mine, past, next: past.at(-1)!.day}
    },
    async saveDaily({day, rev, submit, helper, tickets, ...values}, signal) {
      await wait(delayMs, signal)
      if ((mine?.rev ?? 0) !== rev) throw dailyError(409, {reason: 'conflict'})
      const now = `${fakeToday}T02:20:00Z`
      mine = {
        ...values,
        day,
        rev: rev + 1,
        helper: people.some((p) => p.subject === helper) ? who(helper) : null,
        tickets: tickets.map((id) => ({...ticket, id})),
        submitted: mine?.submitted ?? (submit ? now : null),
        updated: now,
      }
      return mine
    },
    async teamDaily(day = fakeToday, signal) {
      await wait(delayMs, signal)
      const me = {who: who('demo'), expected: true, daily: mine?.submitted ? mine : null}
      const all = me.daily ? [...team.slice(0, -1), me, ...team.slice(-1)] : [...team, me]
      return {day, today: fakeToday, people: day === fakeToday ? all : all.map((e) => ({...e, daily: null})).filter((e) => e.expected)}
    },
  }
}
