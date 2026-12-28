import {describe, expect, it} from 'vitest'
import {turnName} from './labels.ts'
import {parseHomeQuery, parseListQuery, parseNewQuery} from './listQuery.ts'
import {parseTicketId} from './ticketId.ts'

describe('清單的網址參數', () => {
  it('認得的留下，其他丟掉', () => {
    expect(parseListQuery({q: ' 閃退 ', kind: 'bug', category: 'review', rank: 'S', milestone: 'v1.2', foo: '1'})).toEqual({q: '閃退', kind: 'bug', category: 'review', rank: 'S', milestone: 'v1.2'})
    expect(parseListQuery({q: '  ', kind: 'epic', category: 'done', rank: 's', assignee: 'x'.repeat(201)})).toEqual({})
    expect(parseNewQuery({kind: 'task'})).toEqual({kind: 'task'})
    expect(parseNewQuery({kind: 'x'})).toEqual({})
    expect(parseHomeQuery({tab: 'review', kind: 'bug'})).toEqual({tab: 'review'})
    expect(parseHomeQuery({tab: 'done'})).toEqual({})
  })
})

describe('工單編號', () => {
  it.each([['1', 1], ['120', 120], ['0', null], ['01', null], ['-1', null], ['1.5', null], ['1e3', null], ['list', null], ['', null], ['99999999999999999999', null]])('%s', (raw, want) => {
    expect(parseTicketId(raw)).toBe(want)
  })
})

describe('輪到誰', () => {
  it('自己、某個人、整個角色', () => {
    const who = {subject: 'u', name: '小明'}
    expect(turnName({seat: 'assignee', who, mine: true})).toBe('你')
    expect(turnName({seat: 'assignee', who, mine: false})).toBe('小明')
    expect(turnName({seat: 'qa', who: null, mine: false})).toBe('全體 QA')
    expect(turnName({seat: 'manager', who: null, mine: false})).toBe('管理職')
  })
})
