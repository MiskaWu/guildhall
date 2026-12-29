import {describe, expect, it} from 'vitest'
import type {Sheet, Style, Workbook} from './sheet.ts'
import {cellKey, changeAt, compareBooks, compareSheets, marksOf, splitSame, type Change} from './sheetDiff.ts'

const styles: Style[] = [{}, {bold: true}, {fill: '#93c47d'}, {fill: '#f6b26b'}, {fill: '#d9d9d9'}]
const HEAD = 1, GREEN = 2, ORANGE = 3, GREY = 4
type V = string | null | [text: string, style: number] | {link: string; t: string}
/** 一列一個陣列，null 是空的。 */
const sheet = (rows: V[][], more: Partial<Sheet> = {}): Sheet => ({
  name: '表',
  frozenRows: 0,
  frozenCols: 0,
  widths: Array(Math.max(0, ...rows.map((r) => r.length))).fill(90),
  rows: rows.flatMap((r, i) => {
    const cells = r.flatMap((v, c) => (v === null ? [] : [Array.isArray(v) ? {c, ...(v[0] ? {t: v[0]} : {}), s: v[1]} : typeof v === 'object' ? {c, t: v.t, l: v.link} : {c, t: v}]))
    return cells.length ? [{n: i + 1, cells}] : []
  }),
  merges: [],
  drawings: [],
  cut: false,
  ...more,
})
const diff = (a: Sheet | null, b: Sheet | null) => compareSheets(a, b, styles, styles)
const brief = (c: Change) =>
  c.kind === 'cell' ? `${c.place} ${c.where}：${c.before} → ${c.after}${c.link ? '（連結）' : ''}` : c.kind === 'paint' ? `${c.place} ${c.where}塗色：${c.before} → ${c.after}` : `${c.sign}${c.place}：${c.names.join('、')}`
const briefs = (a: Sheet, b: Sheet) => diff(a, b).changes.map(brief)

const head: V[] = [['編號', HEAD], ['項目', HEAD], ['負責', HEAD], ['狀態', HEAD]]
const people = ['小安', '阿哲', '米娜']
const states = ['完成', '進行中', '未開始']
const row = (i: number): V[] => [String(i), `工作 ${i}`, people[i % 3]!, states[(i * 7) % 3]!]
const plan = (n: number): V[][] => [head, ...Array.from({length: n}, (_, i) => row(i + 1))]

describe('多一列、少一列，後面的不受影響', () => {
  it('中間插入一列：只有那一列', () => {
    const rows = plan(40)
    const more = [...rows.slice(0, 11), ['新', '臨時加的', '小安', '未開始'], ...rows.slice(11)]
    expect(briefs(sheet(rows), sheet(more))).toEqual(['+第 12 列：臨時加的'])
    expect(briefs(sheet(more), sheet(rows))).toEqual(['-第 12 列：臨時加的'])
    const d = diff(sheet(rows), sheet(more))
    expect(d.rows.slice(10, 13)).toEqual([{before: 11, after: 11}, {before: null, after: 12, sign: '+'}, {before: 12, after: 13}])
  })
  it('連在一起的算一處；插入的同時改了後面的格子，改的那一格說得出兩個值', () => {
    const rows = plan(20)
    const next = structuredClone([...rows.slice(0, 5), ['a', '新甲', '', ''], ['b', '新乙', '', ''], ...rows.slice(5)]) as V[][]
    next[9]![3] = '卡住'
    expect(briefs(sheet(rows), sheet(next))).toEqual(['+第 6 到 7 列：新甲、新乙', 'D8 → D10 工作 7 · 狀態：進行中 → 卡住'])
  })
  it('空白列被填滿，和多一列是同一件事；多一列空白不算', () => {
    const rows: V[][] = [head, row(1), [null], row(2)]
    expect(briefs(sheet(rows), sheet([head, row(1), row(9), row(2)]))).toEqual(['+第 3 列：工作 9'])
    expect(briefs(sheet([head, row(1), row(2)]), sheet(rows))).toEqual([])
  })
  it('只有一欄字的表：改寫過的看得出是同一列，不是刪一個加一個', () => {
    const [a, b] = [['開場白', '玩家先走到港口，和守燈人說話', '結尾'], ['開場白', '插進來的一段', '玩家先跑到港口，再和守燈人說話', '結尾']].map((r) => sheet(r.map((t) => [t])))
    expect(briefs(a!, b!)).toEqual(['+第 2 列：插進來的一段', 'A2 → A3 玩家先跑到港口，再和守燈人說話 · A 欄：玩家先走到港口，和守燈人說話 → 玩家先跑到港口，再和守燈人說話'])
  })
  it('同一個位置整列換掉：看成改過', () => {
    const next = plan(9)
    next[4] = ['X', '別的事', '大熊', '取消']
    expect(diff(sheet(plan(9)), sheet(next)).changes.map((c) => c.kind)).toEqual(['cell', 'cell', 'cell', 'cell'])
  })
})

