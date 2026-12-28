// 團隊總覽的假資料：固定回應，不實作規則。人和內容都是編的。
import {wait} from '../wait.ts'
import {states, who} from './fakeData.ts'
import type {TrackerApi, TrackerPeopleOverview, TrackerQualityOverview} from './types.ts'

const progress: TrackerPeopleOverview = {
  people: [
    {who: who('amy'), inactive: false, todo: 0, doing: 0, review: 1, returned: 0, dueSoon: 0, overdue: 0, longest: {id: 101, title: '示範工單：按下返回鍵後畫面全黑', days: 2}},
    {who: who('demo'), inactive: false, todo: 1, doing: 1, review: 0, returned: 1, dueSoon: 1, overdue: 1, longest: {id: 99, title: '示範工單：更新安裝說明，這個標題故意寫得很長，看卡片和表格會不會被撐開', days: 27}},
    {who: who('old'), inactive: true, todo: 2, doing: 0, review: 0, returned: 0, dueSoon: 0, overdue: 0, longest: {id: 88, title: '示範工單：整理舊的素材', days: 61}},
    {who: null, inactive: false, todo: 1, doing: 0, review: 0, returned: 0, dueSoon: 0, overdue: 0, longest: {id: 103, title: '示範工單：設定頁的文字被切掉', days: 0}},
  ],
  idle: [who('ben')],
}

const quality: TrackerQualityOverview = {
  ranks: {V: 1, S: 2, A: 4, B: 3, C: 0, none: 2},
  stays: [
    {category: 'todo', count: 5, median: 3, worst: 19},
    {category: 'doing', count: 3, median: 2, worst: 6},
    {category: 'review', count: 2, median: 1, worst: 4},
    {category: 'returned', count: 2, median: 8, worst: 11},
  ],
  weeks: [
    {start: '2026-11-30', opened: 6, closed: 2},
    {start: '2026-12-07', opened: 9, closed: 7},
    {start: '2026-12-14', opened: 4, closed: 8},
    {start: '2026-12-21', opened: 5, closed: 3},
  ],
  sentBack: [
    {id: 101, title: '示範工單：按下返回鍵後畫面全黑', state: states.failed, times: 3},
    {id: 87, title: '示範工單：讀檔後音量被重設', state: states.bugDone, times: 1},
  ],
}

export const createFakeOverview = (delayMs: number): Pick<TrackerApi, 'peopleOverview' | 'qualityOverview'> => ({
  async peopleOverview(signal) {
    await wait(delayMs, signal)
    return structuredClone(progress)
  },
  async qualityOverview(signal) {
    await wait(delayMs, signal)
    return structuredClone(quality)
  },
})
