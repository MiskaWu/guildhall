import {describe, expect, it} from 'vitest'
import {contrastRatio} from './branding.ts'
import {cellName, colored, columnName, drawingName, drawingsAt, findAll, gridOf, headerRow, inkOf, isSpreadsheet, lastRowOf, markText, missingNote, originOf, parseCell, reachOf, rowView, step, viewOf, type Drawing, type Sheet, type Style} from './sheet.ts'

const styles: Style[] = [{}, {bold: true}, {fill: '#ffe599'}, {fill: '#93c47d'}, {align: 'right'}]
const H = 1, YELLOW = 2, GREEN = 3
type C = [col: number, text?: string, style?: number]
const sheet = (rows: Record<number, C[]>, more: Partial<Sheet> = {}): Sheet => ({
  name: '表',
  frozenRows: 0,
  frozenCols: 0,
  widths: Array(1 + Math.max(0, ...Object.values(rows).flat().map(([c]) => c))).fill(90),
  rows: Object.entries(rows).map(([n, cells]) => ({n: Number(n), cells: cells.map(([c, t, s]) => ({c, ...(t ? {t} : {}), ...(s ? {s} : {})}))})),
  merges: [],
  drawings: [],
  cut: false,
  ...more,
})

describe('座標', () => {
  it('欄名與格名來回都對，不合法的不收', () => {
    for (const [col, name] of [[0, 'A'], [25, 'Z'], [26, 'AA'], [54, 'BC'], [701, 'ZZ'], [702, 'AAA']] as const) {
      expect(columnName(col)).toBe(name)
      expect(parseCell(name + '12')).toEqual({row: 12, col})
    }
    expect(cellName({row: 3, col: 1})).toBe('B3')
    for (const bad of ['', 'A', '3', 'A0', 'a1', 'AAAA1', 'A12345678', 'A1:B2']) expect(parseCell(bad)).toBeNull()
  })

  it('只有 xlsx 是試算表', () => {
    expect(['a.xlsx', 'A.XLSX', 'a.xls', 'xlsx', 'a.xlsx.md'].map(isSpreadsheet)).toEqual([true, true, false, false, false])
  })
})

describe('列與合併', () => {
  it('中間的空列照畫；一口氣空太多就跳過，列號接不上', () => {
    const g = gridOf(sheet({2: [[0, 'a']], 5: [[0, 'b']], 105: [[0, 'c']], 206: [[0, 'd']]}))
    expect(g.rows.slice(0, 5)).toEqual([1, 2, 3, 4, 5])
    expect(g.rows.length).toBe(106)
    expect(g.rows.slice(-2)).toEqual([105, 206])
    expect([0, 1, 5, 105, 150, 206, 999].map(g.upTo)).toEqual([0, 1, 5, 105, 105, 106, 106])
  })

  const merged = gridOf(sheet({1: [[0, '標題']], 2: [[3, 'x']], 3: [[1, 'y']], 4: [[3, 'z']]}, {merges: [{row: 2, col: 1, rows: 2, cols: 2}]}))
  it('合併的格子以左上角為準，旁邊的不受影響', () => {
    expect(originOf(merged, {row: 3, col: 2})).toEqual({row: 2, col: 1})
    expect(originOf(merged, {row: 2, col: 1})).toEqual({row: 2, col: 1})
    for (const at of [{row: 1, col: 1}, {row: 4, col: 1}, {row: 2, col: 0}, {row: 2, col: 3}]) expect(originOf(merged, at)).toEqual(at)
  })

  it('最左邊有字的欄：不看只塗色的', () => {
    expect(merged.lead).toBe(0)
    expect(gridOf(sheet({1: [[0, '', GREEN], [3, 'x']], 2: [[2, 'y']]})).lead).toBe(2)
    expect(gridOf(sheet({1: [[0, '', GREEN]]})).lead).toBe(-1)
  })

  it('方向鍵跨過整塊合併，走進去停在左上角，到邊就不動', () => {
    expect(step(merged, {row: 2, col: 1}, 0, 1)).toEqual({row: 2, col: 3})
    expect(step(merged, {row: 2, col: 1}, 1, 0)).toEqual({row: 4, col: 1})
    expect(step(merged, {row: 4, col: 2}, -1, 0)).toEqual({row: 2, col: 1})
    expect(step(merged, {row: 3, col: 3}, 0, -1)).toEqual({row: 2, col: 1})
    expect(step(merged, {row: 1, col: 0}, -1, 0)).toEqual({row: 1, col: 0})
    expect(step(merged, {row: 1, col: 0}, 0, -1)).toEqual({row: 1, col: 0})
    expect(step(merged, {row: 4, col: 3}, 1, 0)).toEqual({row: 4, col: 3})
    expect(step(merged, {row: 4, col: 3}, 0, 1)).toEqual({row: 4, col: 3})
  })

  it('字往右寫到下一個有東西的格子為止；靠右、合併的不往右', () => {
    const g = gridOf(sheet({1: [[0, 'a'], [3, 'b']], 2: [[0, 'a']], 3: [[0, 'a']], 4: [[1, 'a'], [5, '']]}, {merges: [{row: 2, col: 2, rows: 1, cols: 2}, {row: 3, col: 0, rows: 1, cols: 2}]}))
    expect(reachOf(g, {row: 1, col: 0}, {}, 9)).toBe(3)
    expect(reachOf(g, {row: 1, col: 0}, {}, 2)).toBe(2)
    expect(reachOf(g, {row: 1, col: 0}, {align: 'right'}, 9)).toBe(1)
    expect(reachOf(g, {row: 1, col: 3}, {}, 9)).toBe(9)
    expect(reachOf(g, {row: 1, col: 3}, {}, 1)).toBe(4)
    expect(reachOf(g, {row: 2, col: 0}, {}, 9)).toBe(2)
    expect(reachOf(g, {row: 3, col: 0}, {}, 9)).toBe(1)
    expect(reachOf(g, {row: 4, col: 1}, {}, 9)).toBe(5)
  })
})

