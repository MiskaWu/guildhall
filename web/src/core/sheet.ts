// 試算表的表格：座標、合併、找字、整列內容。資料的樣子見契約的 Workbook。
// 列從 1 起算、欄從 0 起算（A 是 0），和契約一樣。
import type {components} from '../api/schema.gen.ts'
import {readableOn} from './branding.ts'
import type {Segment} from './search.ts'
import {safeHttpUrl} from './url.ts'

type S = components['schemas']
export type Workbook = S['Workbook']
export type Sheet = S['Sheet']
export type Style = Workbook['styles'][number]
export type Cell = Sheet['rows'][number]['cells'][number]
export type Merge = Sheet['merges'][number]
export type Drawing = Sheet['drawings'][number]
export type At = {row: number; col: number}

export const isSpreadsheet = (name: string): boolean => /\.xlsx$/i.test(name)

export function columnName(col: number): string {
  let name = ''
  for (let c = col + 1; c > 0; c = Math.floor((c - 1) / 26)) name = String.fromCharCode(65 + ((c - 1) % 26)) + name
  return name
}

export const cellName = (at: At): string => columnName(at.col) + at.row

export function parseCell(text: string): At | null {
  const m = /^([A-Z]{1,3})([1-9][0-9]{0,6})$/.exec(text)
  if (!m) return null
  let col = 0
  for (const letter of m[1]!) col = col * 26 + letter.charCodeAt(0) - 64
  return {row: Number(m[2]), col: col - 1}
}

/** 一張工作表，加上畫面要一直查的東西。 */
export type Grid = {
  sheet: Sheet
  /** 要畫的列號，從上到下。連續很多列都是空的就跳過，列號會接不上，和隱藏列一樣。 */
  rows: readonly number[]
  /** 這一列有東西的格子，從左到右。 */
  cells(row: number): readonly Cell[]
  at(at: At): Cell | undefined
  /** 碰到這一列的合併。 */
  merges(row: number): readonly Merge[]
  /** 蓋住這一格的合併（含左上角那格自己）。 */
  merge(at: At): Merge | undefined
  /** 最左邊有字的欄；整張沒有字是 -1。 */
  lead: number
  /** 列號不超過 row 的有幾列；row 有畫出來時，減一就是它的位置。 */
  upTo(row: number): number
}

const longGap = 100

/** 要畫的列號，從上到下。 */
export function rowsOf(sheet: Sheet): number[] {
  const rows: number[] = []
  let above = 0
  // 圖片與圖表蓋到的列也算有東西。
  const used = [...sheet.rows.map((r) => [r.n, r.n] as const), ...sheet.drawings.map((d) => [d.from.row, d.to.row] as const)].sort((a, b) => a[0] - b[0])
  for (const [from, to] of used) {
    for (let i = from - above <= longGap ? above + 1 : from; i <= to; i++) rows.push(i)
    above = Math.max(above, to)
  }
  return rows
}

export function gridOf(sheet: Sheet, rows: readonly number[] = rowsOf(sheet)): Grid {
  const byRow = new Map(sheet.rows.map((r) => [r.n, r.cells]))
  const mergesByRow = new Map<number, Merge[]>()
  for (const m of sheet.merges)
    for (let row = m.row; row < m.row + m.rows; row++) {
      const same = mergesByRow.get(row)
      if (same) same.push(m)
      else mergesByRow.set(row, [m])
    }
  let lead = -1
  for (const r of sheet.rows) {
    const c = r.cells.find((c) => c.t)
    if (c && (lead < 0 || c.c < lead)) lead = c.c
  }
  const cells = (row: number) => byRow.get(row) ?? []
  const merges = (row: number) => mergesByRow.get(row) ?? []
  return {
    sheet,
    rows,
    cells,
    at: ({row, col}) => cells(row).find((c) => c.c === col),
    merges,
    merge: ({row, col}) => merges(row).find((m) => m.col <= col && col < m.col + m.cols),
    lead,
    upTo: (row) => countUpTo(rows, row),
  }
}

