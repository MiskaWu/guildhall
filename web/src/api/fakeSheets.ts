import {columnName, type Cell, type Drawing, type Sheet, type Style, type Workbook} from '../core/sheet.ts'

// 假資料的試算表：一份合成的排程，畫面上會遇到的樣子都有（甘特圖、合併、凍結、很長的字、很多列、空的工作表）。

type Look = Style & {t?: string; l?: string}
const looks: Style[] = [{}]
const cellOf = (c: number, {t, l, ...style}: Look): Cell => {
  const key = JSON.stringify(style)
  let s = looks.findIndex((l) => JSON.stringify(l) === key)
  if (s < 0) s = looks.push(style) - 1
  return {c, ...(t ? {t} : {}), ...(s ? {s} : {}), ...(l ? {l} : {})}
}
const text = (t: string, more: Style = {}): Look => ({t, ...more})
const link = (t: string, l: string): Look => ({t, l, color: '#1155cc'})
const head = (t: string) => text(t, {bold: true, fill: '#d9d9d9'})

function sheet(name: string, widths: number[], rows: (Look | string | undefined)[][], more: Partial<Sheet> = {}): Sheet {
  const cells = rows.map((r, i) => ({n: i + 1, cells: r.flatMap((l, c) => (l === undefined || l === '' ? [] : [cellOf(c, typeof l === 'string' ? {t: l} : l)]))}))
  return {name, frozenRows: 0, frozenCols: 0, widths, rows: cells.filter((r) => r.cells.length), merges: [], drawings: [], cut: false, ...more}
}

const weeks = 24
const day = (n: number) => new Date(Date.UTC(2027, 0, 4 + n))
const date = (n: number) => `${day(n).getUTCFullYear()}/${day(n).getUTCMonth() + 1}/${day(n).getUTCDate()}`
const colors: Record<string, [string, string]> = {劇情: ['#fce5cd', '#f6b26b'], 美術: ['#d9ead3', '#93c47d'], 程式: ['#cfe2f3', '#6fa8dc'], 音效: ['#d9d2e9', '#b4a7d6']}
const states: Record<string, string> = {完成: '#b6d7a8', 進行中: '#ffe599', 卡住: '#ea9999'}
type Task = [group: string, name: string, who: string, state: string, from: number, weeks: number, note?: string]
const tasks: Task[] = [
  ['劇情', '第一章劇本', '小安', '完成', 0, 2],
  ['劇情', '第二章劇本', '小安', '進行中', 2, 3, '結局分支要等企劃確認'],
  ['劇情', '旁白校對', '阿哲', '未開始', 8, 1],
  ['美術', '主角立繪', '米娜', '完成', 0, 3],
  ['美術', '場景：港口', '米娜', '進行中', 2, 4, '白天和晚上各一張。晚上的燈光要配合燈塔機關的節奏，先出草圖給程式確認光源位置，再上色；如果來不及，晚上那張可以延到第三章之後補。'],
  ['美術', '介面圖示', '大熊', '進行中', 1, 5, '共 48 個，已完成 20 個'],
  ['程式', '存檔重做', '阿凱', '完成', 0, 2],
  ['程式', '燈塔機關', '小雷', '卡住', 4, 3, '等美術給機關的尺寸'],
  ['音效', '港口環境音', '小路', '進行中', 3, 2],
  ['音效', '配音錄製', '小路', '未開始', 6, 2, '錄音室只有 2/15 那一週有空'],
]

const links: Record<string, string> = {
  主角立繪: 'https://example.invalid/art/hero#v3',
  '結局分支要等企劃確認': 'https://example.invalid/docs/endings',
}

const planOf = (tasks: Task[]) => sheet(
  '甘特圖',
  [72, 150, 64, 72, 88, 88, 210, ...Array<number>(weeks).fill(50)],
  [
    [{...link('春季改版排程（示範），週一開會前更新', 'https://example.invalid/meetings'), bold: true}],
    [...['分類', '項目', '負責', '狀態', '開始', '結束', '說明'].map(head), ...Array.from({length: weeks}, (_, i) => head(date(i * 7).slice(5)))],
    ...tasks.map(([group, name, who, state, from, length, note], i): (Look | string | undefined)[] => [
      tasks[i - 1]?.[0] === group ? undefined : text(group, {bold: true, fill: colors[group]![0]}),
      links[name] ? link(name, links[name]) : name,
      who,
      states[state] ? text(state, {fill: states[state]}) : state,
      text(date(from * 7), {align: 'right'}),
      text(date((from + length - 1) * 7 + 4), {align: 'right'}),
      note && links[note] ? link(note, links[note]) : note,
      ...Array.from({length: weeks}, (_, w) => (w >= from && w < from + length ? {fill: colors[group]![1]} : undefined)),
    ]),
  ],
  {
    frozenRows: 2,
    merges: Object.keys(colors).map((group) => ({row: 3 + tasks.findIndex((t) => t[0] === group), col: 0, rows: tasks.filter((t) => t[0] === group).length, cols: 1})),
  },
)

const plan = planOf(tasks)

const content = sheet('內容規劃', [110, 120, 300, 220, 300], [
  ['章節', '地點', '玩法', '獎勵', '備註'].map(head),
  ['第一章', '漁村、港口', '認識操作：走路、對話、撿東西', '提燈', text('不放戰鬥，先讓玩家記得每個角色的名字', {color: '#1b417b'})],
  ['第二章', '港口（夜）', '用提燈照出看不見的腳印，追到倉庫', text('倉庫鑰匙', {fill: '#fff2cc'}), '腳印的亮度要在暗的螢幕上也看得到'],
  ['第三章', '燈塔', '轉動鏡子，把光送到指定的窗戶', '燈塔的門', text('機關尺寸未定', {fill: '#1b417b', color: '#ffffff', strike: true})],
])

