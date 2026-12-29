// 試算表裡的圖表：把檔案存好的數字換成一張圖的座標。只排版，不重算公式。資料的樣子見契約的 Chart。
import type {components} from '../api/schema.gen.ts'
import {readableOn} from './branding.ts'

export type Chart = components['schemas']['Chart']
export type Ink = {light: string; dark: string}

const lightGround = '#ffffff'
const darkGround = '#1b1c20' // theme.css 深色的 --color-surface

/** 檔案沒有指定顏色時用的，照順序、不重複。淺色、深色各一組，用色盤檢查工具驗過相鄰兩色色盲也分得出來。 */
const own: readonly Ink[] = [
  {light: '#257de0', dark: '#338ced'},
  {light: '#f47230', dark: '#e76624'},
  {light: '#00b894', dark: '#00a888'},
  {light: '#f2a600', dark: '#d28e05'},
  {light: '#ee7fac', dark: '#e24d8b'},
  {light: '#008a17', dark: '#0aac23'},
  {light: '#6a4ce2', dark: '#9887ef'},
  {light: '#ec4647', dark: '#eb6263'},
]

/** 檔案指定的顏色照用；和底色太接近、看不出來的才調。 */
const inkOf = (color: string): Ink => ({light: readableOn(color, lightGround, 1.6), dark: readableOn(color, darkGround, 3)})

export const kindName = ({kind, stack}: Pick<Chart, 'kind' | 'stack'>): string =>
  ({column: '長條圖', bar: '橫條圖', line: '折線圖', area: '面積圖', pie: '圓餅圖'})[kind] + (stack === 'sum' ? '（堆疊）' : stack === 'share' ? '（堆疊成百分比）' : '')

const seriesName = (chart: Chart, s: number) => chart.series[s]!.name || `數列 ${s + 1}`

/** 圖例上的一項。圓餅是一塊，其他是一組。 */
export type Entry = {text: string; ink: Ink}

/** 每一組的顏色；看不見的那幾組不占顏色。 */
function seriesInks(chart: Chart): Ink[] {
  let n = 0
  return chart.series.map((s) => (s.color ? inkOf(s.color) : own[(s.hidden ? 0 : n++) % own.length]!))
}

const sliceInks = (chart: Chart): Ink[] => chart.categories.map((_, i) => (chart.series[0]!.colors?.[i] ? inkOf(chart.series[0]!.colors[i]!) : own[i % own.length]!))

/** 分得出是哪一組、哪一塊用的；只有一組就不用。 */
export function entriesOf(chart: Chart): Entry[] {
  if (chart.kind === 'pie') {
    const inks = sliceInks(chart)
    const sum = total(chart)
    return chart.categories.map((c, i) => ({text: `${c || `第 ${i + 1} 塊`} ${shareText((chart.series[0]!.values[i] ?? 0) / sum)}`, ink: inks[i]!}))
  }
  const inks = seriesInks(chart)
  const shown = chart.series.flatMap((s, i) => (s.hidden ? [] : [{text: seriesName(chart, i), ink: inks[i]!}]))
  return shown.length > 1 ? shown : []
}

const total = (chart: Chart) => chart.series[0]!.values.reduce<number>((sum, v) => sum + (v ?? 0), 0)
const shareText = (part: number) => `${Number((part * 100).toFixed(1))}%`

/** 一個數字怎麼寫。去掉電腦存小數留下的尾巴（0.30000000000000004）。 */
export function numberText(value: number, percent = false): string {
  const v = Number((percent ? value * 100 : value).toPrecision(12)) + 0 // 加零：−0 寫成 0
  return v.toLocaleString('en-US', {maximumFractionDigits: 10}) + (percent ? '%' : '')
}

