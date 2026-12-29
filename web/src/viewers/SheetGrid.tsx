import {useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent} from 'react'
import {cellName, colored, columnName, countUpTo, drawingsAt, inkOf, linkOf, markText, originOf, reachOf, step, type At, type Cell, type Drawing, type Grid, type Style} from '../core/sheet.ts'
import type {Mark, Marks} from '../core/sheetDiff.ts'
import styles from './sheet.module.css'
import {SheetChart} from './SheetChart.tsx'

// 只畫看得到的那一塊：幾千列的表在手機上全部畫出來會卡。列一律同高，位置用算的。
const rowHeight = 30
const letterHeight = 24
const spareRows = 8
const spareWidth = 300 // 畫面每移動這麼多才重算一次，四周也多畫這麼多

type Props = {
  grid: Grid
  styles: readonly Style[]
  /** 點到的格子；found 是「在這份表裡找」停在的格子。 */
  selected: At | null
  found: At | null
  query: string
  onSelect: (at: At) => void
  /** 第 i 張圖片的網址。 */
  pictureUrl?: (i: number) => string
  /** 比較兩版的時候：表格叫什麼、列號與欄名怎麼寫、哪裡要標出來。 */
  label?: string
  marks?: Marks
  onScroll?: (grid: HTMLElement) => void
}

const arrows: Record<string, [down: number, right: number]> = {ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1]}
const signs = {'+': '＋', '-': '－', none: ''}
const tones = {'+': styles.plus, '-': styles.minus, none: styles.absent}
const toneOf = (m: Mark | undefined) => (m?.sign ? `${styles.tinted} ${tones[m.sign]}` : '')
const same = (a: At | null, b: At) => a?.row === b.row && a.col === b.col

/** 寬 width、高 height 的畫面裡，欄怎麼排、哪些列與欄固定不動。固定的部分太大就不固定，免得沒地方看其他的。 */
function layOut({sheet, rows, upTo, lead}: Grid, width: number, height: number, signed: boolean) {
  const numbers = ((rows.at(-1) ?? 0) >= 10_000 ? 52 : 38) + (signed ? 12 : 0)
  // 第一個有字的欄一定固定，左右捲的時候才知道在看哪一列；它太寬就縮，手機才看得到別欄。
  const most = Math.max(80, width * 0.45 - numbers)
  const lefts = [0]
  sheet.widths.forEach((w, col) => lefts.push(lefts[col]! + (col <= lead ? Math.min(w, most) : w)))
  let cols = Math.max(sheet.frozenCols, lead + 1)
  while (cols > 1 && numbers + lefts[cols]! > width * 0.55) cols--
  const frozen = upTo(sheet.frozenRows)
  const headRows = letterHeight + frozen * rowHeight > height * 0.5 ? 0 : frozen
  return {numbers, lefts, cols, headRows, headHeight: letterHeight + headRows * rowHeight, side: numbers + (lefts[cols] ?? 0)}
}

/** 圖片。打不開就說出來，不留一塊看不出是什麼的空白。 */
export function Picture({src, alt}: {src: string; alt: string}) {
  const [lost, setLost] = useState(false)
  if (lost) return <span className={styles.lost}>這張圖片打不開</span>
  return <img src={src} alt={alt} decoding="async" className={styles.picture} onError={() => setLost(true)} />
}

/** 浮在格子上的東西，和它在整張表裡的位置。 */
type Float = {key: string; left: number; top: number; right: number; bottom: number} & ({drawing: Drawing} | {frame: string})

