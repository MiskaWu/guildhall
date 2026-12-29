// 兩版試算表的差別：先把列與欄對齊，再一格一格比。中間多一列或多一欄時，後面的不會全部變成「改過」。
// 只比文字與連結；底色只比甘特圖那種「只塗色」的欄位。
import {columnName, countUpTo, fillsAt, gridOf, labelAt, linkOf, nameAt, rangesOf, rowsOf, viewOf, type At, type Cell, type Grid, type Merge, type Sheet, type SheetView, type Style, type Workbook} from './sheet.ts'

export type Sign = '+' | '-'
/** 對齊之後的一列（列號從 1）或一欄（從 0），在兩版各是第幾；那一版沒有就是 null。 */
export type Line = {before: number | null; after: number | null; sign?: Sign}

type Lines = {sign: Sign; count: number; names: string[]}
export type Change = {
  /** 停在哪一格（對齊之後的座標）。 */
  at: At
  /** 哪裡：列與欄的名稱，和它在兩版的座標。 */
  where: string
  place: string
} & (
  | ({kind: 'row'} & Lines)
  | ({kind: 'col'} & Lines)
  /** 沒有字的那一邊是空字串。link 是字一樣、連到的地方變了，before 與 after 是網址。 */
  | {kind: 'cell'; before: string; after: string; link: boolean}
  | {kind: 'paint'; before: string; after: string}
)

export type SheetDiff = {
  name: string
  /** 兩版都有，或只有新的、只有舊的那一版有。 */
  state: 'both' | Sign
  rows: readonly Line[]
  cols: readonly Line[]
  /** 兩版各自的表，與合成一張的；三張的列與欄都對齊。合成的是新的那一版，加上被刪掉的列與欄。 */
  before: Grid
  after: Grid
  merged: Grid
  /** 改過的格子。 */
  changed: ReadonlySet<string>
  changes: Change[]
  /** 有一版太大、後面的沒有送來，只比了前面。 */
  cut: boolean
}
export type BookDiff = {
  sheets: SheetDiff[]
  /** merged 的格子用這一份：舊的那一版的樣式接在新的後面。 */
  styles: Style[]
}

export const cellKey = ({row, col}: At): string => `${row}:${col}`

export function compareBooks(before: Workbook, after: Workbook): BookDiff {
  // 工作表用名稱對應；同名的照順序。
  const left = [...before.sheets]
  const pairs = after.sheets.map((sheet): [Sheet | null, Sheet | null] => {
    const i = left.findIndex((s) => s.name === sheet.name)
    return [i < 0 ? null : left.splice(i, 1)[0]!, sheet]
  })
  // 被刪掉的分頁，放回它原本前一張的後面。
  for (const gone of left) {
    const prev = before.sheets[before.sheets.indexOf(gone) - 1]
    pairs.splice(prev ? pairs.findIndex(([b]) => b === prev) + 1 : 0, 0, [gone, null])
  }
  return {sheets: pairs.map(([b, a]) => compareSheets(b, a, before.styles, after.styles)), styles: [...after.styles, ...before.styles]}
}

const nothing: Sheet = {name: '', frozenRows: 0, frozenCols: 0, widths: [], rows: [], merges: [], drawings: [], cut: false}

export function compareSheets(before: Sheet | null, after: Sheet | null, oldStyles: readonly Style[], newStyles: readonly Style[]): SheetDiff {
  const [a, b] = [before ?? nothing, after ?? nothing]
  const state = !before ? '+' : !after ? '-' : 'both'
  const cols = alignCols(a, b, oldStyles, newStyles)
  const rows = alignRows(a, b, cols)
  const sides = {a: lay(a, 'before', rows, cols, b), b: lay(b, 'after', rows, cols, a)}
  const all = rows.map((_, i) => i + 1)
  const merged = gridOf(merge(sides.a, sides.b, rows, cols, newStyles.length), all)
  const [old, now] = [viewOf(sides.a, oldStyles, gridOf(sides.a, all)), viewOf(sides.b, newStyles, gridOf(sides.b, all))]
  const {changed, changes} = state === 'both' ? listChanges(old, now, oldStyles, newStyles, rows, cols) : {changed: new Set<string>(), changes: []}
  // 固定不動的欄要一樣，左右兩張才對得起來。
  const {lead} = merged
  return {name: (after ?? before)!.name, state, rows, cols, before: {...old.grid, lead}, after: {...now.grid, lead}, merged, changed, changes, cut: a.cut || b.cut}
}

