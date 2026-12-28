import {describe, expect, it} from 'vitest'
import type {components} from '../../api/tracker/schema.gen.ts'
import {parseListQuery} from './listQuery.ts'
import {activeCard, cards, directionOf, groupNotices, groupSize, nextSort, sortColumns, sortHint, sortOptions, toggleCard} from './listTools.ts'
import {unreadCount} from './lists.ts'
import {handoffTitle} from './rowText.ts'
import {trackerContract} from './contract.gen.ts'

type Notice = components['schemas']['Notice']

describe('四個數字', () => {
  it('點了套用、再點一次取消；換一個就換掉，其他條件留著', () => {
    const start = {kind: 'bug', state: 'fixing', category: 'doing', sort: 'due'} as const
    const late = toggleCard(start, 'late')
    expect(late).toEqual({kind: 'bug', scope: 'late', sort: 'due'})
    expect(activeCard(late)).toBe('late')
    const review = toggleCard(late, 'review')
    expect(review).toEqual({kind: 'bug', category: 'review', sort: 'due'})
    expect(activeCard(review)).toBe('review')
    expect(toggleCard(review, 'review')).toEqual({kind: 'bug', sort: 'due'})
    expect(toggleCard(late, 'late')).toEqual({kind: 'bug', sort: 'due'})
  })
  it('每一個按下去都看得出來是它；沒按的時候沒有', () => {
    for (const {key} of cards) expect(activeCard(toggleCard({}, key))).toBe(key)
    expect([activeCard({}), activeCard({category: 'doing'}), activeCard({category: 'review', scope: 'late'})]).toEqual([undefined, undefined, 'late'])
  })
})

describe('排序', () => {
  it('同一欄：順著、倒過來、回到預設；換一欄從順著開始', () => {
    expect([nextSort(undefined, 'due'), nextSort('due', 'due'), nextSort('-due', 'due'), nextSort('-due', 'kind')]).toEqual(['due', '-due', '', 'kind'])
    expect([directionOf('-due', 'due'), directionOf('due', 'due'), directionOf('due', 'kind')]).toEqual(['down', 'up', undefined])
  })
  it('欄位標題說得出現在怎麼排、再按會怎樣', () => {
    const due = sortColumns.find((c) => c.key === 'due')!
    expect([undefined, 'due', '-due'].map((s) => sortHint(due, s as 'due'))).toEqual(['期限，按一下排序：近到遠', '期限，目前近到遠，再按一下改成遠到近', '期限，目前遠到近，再按一下回到預設'])
  })
  it('選單和契約的排序一個不差', () => {
    expect(sortOptions.map((o) => o.value)).toEqual(trackerContract.sorts)
    expect(new Set(sortOptions.map((o) => o.label)).size).toBe(sortOptions.length)
  })
})

it('網址上的範圍與排序：不認得的當成沒給', () => {
  expect(parseListQuery({scope: 'late', sort: '-priority', kind: 'bug'})).toEqual({kind: 'bug', scope: 'late', sort: '-priority'})
  expect(parseListQuery({scope: 'closed', sort: '--due'})).toEqual({})
})

describe('通知合併', () => {
  const notice = (id: number, ticket: number, event: number, read = false): Notice => ({
    id, ticket, read, reason: 'turn', title: `單 ${ticket}`, daily: null,
    event: {id: event, at: '2026-12-22T03:00:00Z', actor: {subject: 'b', name: '示範工程師'}, kind: 'commented', note: '', action: '', from: '', to: '', changes: [], mentions: [], link: 0},
  })
  it('同一張單一則，照最新的排，標已讀到最新的事件為止', () => {
    const groups = groupNotices([notice(9, 1, 90), notice(8, 2, 80), notice(7, 1, 70, true), notice(6, 3, 60, true)])
    expect(groups.map((g) => [g.latest.id, g.count, g.unread, g.upTo])).toEqual([[9, 2, 1, 90], [8, 1, 1, 80], [6, 1, 0, 60]])
    expect(groups.map(groupSize)).toEqual(['共 2 則，1 則未讀', '', ''])
    expect(groupNotices([])).toEqual([])
  })
  it('提到我的那則被更新的蓋住時，合併的那一列要說', () => {
    const said = (id: number, read = false): Notice => ({...notice(id, 1, id * 10, read), reason: 'mention'})
    const sizes = (...all: Notice[]) => groupNotices(all).map(groupSize)
    expect(sizes(notice(9, 1, 90), said(8), notice(7, 1, 70))).toEqual(['共 3 則，有人提到你'])
    expect(sizes(said(8), notice(7, 1, 70), notice(9, 1, 90))).toEqual(['共 3 則，有人提到你'])
    expect(sizes(said(9), said(8))).toEqual(['共 2 則']) // 列上寫的就是這件事
    expect(sizes(notice(9, 1, 90), said(8, true))).toEqual(['共 2 則，1 則未讀']) // 看過了
  })
  it('日報的通知各自一則，不和別份日報或工單併在一起', () => {
    const daily = (id: number): Notice => ({id, reason: 'help', read: false, ticket: null, title: '', event: null, daily: {author: {subject: 'c', name: '示範企劃'}, day: '2026-12-22', at: '2026-12-22T03:00:00Z'}})
    expect(groupNotices([daily(9), notice(8, 2, 80), daily(7)]).map((g) => [g.latest.id, g.count, g.upTo])).toEqual([[9, 1, 0], [8, 1, 80], [7, 1, 0]])
  })
  it('全部未讀或全部讀過就只說共幾則', () => {
    expect([groupSize({count: 3, unread: 3, mentioned: false}), groupSize({count: 3, unread: 0, mentioned: false})]).toEqual(['共 3 則', '共 3 則'])
  })
})

it('首頁：分頁的未讀數算的是單；說明分得出是交付還是退回', () => {
  expect(unreadCount([{unread: true}, {unread: false}, {unread: true}])).toBe(2)
  const state = (category: 'review' | 'returned') => ({key: category, name: '', category})
  expect([handoffTitle({handoff: '做好了', state: state('review')}), handoffTitle({handoff: '還會', state: state('returned')}), handoffTitle({handoff: '', state: state('review')})]).toEqual(['交付', '退回', ''])
})