describe('認哪一列、哪一欄', () => {
  it('少見的字（名稱）比到處都有的字（負責、狀態）更認得出是哪一列', () => {
    const plain = Array.from({length: 12}, (_, i): V[] => [String(i), `別的 ${i}`, '小安', '完成'])
    const rows = [head, ...plain, ['', '甲案', '小安', '完成'], ['', '乙案', '阿哲', '卡住']]
    expect(briefs(sheet(rows), sheet([head, ...plain, ['', '乙案', '小安', '完成']]))).toEqual(['-第 14 列：甲案', 'C15 → C14 乙案 · 負責：阿哲 → 小安', 'D15 → D14 乙案 · 狀態：卡住 → 完成'])
  })
  it('兩列換成完全不同的一列：少了兩列、多了一列，不硬配', () => {
    const rows = plan(6)
    expect(briefs(sheet(rows), sheet([...rows.slice(0, 3), ['X', '別的事', '大熊', '取消'], ...rows.slice(5)]))).toEqual(['-第 4 到 5 列：工作 3、工作 4', '+第 4 列：別的事'])
  })
  it('旁邊多一欄，這一欄的內容又全改了：靠欄位名稱認得出來', () => {
    const next = plan(5).map((r, i): V[] => [...r.slice(0, 3), i ? `1/${i}` : ['期限', HEAD], i ? `結案 ${i}` : r[3]!])
    const d = diff(sheet(plan(5)), sheet(next))
    expect(d.cols.map((l) => [l.before, l.after])).toEqual([[0, 0], [1, 1], [2, 2], [null, 3], [3, 4]])
  })
})

describe('多一欄、少一欄', () => {
  const add = (rows: V[][], at: number, name: string, cell: (i: number) => string) => rows.map((r, i) => [...r.slice(0, at), i ? cell(i) : ([name, HEAD] as V), ...r.slice(at)])
  it('中間插入一欄：只有那一欄，其他格子不算改過', () => {
    const rows = plan(20)
    const wide = add(rows, 2, '期限', (i) => `1/${i}`)
    expect(briefs(sheet(rows), sheet(wide))).toEqual(['+C 欄：期限'])
    expect(briefs(sheet(wide), sheet(rows))).toEqual(['-C 欄：期限'])
    expect(briefs(sheet(rows), sheet(add(add(rows, 2, '期限', String), 3, '備註', () => '同一句')))).toEqual(['+C 到 D 欄：期限、備註'])
  })
  it('欄與列一起插，再改一格', () => {
    const next = add(plan(20), 2, '期限', (i) => `1/${i}`)
    next.splice(8, 0, ['新', '臨時加的', '2/1', '小安', '未開始'])
    next[15]![3] = '大熊'
    expect(briefs(sheet(plan(20)), sheet(next))).toEqual(['+C 欄：期限', '+第 9 列：臨時加的', 'C15 → D16 工作 14 · 負責：米娜 → 大熊'])
  })
  it('整欄的內容都改了，還是同一欄', () => {
    const next = plan(6).map((r, i) => (i ? [...r.slice(0, 3), '已結案'] : r))
    const d = diff(sheet(plan(6)), sheet(next))
    expect(d.cols).toHaveLength(4)
    expect(d.changes.every((c) => c.kind === 'cell' && c.after === '已結案')).toBe(true)
  })
})