/** 這張表最後一列的列號；圖片與圖表蓋到的也算。整張都是空的是 0。 */
export const lastRowOf = (sheet: Sheet): number => sheet.drawings.reduce((last, d) => Math.max(last, d.to.row), sheet.rows.at(-1)?.n ?? 0)

/** 蓋住這一格的圖片與圖表，最上面的在前。 */
export const drawingsAt = (sheet: Sheet, {row, col}: At): Drawing[] =>
  sheet.drawings.filter((d) => d.from.row <= row && row <= d.to.row && d.from.col <= col && col <= d.to.col).reverse()

/** 圖片或圖表叫什麼：圖表的標題，或檔案裡替它寫的說明；都沒有就說它是什麼。 */
export const drawingName = (d: Drawing): string => d.chart?.title || d.alt || (d.chart ? '圖表' : '圖片')

/** 遞增的清單裡，不超過 value 的有幾個。 */
export function countUpTo(list: readonly number[], value: number): number {
  let lo = 0
  let hi = list.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (list[mid]! <= value) lo = mid + 1
    else hi = mid
  }
  return lo
}

/** 合併的格子以左上角那格為準。 */
export function originOf(grid: Grid, at: At): At {
  const m = grid.merge(at)
  return m ? {row: m.row, col: m.col} : at
}

/** 方向鍵：往旁邊一格；在合併的格子上就跨過整塊，走到合併的格子裡就停在它的左上角。 */
export function step(grid: Grid, from: At, down: number, right: number): At {
  const m = grid.merge(from) ?? {row: from.row, col: from.col, rows: 1, cols: 1}
  const top = grid.upTo(m.row) - 1
  const bottom = grid.upTo(m.row + m.rows - 1) - 1
  const at = down < 0 ? top - 1 : down > 0 ? bottom + 1 : grid.upTo(from.row) - 1
  const col = right < 0 ? m.col - 1 : right > 0 ? m.col + m.cols : from.col
  const next = {
    row: grid.rows[Math.min(Math.max(at, 0), grid.rows.length - 1)] ?? from.row,
    col: Math.min(Math.max(col, 0), grid.sheet.widths.length - 1),
  }
  return originOf(grid, next)
}

export type Hit = At & {sheet: number}

/** 每一張工作表裡含有這段字的格子，不分大小寫，照分頁、列、欄的順序。 */
export function findAll(sheets: readonly Sheet[], text: string): Hit[] {
  const want = text.trim().toLowerCase()
  if (!want) return []
  const hits: Hit[] = []
  sheets.forEach((s, sheet) => {
    for (const r of s.rows) for (const c of r.cells) if (c.t?.toLowerCase().includes(want)) hits.push({sheet, row: r.n, col: c.c})
  })
  return hits
}

/** 把一段字切成「找到／沒找到」，找法和 findAll 相同。 */
export function markText(text: string, find: string): Segment[] {
  const want = find.trim().toLowerCase()
  const lower = text.toLowerCase()
  if (!want || lower.length !== text.length) return [{text, hit: false}] // 少數字母換大小寫會變長，位置對不上就不標
  const out: Segment[] = []
  let from = 0
  for (let i = lower.indexOf(want); i >= 0; i = lower.indexOf(want, from)) {
    if (i > from) out.push({text: text.slice(from, i), hit: false})
    from = i + want.length
    out.push({text: text.slice(i, from), hit: true})
  }
  if (from < text.length) out.push({text: text.slice(from), hit: false})
  return out
}

const styleOf = (styles: readonly Style[], c: Cell): Style => styles[c.s ?? 0] ?? {}

/**
 * 哪一列是欄位名稱：有凍結就是凍結的最後一列；沒有凍結時，第一列有字的若每一格都加粗或上色，就當它是。
 * 看不出來回 null，畫面改用 A、B、C，不亂猜。
 */