describe('圖片與圖表', () => {
  const over = (from: [number, number], to: [number, number], more: Partial<Drawing> = {}): Drawing => ({from: {row: from[0], col: from[1], x: 0, y: 0}, to: {row: to[0], col: to[1], x: 1, y: 1}, ...more})
  it('蓋到的列都畫得出來：只有圖的表、圖在最後一列下面、隔了很遠的圖', () => {
    expect(gridOf(sheet({}, {drawings: [over([2, 0], [4, 1])]})).rows).toEqual([1, 2, 3, 4])
    const s = sheet({1: [[0, '甲']], 3: [[0, '乙']]}, {drawings: [over([200, 0], [202, 1]), over([2, 0], [6, 1]), over([4, 0], [5, 0])]})
    expect(gridOf(s).rows).toEqual([1, 2, 3, 4, 5, 6, 200, 201, 202])
    expect([lastRowOf(s), lastRowOf(sheet({7: [[0, '甲']]})), lastRowOf(sheet({}))]).toEqual([202, 7, 0])
  })
  it('一格上面蓋著哪些，最上面的在前；邊上的格子也算', () => {
    const [low, high] = [over([2, 1], [4, 3], {picture: 1}), over([4, 3], [9, 9], {picture: 2})]
    const s = sheet({}, {drawings: [low, high]})
    const at = (row: number, col: number) => drawingsAt(s, {row, col}).map((d) => d.picture)
    expect([at(2, 1), at(4, 3), at(4, 4), at(1, 1), at(5, 1), at(3, 0), at(10, 9)]).toEqual([[1], [2, 1], [2], [], [], [], []])
  })
  it('名字：圖表的標題、檔案寫的說明，都沒有就說是什麼', () => {
    const chart = {kind: 'pie' as const, categories: [], series: []}
    expect([over([1, 0], [1, 0], {chart: {...chart, title: '銷量'}, alt: '說明'}), over([1, 0], [1, 0], {alt: '說明', picture: 1}), over([1, 0], [1, 0], {chart}), over([1, 0], [1, 0], {picture: 1})].map(drawingName)).toEqual(['銷量', '說明', '圖表', '圖片'])
  })
})

describe('找字', () => {
  it('不分大小寫，照分頁、列、欄的順序；空白不算在找', () => {
    const sheets = [sheet({1: [[0, 'Boss 戰']], 9: [[1, '無'], [4, 'boss']]}), sheet({}), sheet({3: [[2, 'BOSS']]})]
    expect(findAll(sheets, ' boss ')).toEqual([{sheet: 0, row: 1, col: 0}, {sheet: 0, row: 9, col: 4}, {sheet: 2, row: 3, col: 2}])
    expect(findAll(sheets, '  ')).toEqual([])
    expect(findAll(sheets, '沒有')).toEqual([])
  })

  it('找到的字標出來，其他原樣留著', () => {
    const show = (text: string, find: string) => markText(text, find).map((s) => (s.hit ? `[${s.text}]` : s.text)).join('|')
    expect(show('Boss 戰與 boss', 'BOSS ')).toBe('[Boss]| 戰與 |[boss]')
    expect(show('aaa', 'a')).toBe('[a]|[a]|[a]')
    expect(show('主題 曲', '題 曲')).toBe('主|[題 曲]')
    expect(show('主題曲', ' ')).toBe('主題曲')
    expect(show('İa', 'a')).toBe('İa')
  })
})