describe('比什麼、不比什麼', () => {
  const one = (a: V, b: V) => briefs(sheet([head, ['1', a]]), sheet([head, ['1', b]]))
  it('字與連結要比；字的樣式與底色不比', () => {
    expect(one('甲', '乙')).toEqual(['B2 乙 · 項目：甲 → 乙'])
    expect(one({t: '甲', link: 'https://a.example/1'}, {t: '甲', link: 'https://a.example/2'})).toEqual(['B2 甲 · 項目：https://a.example/1 → https://a.example/2（連結）'])
    expect(one({t: '甲', link: 'https://a.example/1'}, '甲')).toEqual(['B2 甲 · 項目：https://a.example/1 → （連結）'])
    expect(one('甲', ['甲', GREEN])).toEqual([])
    expect(one({t: '甲', link: 'javascript:alert(1)'}, '甲')).toEqual([])
  })
  it('甘特圖那種只塗色的欄位，塗到哪裡要比；整列同一色是底紋', () => {
    const weeks = ['1/4', '1/11', '1/18', '1/25']
    const gantt = (from: number, to: number, color = GREEN, shade: number[] = []): Sheet =>
      sheet([[['項目', HEAD], ...weeks.map((w): V => [w, HEAD])], ...[0, 1, 2, 3].map((r): V[] => [`工作 ${r}`, ...weeks.map((_, i): V => (shade.includes(r) ? ['', GREY] : r === 1 ? (i >= from && i <= to ? ['', color] : null) : i === r % 3 ? ['', ORANGE] : null))])])
    const [a, b] = [gantt(0, 1), gantt(1, 3)]
    expect(briefs(a, b)).toEqual(['B3 工作 1塗色：1/4 到 1/11 → 1/11 到 1/25'])
    expect([...diff(a, b).changed]).toEqual(['3:1', '3:3', '3:4'])
    expect(briefs(gantt(0, 1), gantt(0, 1, ORANGE))).toEqual(['B3 工作 1塗色：1/4 到 1/11 → 1/4 到 1/11（換了顏色）'])
    expect(briefs(sheet(a.rows.map(() => [null])), a).some((t) => t.includes('塗色'))).toBe(false)
    expect(briefs(gantt(0, 0, GREEN, [3]), gantt(0, 0, GREEN))).toEqual(['B5 工作 3塗色： → 1/4'])
  })
})

describe('工作表', () => {
  const book = (...names: string[]): Workbook => ({sheets: names.map((name) => sheet(plan(3), {name})), styles, pictures: 0, charts: 0, filters: 0, rules: 0, links: 0})
  const states = (a: Workbook, b: Workbook) => compareBooks(a, b).sheets.map((s) => (s.state === 'both' ? '' : s.state) + s.name)
  it('用名稱對應，換順序不算改；多的、少的說出來，少的放回原本的位置', () => {
    expect(states(book('甲', '乙', '丙'), book('丙', '甲', '丁'))).toEqual(['丙', '甲', '-乙', '+丁'])
    expect(states(book('甲', '乙'), book('乙'))).toEqual(['-甲', '乙'])
    expect(states(book('甲', '甲'), book('甲'))).toEqual(['甲', '-甲'])
    expect(compareBooks(book('甲', '乙'), book('乙', '甲')).sheets.flatMap((s) => s.changes)).toEqual([])
  })
  it('只有一版有的，格子都在，不列成一處一處的不同', () => {
    const [gone] = compareBooks(book('甲'), book()).sheets
    expect([gone!.state, gone!.changes, gone!.merged.cells(2).map((c) => c.t)]).toEqual(['-', [], ['1', '工作 1', '阿哲', '進行中']])
  })
  it('太大、後面沒送來的：那一版沒有的尾巴不當成少了', () => {
    const d = diff(sheet(plan(30)), sheet(plan(10), {cut: true}))
    expect([d.cut, d.changes, d.rows.length]).toEqual([true, [], 11])
    expect(diff(sheet(plan(30)), sheet(plan(10))).changes.map(brief)).toEqual([`-第 12 到 31 列：${Array.from({length: 20}, (_, i) => `工作 ${i + 11}`).join('、')}`])
    const changed = plan(10)
    changed[3]![2] = '大熊'
    expect(briefs(sheet(plan(30)), sheet(changed, {cut: true}))).toHaveLength(1)
    // 沒送來的是後面的列，不是後面的欄：最後多一欄還是要說。
    const wider = plan(10).map((r, i): V[] => [...r, i ? `備註 ${i}` : ['備註', HEAD]])
    expect(briefs(sheet(plan(10), {cut: true}), sheet(wider, {cut: true}))).toEqual(['+E 欄：備註'])
  })
})

