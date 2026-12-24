// 單張工單的假資料（任務 5）。
import {wait} from '../wait.ts'
import {trackerError} from './errors.ts'
import {states, who} from './fakeData.ts'
import type {TrackerApi, TrackerTicket} from './types.ts'

const bug: TrackerTicket = {
  id: 101,
  rev: 3,
  kind: 'bug',
  state: states.verify,
  turn: {seat: 'reviewer', who: who('demo'), mine: true},
  title: '示範工單：按下返回鍵後畫面全黑',
  body: '只有第一次進入關卡時會發生。',
  steps: '1. 進入第一關\n2. 按返回鍵',
  actual: '畫面全黑，要重開遊戲',
  expected: '回到主選單',
  acceptance: '',
  rank: 'A',
  priority: 'high',
  project: '示範專案',
  milestone: 'v1.2',
  foundVersion: 'v1.1.0',
  fixedVersion: 'v1.1.1',
  due: '2026-12-31',
  reporter: who('amy'),
  assignee: who('ben'),
  reviewer: who('demo'),
  created: '2026-12-20T02:00:00Z',
  updated: '2026-12-22T03:00:00Z',
  closed: null,
  editable: ['title', 'body', 'steps', 'actual', 'expected', 'rank', 'priority', 'project', 'milestone', 'foundVersion', 'due', 'reviewer'],
  actions: [
    {key: 'pass', name: '通過', to: states.bugDone, needs: []},
    {key: 'fail', name: '退回', to: states.failed, needs: ['note']},
  ],
  files: [],
  events: [
    {id: 1, at: '2026-12-20T02:00:00Z', actor: who('amy'), kind: 'created', note: '', action: '', from: '', to: '待 QA 認證', changes: []},
    {id: 2, at: '2026-12-22T03:00:00Z', actor: who('ben'), kind: 'moved', note: '改成先存檔再離開。', action: '送驗', from: '修正中', to: '待複驗', changes: [{field: 'fixedVersion', before: '', after: 'v1.1.1'}]},
  ],
}

/** 有內容的假工單；清單上的列也從這裡取。 */
export const tickets: Record<number, TrackerTicket> = {101: bug}

export function createFakeTicket(delayMs: number): Pick<TrackerApi, 'ticket' | 'edit' | 'act' | 'comment' | 'addFile' | 'removeFile' | 'fileUrl'> {
  const find = async (id: number, signal?: AbortSignal) => {
    await wait(delayMs, signal)
    const t = tickets[id]
    if (!t) throw trackerError(404)
    return t
  }
  return {
    ticket: find,
    edit: (id, _input, signal) => find(id, signal),
    act: (id, _action, _input, signal) => find(id, signal),
    async comment(id, text, signal) {
      await find(id, signal)
      return {id: 99, at: '2026-12-23T02:00:00Z', actor: who('demo'), kind: 'commented', note: text, action: '', from: '', to: '', changes: []}
    },
    async addFile(id, file, signal) {
      await find(id, signal)
      return {id: 'f'.repeat(22), name: file.name, type: 'image/png', size: file.size, addedBy: who('demo'), added: '2026-12-23T02:00:00Z', removable: true}
    },
    removeFile: (_file, signal) => wait(delayMs, signal),
    fileUrl: () => 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==',
  }
}
