// 首頁、清單、開單、人員與通知的假資料（任務 4）。
import {wait} from '../wait.ts'
import {trackerError} from './errors.ts'
import {people, states, who} from './fakeData.ts'
import {tickets} from './fakeTicket.ts'
import type {TrackerApi, TrackerFlowKind, TrackerNotice, TrackerRow, TrackerTicket} from './types.ts'

const reviewing: TrackerRow = tickets[101]!
const mine: TrackerRow = {
  id: 102,
  kind: 'task',
  state: states.doing,
  turn: {seat: 'assignee', who: who('demo'), mine: true},
  title: '示範工單：整理測試清單',
  rank: '',
  priority: 'normal',
  project: '示範專案',
  milestone: 'v1.2',
  due: null,
  reporter: who('demo'),
  assignee: who('demo'),
  reviewer: who('amy'),
  updated: '2026-12-21T06:00:00Z',
}
const waiting: TrackerRow = {
  id: 103,
  kind: 'bug',
  state: states.triage,
  turn: {seat: 'qa', who: null, mine: false},
  title: '示範工單：設定頁的文字被切掉',
  rank: '',
  priority: '',
  project: '示範專案',
  milestone: '',
  due: null,
  reporter: who('demo'),
  assignee: null,
  reviewer: null,
  updated: '2026-12-23T01:00:00Z',
}

const flow: TrackerFlowKind[] = [
  {
    kind: 'bug',
    name: 'Bug',
    states: [states.triage, states.fixing, states.verify, states.failed, states.bugDone],
    reviewerRoles: ['qa', 'pm', 'admin'],
    createFields: ['title', 'body', 'steps', 'actual', 'expected', 'rank', 'priority', 'project', 'milestone', 'foundVersion', 'due', 'assignee', 'reviewer'],
    createNeeds: [],
  },
  {
    kind: 'improvement',
    name: '改善需求',
    states: [states.todo, states.doing],
    reviewerRoles: ['member', 'qa', 'pm', 'producer', 'admin'],
    createFields: ['title', 'body', 'acceptance', 'priority', 'project', 'milestone', 'due', 'assignee', 'reviewer'],
    createNeeds: [],
  },
  {
    kind: 'task',
    name: '工作任務',
    states: [states.todo, states.doing],
    reviewerRoles: ['member', 'qa', 'pm', 'producer', 'admin'],
    createFields: ['title', 'body', 'acceptance', 'priority', 'project', 'milestone', 'due', 'assignee', 'reviewer'],
    createNeeds: [],
  },
]

const older: TrackerRow = {...mine, id: 99, state: states.todo, title: '示範工單：更新安裝說明', priority: 'low', due: '2026-12-01', updated: '2026-12-01T06:00:00Z'}

/** 清單的固定回應，以查詢條件（加上翻頁游標）當鍵；沒列到的條件就是沒有結果。 */
const listed: Record<string, {tickets: TrackerRow[]; next: string | null}> = {
  '': {tickets: [waiting, reviewing, mine], next: 'more'},
  'after=more': {tickets: [older], next: null},
  'kind=bug': {tickets: [waiting, reviewing], next: null},
  'q=設定': {tickets: [waiting], next: null},
  'kind=bug&q=設定': {tickets: [waiting], next: null},
}
const listKey = (query: object, after?: string) =>
  Object.entries({...query, after})
    .filter(([, v]) => v !== undefined)
    .map(([k, v]) => `${k}=${v}`)
    .sort()
    .join('&')

const comment: TrackerNotice['event'] = {id: 3, at: '2026-12-23T01:30:00Z', actor: who('amy'), kind: 'commented', note: '這邊有新的重現方式。', action: '', from: '', to: '', changes: []}
const initialNotices: TrackerNotice[] = [
  {id: 8, reason: 'comment', read: false, ticket: 102, title: mine.title, event: comment},
  {id: 7, reason: 'turn', read: false, ticket: 101, title: reviewing.title, event: tickets[101]!.events.at(-1)!},
]

export function createFakeLists(delayMs: number): Pick<TrackerApi, 'me' | 'flow' | 'people' | 'setPerson' | 'home' | 'tickets' | 'create' | 'notices' | 'readNotices'> {
  // 只有「已讀」和「人員改了什麼」會記住，讓畫面接得起來。
  let notices = initialNotices
  let everyone = people
  const unread = () => notices.filter((n) => !n.read).length
  return {
    async me(signal) {
      await wait(delayMs, signal)
      return {person: everyone[0]!, manager: true, canManagePeople: true, unread: unread()}
    },
    async flow(signal) {
      await wait(delayMs, signal)
      return flow
    },
    async people(signal) {
      await wait(delayMs, signal)
      return everyone
    },
    async setPerson({rev, subject, role, displayName, active}, signal) {
      await wait(delayMs, signal)
      const p = everyone.find((x) => x.subject === subject)
      if (!p) throw trackerError(404)
      if (p.rev !== rev) throw trackerError(409, {reason: 'conflict'})
      const saved = {...p, rev: rev + 1, role, active, name: displayName || p.account}
      everyone = everyone.map((x) => (x.subject === subject ? saved : x))
      return saved
    },
    async home(signal) {
      await wait(delayMs, signal)
      return {mine: [mine], review: [reviewing], waiting: [waiting]}
    },
    async tickets(query, after, signal) {
      await wait(delayMs, signal)
      return listed[listKey(query, after)] ?? {tickets: [], next: null}
    },
    // 開出來的單放進單張工單的假資料，開完才打得開。
    async create({kind, fields}, signal) {
      await wait(delayMs, signal)
      const id = Math.max(...Object.keys(tickets).map(Number), 103) + 1
      const me = who('demo')
      const now = '2026-12-24T02:00:00Z'
      const state = kind === 'bug' ? states.triage : states.todo
      const text = (v: string | null | undefined) => v ?? ''
      const picked = (s: string | null | undefined) => (s ? who(s) : null)
      const made: TrackerTicket = {
        id,
        rev: 1,
        kind,
        state,
        turn: {seat: kind === 'bug' ? 'qa' : 'manager', who: null, mine: false},
        title: text(fields.title),
        body: text(fields.body),
        steps: text(fields.steps),
        actual: text(fields.actual),
        expected: text(fields.expected),
        acceptance: text(fields.acceptance),
        rank: text(fields.rank),
        priority: text(fields.priority),
        project: text(fields.project),
        milestone: text(fields.milestone),
        foundVersion: text(fields.foundVersion),
        fixedVersion: '',
        due: fields.due || null,
        reporter: me,
        assignee: picked(fields.assignee),
        reviewer: picked(fields.reviewer),
        created: now,
        updated: now,
        closed: null,
        sender: null,
        editable: [],
        actions: [],
        files: [],
        events: [{id: 100 + id, at: now, actor: me, kind: 'created', note: '', action: '', from: '', to: state.name, changes: []}],
      }
      tickets[id] = made
      return made
    },
    async notices(signal) {
      await wait(delayMs, signal)
      return {notices, unread: unread()}
    },
    async readNotices({from = 0, upTo}, signal) {
      await wait(delayMs, signal)
      notices = notices.map((n) => (from <= n.id && n.id <= upTo ? {...n, read: true} : n))
    },
  }
}