/** 從第幾列第幾欄的左上角起，寬幾欄、高幾列。 */
const over = (row: number, col: number, rows: number, cols: number): Pick<Drawing, 'from' | 'to'> => ({
  from: {row, col, x: 0.05, y: 0.2},
  to: {row: row + rows - 1, col: col + cols - 1, x: 0.95, y: 0.8},
})
const months = ['一月', '二月', '三月', '四月', '五月', '六月']
const charts = sheet('圖表', Array<number>(14).fill(80), [
  ['月份', '新玩家', '回流', '完成率'].map(head),
  ...months.map((m, i) => [m, text(String([120, 180, 90, 240, 210, 300][i]), {align: 'right'}), text(String([40, 60, 80, 70, 95, 110][i]), {align: 'right'}), text(`${[25, 32, 41, 38, 55, 62][i]}%`, {align: 'right'})]),
], {
  drawings: [
    {...over(9, 0, 9, 5), alt: '每個月新玩家與回流的人數', chart: {kind: 'column', title: '每月人數', valueTitle: '人', categories: months, series: [{name: '新玩家', values: [120, 180, 90, 240, 210, 300]}, {name: '回流', values: [40, 60, 80, 70, 95, 110]}]}},
    {...over(9, 5, 9, 5), chart: {kind: 'line', title: '完成率', percent: true, categories: months, series: [{name: '第一章', values: [0.25, 0.32, 0.41, 0.38, 0.55, 0.62]}, {name: '第二章', values: [null, null, 0.12, 0.2, 0.31, 0.36]}]}},
    {...over(9, 10, 9, 4), chart: {kind: 'pie', title: '玩家從哪裡來', categories: ['朋友介紹', '影片', '商店推薦', '其他'], series: [{name: '人數', values: [420, 260, 180, 60]}]}},
    {...over(19, 0, 10, 5), chart: {kind: 'bar', stack: 'sum', title: '各章的工時', valueTitle: '小時', backwards: true, categories: ['第一章', '第二章', '第三章'], series: [{name: '劇情', values: [30, 42, 18], color: '#f6b26b'}, {name: '美術', values: [55, 80, 24], color: '#93c47d'}, {name: '程式', values: [40, 36, 52], color: '#6fa8dc'}]}},
    {...over(19, 5, 10, 5), chart: {kind: 'area', stack: 'share', title: '時數占比', categories: months, series: [{name: '開會', values: [10, 12, 9, 14, 11, 8]}, {name: '製作', values: [60, 72, 66, 80, 90, 96]}, {name: '測試', values: [5, 8, 20, 26, 30, 44]}]}},
    {...over(19, 10, 7, 3), alt: '港口的草圖', picture: 1},
  ],
})

const logOf = (days: number) => sheet('每日紀錄', [100, 90, 90, 90], [
  ['日期', '人數', '時數', '備註'].map(head),
  ...Array.from({length: days}, (_, i) => [date(i), text(String(1000 + ((i * 37) % 900)), {align: 'right'}), text(`${(i * 7) % 10}.5`, {align: 'right'}), i === 1400 ? '伺服器維護' : ''] as (Look | string)[]),
])

export const scheduleBook: Workbook = {
  sheets: [plan, content, logOf(1500), charts, sheet('空的', [], [])],
  styles: looks,
  pictures: 1,
  charts: 0,
  filters: 1,
  rules: 0,
  links: 1,
}

/** 前一版：少一個項目、多一個項目、幾格不一樣、少一欄、少一百天的紀錄，還有一張後來刪掉的工作表。 */
const before: Record<string, Partial<{state: string; weeks: number; note: string}>> = {
  '場景：港口': {weeks: 2},
  介面圖示: {note: '共 48 個，已完成 8 個'},
  存檔重做: {state: '進行中'},
}
const oldTasks = tasks
  .filter(([, name]) => name !== '旁白校對')
  .flatMap((t): Task[] => {
    const {state = t[3], weeks = t[5], note = t[6]} = before[t[1]] ?? {}
    const old: Task = [t[0], t[1], t[2], state, t[4], weeks, note]
    return t[1] === '介面圖示' ? [old, ['美術', '字型挑選', '大熊', '完成', 0, 1, '選好了，授權可以商用']] : [old]
  })
const oldContent: Sheet = {
  ...content,
  widths: content.widths.filter((_, c) => c !== 3),
  rows: content.rows.map((r) => ({...r, cells: r.cells.flatMap((c) => (c.c === 3 ? [] : [{...c, c: c.c > 3 ? c.c - 1 : c.c, ...(c.t === '燈塔' ? {t: '燈塔（未定）'} : {})}]))})),
}
const split = sheet('舊分工', [100, 100], [['人', '工作'].map(head), ['小安', '劇情'], ['米娜', '美術']])
export const scheduleV1Book: Workbook = {
  ...scheduleBook,
  sheets: [planOf(oldTasks), oldContent, split, logOf(1400), sheet('空的', [], [])],
  pictures: 0,
  filters: 0,
  links: 0,
}

/** 和伺服器一樣，每格一行：「[甘特圖 B3] 第一章劇本」。 */
export const textOf = (book: Workbook): string =>
  book.sheets.flatMap((s) => s.rows.flatMap((r) => r.cells.flatMap((c) => (c.t ? [`[${s.name} ${columnName(c.c)}${r.n}] ${c.t}\n`] : [])))).join('')