/** 圖表的數字，一個類別一列。圖上看不出確切的數字，這裡看得到。 */
export function tableOf(chart: Chart): {heads: {text: string; ink?: Ink}[]; rows: {name: string; ink?: Ink; values: string[]}[]} {
  const pie = chart.kind === 'pie'
  const inks = pie ? sliceInks(chart) : seriesInks(chart)
  const shown = chart.series.flatMap((s, i) => (s.hidden ? [] : [{...s, i}]))
  return {
    heads: shown.map(({i}) => ({text: chart.series[i]!.name || (shown.length > 1 ? seriesName(chart, i) : chart.valueTitle || '數值'), ...(pie ? {} : {ink: inks[i]!})})),
    rows: chart.categories.map((name, i) => ({
      name: name || String(i + 1),
      ...(pie ? {ink: inks[i]!} : {}),
      values: shown.map((s) => (s.values[i] === null || s.values[i] === undefined ? '' : numberText(s.values[i], chart.percent))),
    })),
  }
}

// ---- 刻度 ----

export type Scale = {min: number; max: number; ticks: number[]}

/** 整齊的刻度，最多 most 條左右。檔案有指定頭尾就照檔案的；頭尾近到分不出刻度時，往上撐開到分得出來。 */
export function scaleOf(low: number, high: number, fixed: {min?: number; max?: number}, most: number): Scale {
  let lo = fixed.min ?? low
  let hi = fixed.max ?? high
  // 刻度只寫得出 12 位數字。範圍相對於數字本身太小的話，刻度會一樣，再小下去連數都數不到底。
  const least = Math.max(Math.abs(lo) * 1e-9, Math.abs(hi) * 1e-9, 1e-300)
  if (hi - lo <= least) [lo, hi] = fixed.max !== undefined && fixed.min === undefined ? [hi - Math.max(1, least), hi] : [lo, lo + Math.max(1, least)]
  const rough = (hi - lo) / Math.max(most, 1)
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 5, 10].map((n) => n * power).find((n) => n >= rough * 0.999)!
  const min = fixed.min ?? Math.floor(lo / step + 1e-9) * step
  const max = fixed.max ?? Math.ceil(hi / step - 1e-9) * step
  const ticks: number[] = []
  for (let n = Math.ceil(min / step - 1e-9); n * step <= max + step * 1e-9; n++) ticks.push(Number((n * step).toPrecision(12)))
  return {min, max, ticks}
}

/** 刻度上的字：大的數字用萬、億，才放得下。 */
export function tickText(value: number, ticks: readonly number[], percent = false): string {
  const most = Math.max(...ticks.map(Math.abs))
  const step = ticks.length > 1 ? ticks[1]! - ticks[0]! : most
  if (percent || value === 0) return numberText(value, percent)
  for (const [unit, name] of [[1e12, '兆'], [1e8, '億'], [1e4, '萬']] as const) if (step >= unit / 10 && most >= unit) return numberText(value / unit) + name
  return numberText(value)
}

// ---- 每個數字從哪裡到哪裡 ----

type Span = {from: number; to: number}

/** 疊起來的從下面那組的頂端開始；疊成百分比的先換成占比。沒有數字的地方是 null。 */
export function spansOf(chart: Chart): (Span | null)[][] {
  const bars = chart.kind === 'column' || chart.kind === 'bar'
  if (!chart.stack) return chart.series.map((s) => s.values.map((v) => (v === null ? null : {from: 0, to: v})))
  const up = chart.categories.map(() => 0)
  const down = chart.categories.map(() => 0)
  const whole = chart.categories.map((_, i) => (chart.stack === 'share' ? chart.series.reduce((sum, s) => sum + Math.abs(s.values[i] ?? 0), 0) || 1 : 1))
  return chart.series.map((s) =>
    s.values.map((v, i) => {
      if (v === null && bars) return null
      const n = (v ?? 0) / whole[i]!
      const pile = bars && n < 0 ? down : up // 長條往上、往下各疊各的；線與面積就是累加
      const from = pile[i]!
      pile[i] = from + n
      return {from, to: pile[i]!}
    }),
  )
}

function rangeOf(chart: Chart, spans: (Span | null)[][]): [low: number, high: number] {
  const ends = spans.flat().flatMap((s) => (s ? [s.to] : []))
  let [low, high] = [Infinity, -Infinity]
  for (const n of ends) [low, high] = [Math.min(low, n), Math.max(high, n)]
  if (low > high) return [0, 1]
  // 長條與面積從零開始，長短才比得出來；折線的數字都擠在一起時才不從零開始。
  if (chart.kind !== 'line' || chart.stack || low < 0 || high - low > high / 6) return [Math.min(0, low), Math.max(0, high)]
  return [low, high]
}