describe('對齊之後的表', () => {
  it('兩張的列、欄、欄寬、固定的部分都一樣；合併的格子跟著變長', () => {
    const rows = plan(8)
    const next = [...rows.slice(0, 4), row(99), ...rows.slice(4)]
    const merges = (n: number) => [{row: 3, col: 2, rows: n, cols: 2}]
    const d = diff(sheet(rows, {frozenRows: 1, widths: [50, 200, 60, 60], merges: merges(4)}), sheet(next, {frozenRows: 1, widths: [80, 100, 60, 60], merges: merges(5)}))
    for (const g of [d.before, d.after, d.merged]) {
      expect(g.rows).toHaveLength(10)
      expect([g.sheet.widths, g.sheet.frozenRows, g.sheet.merges]).toEqual([[80, 200, 60, 60], 1, merges(5)])
    }
    expect(d.before.cells(5)).toEqual([])
  })
  it('最左邊多一欄：兩張固定不動的還是同一欄', () => {
    const d = diff(sheet(plan(5).map((r) => r.slice(1))), sheet(plan(5)))
    expect(d.changes.map(brief)).toEqual(['+A 欄：編號'])
    expect([d.before.lead, d.after.lead, d.merged.lead]).toEqual([0, 0, 0])
  })
  it('合成的那張：新的內容，加上刪掉的列與欄、清空的格子', () => {
    const [a, b] = [sheet([['甲', '1', 'x'], ['乙', '2', 'x'], ['丙', '3', 'x'], ['丁', '4', 'x']]), sheet([['甲', '1'], ['丙', null], ['丁', '5']])]
    const d = compareBooks({sheets: [a], styles, pictures: 0, charts: 0, filters: 0, rules: 0, links: 0}, {sheets: [b], styles: [{}], pictures: 0, charts: 0, filters: 0, rules: 0, links: 0})
    const [s] = d.sheets
    expect(s!.merged.rows.map((n) => s!.merged.cells(n).map((c) => c.t).join())).toEqual(['甲,1,x', '乙,2,x', '丙,3,x', '丁,5,x'])
    expect(d.styles.slice(1)).toEqual(styles)
    expect(s!.merged.cells(2).map((c) => c.s)).toEqual([1, 1, 1])
    expect([...s!.changed]).toEqual(['3:1', '4:1'])
  })
})