// ---- 對齊 ----

type Pair = readonly [before: number, after: number]
const enough = 0.35 // 像到這個程度才算同一列、同一欄
const mostCols = 1000 // 伺服器一張表最多送這麼多欄；沒到這個數，就是欄都送來了，只有後面的列沒有

/** 一段一段對起來：像的配成一對，總和最大。score 回負的代表不能配。 */
function best(n: number, m: number, score: (i: number, j: number) => number): Pair[] {
  const sum = new Float64Array((n + 1) * (m + 1))
  const at = (i: number, j: number) => i * (m + 1) + j
  const took = new Uint8Array(sum.length)
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--) {
      const s = score(i, j)
      const both = s < 0 ? -1 : s + sum[at(i + 1, j + 1)]!
      const skip = Math.max(sum[at(i + 1, j)]!, sum[at(i, j + 1)]!)
      took[at(i, j)] = both >= skip ? 1 : 0
      sum[at(i, j)] = Math.max(both, skip)
    }
  const out: Pair[] = []
  for (let i = 0, j = 0; i < n && j < m; ) {
    if (took[at(i, j)]) out.push([i++, j++])
    else if (sum[at(i + 1, j)]! >= sum[at(i, j + 1)]!) i++
    else j++
  }
  return out
}

/** 對起來的兩對之間，剩下的數量一樣多就一對一配：同一個位置整個改寫，看成改過，不看成刪一個又加一個。 */
function fillGaps(n: number, m: number, pairs: readonly Pair[]): Pair[] {
  const out: Pair[] = []
  let [i, j] = [0, 0]
  for (const [a, b] of [...pairs, [n, m] as const]) {
    if (a - i === b - j) while (i < a) out.push([i++, j++])
    if (a < n) out.push([a, b])
    ;[i, j] = [a + 1, b + 1]
  }
  return out
}

function linesOf(olds: readonly number[], news: readonly number[], pairs: readonly Pair[]): Line[] {
  const out: Line[] = []
  let [i, j] = [0, 0]
  for (const [a, b] of [...pairs, [olds.length, news.length] as const]) {
    while (i < a) out.push({before: olds[i++]!, after: null})
    while (j < b) out.push({before: null, after: news[j++]!})
    if (a < olds.length) out.push({before: olds[a]!, after: news[b]!})
    ;[i, j] = [a + 1, b + 1]
  }
  return out
}

/** 太大的表後面沒有送來：另一版多出來的尾巴不知道是不是真的多，不標。 */
function dropTail(lines: Line[], oldCut: boolean, newCut: boolean): Line[] {
  let end = lines.length
  while (end && ((newCut && lines[end - 1]!.after === null) || (oldCut && lines[end - 1]!.before === null))) end--
  return lines.slice(0, end)
}

const range = (n: number) => Array.from({length: n}, (_, i) => i)
/** 比的是這個：字和它連到的網址。 */
const contentOf = (c: Cell | undefined): string => (c?.t ? c.t + (linkOf(c) ? `\n${linkOf(c)}` : '') : '')