// ---- 一張圖 ----

export type Point = {x: number; y: number}
type Side = 'top' | 'bottom' | 'left' | 'right'
export type Shape = {ink: Ink; hint: string} & (
  | {kind: 'bar'; x: number; y: number; width: number; height: number; round: Side | null}
  | {kind: 'line'; points: Point[]}
  /** size 是 0 的看不見，只給滑鼠停留用：點太密，或面積圖。 */
  | {kind: 'dot'; at: Point; size: number}
  | {kind: 'area'; points: Point[]; base: Point[]; soft: boolean}
  | {kind: 'slice'; center: Point; radius: number; from: number; to: number}
)
export type Words = Point & {text: string; anchor: 'start' | 'middle' | 'end'; strong?: boolean}
export type Figure = {
  words: Words[]
  /** 圖例：色塊的左上角與字。 */
  legend: (Point & Entry)[]
  /** 畫圖的範圍；shapes 與 lines 的座標從它的左上角算起，超出去的裁掉。 */
  plot: {x: number; y: number; width: number; height: number}
  lines: {from: Point; to: Point; zero: boolean}[]
  shapes: Shape[]
}

export const fontSize = 12
const rowHeight = 17
const swatch = 10

/** 字大約多寬：中日韓一個字寬，其他的六成。 */
export const widthOf = (text: string): number => [...text].reduce((sum, c) => sum + (c > '\u2e7f' ? 1 : 0.6), 0) * fontSize

/** 放不下就截短。 */
export function fit(text: string, room: number): string {
  if (widthOf(text) <= room) return text
  const letters = [...text]
  while (letters.length && widthOf(letters.join('') + '…') > room) letters.pop()
  return letters.length ? letters.join('').trimEnd() + '…' : ''
}

/** 圖例排成幾列；rows 列放不下的最後一項改寫「還有 N 項」。 */
function legendOf(entries: readonly Entry[], left: number, width: number, rows: number): {items: (Point & Entry)[]; rows: number; more: number} {
  const items: (Point & Entry)[] = []
  let [x, row] = [0, 0]
  for (const [i, e] of entries.entries()) {
    const text = fit(e.text, Math.min(width - swatch - 5, 180))
    const wide = swatch + 5 + widthOf(text)
    if (x > 0 && x + wide > width) [x, row] = [0, row + 1]
    if (row >= rows) return {items, rows, more: entries.length - i}
    items.push({x: left + x, y: row * rowHeight, text, ink: e.ink})
    x += wide + 14
  }
  return {items, rows: entries.length ? row + 1 : 0, more: 0}
}

/** 把圖表排進寬 width、高 height 的範圍。whole 是圖例要不要全部列出來（放大看的時候）。 */
export function figureOf(chart: Chart, width: number, height: number, whole = false): Figure {
  const pad = 8
  const out: Figure = {words: [], legend: [], plot: {x: pad, y: pad, width: 0, height: 0}, lines: [], shapes: []}
  const tiny = width < 130 || height < 90
  let [top, bottom] = [pad, height - pad]
  if (chart.title && !tiny) {
    out.words.push({x: pad, y: top + fontSize, text: fit(chart.title, width - 2 * pad), anchor: 'start', strong: true})
    top += rowHeight + 4
  }
  const entries = entriesOf(chart)
  const beside = chart.kind === 'pie' && !tiny && width > height * 1.5 // 圓餅旁邊有空位，圖例放右邊
  if (entries.length && !tiny && !beside) {
    const room = whole ? Infinity : Math.max(1, Math.floor((bottom - top) / rowHeight / 4))
    const {items, rows, more} = legendOf(entries, pad, width - 2 * pad, room)
    bottom -= rows * rowHeight
    out.legend = items.map((e) => ({...e, y: bottom + e.y + 5}))
    if (more) moreOf(out, more)
    bottom -= 4
  }
  if (chart.kind === 'pie') {
    const size = Math.max(0, Math.min(bottom - top, beside ? width * 0.55 : width - 2 * pad))
    out.plot = {x: beside ? pad : (width - size) / 2, y: top + (bottom - top - size) / 2, width: size, height: size}
    if (beside) {
      const x = pad + size + 14
      const room = Math.max(1, Math.floor((bottom - top) / rowHeight))
      const shown = entries.length > room ? entries.slice(0, room - 1) : entries
      const start = top + Math.max(0, (bottom - top - Math.min(entries.length, room) * rowHeight) / 2)
      out.legend = shown.map((e, i) => ({x, y: start + i * rowHeight + 3, text: fit(e.text, width - x - swatch - 5 - pad), ink: e.ink}))
      if (shown.length < entries.length) out.words.push({x, y: start + shown.length * rowHeight + 12, text: `還有 ${entries.length - shown.length} 項`, anchor: 'start'})
    }
    out.shapes = slicesOf(chart, size)
    return out
  }
  axes(chart, out, {left: pad, right: width - pad, top, bottom}, tiny)
  return out
}

