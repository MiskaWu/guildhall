import {describe, expect, it} from 'vitest'
import {contrastRatio} from './branding.ts'
import {entriesOf, figureOf, fit, heightFor, kindName, numberText, pathOf, scaleOf, spansOf, tableOf, tickText, widthOf, type Chart, type Shape} from './chart.ts'

const chart = (kind: Chart['kind'], values: (number | null)[][], more: Partial<Chart> = {}): Chart => ({
  kind,
  categories: values[0]!.map((_, i) => `第${i + 1}項`),
  series: values.map((v, i) => ({name: `組${i + 1}`, values: v})),
  ...more,
})
const round = (n: number) => Math.round(n * 10) / 10
const bars = (c: Chart, w = 400, h = 300) => {
  const f = figureOf(c, w, h)
  return {...f, bars: f.shapes.filter((s) => s.kind === 'bar')}
}
/** 長條的兩端換回數值，用刻度線當尺。 */
const values = (c: Chart) => {
  const f = bars(c)
  const flat = c.kind === 'bar'
  const texts = f.words.filter((w) => /^-?[\d.,]+%?$/.test(w.text)).map((w) => Number(w.text.replace(/[,%]/g, '')))
  const at = f.lines.map((l) => (flat ? l.from.x : l.from.y))
  const per = (texts[1]! - texts[0]!) / (at[1]! - at[0]!)
  const value = (p: number) => round(texts[0]! + (p - at[0]!) * per)
  return f.bars.map((b) => (flat ? [value(b.x), value(b.x + b.width)] : [value(b.y + b.height), value(b.y)]))
}

describe('刻度', () => {
  it('從整齊的數字到整齊的數字，把資料包進去', () => {
    expect(scaleOf(0, 300, {}, 5)).toEqual({min: 0, max: 300, ticks: [0, 100, 200, 300]})
    expect(scaleOf(-3, 12.5, {}, 5)).toEqual({min: -5, max: 15, ticks: [-5, 0, 5, 10, 15]})
    expect(scaleOf(0, 0.62, {}, 5)).toEqual({min: 0, max: 0.8, ticks: [0, 0.2, 0.4, 0.6, 0.8]})
    expect(scaleOf(0, 1, {}, 5).max).toBe(1) // 剛好一百趴時不多留一格
  })
  it('檔案指定頭尾就照檔案的，刻度只放在範圍裡', () => {
    expect(scaleOf(0, 300, {min: 50, max: 170}, 4)).toEqual({min: 50, max: 170, ticks: [50, 100, 150]})
    expect(scaleOf(0, 3, {min: 10}, 4)).toMatchObject({min: 10, max: 11})
    expect(scaleOf(0, 3, {max: -10}, 4)).toMatchObject({min: -11, max: -10})
    expect(scaleOf(0, 0, {}, 4)).toMatchObject({min: 0, max: 1})
  })
  it('再怎麼極端的數字，刻度都數得完，不會讓頁面卡死', () => {
    const sizes = [0, 5e-324, 1e-320, 1e-300, 1e-9, 0.05, 1, 3, 1e4, 1e9, 1e12, 1e14, 9e14, 999999999999999]
    const signed = sizes.flatMap((n) => [n, -n])
    // 上限是「檔案能指定的範圍」與「資料」各種排列；停不下來的話，這裡會先把記憶體用完。
    for (const low of signed)
      for (const wide of sizes)
        for (const fixed of [{}, {min: low}, {max: low}, {min: low, max: low + wide || undefined}]) {
          if (fixed.min !== undefined && fixed.max !== undefined && fixed.min >= fixed.max) continue // 伺服器不會送出這種
          const {min, max, ticks} = scaleOf(low, low + wide, fixed, 5)
          const said = JSON.stringify({low, wide, fixed, min, max})
          expect(max, said).toBeGreaterThan(min)
          expect(ticks.length, said).toBeLessThanOrEqual(12)
          expect(ticks.every(Number.isFinite), said).toBe(true)
        }
    // 分不出刻度時往上撐開，刻度寫得出不同的數字。
    expect(new Set(scaleOf(1e14, 1e14 + 0.05, {}, 5).ticks).size).toBeGreaterThan(2)
    expect(scaleOf(0, 1, {min: 999999999999999, max: 999999999999999.1}, 5)).toMatchObject({min: 999999999999999})
  })
  it('大的數字用萬、億；百分比、小數照寫', () => {
    expect([0, 50_000, 100_000].map((n, _, all) => tickText(n, all))).toEqual(['0', '5萬', '10萬'])
    expect([0, 2e8, 4e8].map((n, _, all) => tickText(n, all))).toEqual(['0', '2億', '4億'])
    expect([9000, 9500, 10_000].map((n, _, all) => tickText(n, all))).toEqual(['9,000', '9,500', '10,000'])
    expect([0, 0.5].map((n, _, all) => tickText(n, all, true))).toEqual(['0%', '50%'])
    expect([numberText(0.1 + 0.2), numberText(1234567.891), numberText(0.07, true), numberText(-0)]).toEqual(['0.3', '1,234,567.891', '7%', '0'])
  })
})