function alignCols(a: Sheet, b: Sheet, oldStyles: readonly Style[], newStyles: readonly Style[]): Line[] {
  const [n, m] = [a.widths.length, b.widths.length]
  const labels = [viewOf(a, oldStyles), viewOf(b, newStyles)].map((v) => range(v.grid.sheet.widths.length).map((c) => labelAt(v, c)))
  // 每一欄有哪些字、各幾次；到處都有的字（0、完成）分不出是哪一欄，算得輕。
  const counts = [a, b].map((s) => {
    const words = new Map<string, Map<number, number>>()
    for (const r of s.rows)
      for (const c of r.cells) {
        if (!c.t || c.c >= s.widths.length) continue
        const cols = words.get(c.t) ?? new Map<number, number>()
        words.set(c.t, cols.set(c.c, (cols.get(c.c) ?? 0) + 1))
      }
    return words
  }) as [Map<string, Map<number, number>>, Map<string, Map<number, number>>]
  const common = new Float64Array(n * m)
  const size = [new Float64Array(n), new Float64Array(m)] as const
  for (const text of new Set([...counts[0].keys(), ...counts[1].keys()])) {
    const [x, y] = [counts[0].get(text), counts[1].get(text)]
    const weight = 1 / Math.max(x?.size ?? 0, y?.size ?? 0)
    x?.forEach((k, i) => (size[0][i]! += k * weight))
    y?.forEach((k, j) => (size[1][j]! += k * weight))
    if (weight < 0.02) continue
    x?.forEach((k, i) => y?.forEach((l, j) => (common[i * m + j]! += Math.min(k, l) * weight)))
  }
  const pairs = best(n, m, (i, j) => {
    const [p, q] = [labels[0]![i]!, labels[1]![j]!]
    const most = Math.max(size[0][i]!, size[1][j]!)
    if (!most) return 0.01 // 兩邊都空
    const alike = common[i * m + j]! / most
    if (!p && !q) return alike >= 0.15 ? alike : -1 // 沒有欄位名稱可以認，像一點就算
    const score = alike * 0.6 + (p === q ? 0.4 : 0)
    return score >= enough ? score : -1
  })
  return dropTail(linesOf(range(n), range(m), fillGaps(n, m, pairs)), a.cut && n >= mostCols, b.cut && m >= mostCols)
}

/** 一列裡有字的格子：在對齊之後的哪一欄、是哪一段字（編號）、多認得出這一列。cols 由左到右。 */
type Row = {key: string; cols: number[]; texts: number[]; weights: number[]; total: number}

function alignRows(a: Sheet, b: Sheet, cols: readonly Line[]): Line[] {
  const [olds, news] = [rowsOf(a), rowsOf(b)]
  const words: string[] = []
  const ids = new Map<string, number>()
  const idOf = (text: string) => {
    let id = ids.get(text)
    if (id === undefined) ids.set(text, (id = words.push(text) - 1))
    return id
  }
  const rowsFor = (s: Sheet, side: 'before' | 'after', shown: readonly number[]): Row[] => {
    // 只有一版才有的欄不拿來認列，不然多一欄就每一列都不一樣。
    const to = new Map(cols.flatMap((l, i) => (l.before === null || l.after === null ? [] : [[l[side]!, i] as const])))
    const byRow = new Map(s.rows.map((r) => [r.n, r.cells]))
    return shown.map((n) => {
      const row: Row = {key: '', cols: [], texts: [], weights: [], total: 0}
      for (const c of byRow.get(n) ?? []) {
        const col = to.get(c.c)
        if (!c.t || col === undefined) continue
        row.cols.push(col)
        row.texts.push(idOf(contentOf(c)))
      }
      return {...row, key: row.cols.map((c, i) => `${c}:${row.texts[i]}`).join()}
    })
  }
  const [x, y] = [rowsFor(a, 'before', olds), rowsFor(b, 'after', news)]
  return dropTail(linesOf(olds, news, pairRows(x, y, words)), a.cut, b.cut)
}