describe('給畫面用', () => {
  // 舊的：甲、乙、丙；新的：甲、新、丙（改一格、清掉一格）；中間多一欄。
  const a = sheet([head, ['1', '甲', '小安', '完成'], ['2', '乙', '阿哲', '完成'], ['3', '丙', '米娜', '完成']])
  const b = sheet([[...head.slice(0, 2), ['期限', HEAD], ...head.slice(2)], ['1', '甲', '1/1', '小安', '完成'], ['3', '丙', '1/3', '大熊', null], ['4', '丁', '1/4', '小路', '卡住']])
  const d = diff(a, b)
  it('每一處的位置，和點哪一格算哪一處', () => {
    expect(d.changes.map(brief)).toEqual(['+C 欄：期限', '-第 3 列：乙', 'C4 → D3 丙 · 負責：米娜 → 大熊', 'D4 → E3 丙 · 狀態：完成 → ', '+第 4 列：丁'])
    const at = (row: number, col: number) => changeAt(d, {row, col})
    expect([at(2, 1), at(2, 2), at(3, 0), at(3, 2), at(4, 3), at(4, 4), at(4, 1), at(5, 4)]).toEqual([-1, 0, 1, 1, 2, 3, -1, 4])
  })
  it('列號與欄名寫原本的；多的標在新的那邊，少的標在舊的那邊，沒有的那邊標成沒有', () => {
    const names = (side: 'before' | 'after' | 'merged') => {
      const m = marksOf(d, side)
      const of = ({name, sign}: {name: string; sign?: string}) => (sign ?? '') + name
      return [[1, 2, 3, 4, 5].map((n) => of(m.row(n))).join(' '), [0, 1, 2, 3, 4].map((c) => of(m.col(c))).join(' ')]
    }
    expect(names('before')).toEqual(['1 2 -3 4 none', 'A B none C D'])
    expect(names('after')).toEqual(['1 2 none 3 +4', 'A B +C D E'])
    expect(names('merged')).toEqual(['1 2 -3 3 +4', 'A B +C D E'])
  })
  it('空白列被填滿：只有新的那邊標多了，舊的那邊是普通的空白列', () => {
    const f = diff(sheet([head, row(1), [null], row(2)]), sheet([head, row(1), row(9), row(2)]))
    expect([marksOf(f, 'before').row(3), marksOf(f, 'after').row(3)]).toEqual([{name: '3'}, {name: '3', sign: '+'}])
  })
  it('合成的那張：刪掉的列與清空的格子算已經沒有的字，改過的不算', () => {
    const m = marksOf(d, 'merged')
    expect([m.changed(4), m.changed(2)]).toEqual([[3, 4], []])
    expect([[3, 1], [4, 4], [4, 3], [5, 1], [2, 1]].map(([r, c]) => m.gone({row: r!, col: c!}))).toEqual([true, true, false, false, false])
    expect(marksOf(d, 'before').gone({row: 3, col: 1})).toBe(false)
  })
  it('只塗色的格子也算那一處', () => {
    const weeks = ['a', 'b', 'c']
    const g = (n: number) => sheet([['', ...weeks].map((t): V => [t || '項目', HEAD]), ...[0, 1, 2].map((r): V[] => [`工作 ${r}`, ...weeks.map((_, i): V => ((r === 1 ? i < n : i === r) ? ['', GREEN] : null))])])
    const e = diff(g(1), g(2))
    expect(e.changes.map(brief)).toEqual(['C3 工作 1塗色：a → a 到 b'])
    expect([changeAt(e, {row: 3, col: 2}), changeAt(e, {row: 3, col: 1})]).toEqual([0, -1])
  })
  it('前後兩段字，切出不同的那一段；重複的字不會切壞，表情符號不切一半', () => {
    expect(splitSame('共 48 個，已完成 8 個', '共 48 個，已完成 20 個')).toEqual([['共 48 個，已完成 ', '8', ' 個'], ['共 48 個，已完成 ', '20', ' 個']])
    expect(splitSame('aa', 'aaa')).toEqual([['aa', '', ''], ['aa', 'a', '']])
    expect(splitSame('😀', '😁')).toEqual([['', '😀', ''], ['', '😁', '']])
  })
})

/** 固定種子的亂數，壞的時候重跑得出來。 */
function dice(seed: number) {
  let x = seed
  return (n: number) => {
    x = (Math.imul(x, 1103515245) + 12345) & 0x7fffffff
    return (x >> 8) % n
  }
}

