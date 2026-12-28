// 每一種「現在不能做」都說得出為什麼、那要怎麼做。
import {describe, expect, it} from 'vitest'
import type {components} from '../../api/tracker/schema.gen.ts'
import {barredReviewer, createNote, dailyWhy, fileProblem, fileWhy, lockedInEdit, peopleNotMine, type ReviewCase, reviewerHint, seatClash, whyNot} from './whyNot.ts'

type S = components['schemas']
type Ticket = S['Ticket']
const who = (subject: string): S['Who'] => ({subject, name: subject.toUpperCase()})
const state = (category: S['Category']): S['State'] => ({key: category, name: category, category})
const reopen: S['Action'] = {key: 'reopen', name: '重開', to: state('returned'), needs: ['note']}
const reviewing: Ticket = {
  ...{id: 1, rev: 1, kind: 'bug', title: '單', rank: '', priority: '', project: '', milestone: '', due: null, updated: '', created: '', closed: null, files: [], events: [], links: []},
  ...{body: '', steps: '', actual: '', expected: '', acceptance: '', foundVersion: '', fixedVersion: ''},
  state: state('review'),
  reporter: who('rep'),
  assignee: who('dev'),
  reviewer: who('qa'),
  sender: who('dev'),
  turn: {seat: 'reviewer', who: who('qa'), mine: false},
  actions: [],
  editable: ['title'],
}
const doing: Ticket = {...reviewing, state: state('doing'), sender: null, turn: {seat: 'assignee', who: who('dev'), mine: false}}
const closed: Ticket = {...reviewing, state: state('closed'), sender: null, turn: null, closed: '2026-12-23T03:00:00Z', editable: [], actions: [reopen]}
const said = (t: Partial<Ticket>, me = 'x', from = reviewing) => whyNot({...from, ...t}, me).join('')

describe('工單內頁', () => {
  it('有事可做、也能編輯：什麼都不用說', () => {
    expect(whyNot({...doing, actions: [reopen]}, 'dev')).toEqual([])
  })

  it('驗收中：說出為什麼不是我驗，驗收人不在時怎麼辦', () => {
    expect(said({}, 'dev')).toBe('你是負責人，不能驗收自己的單。驗收人不在的話，請找 PM、製作人或管理者換一位。')
    expect(said({sender: who('pm'), editable: ['reviewer']}, 'pm')).toBe('這次由你送驗，所以要由別人驗收。驗收人不在的話，可以按「編輯」換一位。')
    expect(said({}, 'rep')).toContain('這次由DEV送驗，只有驗收人能決定通過或退回。')
    expect(said({sender: null}, 'rep')).toContain('只有驗收人能決定通過或退回。')
  })

  it('驗收人空著或停用了：管理職自己選，其他人知道要找誰', () => {
    const vacant = {reviewer: null, turn: {seat: 'manager' as const, who: null, mine: true}}
    expect(said({...vacant, editable: ['reviewer']}, 'pm')).toContain('驗收人空著或已停用，請按「編輯」選一位。')
    expect(said(vacant, 'rep')).toContain('驗收人空著或已停用，請找 PM、製作人或管理者安排。')
  })

  it('其他狀態：說這一步是誰的', () => {
    const turn = (seat: S['Turn']['seat']) => said({turn: {seat, who: null, mine: false}}, 'x', doing)
    expect(turn('assignee')).toContain('這一步要由負責人處理。負責人不在的話，請找 PM、製作人或管理者換人。')
    expect(turn('qa')).toContain('這一步要由 QA 處理。')
    expect(turn('reporter')).toContain('這一步要等回報者。')
    expect(turn('manager')).toContain('這一步要由 PM、製作人或管理者處理。')
  })

  it('不能編輯：說為什麼、能做什麼、找誰改', () => {
    expect(said({editable: []})).toContain('你不是這張單的回報者或負責人，所以不能改內容，只能回覆。要改的話，請找他們，或 PM、製作人或管理者。')
  })

  it('結束了：不能改，要繼續的話按哪裡、或找誰', () => {
    expect(whyNot(closed, 'demo')).toEqual(['已經結束的單不能再改，只能回覆。要繼續處理，請按「重開」。'])
    expect(whyNot({...closed, actions: []}, 'x')).toEqual(['已經結束的單不能再改，只能回覆。要重開的話，請找 PM、製作人或管理者。'])
  })
})

