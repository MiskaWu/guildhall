import {describe, expect, it} from 'vitest'
import {
  appendText,
  dailyErrors,
  dailyLine,
  dailyValues,
  dayText,
  draftOf,
  emptyDaily,
  isDay,
  lastPlan,
  mergeDaily,
  parseStandupQuery,
  parseTeamQuery,
  refusedDaily,
  sameDaily,
  shiftDay,
  standupPeople,
  standupStep,
  teamParts,
  type Daily,
  type DailyDraft,
  type Health,
} from './daily.ts'

const daily = (over: Partial<Daily> = {}): Daily => ({day: '2026-12-24', rev: 1, attendance: 'present', health: 'normal', yesterday: '做完', plan: '要做', blockers: '', helper: null, tickets: [], submitted: 't', updated: 't', ...over})
const draft = (over: Partial<DailyDraft> = {}): DailyDraft => ({...emptyDaily, yesterday: '做完', plan: '要做', ...over})
const linked = (id: number) => ({id, kind: 'bug' as const, title: '', state: {key: 'x', name: '', category: 'todo' as const}})

describe('日期', () => {
  it('換月、跨年、閏日，和星期幾', () => {
    expect([shiftDay('2026-12-31', 1), shiftDay('2027-01-01', -1), shiftDay('2028-02-28', 1)]).toEqual(['2027-01-01', '2026-12-31', '2028-02-29'])
    expect([dayText('2026-12-24'), dayText('2026-12-27')]).toEqual(['12 月 24 日（四）', '12 月 27 日（日）'])
  })
  it('打到一半的年份和不存在的日子不算', () => {
    expect(['2026-12-24', '0002-12-24', '2026-02-30', '2026-13-01', '', undefined].map(isDay)).toEqual([true, false, false, false, false, false])
  })
})

describe('填寫', () => {
  it('提交前要有什麼：出席和缺席朝會都要寫，休假可以不寫；有狀況一定要寫阻礙', () => {
    const bad = (d: DailyDraft, submit = true) => Object.keys(dailyErrors(d, submit))
    expect(bad(emptyDaily)).toEqual(['yesterday', 'plan'])
    expect(bad({...emptyDaily, attendance: 'no_meeting', plan: ' \n'})).toEqual(['yesterday', 'plan'])
    expect(bad({...emptyDaily, attendance: 'leave'})).toEqual([])
    for (const health of ['risk', 'blocked'] as const) {
      expect(bad(draft({health}))).toEqual(['blockers'])
      expect(bad({...emptyDaily, attendance: 'leave', health})).toEqual(['blockers'])
    }
    expect(bad({...emptyDaily, health: 'blocked'}, false)).toEqual([]) // 草稿可以還沒寫完
  })
  it('字數上限是 2,000 個字，草稿也一樣；一個表情符號算一個字', () => {
    expect(dailyErrors(draft({plan: '😀'.repeat(2000)}), false)).toEqual({})
    expect(dailyErrors(draft({plan: '字'.repeat(2003)}), false)).toEqual({plan: '超過 2,000 字的上限，請刪掉 3 個字'})
  })
  it('改回正常時不送阻礙和幫手，但表單上還留著', () => {
    const d = draft({health: 'normal', blockers: '卡', helper: 'b', tickets: [linked(3)]})
    expect(dailyValues(d)).toEqual({attendance: 'present', health: 'normal', yesterday: '做完', plan: '要做', blockers: '', helper: '', tickets: [3]})
    expect(sameDaily(d, draft({tickets: [linked(3)]}))).toBe(true)
    expect(sameDaily({...d, health: 'risk'}, d)).toBe(false)
  })
  it('只有空白不算有內容', () => {
    expect(sameDaily({...emptyDaily, plan: '  \n'}, emptyDaily)).toBe(true)
  })
  it('帶入前次計畫：找最近一份有寫計畫的；接在後面時另起一行', () => {
    expect(lastPlan([daily({day: 'c', plan: ' '}), daily({day: 'b'}), daily({day: 'a'})])?.day).toBe('b')
    expect(lastPlan([])).toBeNull()
    expect([appendText('', '甲'), appendText('乙\n', '甲')]).toEqual(['甲', '乙\n甲'])
  })
  it('後端退回的欄位各有一句話', () => {
    expect(refusedDaily('missing', ['plan'])).toEqual({plan: '請填今日計畫'})
    expect(refusedDaily('invalid', ['helper']).helper).toContain('可能剛被停用')
  })
})

