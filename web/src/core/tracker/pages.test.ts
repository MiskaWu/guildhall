import {describe, expect, it} from 'vitest'
import {changeQuery, firstTab, isLate, kindCounts, mergePages, noticeText, unreadBadge} from './lists.ts'
import {createBody, createSections, hasContent, keepForNext, missingFields, nextDraft, requestNamer, requiredFields} from './newTicket.ts'
import {editPerson, personChanged, personDifference, personValues} from './people.ts'

describe('清單', () => {
  it('期限：過期只算沒結束、早於今天的', () => {
    const now = new Date('2026-12-23T16:00:00Z') // 台北剛到 24 日
    const late = (due: string | null, category: 'todo' | 'closed', at = now) => isLate({due, state: {key: category, name: '', category}}, at)
    expect(late(null, 'todo')).toBe(false)
    expect(late('2026-12-24', 'todo')).toBe(false)
    expect(late('2026-12-23', 'todo')).toBe(true)
    expect(late('2026-12-23', 'todo', new Date('2026-12-23T15:59:00Z'))).toBe(false)
    expect(late('2026-12-23', 'closed')).toBe(false)
  })
  it('首頁先開哪個分頁：手上沒事、有單等我驗收時才開驗收', () => {
    expect(firstTab({mine: [1], review: [2], waiting: []})).toBe('mine')
    expect(firstTab({mine: [], review: [2], waiting: [3]})).toBe('review')
    expect(firstTab({mine: [], review: [], waiting: [3]})).toBe('mine')
  })
  it('各種類型有幾張', () => {
    expect(kindCounts([{kind: 'task'}, {kind: 'bug'}, {kind: 'task'}])).toEqual([{kind: 'task', count: 2}, {kind: 'bug', count: 1}])
    expect(kindCounts([])).toEqual([])
  })
  it('翻頁重複的單只留一次', () => {
    expect(mergePages([{tickets: [{id: 1}, {id: 2}]}, {tickets: [{id: 2}, {id: 3}]}]).map((t) => t.id)).toEqual([1, 2, 3])
  })
  it('改條件：空字串是拿掉，其他保留', () => {
    expect(changeQuery({kind: 'bug', state: 'fixing', q: '閃退'}, {kind: '', rank: 'S', q: '  '})).toEqual({state: 'fixing', rank: 'S'})
  })
  it('通知說得出誰做了什麼', () => {
    const event = {id: 1, at: '2026-12-22T03:00:00Z', actor: {subject: 'b', name: '示範工程師'}, kind: 'moved' as const, note: '', action: '送驗', from: '', to: '', changes: [], mentions: [], link: 0}
    expect(noticeText({reason: 'turn', event})).toBe('輪到你了：示範工程師 按了「送驗」')
    expect(noticeText({reason: 'watch', event: {...event, kind: 'edited', changes: [{field: 'due', before: '', after: 'x'}]}})).toBe('有進度：示範工程師 修改了期限')
    expect([unreadBadge(3), unreadBadge(100)]).toEqual(['3', '99+'])
  })
})

describe('開單草稿', () => {
  it('必填是標題加上後端說的', () => {
    expect(requiredFields(['rank', 'note'])).toEqual(['title', 'rank'])
    expect(missingFields({title: '  ', rank: 'A'}, ['rank', 'assignee'])).toEqual(['title', 'assignee'])
  })
  it('只送這個類型能填而且有填的', () => {
    expect(createBody({title: '單', steps: '一', acceptance: '二', body: '  '}, ['title', 'body', 'acceptance'])).toEqual({title: '單', acceptance: '二'})
    expect([hasContent({}), hasContent({title: ' '}), hasContent({rank: 'S'})]).toEqual([false, false, true])
  })
  it('先問最少的：只露標題和最重要的一格，必填的不能收起來', () => {
    const bug = ['title', 'body', 'steps', 'actual', 'rank', 'project', 'due', 'assignee', 'reviewer'] as const
    expect(createSections({createFields: [...bug], createNeeds: []})).toEqual({main: ['title', 'steps'], extra: ['body', 'actual'], seats: ['assignee', 'reviewer'], more: ['rank', 'project', 'due']})
    expect(createSections({createFields: [...bug], createNeeds: ['rank', 'assignee']})).toMatchObject({seats: ['rank', 'assignee', 'reviewer'], more: ['project', 'due']})
    const task = ['title', 'body', 'acceptance', 'priority'] as const
    expect(createSections({createFields: [...task], createNeeds: []})).toEqual({main: ['title', 'body'], extra: ['acceptance'], seats: [], more: ['priority']})
    expect(createSections({createFields: [...task], createNeeds: ['acceptance']})).toMatchObject({main: ['title', 'body', 'acceptance'], extra: []})
  })
  it('繼續新增：沿用專案、版本和人，其他清掉；等回應時又打的字留著', () => {
    const sent = {title: '閃退', steps: '一', rank: 'A', due: '2026-12-30', project: 'P', milestone: 'v1', assignee: 'ben', reviewer: 'amy'}
    const next = {project: 'P', milestone: 'v1', assignee: 'ben', reviewer: 'amy'}
    expect(keepForNext(sent)).toEqual(next)
    expect(nextDraft(sent, sent)).toEqual(next)
    expect(nextDraft({...sent, title: '下一張'}, sent)).toEqual({...next, title: '下一張'})
    // 沿用的不是「還沒送出的內容」，改過才是。
    expect([hasContent(next, next), hasContent({...next, project: 'Q'}, next), hasContent({...next, title: '下'}, next)]).toEqual([false, true, true])
  })
  it('內容沒變就是同一個請求；改過、或另一次開單就不是', () => {
    const name = requestNamer()
    const first = name({kind: 'bug', fields: {title: '閃退'}})
    expect(first).toMatch(/^[0-9a-f]{32}$/)
    expect(name({kind: 'bug', fields: {title: '閃退'}})).toBe(first)
    expect(name({kind: 'bug', fields: {title: '閃退了'}})).not.toBe(first)
    expect(requestNamer()({kind: 'bug', fields: {title: '閃退'}})).not.toBe(first)
  })
})

describe('人員草稿', () => {
  const p = {rev: 1, subject: 'a', name: 'amy', account: 'amy', role: 'qa' as const, active: true, lastSeen: '2026-12-23T03:00:00Z'}
  it('沒取名時顯示名稱是空的；改了才算改', () => {
    expect(personValues(p).displayName).toBe('')
    expect(personChanged(p, {})).toBe(false)
    expect(personChanged(p, {displayName: ' '})).toBe(false)
    expect(personChanged(p, {role: 'pm'})).toBe(true)
    expect(personChanged(p, {displayName: '小美'})).toBe(true)
  })
  it('只記動過的，改回原樣就等於沒改', () => {
    expect(editPerson(p, {}, {role: 'pm'})).toEqual({role: 'pm'})
    expect(editPerson(p, {role: 'pm', displayName: '小美'}, {role: 'qa'})).toEqual({displayName: '小美'})
    expect(editPerson(p, {active: false}, {active: true})).toEqual({})
  })
  it('別人剛改了什麼', () => {
    expect(personDifference(p, {...p, rev: 2})).toBe('')
    expect(personDifference(p, {...p, role: 'member', name: '小美', active: false})).toBe('角色從「QA」改成「成員」，名稱從「amy」改成「小美」，停用了這個人')
    expect(personDifference({...p, active: false}, p)).toBe('取消停用')
  })
})