function pairRows(x: readonly Row[], y: readonly Row[], words: readonly string[]): Pair[] {
  const out: Pair[] = []
  // 越少見的字越認得出是哪一列：名稱比「完成」有用。
  const seen = new Map<number, number>()
  const spot = (r: Row, i: number) => r.cols[i]! * words.length + r.texts[i]!
  for (const r of [...x, ...y]) r.cols.forEach((_, i) => seen.set(spot(r, i), (seen.get(spot(r, i)) ?? 0) + 1))
  for (const r of [...x, ...y]) {
    r.weights = r.cols.map((_, i) => 1 / Math.sqrt(seen.get(spot(r, i))!))
    r.total = r.weights.reduce((sum, w) => sum + w, 0)
  }
  const alike = resemblance(words)

  /** 兩列有多像，0 到 1；close 的時候，不一樣的字再看有幾分像。 */
  const likeness = (r: Row, s: Row, close: boolean): number => {
    const size = (r.total + s.total) / 2
    if (!size) return 0.01 // 兩邊都是空白列
    let sum = 0
    for (let i = 0, j = 0; i < r.cols.length && j < s.cols.length; ) {
      const step = r.cols[i]! - s.cols[j]!
      if (!step) {
        if (r.texts[i] === s.texts[j]) sum += r.weights[i]!
        else if (close) sum += alike(r.texts[i]!, s.texts[j]!) * Math.min(r.weights[i]!, s.weights[j]!) * 0.9
      }
      if (step <= 0) i++
      if (step >= 0) j++
    }
    return sum / size
  }

  const walk = (i: number, iEnd: number, j: number, jEnd: number) => {
    while (i < iEnd && j < jEnd && x[i]!.key === y[j]!.key) out.push([i++, j++])
    const tail: Pair[] = []
    while (i < iEnd && j < jEnd && x[iEnd - 1]!.key === y[jEnd - 1]!.key) tail.push([--iEnd, --jEnd])
    if (i < iEnd && j < jEnd) {
      const fixed = anchors(x, y, i, iEnd, j, jEnd)
      for (const [p, q] of fixed) {
        walk(i, p, j, q)
        out.push([p, q])
        ;[i, j] = [p + 1, q + 1]
      }
      if (fixed.length) walk(i, iEnd, j, jEnd)
      else block(i, iEnd, j, jEnd)
    }
    while (tail.length) out.push(tail.pop()!)
  }
  const block = (i: number, iEnd: number, j: number, jEnd: number) => {
    const [n, m] = [iEnd - i, jEnd - j]
    if (n * m > 250_000) {
      for (let k = 0; k < Math.min(n, m); k++) out.push([i + k, j + k]) // 太大，照順序配
      return
    }
    const close = n * m <= 2500 // 小的才逐字比有多像
    const pairs = best(n, m, (p, q) => {
      const score = likeness(x[i + p]!, y[j + q]!, close)
      return score >= enough || score === 0.01 ? score : -1
    })
    out.push(...fillGaps(n, m, pairs).map(([p, q]): Pair => [i + p, j + q]))
  }
  walk(0, x.length, 0, y.length)
  return out
}

/** 兩邊都只出現一次、內容又一樣的列，取前後順序不亂的最長一串。 */
function anchors(x: readonly Row[], y: readonly Row[], i: number, iEnd: number, j: number, jEnd: number): Pair[] {
  const once = (rows: readonly Row[], from: number, to: number) => {
    const at = new Map<string, number>()
    for (let k = from; k < to; k++) if (rows[k]!.cols.length) at.set(rows[k]!.key, at.has(rows[k]!.key) ? -1 : k)
    return at
  }
  const there = once(y, j, jEnd)
  const both: Pair[] = []
  for (const [key, p] of once(x, i, iEnd)) {
    const q = there.get(key)
    if (p >= 0 && q !== undefined && q >= 0) both.push([p, q])
  }
  // 最長遞增：ends[k] 是長度 k+1 的那一串裡，結尾最小的那一個。
  const ends: number[] = []
  const endsAt: number[] = []
  const prev: number[] = []
  both.forEach(([, q], k) => {
    const len = countUpTo(endsAt, q)
    prev[k] = len ? ends[len - 1]! : -1
    ;[ends[len], endsAt[len]] = [k, q]
  })
  const out: Pair[] = []
  for (let k = ends.at(-1) ?? -1; k >= 0; k = prev[k]!) out.push(both[k]!)
  return out.reverse()
}

/** 兩段字有多像：相鄰兩字的重疊，0 到 1。整張表能花的力氣有上限，用完就只看一不一樣。 */
function resemblance(words: readonly string[]): (a: number, b: number) => number {
  let budget = 3_000_000
  const known = new Map<number, Map<string, number>>()
  const pairsOf = (id: number) => {
    let out = known.get(id)
    if (out) return out
    known.set(id, (out = new Map()))
    const letters = [...words[id]!.slice(0, 200)]
    for (let i = 0; i < Math.max(1, letters.length - 1); i++) {
      const two = letters.slice(i, i + 2).join('')
      out.set(two, (out.get(two) ?? 0) + 1)
    }
    return out
  }
  return (a, b) => {
    if (budget <= 0) return 0
    const [p, q] = [pairsOf(a), pairsOf(b)]
    budget -= p.size + q.size
    let [same, all] = [0, 0]
    for (const [two, n] of p) [same, all] = [same + Math.min(n, q.get(two) ?? 0), all + n]
    for (const n of q.values()) all += n
    return (2 * same) / all
  }
}