describe('整列內容', () => {
  it('標題取自名稱欄：流水號、日期、重複的分類都不是名稱；這一列的名稱空著就用第一格', () => {
    const v = viewOf(
      sheet({
        1: [[0, '編號', H], [1, '分類', H], [2, '內容', H], [3, '日期', H], [4, '備註', H]],
        2: [[0, '7'], [1, '教學'], [2, '走路'], [3, '2027/1/4']],
        3: [[0, '8'], [1, '教學'], [2, '跳'], [3, '2027/1/5'], [4, '急']],
        4: [[0, '9'], [1, '戰鬥'], [2, '閃避'], [3, '2027/1/6'], [4, '急']],
        5: [[0, '10'], [1, '戰鬥']],
      }),
      styles,
    )
    expect([2, 3, 4, 5].map((n) => rowView(v, styles, n).title)).toEqual(['走路', '跳', '閃避', '10'])
    expect(rowView(v, styles, 2).fields.map((f) => f.label)).toEqual(['編號', '分類', '日期'])
    const same = viewOf(sheet({1: [[1, '甲'], [0, '乙']], 2: [[1, '丙'], [0, '丁']]}), styles)
    expect(rowView(same, styles, 1).title).toBe('乙')
    expect(rowView(viewOf(sheet({1: [[0, '1'], [1, '2']]}), styles), styles, 1).title).toBe('1')
  })

  it('隔行用的近白底色不當成上色：不列成色塊，也不算塗色的欄位', () => {
    const pale: Style[] = [{}, {fill: '#f8fafc'}, {fill: '#93c47d'}]
    const v = viewOf(sheet({1: [[0, 'a', 1], [1, 'x', 1], [2, '', 1], [3, '', 1]], 2: [[0, 'b'], [2, '', 2], [3, '', 2]], 3: [[0, 'c', 1], [2, '', 1], [3, '', 1]]}), pale)
    expect(rowView(v, pale, 1)).toEqual({title: 'a', fields: [{col: 1, label: 'B', text: 'x'}], bars: null})
    expect(rowView(v, pale, 2).bars).toEqual({fills: ['#93c47d', '#93c47d'], ranges: 'C 到 D'})
    const mostlyText: C[] = [[2, '7'], [3, '8']]
    const w = viewOf(sheet({1: mostlyText, 2: mostlyText, 3: [[2, '', 2], [3, '', 2]], 4: [[2, '', 1], [3, '', 1]], 5: [[2, '', 1], [3, '', 1]]}), pale)
    expect(rowView(w, pale, 3).bars).toBeNull()
  })

  it('欄位名稱在哪一列：凍結的最後一列，或看得出是標題的第一列；看不出來就不猜', () => {
    const body: C[] = [[0, 'a'], [1, 'b']]
    expect(headerRow(sheet({1: body, 2: body, 3: body}, {frozenRows: 2}), styles)).toBe(2)
    expect(headerRow(sheet({2: [[0, '項目', H], [1, '負責', YELLOW]], 3: body}), styles)).toBe(2)
    expect(headerRow(sheet({1: [[0, '', YELLOW]], 2: [[0, '項目', H], [1, '負責', H], [2, '', 0]], 3: body}), styles)).toBe(2)
    expect(headerRow(sheet({1: [[0, '項目', H], [1, '負責']], 2: body}), styles)).toBeNull()
    expect(headerRow(sheet({1: [[0, '大標', H]], 2: body}), styles)).toBeNull()
    expect(headerRow(sheet({1: [[0, '項目', H], [1, '負責', H]]}), styles)).toBeNull()
    expect(headerRow(sheet({}), styles)).toBeNull()
  })

  const gantt = sheet(
    {
      1: [[0, '分類'], [1, '項目'], [2, '狀態'], [4, '1/4'], [5, '1/11'], [6, '1/18'], [7, '1/25']],
      2: [[0, '美術'], [1, '立繪'], [2, '進行中', YELLOW], [4, '', GREEN], [5, '', GREEN], [7, '', GREEN]],
      3: [[1, '場景'], [3, '晚一點'], [5, '', GREEN], [6, '里程碑', GREEN]],
      4: [[1, '介面'], [6, '', GREEN], [7, '', YELLOW]],
      6: [[6, '', GREEN]],
    },
    {frozenRows: 1, merges: [{row: 2, col: 0, rows: 2, cols: 1}]},
  )
  const view = viewOf(gantt, styles)

  it('名稱欄的字是標題，其他有字的各一行，前面是欄位名稱', () => {
    expect(rowView(view, styles, 2)).toEqual({
      title: '立繪',
      fields: [
        {col: 0, label: '分類', text: '美術'},
        {col: 2, label: '狀態', text: '進行中', fill: '#ffe599', ink: '#1b1c1f'},
      ],
      bars: {fills: ['#93c47d', '#93c47d', undefined, '#93c47d'], ranges: '1/4 到 1/11、1/25'},
    })
  })

  it('往下合併的分類，在它蓋住的每一列都看得到；塗色欄裡的字照樣列出；沒有欄位名稱的用欄名', () => {
    expect(rowView(view, styles, 3)).toEqual({
      title: '場景',
      fields: [
        {col: 0, label: '分類', text: '美術'},
        {col: 3, label: 'D', text: '晚一點'},
        {col: 6, label: '1/18', text: '里程碑', fill: '#93c47d', ink: '#1b1c1f'},
      ],
      bars: {fills: [undefined, '#93c47d', undefined, undefined], ranges: '1/11'},
    })
    expect(rowView(view, styles, 4).fields).toEqual([])
    expect(rowView(view, styles, 4).bars?.ranges).toBe('1/18 到 1/25')
    expect(rowView(view, styles, 5)).toEqual({title: '', fields: [], bars: null})
  })

  it('連結跟著它那一格：名稱的、欄位的、上面合併下來的；不是網址的不給', () => {
    const linked = structuredClone(gantt)
    const put = (row: number, col: number, l: string) => (linked.rows.find((r) => r.n === row)!.cells.find((c) => c.c === col)!.l = l)
    put(2, 0, 'https://a.example/art')
    put(3, 1, 'http://a.example/scene')
    put(3, 3, 'https://a.example/later#x')
    put(3, 6, 'javascript:alert(1)')
    const {link, fields} = rowView(viewOf(linked, styles), styles, 3)
    expect([link, ...fields.map((f) => f.link)]).toEqual(['http://a.example/scene', 'https://a.example/art', 'https://a.example/later#x', undefined])
    expect(rowView(viewOf(linked, styles), styles, 2)).not.toHaveProperty('link')
  })

  it('沒有標題列就用欄名；只有一欄塗色不算', () => {
    const v = viewOf(sheet({1: [[0, 'a'], [1, 'b'], [2, '', GREEN]], 2: [[0, 'c'], [2, '', GREEN]]}), styles)
    expect(rowView(v, styles, 1)).toEqual({title: 'a', fields: [{col: 1, label: 'B', text: 'b'}], bars: null})
  })
})

