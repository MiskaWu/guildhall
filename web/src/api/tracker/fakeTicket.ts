// 單張工單的假資料（任務 5）。每個動作的結果都是事先寫好的（outcomes），不實作流程與權限規則；
// 只有三件事照真的伺服器做，畫面才測得到：版本過期回 409、送來的欄位會留下來、附件太大或類型不收會被拒絕。
//
// 101 待我驗收；111 缺必填的送驗；112 第一次送出前剛好被別人改過；113 我什麼都不能做；114 已結案，有圖片與影片；
// 115 被退回兩次、過期、輪到我
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {wait} from '../wait.ts'
import {fileError, linkError, trackerError} from './errors.ts'
import {people, states, who} from './fakeData.ts'
import type {TrackerAction, TrackerApi, TrackerCommentInput, TrackerEvent, TrackerField, TrackerFields, TrackerFile, TrackerLink, TrackerState, TrackerTicket, TrackerWho} from './types.ts'

const review: TrackerState = {key: 'review', name: '待驗收', category: 'review'}
const dropped: TrackerState = {key: 'dropped', name: '不做了', category: 'closed'}

const action = (key: string, name: string, to: TrackerState, ...needs: TrackerAction['needs']): TrackerAction => ({key, name, to, needs})
const fail = action('fail', '退回', states.failed, 'note')
const reopen = action('reopen', '重開', states.failed, 'note')

/** 沒有標註也沒有關聯的歷程。 */
const plain = {mentions: [], link: 0}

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
  sender: who('ben'),
  editable: ['title', 'body', 'steps', 'actual', 'expected', 'rank', 'priority', 'project', 'milestone', 'foundVersion', 'due', 'reviewer'],
  actions: [action('pass', '通過', states.bugDone), fail],
  files: [],
  links: [],
  events: [
    {id: 1, at: '2026-12-20T02:00:00Z', actor: who('amy'), kind: 'created', note: '', action: '', from: '', to: '待 QA 認證', changes: [], ...plain},
    {id: 2, at: '2026-12-22T03:00:00Z', actor: who('ben'), kind: 'moved', note: '改成先存檔再離開。', action: '送驗', from: '修正中', to: '待複驗', changes: [{field: 'fixedVersion', before: '', after: 'v1.1.1'}], ...plain},
  ],
}

const fixing: TrackerTicket = {
  ...bug,
  id: 111,
  rev: 5,
  state: states.fixing,
  turn: {seat: 'assignee', who: who('demo'), mine: true},
  title: '示範工單：商店的價格沒有對齊',
  body: '寬螢幕才看得出來，參考 https://example.invalid/spec 的第三張圖。',
  steps: '1. 用寬螢幕開商店',
  actual: '價格往右偏',
  expected: '價格和圖示對齊',
  rank: 'B',
  priority: '',
  fixedVersion: '',
  due: null,
  assignee: who('demo'),
  reviewer: null,
  sender: null,
  editable: ['title', 'body', 'steps', 'actual', 'expected', 'rank', 'priority', 'project', 'milestone', 'foundVersion', 'fixedVersion', 'due', 'assignee', 'reviewer'],
  actions: [action('submit', '送驗', states.verify, 'reviewer', 'fixedVersion', 'note')],
  events: [bug.events[0]!],
}

const task: TrackerTicket = {
  ...fixing,
  id: 112,
  rev: 2,
  kind: 'task',
  state: states.doing,
  title: '示範工單：整理教學關卡的文字',
  body: '先列出要改的句子。',
  steps: '',
  actual: '',
  expected: '',
  acceptance: '每一句都看過',
  rank: '',
  priority: 'normal',
  foundVersion: '',
  reviewer: who('amy'),
  editable: ['title', 'body', 'acceptance', 'priority', 'project', 'milestone', 'due', 'assignee', 'reviewer'],
  actions: [action('submit', '送驗', review, 'note'), action('drop', '不做了', dropped, 'note')],
  events: [{...bug.events[0]!, to: '待處理'}],
}

const watching: TrackerTicket = {...bug, id: 113, title: '示範工單：我只能看的單', turn: {seat: 'reviewer', who: who('amy'), mine: false}, reviewer: who('amy'), editable: [], actions: []}

