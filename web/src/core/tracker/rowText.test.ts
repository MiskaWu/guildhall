import {expect, test} from 'vitest'
import type {components} from '../../api/tracker/schema.gen.ts'
import {nextStep, reasons} from './rowText.ts'

type S = components['schemas']
const state = (category: S['Category']): S['State'] => ({key: category, name: category, category})
const turn = (seat: S['Turn']['seat'], mine: boolean, name?: string): S['Turn'] => ({seat, mine, who: name ? {subject: name, name} : null})
// 台北 12 月 28 日凌晨，UTC 還在 27 日。
const now = new Date('2026-12-27T17:00:00Z')

test('下一步：輪到我時說要做什麼，輪到別人時說在等誰', () => {
  expect(nextStep({turn: turn('assignee', true, '我'), state: state('returned')})).toBe('待你修改，請先看退回說明')
  expect(nextStep({turn: turn('assignee', true, '我'), state: state('doing')})).toBe('處理完成後可送驗')
  expect(nextStep({turn: turn('assignee', true, '我'), state: state('todo')})).toBe('新分派給你，請確認工作內容')
  expect(nextStep({turn: turn('reviewer', true, '我'), state: state('review')})).toBe('待你驗收，請確認處理結果')
  expect(nextStep({turn: turn('qa', false), state: state('todo')})).toBe('等全體 QA 確認這個問題')
  expect(nextStep({turn: turn('reviewer', false, '小明'), state: state('review')})).toBe('等小明驗收')
  expect(nextStep({turn: null, state: state('closed')})).toBe('已經結束')
})

test('優先原因：天數照台北的日期算，當天是今天到期、不是逾期', () => {
  const row = {due: '2026-12-25', rank: 'V', priority: 'high', state: state('doing')} as const
  expect(reasons(row, now).map((r) => r.text)).toEqual(['逾期 3 天', 'V 級', '高優先'])
  expect(reasons({...row, due: '2026-12-28', rank: 'A', priority: 'low'}, now).map((r) => r.text)).toEqual(['今天到期'])
  expect(reasons({...row, due: '2026-12-29', rank: 'B', priority: ''}, now)).toEqual([])
})

test('優先原因：結束的單不催', () => {
  expect(reasons({due: '2026-12-01', rank: 'V', priority: 'high', state: state('closed')}, now)).toEqual([])
})