describe('編輯與開單時沒有列出來的欄位', () => {
  it('驗收中', () => {
    expect(lockedInEdit({...reviewing, editable: ['title', 'rank', 'reviewer']})).toEqual(['驗收期間不能改負責人和修正版本。要改的話，先請驗收人退回。'])
    const task = lockedInEdit({...reviewing, kind: 'task', editable: ['title']}).join('')
    expect(task).toContain('不能改負責人和完成條件')
    expect(task).toContain('驗收期間只有 PM、製作人或管理者能換驗收人。')
    expect(task).not.toContain('等級')
  })
  it('還沒確認的 Bug，與 QA 不是當事人的單', () => {
    expect(lockedInEdit({...doing, editable: ['title']}).join('')).toBe('這個 Bug 確認有效之前，負責人和驗收人由 QA、PM、製作人或管理者來選。等級由 QA、PM、製作人或管理者決定。')
    expect(lockedInEdit({...doing, editable: ['title', 'rank']})).toEqual(['負責人和驗收人由回報者、負責人、PM、製作人或管理者來選。'])
    expect(lockedInEdit({...doing, editable: ['title', 'rank', 'assignee', 'reviewer']})).toEqual([])
  })
  it('開 Bug：一般成員少三欄，QA 多兩欄必填；其他類型不用說', () => {
    expect(createNote({kind: 'bug', createFields: ['title'], createNeeds: []})).toContain('不用填等級、負責人和驗收人')
    expect(createNote({kind: 'bug', createFields: ['title', 'assignee', 'rank'], createNeeds: ['assignee', 'rank']})).toContain('要先選好負責人和等級')
    expect(createNote({kind: 'bug', createFields: ['title', 'assignee', 'rank'], createNeeds: []})).toBeNull()
    expect(createNote({kind: 'task', createFields: ['title'], createNeeds: []})).toBeNull()
  })
})

describe('選驗收人', () => {
  const c: ReviewCase = {me: 'pm', assignee: 'dev', sender: 'pm', roles: ['qa', 'pm', 'admin']}
  it('不能選的人各有原因', () => {
    expect(barredReviewer('dev', c)).toBe('負責人，不能驗收自己的單')
    expect(barredReviewer('pm', c)).toBe('這次由你送驗，要由別人驗收')
    expect(barredReviewer('pm', {...c, me: 'admin'})).toBe('這次的送驗人，不能自己驗收')
    expect([barredReviewer('qa', c), barredReviewer('', {...c, assignee: '', sender: ''})]).toEqual([null, null])
  })
  it('誰能驗收；送驗的人想自己驗收時怎麼做', () => {
    expect(reviewerHint(c, {others: 2, meListed: true})).toBe('能驗收的角色是 QA、PM、管理者。這次由你送驗，驗收人要選別人。想自己驗收的話，請讓負責人自己按送驗。')
    expect(reviewerHint(c, {others: 2, meListed: false})).toBe('能驗收的角色是 QA、PM、管理者。')
    expect(reviewerHint({...c, me: 'dev', sender: 'dev'}, {others: 1, meListed: true})).toBe('能驗收的角色是 QA、PM、管理者。')
    expect(reviewerHint({...c, sender: '', roles: ['member', 'qa', 'pm', 'producer', 'admin']}, {others: 1, meListed: true})).toBeNull()
  })
  it('沒有人能選：說要請誰做什麼', () => {
    expect(reviewerHint(c, {others: 0, meListed: true})).toBe('現在沒有別人能驗收。能驗收的角色是 QA、PM、管理者，請管理者到「人員」頁設定一位。')
    expect(reviewerHint({...c, roles: ['member', 'qa', 'pm', 'producer', 'admin']}, {others: 0, meListed: true})).toBe('現在沒有別人能驗收。請管理者到「人員」頁啟用一位。')
  })
  it('負責人和驗收人選成同一個：寫在看得到的那一欄', () => {
    expect(seatClash({assignee: 'a', reviewer: 'a'}, true)?.field).toBe('reviewer')
    expect(seatClash({assignee: 'a', reviewer: 'a'}, false)).toMatchObject({field: 'assignee', why: expect.stringContaining('不能同時負責')})
    expect([seatClash({assignee: '', reviewer: ''}, true), seatClash({assignee: 'a', reviewer: 'b'}, true)]).toEqual([null, null])
  })
})

describe('附件與人員', () => {
  it('不收的檔案：說原因，也說能怎麼辦', () => {
    const file = (name: string, type: string, size = 1) => fileProblem({name, type, size})
    expect(file('a.png', 'image/png', 8 * 1024 * 1024)).toBeNull()
    expect(file('a.png', 'image/png', 8 * 1024 * 1024 + 1)).toBe(fileWhy.tooLarge)
    expect(file('a.txt', 'text/plain')).toBe(fileWhy.type)
    expect([file('IMG_1.MOV', ''), file('a', 'video/quicktime', 9e9)]).toEqual([fileWhy.mov, fileWhy.mov])
    expect([file('IMG_1.HEIC', ''), file('a', 'image/heif')]).toEqual([fileWhy.heic, fileWhy.heic])
    expect(file('沒有類型', '')).toBeNull()
  })
  it('不是管理者：指出可以找誰', () => {
    const p = (name: string, role: S['Role'], active = true): S['Person'] => ({rev: 1, subject: name, name, account: name, role, active, lastSeen: ''})
    expect(peopleNotMine([p('小甲', 'admin'), p('小乙', 'pm'), p('小丙', 'admin', false), p('小丁', 'admin')])).toContain('請找：小甲、小丁。')
    expect(peopleNotMine([])).toContain('請找網站的管理者。')
  })
})

describe('日報', () => {
  it('每一句都說了接下來怎麼辦，或字還在不在', () => {
    expect(dailyWhy.noWayBack).toContain('更新日報')
    expect(dailyWhy.notToday).toContain('字還在')
    expect(dailyWhy.unsure).toContain('再按一次')
    expect(dailyWhy.future).toContain('請選今天或更早')
    expect(dailyWhy.nobodyToAsk).toContain('登入過一次')
  })
})