describe('長條與橫條', () => {
  it('長短等於數值，從零開始；負的往另一邊', () => {
    expect(values(chart('column', [[120, 60, -30]]))).toEqual([[0, 120], [0, 60], [-30, 0]])
    expect(values(chart('bar', [[120, 60, -30]]))).toEqual([[0, 120], [0, 60], [-30, 0]])
    expect(values(chart('column', [[100, 101, 102]]))).toEqual([[0, 100], [0, 101], [0, 102]]) // 數字都很接近也不能從 100 開始
  })
  it('疊起來：接著下面那組的頂端，正的負的各疊各的，看不見的一樣占位置', () => {
    const c = chart('column', [[1, -1], [2, -2], [3, 3]], {stack: 'sum'})
    expect(spansOf(c)).toEqual([[{from: 0, to: 1}, {from: 0, to: -1}], [{from: 1, to: 3}, {from: -1, to: -3}], [{from: 3, to: 6}, {from: 0, to: 3}]])
    const gantt = chart('bar', [[5, 8], [2, 4]], {stack: 'sum'})
    gantt.series[0]!.hidden = true
    expect(values(gantt)).toEqual([[5, 7], [8, 12]])
    expect(entriesOf(gantt)).toEqual([])
  })
  it('疊成百分比：每一條都是整條，占比照絕對值算', () => {
    expect(spansOf(chart('column', [[1, 0], [3, 0]], {stack: 'share'}))).toEqual([[{from: 0, to: 0.25}, {from: 0, to: 0}], [{from: 0.25, to: 1}, {from: 0, to: 0}]])
    expect(bars(chart('column', [[1, 2], [3, 5]], {stack: 'share'})).words.map((w) => w.text)).toContain('100%')
  })
  it('並排的順序：第一項在左邊（橫條在上面）；檔案說反過來就反過來', () => {
    const order = (c: Chart) => bars(c).bars.map((b) => [c.kind === 'bar' ? b.y : b.x, b.hint] as const).sort((a, b) => a[0] - b[0]).map(([, hint]) => hint)
    const straight = ['第1項 · 組1：1', '第1項 · 組2：3', '第2項 · 組1：2', '第2項 · 組2：4']
    for (const kind of ['column', 'bar'] as const) {
      expect(order(chart(kind, [[1, 2], [3, 4]]))).toEqual(straight)
      expect(order(chart(kind, [[1, 2], [3, 4]], {backwards: true}))).toEqual([...straight].reverse())
    }
  })
  it('長條不重疊、不超過 24 寬、都在圖裡；空的不畫', () => {
    for (const n of [1, 3, 40]) {
      const f = bars(chart('column', [Array(n).fill(5), Array(n).fill(7)]))
      const sorted = [...f.bars].sort((a, b) => a.x - b.x)
      sorted.forEach((b, i) => {
        expect(b.width).toBeLessThanOrEqual(24)
        expect(b.x).toBeGreaterThanOrEqual(i ? sorted[i - 1]!.x + sorted[i - 1]!.width - 0.01 : 0)
      })
      expect(sorted.at(-1)!.x + sorted.at(-1)!.width).toBeLessThanOrEqual(f.plot.width)
    }
    expect(bars(chart('column', [[1, null, 0]])).bars).toHaveLength(1)
  })
})

