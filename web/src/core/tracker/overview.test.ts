import {describe, expect, it} from 'vitest'
import {parseOverviewQuery, progressLink, severeSentence, share, weekName, type ProgressRow} from './overview.ts'

const row: ProgressRow = {who: {subject: 'amy', name: 'Amy'}, inactive: false, todo: 1, doing: 1, review: 1, returned: 1, dueSoon: 1, overdue: 1, longest: {id: 1, title: 't', days: 0}}

describe('團隊總覽', () => {
  it('每個數字都連到那個人手上的單，帶著分類或期限；沒有人的那一列也連得到', () => {
    for (const key of ['todo', 'doing', 'returned', 'review'] as const) expect(progressLink(row, key)).toEqual({holder: 'amy', category: key})
    expect(progressLink(row, 'dueSoon')).toEqual({holder: 'amy', scope: 'soon'})
    expect(progressLink(row, 'overdue')).toEqual({holder: 'amy', scope: 'late'})
    expect(progressLink({...row, who: null}, 'todo')).toEqual({holder: '-', category: 'todo'})
  })
  it('分頁只收認得的值', () => {
    expect(parseOverviewQuery({tab: 'quality'})).toEqual({tab: 'quality'})
    expect(parseOverviewQuery({tab: 'x', other: '1'})).toEqual({})
  })
  it('句子、長條與週', () => {
    expect(severeSentence({V: 0, S: 0, A: 3, B: 0, C: 0, none: 0})).toBe('V／S 級的 Bug 目前都結案了。')
    expect(severeSentence({V: 1, S: 2, A: 0, B: 0, C: 0, none: 0})).toBe('V／S 級還有 3 張 Bug 沒結案（V 1、S 2）。')
    expect([share(2, 8), share(0, 0), share(8, 8)]).toEqual([25, 0, 100])
    expect(weekName('2026-12-07')).toBe('12/7 起')
  })
})