export function headerRow(sheet: Sheet, styles: readonly Style[]): number | null {
  if (sheet.frozenRows) return sheet.frozenRows
  const i = sheet.rows.findIndex((r) => r.cells.some((c) => c.t))
  if (i < 0 || i === sheet.rows.length - 1) return null
  const named = sheet.rows[i]!.cells.filter((c) => c.t)
  const standsOut = named.every((c) => styleOf(styles, c).bold || colored(styleOf(styles, c)))
  return named.length > 1 && standsOut ? sheet.rows[i]!.n : null
}

/** fill 是這一格的底色，ink 是底色上的字色；沒有底色就都沒有。link 是這一格的字連到的網址。 */
export type Field = {col: number; label: string; text: string; fill?: string; ink?: string; link?: string}
export type RowView = {
  /** 這一列叫什麼：名稱那一欄的字；那一欄空著就用第一格的。 */
  title: string
  /** 名稱那一格連到的網址。 */
  link?: string
  fields: Field[]
  /** 甘特圖那種只塗色的欄位：每一欄的顏色，和塗到的範圍。 */
  bars: {fills: (string | undefined)[]; ranges: string} | null
}

export type SheetView = {grid: Grid; header: number | null; name: number; bars: number[]}

export function viewOf(sheet: Sheet, styles: readonly Style[], grid: Grid = gridOf(sheet)): SheetView {
  const header = headerRow(sheet, styles)
  // 塗了色卻沒有字的格子比有字的多，這一欄就是拿來塗色的。
  const score = new Map<number, number>()
  // 名稱是哪一欄：不重複的字最多的那欄，一樣多取左邊的。流水號、日期、進度這些沒有文字的不算。
  const words = new Map<number, Set<string>>()
  for (const r of sheet.rows) {
    if (r.n <= (header ?? 0)) continue
    for (const c of r.cells) {
      if (!c.t && !colored(styleOf(styles, c))) continue
      score.set(c.c, (score.get(c.c) ?? 0) + (c.t ? -1 : 1))
      if (c.t && /\p{L}/u.test(c.t)) words.set(c.c, (words.get(c.c) ?? new Set()).add(c.t))
    }
  }
  const bars = [...score].filter(([, n]) => n > 0).map(([col]) => col)
  const [name] = [...words].sort(([a, x], [b, y]) => y.size - x.size || a - b)
  return {grid, header, name: name?.[0] ?? -1, bars: bars.length > 1 ? bars.sort((a, b) => a - b) : []}
}

/** 這一格的字連到的網址；沒有就是 undefined。 */
export const linkOf = (c: Cell | undefined): string | undefined => safeHttpUrl(c?.l)

/** 這一欄的名稱；沒有就是空字串。 */
export const labelAt = ({grid, header}: SheetView, col: number): string => (header !== null && grid.at(originOf(grid, {row: header, col}))?.t) || ''

/** 這一列叫什麼的那一格：名稱那一欄；那一欄空著就用第一格有字的。 */
export function nameAt({grid, name}: SheetView, row: number): Cell | undefined {
  const own = grid.cells(row).filter((c) => c.t)
  return own.find((c) => c.c === name) ?? own[0]
}

/** 甘特圖那種只塗色的欄位，這一列塗了哪些顏色；有字的格子不算。 */
export const fillsAt = ({grid, bars}: SheetView, styles: readonly Style[], row: number): (string | undefined)[] =>
  bars.map((col) => {
    const c = grid.at({row, col})
    const look = c && !c.t ? styleOf(styles, c) : {}
    return colored(look) ? look.fill : undefined
  })

/** 連在一起的寫成「從哪一欄到哪一欄」。 */
export function rangesOf(on: readonly unknown[], label: (i: number) => string): string {
  const ranges: string[] = []
  for (let i = 0; i < on.length; i++) {
    if (!on[i]) continue
    const from = i
    while (on[i + 1]) i++
    const [a, b] = [label(from), label(i)]
    ranges.push(a === b ? a : `${a} 到 ${b}`)
  }
  return ranges.join('、')
}