describe('折線與面積', () => {
  const lines = (c: Chart) => figureOf(c, 400, 300).shapes
  it('缺的數字斷開，不連過去；前後都沒有的那一點自己畫一個點', () => {
    const shapes = lines(chart('line', [[1, 2, null, 4, null, 6, 7]], {categories: Array(7).fill('x')}))
    expect(shapes.filter((s) => s.kind === 'line').map((s) => s.points.length)).toEqual([2, 2])
    expect(shapes.filter((s) => s.kind === 'dot')).toHaveLength(5)
    const dense = lines(chart('line', [[...Array(99).fill(1), null, 5, null]]))
    expect(dense.filter((s) => s.kind === 'dot' && s.size)).toHaveLength(1) // 很密時只有孤單的那點看得到
  })
  it('數字都擠在一起時不從零開始；面積一定從零開始', () => {
    const labels = (c: Chart) => figureOf(c, 400, 300).words.map((w) => w.text)
    expect(labels(chart('line', [[1000, 1010]]))).not.toContain('0')
    expect(labels(chart('line', [[1000, 1010]], {stack: 'sum'}))).toContain('0')
    expect(labels(chart('line', [[100, 1010]]))).toContain('0')
    expect(labels(chart('area', [[1000, 1010]]))).toContain('0')
  })
  it('疊起來的面積，下緣就是下面那組的上緣；從最左畫到最右', () => {
    const f = figureOf(chart('area', [[1, 2, 3], [4, 5, 6]], {stack: 'sum'}), 400, 300)
    const [low, high] = f.shapes.filter((s) => s.kind === 'area')
    expect(high!.base).toEqual(low!.points)
    expect([low!.points[0]!.x, low!.points.at(-1)!.x]).toEqual([0, f.plot.width])
    const one = figureOf(chart('area', [[5]]), 400, 300)
    expect(one.shapes.filter((s) => s.kind === 'area')[0]!.points.map((p) => p.x)).toEqual([0, one.plot.width])
  })
})

describe('圓餅', () => {
  it('每一塊的角度等於占比，圖例寫名稱與占比；零的不畫', () => {
    const c = chart('pie', [[1, 0, 3, null]], {categories: ['甲', '乙', '丙', '']})
    const slices = figureOf(c, 300, 300).shapes.filter((s) => s.kind === 'slice')
    expect(slices.map((s) => [s.from, s.to, s.hint])).toEqual([[0, 0.25, '甲：1（25%）'], [0.25, 1, '丙：3（75%）']])
    expect(entriesOf(c).map((e) => e.text)).toEqual(['甲 25%', '乙 0%', '丙 75%', '第 4 塊 0%'])
  })
  it('只有一塊時是一整個圓，不是什麼都沒有', () => {
    const [whole] = figureOf(chart('pie', [[7]]), 300, 300).shapes
    expect(pathOf(whole!).match(/A/g)).toHaveLength(2)
  })
})

describe('顏色', () => {
  it('檔案有指定就照用，太接近底色才調；沒有指定的照順序，看不見的不占', () => {
    const c = chart('column', [[1], [1], [1]])
    c.series[0]!.hidden = true
    const own = entriesOf(c)
    expect(own.map((e) => e.ink.light)).toEqual(['#257de0', '#f47230'])
    c.series = c.series.map((s, i) => ({...s, hidden: false, color: ['#336699', '#ffffee', '#000000'][i]!}))
    const [mid, pale, black] = entriesOf(c).map((e) => e.ink)
    expect(mid!.light).toBe('#336699')
    expect(contrastRatio(pale!.light, '#ffffff')).toBeGreaterThanOrEqual(1.6)
    expect(contrastRatio(black!.dark, '#1b1c20')).toBeGreaterThanOrEqual(3)
    expect(black!.light).toBe('#000000')
  })
  it('單獨上色的那一條用自己的顏色', () => {
    const c = chart('column', [[1, 2]])
    c.series[0] = {...c.series[0]!, color: '#336699', colors: ['', '#cc0000']}
    expect(bars(c).bars.map((b) => b.ink.light)).toEqual(['#336699', '#cc0000'])
  })
})