// ---- 對齊之後的表 ----

/** 把一版的格子搬到對齊之後的位置。欄寬兩版取寬的，兩張才對得起來。 */
function lay(s: Sheet, side: 'before' | 'after', rows: readonly Line[], cols: readonly Line[], other: Sheet): Sheet {
  const place = (lines: readonly Line[], first: number) => new Map(lines.flatMap((l, i) => (l[side] === null ? [] : [[l[side], i + first] as const])))
  const [toRow, toCol] = [place(rows, 1), place(cols, 0)]
  const [rowNumbers, colNumbers] = [[...toRow.keys()], [...toCol.keys()]]
  // 合併的範圍可以蓋到沒有畫出來的列；到畫得出來的最後一列為止。
  const last = (numbers: number[], to: Map<number, number>, n: number) => to.get(numbers[countUpTo(numbers, n) - 1] ?? -1)
  const merges = s.merges.flatMap((m): Merge[] => {
    const [row, col] = [toRow.get(m.row), toCol.get(m.col)]
    const [bottom, right] = [last(rowNumbers, toRow, m.row + m.rows - 1), last(colNumbers, toCol, m.col + m.cols - 1)]
    return row === undefined || col === undefined || bottom === undefined || right === undefined ? [] : [{row, col, rows: bottom - row + 1, cols: right - col + 1}]
  })
  const theirs = side === 'before' ? 'after' : 'before'
  const width = (l: Line) => Math.max(l[side] === null ? 0 : s.widths[l[side]]!, l[theirs] === null ? 0 : other.widths[l[theirs]]!)
  const frozen = (lines: readonly Line[], count: (s: Sheet) => number, first: number) => {
    // 固定幾列幾欄，兩張要一樣：照新的那一版，新的沒有固定才照舊的。
    const [now, old] = side === 'after' ? [s, other] : [other, s]
    const [n, key] = count(now) ? [count(now), 'after' as const] : [count(old), 'before' as const]
    return lines.reduce((most, l, i) => (l[key] !== null && l[key] < n + first ? i + 1 : most), 0)
  }
  return {
    name: s.name,
    frozenRows: frozen(rows, (s) => s.frozenRows, 1),
    frozenCols: frozen(cols, (s) => s.frozenCols, 0),
    widths: cols.map(width),
    rows: s.rows.flatMap((r) => {
      const n = toRow.get(r.n)
      const cells = r.cells.flatMap((c) => (toCol.has(c.c) ? [{...c, c: toCol.get(c.c)!}] : []))
      return n === undefined || !cells.length ? [] : [{n, cells}]
    }),
    merges,
    drawings: [],
    cut: s.cut,
  }
}

/** 合成一張：新的那一版，加上舊的才有的列與欄。清空的格子留著舊的字。 */
function merge(a: Sheet, b: Sheet, rows: readonly Line[], cols: readonly Line[], shift: number): Sheet {
  const [old, now] = [a, b].map((s) => new Map(s.rows.map((r) => [r.n, r.cells]))) as [Map<number, Cell[]>, Map<number, Cell[]>]
  const covered = gridOf(b)
  const inOld = new Set(rows.flatMap((l, i) => (l.after === null ? [i + 1] : [])))
  return {
    ...b,
    name: b.name || a.name,
    rows: rows.flatMap((_, i) => {
      const n = i + 1
      const mine = now.get(n) ?? []
      const has = new Set(mine.map((c) => c.c))
      const theirs = (old.get(n) ?? []).filter((c) => !has.has(c.c) && (inOld.has(n) || cols[c.c]!.after === null || (c.t && !covered.merge({row: n, col: c.c}))))
      const cells = [...mine, ...theirs.map((c) => ({...c, s: (c.s ?? 0) + shift}))].sort((x, y) => x.c - y.c)
      return cells.length ? [{n, cells}] : []
    }),
    merges: [...b.merges, ...a.merges.filter((m) => range(m.rows).every((k) => inOld.has(m.row + k)))],
  }
}

// ---- 列出每一處不同 ----