describe('兩個分頁同時改', () => {
  const before = draftOf(daily())
  it('我沒動的用存好的，我動過的留我的，兩邊都動才列出來', () => {
    const saved = daily({rev: 2, yesterday: '別處改的', plan: '別處的計畫'})
    expect(mergeDaily(before, {...before, plan: '我的計畫'}, saved)).toEqual({draft: {...before, yesterday: '別處改的', plan: '我的計畫'}, clashes: [{label: '今日計畫', saved: '別處的計畫'}]})
    expect(mergeDaily(before, {...before, attendance: 'no_meeting'}, saved).clashes).toEqual([])
    expect(mergeDaily(before, {...before, plan: '別處的計畫'}, saved).clashes).toEqual([]) // 改得一樣
  })
  it('狀況、阻礙、幫手一起算：我寫的阻礙不會因為那邊改成正常就不見', () => {
    const stuck = daily({health: 'blocked', blockers: '卡'})
    const mine = {...draftOf(stuck), blockers: '卡在另一處'}
    const {draft: merged, clashes} = mergeDaily(draftOf(stuck), mine, daily({rev: 2}))
    expect([merged.health, merged.blockers]).toEqual(['blocked', '卡在另一處'])
    expect(clashes).toEqual([{label: '工作狀況', saved: '正常'}])
  })
})

describe('團隊與朝會', () => {
  const person = (name: string, health: Health | null, expected = true) => ({who: {subject: name, name}, expected, daily: health && daily({health})})
  const people = [person('a', 'blocked'), person('b', 'risk'), person('c', 'normal'), person('d', 'normal', false), person('e', null)]
  const names = (list: readonly {who: {name: string}}[]) => list.map((e) => e.who.name).join('')
  it('停用的人交過還看得到，但不算在該交的人裡', () => {
    const p = teamParts(people)
    expect([p.expected, p.done, names(p.trouble), names(p.others), names(p.waiting)]).toEqual([4, 3, 'ab', 'cd', 'e'])
  })
  it('略過還沒交的、只看有狀況的', () => {
    expect([names(standupPeople(people, {})), names(standupPeople(people, {skip: '1'})), names(standupPeople(people, {only: '1'}))]).toEqual(['abcde', 'abcd', 'ab'])
  })
  it('一行寫今天要做什麼', () => {
    expect(dailyLine(daily({plan: '\n先做甲\n再做乙'}))).toBe('先做甲')
    expect(dailyLine(daily({attendance: 'leave', plan: '', yesterday: ''}))).toBe('今天休假')
  })
  it('左右鍵換人；打字、組字、帶組合鍵時不管', () => {
    const key = (k: string, over = {}) => ({key: k, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, isComposing: false, defaultPrevented: false, ...over})
    expect([standupStep(key('ArrowRight'), false), standupStep(key('ArrowLeft'), false), standupStep(key('a'), false)]).toEqual([1, -1, 0])
    expect(standupStep(key('ArrowRight'), true)).toBe(0)
    for (const over of [{ctrlKey: true}, {metaKey: true}, {altKey: true}, {shiftKey: true}, {isComposing: true}, {defaultPrevented: true}]) expect(standupStep(key('ArrowLeft', over), false)).toBe(0)
  })
  it('網址只收認得的', () => {
    expect(parseTeamQuery({day: '2026-12-01', x: '1'})).toEqual({day: '2026-12-01'})
    expect(parseTeamQuery({day: '昨天'})).toEqual({})
    expect(parseStandupQuery({day: '2026-12-01', who: 'u', skip: '1', only: 'yes'})).toEqual({day: '2026-12-01', who: 'u', skip: '1'})
    expect(parseStandupQuery({who: 'x'.repeat(201)})).toEqual({})
  })
})