/** 放大看的時候要多高，才每一項都看得清楚。 */
export function heightFor(chart: Chart, width: number): number {
  const legend = legendOf(entriesOf(chart), 0, width - 16, Infinity).rows * rowHeight
  const shown = chart.stack ? 1 : chart.series.length
  return legend + (chart.kind === 'bar' ? Math.min(Math.max(220, 80 + chart.categories.length * Math.max(20, 10 * shown + 6)), 640) : 240)
}

/** 圖例放不下時，最後一項的位置改寫還有幾項。 */
function moreOf(out: Figure, more: number) {
  const last = out.legend.pop()
  if (last) out.words.push({x: last.x, y: last.y + 9, text: `還有 ${more + 1} 項`, anchor: 'start'})
}

function slicesOf(chart: Chart, size: number): Shape[] {
  const inks = sliceInks(chart)
  const sum = total(chart)
  let at = 0
  return chart.categories.flatMap((c, i): Shape[] => {
    const part = (chart.series[0]!.values[i] ?? 0) / sum
    if (!part) return []
    const from = at
    at += part
    return [{kind: 'slice', center: {x: size / 2, y: size / 2}, radius: size / 2, from, to: at, ink: inks[i]!, hint: `${c}：${numberText(chart.series[0]!.values[i]!, chart.percent)}（${shareText(part)}）`}]
  })
}