/** 一整列攤開來看：有字的每一欄一行，前面是欄位名稱。 */
export function rowView(view: SheetView, styles: readonly Style[], row: number): RowView {
  const {grid, bars} = view
  const withLink = (c: Cell | undefined) => (linkOf(c) ? {link: linkOf(c)} : {})
  const label = (col: number) => labelAt(view, col) || columnName(col)
  const own = grid.cells(row).filter((c) => c.t)
  const name = nameAt(view, row)
  // 往下合併的格子（例如左邊的分類）也算在它蓋住的每一列裡。
  const above = grid
    .merges(row)
    .filter((m) => m.row < row)
    .flatMap((m) => grid.at(m) ?? [])
  const fields = [...above, ...own]
    .filter((c) => c.t && c !== name)
    .sort((a, b) => a.c - b.c)
    .map((c): Field => {
      const look = styleOf(styles, c)
      return {col: c.c, label: label(c.c), text: c.t!, ...(colored(look) ? {fill: look.fill, ink: inkOf(look).light} : {}), ...withLink(c)}
    })
  const fills = fillsAt(view, styles, row)
  const ranges = rangesOf(fills, (i) => label(bars[i]!))
  return {title: name?.t ?? '', ...withLink(name), fields, bars: ranges ? {fills, ranges} : null}
}

/** 沒有被別的格子擋住時，字可以往右寫到哪一欄為止（不含）。靠右、置中的不會往右。 */
export function reachOf(grid: Grid, at: At, style: Style, limit: number): number {
  const next = at.col + 1
  if (style.align || grid.merge(at)) return next
  const blocked = [...grid.cells(at.row).map((c) => c.c), ...grid.merges(at.row).map((m) => m.col)]
  return Math.max(next, Math.min(limit, ...blocked.filter((col) => col > at.col)))
}

const darkGround = '#1b1c20' // theme.css 深色的 --color-surface
const darkInk = '#1b1c1f'

const channels = (color: string) => [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16))

/** 看得出上了色。接近白色的底（表格常用來隔行）不算：深色模式留著會變成一條條刺眼的白。 */
export function colored({fill}: Style): boolean {
  if (!fill) return false
  const [most, least] = [Math.max(...channels(fill)), Math.min(...channels(fill))]
  return most + least < 492 || most - least > 12
}

/** 字的顏色。有底色的照原檔，深色模式也一樣；沒有底色的，深色模式把深的字換成一樣淡的。沒有指定就是 undefined。 */
export function inkOf(style: Style): {light?: string; dark?: string} {
  const {fill, color} = style
  if (colored(style)) return {light: color ?? darkInk, dark: color ?? darkInk}
  return color ? {light: color, dark: readableOn(mirrored(color), darkGround)} : fill ? {light: darkInk} : {}
}

/** 色相不變，深淺對調；本來就淡的不動。 */
function mirrored(color: string): string {
  const rgb = channels(color)
  const shift = Math.max(0, 255 - Math.max(...rgb) - Math.min(...rgb))
  return '#' + rgb.map((v) => (v + shift).toString(16).padStart(2, '0')).join('')
}

/** 畫面沒有畫出來的東西，一句話；都畫出來了就是空字串。 */
export function missingNote(book: Pick<Workbook, 'pictures' | 'charts' | 'filters' | 'rules' | 'links' | 'sheets'>): string {
  const left = [
    book.pictures && `${book.pictures} 張圖片`,
    book.charts && `${book.charts} 個圖表`,
    book.filters && `${book.filters} 張表的篩選`,
    book.rules && `${book.rules} 條依條件上色的規則`,
    book.links && `${book.links} 個在這裡打不開的連結`,
  ].filter(Boolean)
  if (book.sheets.some((s) => s.cut)) left.push('放不下的列或欄（這份表太大）')
  return left.length ? `未顯示 ${left.join('、')}，下載原檔可以看到。` : ''
}