export function SheetGrid({grid, styles: looks, selected, found, query, onSelect, pictureUrl, label, marks, onScroll}: Props) {
  const {sheet, rows} = grid
  const box = useRef<HTMLDivElement>(null)
  const id = useId()
  const [view, setView] = useState({top: 0, left: 0, width: 0, height: 0, aside: false, below: false})
  const sizeOf = (el: HTMLElement) => [el.clientWidth || 1000, el.clientHeight || 600] as const // jsdom 量不到大小

  const measure = useCallback(() => {
    const el = box.current
    if (!el) return
    const [width, height] = sizeOf(el)
    const snap = (n: number) => Math.floor(n / spareWidth) * spareWidth
    const next = {top: snap(el.scrollTop), left: snap(el.scrollLeft), width, height, aside: el.scrollLeft > 0, below: el.scrollTop > 0}
    setView((v) => (Object.entries(next).every(([k, n]) => v[k as keyof typeof v] === n) ? v : next))
  }, [])
  useLayoutEffect(() => {
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(box.current!)
    return () => watch.disconnect()
  }, [measure])

  const {width, height} = view
  const signed = !!marks
  const plan = useMemo(() => layOut(grid, width, height, signed), [grid, width, height, signed])
  const {numbers, lefts, cols, headRows, headHeight, side} = plan
  const total = {width: numbers + lefts.at(-1)!, height: letterHeight + rows.length * rowHeight}

  // 點到或找到的格子要看得到。大小直接問畫面：旁邊的整列內容同時打開時，這裡已經變小了。
  // 第一次畫還沒量過大小，欄寬是錯的，捲了也會被擋在錯的邊界，所以等量完才捲。
  const target = selected ?? found
  const [row, col, measured] = [target?.row, target?.col, width > 0]
  useLayoutEffect(() => {
    const el = box.current
    if (!el || !measured || row === undefined || col === undefined) return
    const now = layOut(grid, ...sizeOf(el), signed)
    const y = letterHeight + (grid.upTo(row) - 1) * rowHeight
    if (grid.upTo(row) > now.headRows) {
      if (y < el.scrollTop + now.headHeight) el.scrollTop = y - now.headHeight - rowHeight
      else if (y + rowHeight > el.scrollTop + el.clientHeight) el.scrollTop = y + 2 * rowHeight - el.clientHeight
    }
    if (col >= now.cols) {
      const [from, to] = [now.numbers + now.lefts[col]!, now.numbers + (now.lefts[col + 1] ?? 0)]
      if (from < el.scrollLeft + now.side) el.scrollLeft = from - now.side - 20
      else if (to > el.scrollLeft + el.clientWidth) el.scrollLeft = Math.min(to + 20 - el.clientWidth, from - now.side)
    }
  }, [grid, row, col, measured, signed])

  const pick = (e: MouseEvent<HTMLDivElement>) => {
    if (getSelection()?.isCollapsed === false) return // 正在選取文字，不是點格子
    const cell = (e.target as Element).closest<HTMLElement>('[data-row]')
    if (cell) return onSelect({row: Number(cell.dataset.row), col: Number(cell.dataset.col)})
    const el = e.currentTarget
    const r = el.getBoundingClientRect()
    const [px, py] = [e.clientX - r.left - el.clientLeft, e.clientY - r.top - el.clientTop]
    const x = (px < side ? px : px + el.scrollLeft) - numbers
    const y = (py < headHeight ? py : py + el.scrollTop) - letterHeight
    const at = rows[Math.floor(y / rowHeight)]
    if (py < letterHeight || at === undefined || x >= lefts.at(-1)!) return
    onSelect(originOf(grid, {row: at, col: Math.max(0, countUpTo(lefts, x) - 1)}))
  }
  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    const arrow = arrows[e.key]
    if (!arrow || e.altKey || e.ctrlKey || e.metaKey) return
    e.preventDefault()
    onSelect(selected || found ? step(grid, (selected ?? found)!, ...arrow) : originOf(grid, {row: rows[0]!, col: 0}))
  }

  const first = Math.max(headRows, Math.floor(view.top / rowHeight) - spareRows)
  const last = Math.min(rows.length, Math.ceil((view.top + spareWidth + height) / rowHeight) + spareRows)
  const from = Math.max(cols, countUpTo(lefts, view.left - spareWidth) - 1)
  const to = Math.min(sheet.widths.length, countUpTo(lefts, view.left + width + 2 * spareWidth))
  const shown = rows.slice(first, last)
  // 合併的格子從畫面上面開始的，也要畫。
  const above = [...new Set(sheet.merges.filter((m) => m.rows > 1 && grid.upTo(m.row) - 1 < first && grid.upTo(m.row + m.rows - 1) > first).map((m) => m.row))].filter((n) => grid.upTo(n) > headRows)

  // 圖片與圖表浮在格子上，點下去選到的是底下的格子。固定的列與欄是不透明的，蓋在它們上面的圖要在那一區再畫一份。
  const placed = useMemo((): Float[] => {
    const x = (s: Drawing['from']) => numbers + (lefts[s.col] ?? 0) + s.x * ((lefts[s.col + 1] ?? 0) - (lefts[s.col] ?? 0))
    const y = (s: Drawing['from']) => letterHeight + (grid.upTo(s.row) - 1 + s.y) * rowHeight
    return sheet.drawings.map((d, i) => ({key: String(i), drawing: d, left: x(d.from), top: y(d.from), right: x(d.to), bottom: y(d.to)}))
  }, [grid, sheet, numbers, lefts])
  const under = target ? drawingsAt(sheet, target) : []
  const covered = target && under.length ? target : null // 停在被圖蓋住的格子：格子上框的線看不到，在圖的上面再框一次
  const faded = !!covered && !!grid.at(covered)?.t // 那一格有字，圖就先讓開
  const floats = [...placed]
  if (covered) {
    const m = grid.merge(covered)
    const top = letterHeight + (grid.upTo(covered.row) - 1) * rowHeight
    const bottom = letterHeight + grid.upTo(covered.row + (m?.rows ?? 1) - 1) * rowHeight
    floats.push({key: 'frame', frame: (covered === selected ? styles.selected : styles.found) ?? '', left: numbers + lefts[covered.col]!, right: numbers + (lefts[covered.col + (m?.cols ?? 1)] ?? lefts.at(-1)!), top, bottom})
  }
  const float = (up: number, isHere: (f: Float) => boolean) =>
    floats.filter(isHere).map((f) => {
      const [wide, tall] = [f.right - f.left, f.bottom - f.top]
      const at = {left: f.left, top: f.top - up, width: wide, height: tall}
      if ('frame' in f) return <div key={f.key} className={`${styles.drawing} ${f.frame}`} style={at} />
      const {chart, picture} = f.drawing
      return (
        <div key={f.key} className={[styles.drawing, chart ? styles.card : '', faded && under.includes(f.drawing) ? styles.faded : ''].join(' ')} style={at}>
          {chart ? <SheetChart chart={chart} width={Math.round(wide)} height={Math.round(tall)} /> : picture && pictureUrl ? <Picture src={pictureUrl(picture)} alt="" /> : null}
        </div>
      )
    })
  const inRows = (f: Float) => f.bottom > view.top && f.top < view.top + spareWidth + height
  const inCols = (f: Float) => f.right > view.left - spareWidth && f.left < view.left + width + 2 * spareWidth
  // 只有一部分在固定區的，捲動之後那一份就不畫，讓圖從固定區底下滑過去；留著的話，兩份錯開會接成一張假的圖。
  const inHead = (f: Float) => f.top < headHeight && (!view.below || f.bottom <= headHeight)
  const inSide = (f: Float) => f.left < side && (!view.aside || f.right <= side)
  // 說明在表格外面用一句話給讀螢幕的人；這裡的圖都不重複念。
  const layers = (up: number, isHere: (f: Float) => boolean) =>
    floats.length ? (
      <>
        <div aria-hidden="true" className={styles.floats}>
          {float(up, (f) => isHere(f) && inCols(f))}
        </div>
        <div aria-hidden="true" className={`${styles.floats} ${styles.floatsSide}`}>
          <div style={{width: side}}>{float(up, (f) => isHere(f) && inSide(f))}</div>
        </div>
      </>
    ) : null

  const isShown = (c: number) => c < cols || (c >= from && c < to)
  const cellAt = (c: Cell, n: number) => {
    const at = {row: n, col: c.c}
    const merged = grid.merge(at)
    if (merged && !same(merged, at)) return null
    const look = looks[c.s ?? 0] ?? {}
    const ink = inkOf(look)
    const wide = lefts[Math.min(at.col + (merged?.cols ?? 1), lefts.length - 1)]! - lefts[at.col]!
    const tall = merged ? grid.upTo(n + merged.rows - 1) - grid.upTo(n) + 1 : 1
    // 固定的欄在往右捲之後，字不能蓋到捲過來的格子上。
    const reach = c.t ? lefts[reachOf(grid, at, look, at.col < cols && view.aside ? cols : lefts.length - 1)]! - lefts[at.col]! : 0
    const on = same(selected, at)
    const differs = marks?.changed(n).includes(at.col)
    const strike = look.strike || marks?.gone(at)
    return (
      <div
        key={at.col}
        role="gridcell"
        id={`${id}${cellName(at)}`}
        aria-colindex={at.col + 1}
        aria-selected={on}
        data-row={n}
        data-col={at.col}
        className={[styles.cell, look.fill || merged ? styles.solid : reach > wide ? styles.over : '', look.fill && !colored(look) ? styles.pale : '', on ? styles.selected : same(found, at) ? styles.found : '', differs ? styles.differs : tones[marks?.col(at.col).sign ?? 'none']].join(' ')}
        style={{left: numbers + lefts[at.col]!, width: wide, height: tall * rowHeight, '--fill': look.fill, '--ink': ink.light, '--ink-dark': ink.dark} as CSSProperties}
      >
        {c.t ? (
          <span
            style={{
              maxWidth: Math.max(wide, reach),
              ...(look.align ? {textAlign: look.align, width: '100%'} : {}),
              ...(look.bold ? {fontWeight: 700} : {}),
              ...(look.italic ? {fontStyle: 'italic'} : {}),
              ...(strike || linkOf(c) ? {textDecoration: [strike && 'line-through', linkOf(c) && 'underline'].filter(Boolean).join(' ')} : {}),
            }}
          >
            {differs ? <span className="sr-only">改過：</span> : null}
            {markText(c.t.slice(0, 300), query).map((s, i) => (s.hit ? <mark key={i}>{s.text}</mark> : s.text))}
          </span>
        ) : null}
      </div>
    )
  }
  const line = (n: number, top: number) => {
    const cells = grid.cells(n).filter((c) => isShown(c.c))
    // 空白的格子平常不畫，點到或找到時才需要一個可以框起來的。
    const empty = [selected, found].flatMap((at) => (at?.row === n ? [at.col] : []))
    for (const col of [...empty, ...(marks?.changed(n).filter(isShown) ?? [])]) if (!cells.some((c) => c.c === col)) cells.push({c: col})
    const mark = marks?.row(n)
    return (
      <div key={n} role="row" aria-rowindex={n} className={`${styles.row} ${mark?.sign ? tones[mark.sign] : ''}`} style={{top: top + (grid.upTo(n) - 1) * rowHeight}}>
        <div role="presentation" className={styles.stick} style={{width: side}}>
          <div role="rowheader" className={styles.number} style={{width: numbers}}>
            {mark ? signs[mark.sign ?? 'none'] + mark.name : n}
          </div>
          {cells.filter((c) => c.c < cols).map((c) => cellAt(c, n))}
        </div>
        {cells.filter((c) => c.c >= cols).map((c) => cellAt(c, n))}
      </div>
    )
  }
  const letters = (columns: number[]) =>
    columns.map((c) => (
      <div key={c} role="columnheader" aria-colindex={c + 1} className={styles.letter} style={{left: numbers + lefts[c]!, width: lefts[c + 1]! - lefts[c]!}}>
        {marks ? signs[marks.col(c).sign ?? 'none'] + marks.col(c).name : columnName(c)}
      </div>
    ))
  const range = (a: number, b: number) => Array.from({length: Math.max(0, b - a)}, (_, i) => a + i)
  const ruled = (columns: number[]) =>
    columns.flatMap((c) => [
      marks?.col(c).sign ? <i key={`${c} 整欄`} className={`${styles.strip} ${toneOf(marks.col(c))}`} style={{left: numbers + lefts[c]!, width: lefts[c + 1]! - lefts[c]!}} /> : null,
      <i key={c} className={styles.rule} style={{left: numbers + lefts[c + 1]! - 1}} />,
    ])
  // 整列的底色畫在格子底下，合併的格子才不會被塗到一半。
  const stripes = (lines: readonly number[], top: number) =>
    marks ? lines.flatMap((n) => (marks.row(n).sign ? [<i key={`${n} 整列`} className={`${styles.stripe} ${toneOf(marks.row(n))}`} style={{top: top + (grid.upTo(n) - 1) * rowHeight}} />] : [])) : null
  const band = (lines: readonly number[], top: number) => (
    <div aria-hidden="true" className={styles.band} style={{width: side}}>
      {stripes(lines, top)}
      <i className={styles.rule} style={{left: numbers - 1}} />
      {ruled(range(0, marks ? cols : cols - 1))}
    </div>
  )

  return (
    <div
      ref={box}
      role="grid"
      aria-label={label ?? `工作表 ${sheet.name}`}
      aria-rowcount={rows.at(-1) ?? 0}
      aria-colcount={sheet.widths.length}
      aria-activedescendant={target ? id + cellName(target) : undefined}
      tabIndex={0}
      className={styles.grid}
      style={{'--numbers': `${numbers}px`} as CSSProperties}
      onScroll={(e) => {
        measure()
        onScroll?.(e.currentTarget)
      }}
      onClick={pick}
      onKeyDown={move}
    >
      <div role="presentation" className={styles.canvas} style={total}>
        <div role="rowgroup" className={styles.head} style={{height: headHeight}}>
          {stripes(rows.slice(0, headRows), letterHeight)}
          {band(rows.slice(0, headRows), letterHeight)}
          <div role="row" className={styles.letters}>
            <div role="presentation" className={styles.stick} style={{width: side}}>
              {letters(range(0, cols))}
            </div>
            {letters(range(from, to))}
          </div>
          {ruled(range(from, to))}
          {rows.slice(0, headRows).map((n) => line(n, letterHeight))}
          {layers(0, inHead)}
        </div>
        <div role="rowgroup" className={styles.body} style={{height: total.height - headHeight}}>
          {stripes(shown, letterHeight - headHeight)}
          {band(shown, letterHeight - headHeight)}
          {ruled(range(from, to))}
          {[...above, ...shown].map((n) => line(n, letterHeight - headHeight))}
          {layers(headHeight, inRows)}
        </div>
      </div>
    </div>
  )
}