/** 有座標軸的圖。橫條圖的數值軸在下面，其他的在左邊。 */
function axes(chart: Chart, out: Figure, box: {left: number; right: number; top: number; bottom: number}, tiny: boolean) {
  const flat = chart.kind === 'bar'
  const spans = spansOf(chart)
  const [low, high] = rangeOf(chart, spans)
  const percent = chart.percent || chart.stack === 'share'
  const names = chart.categories
  const longest = Math.min(Math.max(...names.slice(0, 500).map(widthOf)), 130)
  let {left, right, top, bottom} = box
  if (!tiny) {
    const [above, below] = flat ? [chart.categoryTitle, chart.valueTitle] : [chart.valueTitle, chart.categoryTitle]
    if (above) {
      out.words.push({x: left, y: top + fontSize - 1, text: fit(above, right - left), anchor: 'start'})
      top += rowHeight
    }
    if (below) {
      out.words.push({x: (left + right) / 2, y: bottom - 3, text: fit(below, right - left), anchor: 'middle'})
      bottom -= rowHeight
    }
    bottom -= rowHeight // 下面那一排：類別的名稱，或橫條圖的刻度
    top += 5
  }
  const scale = scaleOf(low, high, chart, flat ? Math.min(6, (right - left) / 90) : Math.min(6, (bottom - top) / 32))
  const ticks = scale.ticks.map((t) => tickText(t, scale.ticks, percent))
  if (!tiny) {
    left += flat ? Math.min(longest, (right - left) * 0.4) + 6 : Math.max(0, ...ticks.map(widthOf)) + 6
    if (flat) right -= Math.min(12, widthOf(ticks.at(-1) ?? '') / 2)
  }
  const plot = (out.plot = {x: left, y: top, width: Math.max(1, right - left), height: Math.max(1, bottom - top)})
  const long = flat ? plot.height : plot.width
  const deep = flat ? plot.width : plot.height
  // 數值在數值軸上的位置，類別在類別軸上的位置。
  const value = (v: number) => {
    const at = ((v - scale.min) / (scale.max - scale.min)) * deep
    return flat ? at : deep - at
  }
  const band = long / names.length
  const place = (i: number) => (chart.backwards ? names.length - 1 - i : i)
  const middle = (i: number) => (chart.kind === 'area' && names.length > 1 ? (place(i) / (names.length - 1)) * long : (place(i) + 0.5) * band)

  let written = -Infinity // 橫條圖的刻度字寫到哪裡了；疊得到前一個的就不寫
  scale.ticks.forEach((t, i) => {
    const at = value(t)
    out.lines.push(flat ? {from: {x: at, y: 0}, to: {x: at, y: deep && long}, zero: t === 0} : {from: {x: 0, y: at}, to: {x: long, y: at}, zero: t === 0})
    if (tiny) return
    if (!flat) return void out.words.push({x: left - 6, y: top + at + 4, text: ticks[i]!, anchor: 'end'})
    const half = widthOf(ticks[i]!) / 2
    if (at - half < written + 4) return
    written = at + half
    out.words.push({x: left + at, y: bottom + 13, text: ticks[i]!, anchor: 'middle'})
  })
  if (!tiny) {
    // 名稱擠不下就每隔幾個寫一個。
    const every = Math.max(1, Math.ceil(flat ? 15 / band : (Math.min(longest, 84) + 8) / band))
    for (let i = 0; i < names.length; i += every)
      out.words.push(
        flat
          ? {x: left - 6, y: top + middle(i) + 4, text: fit(names[i]!, left - box.left - 6), anchor: 'end'}
          : {x: left + middle(i), y: bottom + 14, text: fit(names[i]!, Math.max(band * every - 6, 24)), anchor: chart.kind === 'area' && names.length > 1 && place(i) === 0 ? 'start' : chart.kind === 'area' && names.length > 1 && place(i) === names.length - 1 ? 'end' : 'middle'},
      )
  }

  const inks = seriesInks(chart)
  const hint = (s: number, i: number) => `${[names[i], chart.series.length > 1 || chart.series[s]!.name ? seriesName(chart, s) : ''].filter(Boolean).join(' · ')}：${numberText(chart.series[s]!.values[i] ?? 0, chart.percent)}`
  if (chart.kind === 'column' || chart.kind === 'bar') {
    const slots = chart.stack ? 1 : chart.series.length
    const room = Math.min(24, (band * 0.72) / slots)
    const gap = slots > 1 && room >= 6 ? 2 : 0
    const start = Math.min(Math.max(scale.min, 0), scale.max)
    chart.series.forEach((series, s) => {
      if (series.hidden) return
      const slot = chart.backwards ? slots - 1 - s : s
      spans[s]!.forEach((span, i) => {
        if (!span || span.to === span.from) return
        const [a, b] = [value(chart.stack ? span.from : start), value(span.to)]
        // 疊起來的兩段之間留一點底色，才看得出是兩段。
        const seam = chart.stack && Math.abs(b - a) > 4 && spans.some((other, o) => o < s && !chart.series[o]!.hidden && other[i]?.to === span.from) ? 2 : 0
        const near = a < b ? a + seam : a - seam
        const across = middle(i) + (chart.stack ? -room / 2 : (slot - slots / 2) * room + gap / 2)
        const last = !chart.stack || !spans.some((other, o) => o > s && !chart.series[o]!.hidden && other[i] && other[i].to !== other[i].from && Math.sign(other[i].to - other[i].from) === Math.sign(span.to - span.from))
        const [from, size] = [Math.min(near, b), Math.abs(b - near)]
        const thick = Math.max(0.5, room - gap)
        const ink = series.colors?.[i] ? inkOf(series.colors[i]) : inks[s]!
        out.shapes.push({
          kind: 'bar',
          ...(flat ? {x: from, y: across, width: size, height: thick} : {x: across, y: from, width: thick, height: size}),
          round: !last ? null : flat ? (b > a ? 'right' : 'left') : b < a ? 'top' : 'bottom',
          ink,
          hint: hint(s, i),
        })
      })
    })
    return
  }
  chart.series.forEach((series, s) => {
    if (series.hidden) return
    const ink = inks[s]!
    let points: (Point & {base: number})[] = []
    const dots: (Shape & {kind: 'dot'})[] = []
    const end = () => {
      const [only] = points
      if (points.length === 1 && chart.kind === 'line') dots.at(-1)!.size = 6 // 前後都沒有數字，連不成線
      else if (only) {
        const line = points.length > 1 ? points : [{...only, x: 0}, {...only, x: long}] // 只有一個數字的面積，畫滿整個寬度
        const top = line.map(({x, y}) => ({x, y}))
        const about = {ink, hint: seriesName(chart, s)}
        if (chart.kind === 'area') out.shapes.push({kind: 'area', points: top, base: line.map(({x, base}) => ({x, y: base})), soft: !chart.stack, ...about})
        if (chart.kind === 'line' || !chart.stack) out.shapes.push({kind: 'line', points: top, ...about})
      }
      points = []
    }
    spans[s]!.forEach((span, i) => {
      if (!span) return end()
      const at = {x: middle(i), y: value(span.to)}
      points.push({...at, base: value(chart.stack ? span.from : Math.min(Math.max(scale.min, 0), scale.max))})
      dots.push({kind: 'dot', at, size: chart.kind === 'line' && band >= 14 ? 6 : 0, ink, hint: hint(s, i)})
    })
    end()
    out.shapes.push(...dots)
  })
}