it('字的顏色：有底色的照原檔，沒有底色的在深色模式調亮', () => {
  expect(inkOf({})).toEqual({})
  expect(inkOf({fill: '#ffe599'})).toEqual({light: '#1b1c1f', dark: '#1b1c1f'})
  expect(inkOf({fill: '#1b417b', color: '#ffffff'})).toEqual({light: '#ffffff', dark: '#ffffff'})
  expect(inkOf({color: '#ffffff'})).toEqual({light: '#ffffff', dark: '#ffffff'})
  // 深字換成一樣淡的字，色相不變；本來就淡的不動。
  expect(inkOf({color: '#1f2937'})).toEqual({light: '#1f2937', dark: '#c8d2e0'})
  expect(inkOf({color: '#f6b26b'}).dark).toBe('#f6b26b')
  expect(contrastRatio(inkOf({color: '#0000ff'}).dark!, '#1b1c20')).toBeGreaterThanOrEqual(4.5)
})

it('接近白色的底不算上色：深色模式照沒有底色的處理', () => {
  expect(['#ffffff', '#f5f9ff', '#f8fafc', '#f6f6f6'].filter((fill) => colored({fill}))).toEqual([])
  expect(['#f5f5f5', '#fff2cc', '#f0fdf4', '#ffeeff', '#000000'].filter((fill) => !colored({fill}))).toEqual([])
  expect(colored({})).toBe(false)
  expect(inkOf({fill: '#f8fafc'})).toEqual({light: '#1b1c1f'})
  expect(inkOf({fill: '#f8fafc', color: '#1f2937'})).toEqual({light: '#1f2937', dark: '#c8d2e0'})
})

it('少了什麼要說出來；都有就不說', () => {
  const none = {pictures: 0, charts: 0, filters: 0, rules: 0, links: 0, sheets: [sheet({})]}
  expect(missingNote(none)).toBe('')
  expect(missingNote({...none, pictures: 2, charts: 1, filters: 1, rules: 3, links: 4})).toBe('未顯示 2 張圖片、1 個圖表、1 張表的篩選、3 條依條件上色的規則、4 個在這裡打不開的連結，下載原檔可以看到。')
  expect(missingNote({...none, sheets: [sheet({}), sheet({}, {cut: true})]})).toBe('未顯示 放不下的列或欄（這份表太大），下載原檔可以看到。')
})