describe('排版', () => {
  const overlap = (a: number[], b: number[]) => a[0]! < b[1]! && b[0]! < a[1]!
  const sizes = [[400, 260], [240, 160], [131, 91], [800, 200], [60, 40], [1, 1]] as const
  const kinds: Chart[] = [
    chart('column', [[1, 2, 3], [4, 5, 6]], {title: '一個不短的標題，寫這張圖在講什麼', valueTitle: '人數', categoryTitle: '月份'}),
    chart('bar', [Array(30).fill(123456)], {categories: Array(30).fill('很長很長很長很長很長的名稱'), title: '標題', valueTitle: '人數', categoryTitle: '月份'}),
    chart('line', [Array(200).fill(0.5)], {percent: true}),
    chart('area', [[1, 2], [2, 3]], {stack: 'share', title: '標題'}),
    chart('pie', [Array(20).fill(1)], {title: '標題'}),
  ]
  it('任何大小都不出邊界、沒有算不出來的座標，同一行的字不重疊', () => {
    for (const c of kinds)
      for (const [w, h] of sizes) {
        const f = figureOf(c, w, h)
        const name = `${c.kind} ${w}×${h}`
        expect(f.shapes.map(pathOf).join(''), name).not.toMatch(/NaN|Infinity/)
        const spans = f.words.map((t) => {
          const wide = widthOf(t.text)
          const left = t.anchor === 'start' ? t.x : t.anchor === 'end' ? t.x - wide : t.x - wide / 2
          return [left, left + wide, t.y]
        })
        for (const [i, s] of spans.entries()) {
          expect(s[0], `${name} ${f.words[i]!.text}`).toBeGreaterThanOrEqual(-1)
          expect(s[1], `${name} ${f.words[i]!.text}`).toBeLessThanOrEqual(w + 1)
          expect(s[2]).toBeLessThanOrEqual(h)
          for (const other of spans.slice(i + 1)) if (other[2] === s[2]) expect(overlap(s, other), `${name} ${f.words[i]!.text}`).toBe(false)
        }
        for (const e of f.legend) expect([e.x >= 0, e.x + 15 + widthOf(e.text) <= w + 1, e.y + 10 <= h], `${name} 圖例 ${e.text}`).toEqual([true, true, true])
      }
  })
  it('格子上放不下的圖例說還有幾項；放大看時全部列出', () => {
    const many = chart('column', Array.from({length: 40}, () => [1]))
    const f = figureOf(many, 300, 200)
    const left = f.words.map((w) => /^還有 (\d+) 項$/.exec(w.text)?.[1]).find(Boolean)
    expect(f.legend.length + Number(left)).toBe(40)
    expect(figureOf(many, 290, heightFor(many, 290), true).legend).toHaveLength(40)
    const pie = figureOf(kinds[4]!, 400, 120)
    expect(pie.legend.length + Number(pie.words.map((w) => /^還有 (\d+) 項$/.exec(w.text)?.[1]).find(Boolean))).toBe(20)
  })
  it('太長的字截短，中文一個字算一個字寬', () => {
    expect(fit('一二三四五', 48)).toBe('一二三…')
    expect(fit('abc', 48)).toBe('abc')
    expect(fit('一二三', 5)).toBe('')
  })
})

it('數字表：每一類一列，沒有的留空；看不見的那組不列；圓餅的色塊跟著列走', () => {
  const c = chart('bar', [[1, null], [0.5, 2]], {percent: true, categories: ['甲', '']})
  expect(tableOf(c)).toMatchObject({heads: [{text: '組1'}, {text: '組2'}], rows: [{name: '甲', values: ['100%', '50%']}, {name: '2', values: ['', '200%']}]})
  c.series[0]!.hidden = true
  c.series[1]!.name = ''
  expect(tableOf(c).heads.map((h) => h.text)).toEqual(['數值'])
  const pie = tableOf(chart('pie', [[1, 2]]))
  expect([pie.heads[0]!.ink, pie.rows[1]!.ink?.light]).toEqual([undefined, '#f47230'])
  expect([kindName({kind: 'bar', stack: 'sum'}), kindName({kind: 'pie'})]).toEqual(['橫條圖（堆疊）', '圓餅圖'])
})

it('圓角只在長條的末端', () => {
  const bar = (round: 'top' | 'right' | null): Shape => ({kind: 'bar', x: 10, y: 20, width: 20, height: 30, round, hint: '', ink: {light: '', dark: ''}})
  expect(pathOf(bar(null))).toBe('M10 20h20v30h-20v-30z')
  expect(pathOf(bar('top'))).toBe('M14 20h12a4 4 0 0 1 4 4v26h-20v-26a4 4 0 0 1 4 -4z')
  expect(pathOf(bar('right'))).toBe('M10 20h16a4 4 0 0 1 4 4v22a4 4 0 0 1 -4 4h-16v-30z')
})