const picture = (label: string) => `data:image/svg+xml,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360"><rect width="640" height="360" fill="#8a94a6"/><text x="320" y="190" font-size="32" text-anchor="middle" fill="#fff">${label}</text></svg>`)}`
const fileId = (n: number) => String(n).padStart(22, 'f')
const attached = (n: number, name: string, type: TrackerFile['type'], at: string): TrackerFile => ({id: fileId(n), name, type, size: 48_000, addedBy: who('ben'), added: at, removable: false})

const closed: TrackerTicket = {
  ...bug,
  id: 114,
  rev: 6,
  title: '示範工單：已經結案的單',
  state: states.bugDone,
  turn: null,
  closed: '2026-12-23T03:00:00Z',
  updated: '2026-12-23T03:00:00Z',
  sender: null,
  editable: [],
  actions: [reopen],
  files: [attached(1, '修好的畫面.png', 'image/png', '2026-12-22T04:00:00Z'), attached(2, '操作過程.mp4', 'video/mp4', '2026-12-22T05:00:00Z')],
  events: [
    ...bug.events,
    {id: 3, at: '2026-12-22T04:00:00Z', actor: who('ben'), kind: 'file_added', note: '修好的畫面.png', action: '', from: '', to: '', changes: [], ...plain},
    {id: 4, at: '2026-12-22T05:00:00Z', actor: who('ben'), kind: 'file_added', note: '操作過程.mp4', action: '', from: '', to: '', changes: [], ...plain},
    {id: 5, at: '2026-12-23T03:00:00Z', actor: who('demo'), kind: 'moved', note: '', action: '通過', from: '待複驗', to: '已結案', changes: [], ...plain},
  ],
}

const returned: TrackerTicket = {
  ...fixing,
  id: 115,
  rev: 9,
  state: states.failed,
  title: '示範工單：多人連線打到第三關時，後加入的人看到的血條沒有跟著減少，重新進場之後又恢復正常',
  body: '兩個人以上連線才會發生。',
  steps: '1. 兩人進入同一房間\n2. 其中一人受到攻擊',
  actual: '另一人看到的血量沒有減少。',
  expected: '雙方血量一致。',
  rank: 'V',
  priority: 'high',
  fixedVersion: 'v1.1.3',
  due: '2026-12-25',
  updated: '2026-12-24T03:00:00Z',
  reviewer: who('amy'),
  actions: [action('start', '開始修正', states.fixing), action('submit', '送驗', states.verify, 'note')],
  events: [
    {id: 1, at: '2026-12-20T02:00:00Z', actor: who('amy'), kind: 'created', note: '', action: '', from: '', to: '待 QA 認證', changes: [], ...plain},
    {id: 2, at: '2026-12-21T03:00:00Z', actor: who('demo'), kind: 'moved', note: '改成每次受擊都重送血量。', action: '送驗', from: '修正中', to: '待複驗', changes: [{field: 'fixedVersion', before: '', after: 'v1.1.2'}], ...plain},
    {id: 3, at: '2026-12-22T03:00:00Z', actor: who('amy'), kind: 'moved', note: '第三個人加入後還是會。', action: '退回', from: '待複驗', to: '複驗未過', changes: [], ...plain},
    {id: 4, at: '2026-12-23T03:00:00Z', actor: who('demo'), kind: 'moved', note: '加入時先補送一次。', action: '送驗', from: '複驗未過', to: '待複驗', changes: [{field: 'fixedVersion', before: 'v1.1.2', after: 'v1.1.3'}], ...plain},
    {id: 5, at: '2026-12-24T03:00:00Z', actor: who('amy'), kind: 'moved', note: '第二次進場仍會發生：\n1. 離開房間\n2. 再加入同一個房間\n預期第二次進場也看到正確的血量。', action: '退回', from: '待複驗', to: '複驗未過', changes: [], ...plain},
  ],
}

/** 有內容的假工單；清單上的列也從這裡取。 */
export const tickets: Record<number, TrackerTicket> = {101: bug, 111: fixing, 112: task, 113: watching, 114: closed, 115: returned}

/** 做了某個動作之後，畫面會看到什麼；鍵是到達的狀態。沒寫的就是輪到別人、我不能做事。 */
const outcomes: Record<string, Partial<TrackerTicket>> = {
  [states.bugDone.key]: {turn: null, editable: [], actions: [reopen], closed: '2026-12-24T02:00:00Z', sender: null},
  [states.failed.key]: {turn: {seat: 'assignee', who: who('ben'), mine: false}, actions: [action('start', '開始修正', states.fixing)], closed: null, sender: null},
  [dropped.key]: {turn: null, editable: [], actions: [], closed: '2026-12-24T02:00:00Z', sender: null},
}

export function createFakeTicket(delayMs: number): Pick<TrackerApi, 'ticket' | 'edit' | 'act' | 'comment' | 'link' | 'unlink' | 'addFile' | 'removeFile' | 'fileUrl'> {
  // 改過的單只留在這一份假資料裡，不動上面共用的內容，測試之間才不會互相影響。
  const changed = new Map<number, TrackerTicket>()
  const urls = new Map<string, string>()
  let n = 100
  let raced = false

  const find = async (id: number, signal?: AbortSignal) => {
    await wait(delayMs, signal)
    const t = changed.get(id) ?? tickets[id]
    if (!t) throw trackerError(404)
    return t
  }
  const event = (over: Partial<TrackerEvent>): TrackerEvent => ({id: ++n, at: new Date().toISOString(), actor: who('demo'), kind: 'commented', note: '', action: '', from: '', to: '', changes: [], ...plain, ...over})
  const store = (t: TrackerTicket, e: TrackerEvent) => {
    const next = {...t, updated: e.at, events: [...t.events, e]}
    changed.set(t.id, next)
    return next
  }

  /** 要改狀態或欄位的請求：112 的第一次一定剛好晚了別人一步。 */
  const current = async (id: number, rev: number, signal?: AbortSignal) => {
    const t = await find(id, signal)
    if (id === 112 && !raced) {
      raced = true
      const theirs = {body: '先列出要改的句子，這週只做前兩關。', priority: 'high'} as const
      store({...t, ...theirs, rev: t.rev + 1}, event({actor: who('ben'), kind: 'edited', note: '範圍縮小。', changes: changesOf(t, theirs)}))
      throw trackerError(409, {reason: 'conflict'})
    }
    if (rev !== t.rev) throw trackerError(409, {reason: 'conflict'})
    return t
  }

  return {
    ticket: find,
    async edit(id, {rev, fields, note}, signal) {
      const t = await current(id, rev, signal)
      return store({...t, ...applied(fields), rev: rev + 1}, event({kind: 'edited', note, changes: changesOf(t, fields)}))
    },
    async act(id, key, {rev, fields = {}, note = '', mentions}, signal) {
      const t = await current(id, rev, signal)
      const a = t.actions.find((x) => x.key === key)
      if (!a) throw trackerError(409, {reason: 'unavailable_action'})
      const after = {...t, ...applied(fields), rev: rev + 1, state: a.to}
      const outcome = outcomes[a.to.key] ?? {turn: {seat: 'reviewer', who: after.reviewer, mine: false}, actions: [], sender: who('demo')}
      return store({...after, ...outcome}, event({kind: 'moved', note, mentions: tagged(mentions), action: a.name, from: t.state.name, to: a.to.name, changes: changesOf(t, fields)}))
    },
    async comment(id, {text, mentions}, signal) {
      const e = event({note: text, mentions: tagged(mentions)})
      store(await find(id, signal), e)
      return e
    },
    // 兩張單都看得到對方；歷程也各記一筆。
    async link(id, other, signal) {
      const [t, o] = [await find(id, signal), await find(other)]
      if (id === other) throw linkError(422, {reason: 'invalid'})
      if (t.links.some((l) => l.id === other)) return t
      if (t.links.length >= trackerContract.linksMax || o.links.length >= trackerContract.linksMax) throw linkError(409)
      store({...o, links: byId([...o.links, linkTo(t)])}, event({kind: 'linked', note: t.title, link: id}))
      return store({...t, links: byId([...t.links, linkTo(o)])}, event({kind: 'linked', note: o.title, link: other}))
    },
    async unlink(id, other, signal) {
      const [t, o] = [await find(id, signal), await find(other)]
      if (!t.links.some((l) => l.id === other)) return t
      store({...o, links: o.links.filter((l) => l.id !== id)}, event({kind: 'unlinked', note: t.title, link: id}))
      return store({...t, links: t.links.filter((l) => l.id !== other)}, event({kind: 'unlinked', note: o.title, link: other}))
    },
    async addFile(id, file, signal) {
      const t = await find(id, signal)
      if (file.size > trackerContract.fileMaxBytes) throw fileError(413)
      const type = trackerContract.fileTypes.find((x) => x === file.type)
      if (!type) throw fileError(415)
      const added = event({kind: 'file_added', note: file.name})
      const f: TrackerFile = {id: fileId(added.id), name: file.name, type, size: file.size, addedBy: who('demo'), added: added.at, removable: true}
      urls.set(f.id, await dataUrl(file))
      store({...t, files: [...t.files, f]}, added)
      return f
    },
    async removeFile(file, signal) {
      await wait(delayMs, signal)
      const t = [...changed.values()].find((x) => x.files.some((f) => f.id === file))
      if (!t) throw trackerError(404)
      store({...t, files: t.files.filter((f) => f.id !== file)}, event({kind: 'file_removed', note: t.files.find((f) => f.id === file)!.name}))
    },
    fileUrl: (file) => urls.get(file) ?? picture('示範截圖'),
  }
}

const linkTo = ({id, kind, title, state}: TrackerTicket): TrackerLink => ({id, kind, title, state})
const byId = (links: TrackerLink[]) => links.toSorted((a, b) => a.id - b.id)
const tagged = (mentions: TrackerCommentInput['mentions'] = []): TrackerEvent['mentions'] => mentions.map((m) => ({...m, person: who(m.person)}))

const person = (subject: string | null | undefined): TrackerWho | null => (people.some((p) => p.subject === subject) ? who(subject!) : null)

function applied({assignee, reviewer, ...rest}: TrackerFields): Partial<TrackerTicket> {
  return {...rest, ...(assignee === undefined ? {} : {assignee: person(assignee)}), ...(reviewer === undefined ? {} : {reviewer: person(reviewer)})}
}

function changesOf(t: TrackerTicket, fields: TrackerFields): TrackerEvent['changes'] {
  const shown = (v: string | TrackerWho | null | undefined) => (typeof v === 'object' ? (v?.name ?? '') : (v ?? ''))
  const after = applied(fields)
  return (Object.keys(fields) as TrackerField[]).map((field) => ({field, before: shown(t[field]), after: shown(after[field])}))
}

const dataUrl = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => reject(reader.error ?? new Error('讀不到檔案'))
    reader.readAsDataURL(file)
  })