const n = (v: number) => String(Math.round(v * 100) / 100)
const at = ({x, y}: Point) => `${n(x)} ${n(y)}`

/** 一個形狀的 SVG 路徑。 */
export function pathOf(shape: Shape): string {
  switch (shape.kind) {
    case 'bar': {
      const {x, y, width: w, height: h, round} = shape
      const upright = round === 'top' || round === 'bottom'
      const r = round ? Math.min(4, (upright ? w : h) / 2, upright ? h : w) : 0
      const [tl, tr, br, bl] = [round === 'top' || round === 'left', round === 'top' || round === 'right', round === 'bottom' || round === 'right', round === 'bottom' || round === 'left'].map((on) => (on ? r : 0)) as [number, number, number, number]
      const turn = (r: number, x: number, y: number) => (r ? `a${n(r)} ${n(r)} 0 0 1 ${n(x)} ${n(y)}` : '')
      return `M${n(x + tl)} ${n(y)}h${n(w - tl - tr)}${turn(tr, tr, tr)}v${n(h - tr - br)}${turn(br, -br, br)}h${n(-(w - br - bl))}${turn(bl, -bl, -bl)}v${n(-(h - bl - tl))}${turn(tl, tl, -tl)}z`
    }
    case 'line':
      return 'M' + shape.points.map(at).join('L')
    case 'dot':
      return `M${at(shape.at)}h0`
    case 'area':
      return 'M' + [...shape.points, ...[...shape.base].reverse()].map(at).join('L') + 'z'
    case 'slice': {
      const {center: c, radius: r, from, to} = shape
      const on = (turn: number) => ({x: c.x + r * Math.sin(turn * 2 * Math.PI), y: c.y - r * Math.cos(turn * 2 * Math.PI)})
      // 一整圈的弧起點和終點相同，什麼都畫不出來，分兩半畫。
      if (to - from > 0.9999) return `M${at(on(0))}A${n(r)} ${n(r)} 0 1 1 ${at(on(0.5))}A${n(r)} ${n(r)} 0 1 1 ${at(on(0))}z`
      return `M${at(c)}L${at(on(from))}A${n(r)} ${n(r)} 0 ${to - from > 0.5 ? 1 : 0} 1 ${at(on(to))}z`
    }
  }
}
