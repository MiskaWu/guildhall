// 首頁、清單、開單、人員與通知的假資料（任務 4）。
import {wait} from '../wait.ts'
import {trackerError} from './errors.ts'
import {people, states, who} from './fakeData.ts'
import {tickets} from './fakeTicket.ts'
import type {TrackerApi, TrackerFlowKind, TrackerNotice, TrackerRow} from './types.ts'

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

const notices: TrackerNotice[] = [{id: 7, reason: 'turn', read: false, ticket: 101, title: reviewing.title, event: tickets[101]!.events.at(-1)!}]

export function createFakeLists(delayMs: number): Pick<TrackerApi, 'me' | 'flow' | 'people' | 'setPerson' | 'home' | 'tickets' | 'create' | 'notices' | 'readNotices'> {
  return {
    async me(signal) {
      await wait(delayMs, signal)
      return {person: people[0]!, manager: true, canManagePeople: true, unread: notices.length}
    },
    async flow(signal) {
      await wait(delayMs, signal)
      return flow
    },
    async people(signal) {
      await wait(delayMs, signal)
      return people
    },
    async setPerson({subject, role, displayName, active}, signal) {
      await wait(delayMs, signal)
      const p = people.find((x) => x.subject === subject)
      if (!p) throw trackerError(404)
      return {...p, role, active, name: displayName || p.account}
    },
    async home(signal) {
      await wait(delayMs, signal)
      return {mine: [mine], review: [reviewing], waiting: [waiting]}
    },
    async tickets(_query, _after, signal) {
      await wait(delayMs, signal)
      return {tickets: [waiting, reviewing, mine], next: null}
    },
    async create(_input, signal) {
      await wait(delayMs, signal)
      return tickets[101]!
    },
    async notices(signal) {
      await wait(delayMs, signal)
      return {notices, unread: notices.length}
    },
    readNotices: (_upTo, signal) => wait(delayMs, signal),
  }
}