describe('隨機改', () => {
  // 期望值直接來自「動了哪些手腳」，不經過任何比對。
  it('刪列、加列、改格子（彼此不相鄰）：找到的正好是動過的', () => {
    for (let seed = 1; seed <= 60; seed++) {
      const roll = dice(seed)
      const rows = plan(80)
      const next: V[][] = []
      const want: string[] = []
      let fresh = 0
      for (let i = 0; i < rows.length; i++) {
        const act = i % 4 === 2 ? roll(4) : 3
        if (act === 0) want.push(`-${i + 1}`)
        else if (act === 1) {
          next.push([`n${++fresh}`, `新的 ${seed}-${fresh}`, people[roll(3)]!, states[roll(3)]!], rows[i]!)
          want.push(`+${next.length - 1}`)
        } else if (act === 2) {
          const c = 1 + roll(3)
          next.push(rows[i]!.map((v, k) => (k === c ? `改 ${i}` : v)))
          want.push(`${i + 1}:${c}>${next.length}`)
        } else next.push(rows[i]!)
      }
      const d = diff(sheet(rows), sheet(next))
      const got = d.changes.map((c) => {
        const line = d.rows[c.at.row - 1]!
        return c.kind === 'cell' ? `${line.before}:${c.at.col}>${line.after}` : c.kind === 'row' && c.sign === '-' ? `-${line.before}` : `+${line.after}`
      })
      expect(got, `種子 ${seed}`).toEqual(want)
    }
  })

  it('任何兩張表：每一列、每一欄恰好出現一次、順序不變；沒標出來的格子兩版一定一樣', () => {
    for (let seed = 1; seed <= 400; seed++) {
      const roll = dice(seed)
      const make = (h: number, w: number) => sheet(Array.from({length: h}, () => Array.from({length: w}, (): V => (roll(4) ? String.fromCharCode(97 + roll(seed % 9 ? 3 : 30)) : null))))
      const [a, b] = [make(roll(9), 1 + roll(5)), make(roll(9), 1 + roll(5))]
      const d = diff(a, b)
      const listed = (s: Sheet) => Array.from({length: s.rows.at(-1)?.n ?? 0}, (_, i) => i + 1)
      for (const [side, s] of [['before', a], ['after', b]] as const) {
        expect(d.rows.flatMap((l) => l[side] ?? [])).toEqual(listed(s))
        expect(d.cols.flatMap((l) => l[side] ?? [])).toEqual(s.widths.map((_, i) => i))
      }
      const text = (s: Sheet, r: number | null, c: number | null) => (r === null || c === null ? undefined : s.rows.find((x) => x.n === r)?.cells.find((x) => x.c === c)?.t)
      d.rows.forEach((r, i) =>
        d.cols.forEach((c, col) => {
          const [was, is] = [text(a, r.before, c.before), text(b, r.after, c.after)]
          expect(d.before.at({row: i + 1, col})?.t, `種子 ${seed}`).toBe(was)
          expect(d.after.at({row: i + 1, col})?.t).toBe(is)
          const marked = !!r.sign || !!c.sign || d.changed.has(cellKey({row: i + 1, col}))
          if (was !== is) expect(marked, `種子 ${seed} 第 ${i + 1} 列第 ${col} 欄 ${was} ${is}`).toBe(true)
          else if (!r.sign && !c.sign) expect(marked).toBe(false)
          if (r.sign === '+' && was) throw new Error(`種子 ${seed}：說是新的一列，舊的那版卻有字`)
          if (c.sign === '-' && is) throw new Error(`種子 ${seed}：說是少了的一欄，新的那版卻有字`)
        }),
      )
      expect(diff(a, structuredClone(a)).changes).toEqual([])
    }
  })
})

it('很大的表也比得完', () => {
  const rows = plan(20_000) // 一份試算表最多 100,000 格
  const next = rows.flatMap((r, i) => (i % 1000 === 500 ? [[`n${i}`, `新的 ${i}`, '', ''], r] : [r]))
  expect(diff(sheet(rows), sheet(next)).changes).toHaveLength(20)
  const other = plan(20_000).map((r, i) => (i ? [`z${i}`, `全都不一樣 ${i}`, r[2]!, r[3]!] : r))
  expect(diff(sheet(rows), sheet(other)).rows).toHaveLength(20_001)
  // 逐字比有多像的力氣有上限：幾十列長字，和幾千列短字一樣快。
  const long = (n: number, t: string) => sheet(Array.from({length: n}, (_, r) => Array.from({length: 20}, (_, c) => `${r}${t.repeat(70)}${c}`)))
  expect(diff(long(50, '很長的字'), long(49, '很長的句')).rows.length).toBeGreaterThan(49)
})

it('十幾萬列、頭尾都一樣的表：不會因為太長而出錯', () => {
  const tall = (first: string): Sheet => sheet([], {widths: [80], rows: Array.from({length: 70_000}, (_, r) => ({n: 2 * r + 1, cells: [{c: 0, t: r ? String(r) : first}]}))})
  expect(briefs(tall('甲'), tall('乙'))).toEqual(['A1 乙 · A 欄：甲 → 乙'])
})