function listChanges(old: SheetView, now: SheetView, oldStyles: readonly Style[], newStyles: readonly Style[], rows: readonly Line[], cols: readonly Line[]) {
  const texts = (g: Grid, row: number) => new Map(g.cells(row).flatMap((c) => (c.t ? [[c.c, c] as const] : [])))
  const contents = rows.map((_, i) => [texts(old.grid, i + 1), texts(now.grid, i + 1)] as const)
  const hasText = [new Set<number>(), new Set<number>()] as const
  for (const pair of contents) pair.forEach((cells, side) => cells.forEach((_, c) => hasText[side as 0 | 1].add(c)))
  const sign = (was: boolean, is: boolean): {sign?: Sign} => (was === is ? {} : {sign: is ? '+' : '-'})
  // 有沒有「多一列」看的是字：空白列填滿了，和多一列是同一件事；多一列空白不算。
  rows.forEach((l, i) => Object.assign(l, sign(contents[i]![0].size > 0, contents[i]![1].size > 0)))
  cols.forEach((l, c) => Object.assign(l, sign(hasText[0].has(c), hasText[1].has(c))))

  const labelOf = (c: number) => labelAt(now, c) || labelAt(old, c)
  const letter = (c: number) => columnName((cols[c]!.after ?? cols[c]!.before)!)
  const titleOf = (n: number) => (nameAt(now, n) ?? nameAt(old, n))?.t ?? ''
  const both = (was: string | null, is: string | null) => (was === null || is === null || was === is ? (is ?? was)! : `${was} → ${is}`)
  const placeOf = (n: number, c: number) => {
    const [r, l] = [rows[n - 1]!, cols[c]!]
    const name = (row: number | null, col: number | null) => (row === null || col === null ? null : columnName(col) + row)
    return both(name(r.before, l.before), name(r.after, l.after))
  }
  const changes: Change[] = []
  const changed = new Set<string>()

  // 連在一起的列（欄）是同一處。
  const groups = (lines: readonly Line[]) => {
    const out: {sign: Sign; from: number; to: number}[] = []
    lines.forEach((l, i) => {
      if (!l.sign) return
      const last = out.at(-1)
      if (last?.sign === l.sign && last.to === i - 1) last.to = i
      else out.push({sign: l.sign, from: i, to: i})
    })
    return out
  }
  const top = Math.max(now.header ?? old.header ?? 1, 1)
  for (const g of groups(cols)) {
    const names = range(g.to - g.from + 1).map((k) => labelOf(g.from + k) || `${letter(g.from + k)} 欄`)
    changes.push({kind: 'col', sign: g.sign, count: names.length, names, at: {row: top, col: g.from}, where: names[0]!, place: g.from === g.to ? `${letter(g.from)} 欄` : `${letter(g.from)} 到 ${letter(g.to)} 欄`})
  }
  const lead = Math.max(0, now.name >= 0 ? now.name : old.name)
  const byRow = new Map(groups(rows).map((g) => [g.from, g]))
  const bars = [...new Set([...old.bars, ...now.bars])].filter((c) => !cols[c]!.sign).sort((x, y) => x - y)
  const paint = (view: SheetView, styles: readonly Style[], n: number) => {
    const fills = fillsAt({...view, bars}, styles, n)
    return fills.length && fills.every((f) => f && f === fills[0]) ? fills.map(() => undefined) : fills // 整列同一色是底紋
  }
  rows.forEach((l, i) => {
    const n = i + 1
    const g = byRow.get(i)
    if (g) {
      const side = g.sign === '+' ? 'after' : 'before'
      const names = range(g.to - g.from + 1).map((k) => titleOf(n + k))
      const [first, last] = [rows[g.from]![side]!, rows[g.to]![side]!]
      changes.push({kind: 'row', sign: g.sign, count: names.length, names, at: {row: n, col: lead}, where: names[0]!, place: first === last ? `第 ${first} 列` : `第 ${first} 到 ${last} 列`})
    }
    if (l.sign) return
    const [was, is] = contents[i]!
    for (const c of [...new Set([...was.keys(), ...is.keys()])].sort((x, y) => x - y)) {
      const [x, y] = [was.get(c), is.get(c)]
      if (cols[c]!.sign || contentOf(x) === contentOf(y)) continue
      changed.add(cellKey({row: n, col: c}))
      const where = [titleOf(n), labelOf(c) || `${letter(c)} 欄`].filter((t, k, all) => t && (k > 0 || t !== all[1])).join(' · ')
      changes.push({kind: 'cell', at: {row: n, col: c}, where, place: placeOf(n, c), ...(x?.t === y?.t ? {before: linkOf(x) ?? '', after: linkOf(y) ?? '', link: true} : {before: x?.t ?? '', after: y?.t ?? '', link: false})})
    }
    const [p, q] = [paint(old, oldStyles, n), paint(now, newStyles, n)]
    const first = p.findIndex((f, k) => f !== q[k])
    if (first < 0) return
    p.forEach((f, k) => f !== q[k] && changed.add(cellKey({row: n, col: bars[k]!})))
    const ranges = (fills: typeof p) => rangesOf(fills, (k) => labelOf(bars[k]!) || letter(bars[k]!))
    const [from, to] = [ranges(p), ranges(q)]
    changes.push({kind: 'paint', at: {row: n, col: bars[first]!}, where: titleOf(n) || `第 ${l.after ?? l.before} 列`, place: placeOf(n, bars[first]!), before: from, after: from === to ? `${to}（換了顏色）` : to})
  })
  return {changed, changes}
}

// ---- 給畫面用 ----

/** 這一格屬於第幾處不同；不屬於任何一處是 -1。整列多出來的格子算那一列的。 */
export function changeAt({changes, changed}: SheetDiff, {row, col}: At): number {
  const within = (n: number, from: number, count: number) => from <= n && n < from + count
  const own = changes.findIndex((c) => c.kind === 'cell' && c.at.row === row && c.at.col === col)
  if (own >= 0) return own
  if (changed.has(cellKey({row, col}))) return changes.findIndex((c) => c.kind === 'paint' && c.at.row === row)
  const line = changes.findIndex((c) => c.kind === 'row' && within(row, c.at.row, c.count))
  return line >= 0 ? line : changes.findIndex((c) => c.kind === 'col' && within(col, c.at.col, c.count))
}

/** 前後兩段字，把開頭與結尾一樣的部分分開：[一樣, 不同, 一樣]。長的字才找得到改在哪裡。 */
export function splitSame(before: string, after: string): [string, string, string][] {
  const [a, b] = [[...before], [...after]]
  const least = Math.min(a.length, b.length)
  let [head, tail] = [0, 0]
  while (head < least && a[head] === b[head]) head++
  while (tail < least - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) tail++
  return [a, b].map((t) => [t.slice(0, head).join(''), t.slice(head, t.length - tail).join(''), t.slice(t.length - tail).join('')])
}

export type Side = 'before' | 'after' | 'merged'
/** 列號或欄名怎麼寫、要不要標；none 是這一版沒有這一列（欄）。 */
export type Mark = {name: string; sign?: Sign | 'none'}
export type Marks = {
  row: (n: number) => Mark
  col: (c: number) => Mark
  /** 這一列改過的欄。 */
  changed: (n: number) => readonly number[]
  /** 新的那一版已經沒有的字。 */
  gone: (at: At) => boolean
}

export function marksOf({rows, cols, changed, before, after}: SheetDiff, side: Side): Marks {
  const byRow = new Map<number, number[]>()
  for (const key of changed) {
    const [row, col] = key.split(':').map(Number) as [number, number]
    byRow.set(row, [...(byRow.get(row) ?? []), col])
  }
  const markOf = (l: Line | undefined, name: (n: number) => string): Mark => {
    if (!l) return {name: ''}
    const n = side === 'merged' ? (l.after ?? l.before) : l[side]
    if (n === null) return {name: '', sign: 'none'}
    // 多的只標在新的那一版，少的只標在舊的；另一邊就算有這一列，也是空白的。
    return {name: name(n), ...(l.sign && (side === 'merged' || (l.sign === '+') === (side === 'after')) ? {sign: l.sign} : {})}
  }
  return {
    row: (n) => markOf(rows[n - 1], String),
    col: (c) => markOf(cols[c], columnName),
    changed: (n) => byRow.get(n) ?? [],
    gone: (at) => side === 'merged' && !after.at(at)?.t && !!before.at(at)?.t,
  }
}
