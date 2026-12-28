import {useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent} from 'react'
import {cellName, colored, columnName, countUpTo, inkOf, linkOf, markText, originOf, reachOf, step, type At, type Cell, type Grid, type Style} from '../core/sheet.ts'
import styles from './sheet.module.css'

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
}

const arrows: Record<string, [down: number, right: number]> = {ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1]}
const same = (a: At | null, b: At) => a?.row === b.row && a.col === b.col

/** 寬 width、高 height 的畫面裡，欄怎麼排、哪些列與欄固定不動。固定的部分太大就不固定，免得沒地方看其他的。 */
function layOut({sheet, rows, upTo, lead}: Grid, width: number, height: number) {
  const numbers = (rows.at(-1) ?? 0) >= 10_000 ? 52 : 38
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

export function SheetGrid({grid, styles: looks, selected, found, query, onSelect}: Props) {
  const {sheet, rows} = grid
  const box = useRef<HTMLDivElement>(null)
  const id = useId()
  const [view, setView] = useState({top: 0, left: 0, width: 0, height: 0, aside: false})
  const sizeOf = (el: HTMLElement) => [el.clientWidth || 1000, el.clientHeight || 600] as const // jsdom 量不到大小

  const measure = useCallback(() => {
    const el = box.current
    if (!el) return
    const [width, height] = sizeOf(el)
    const snap = (n: number) => Math.floor(n / spareWidth) * spareWidth
    const next = {top: snap(el.scrollTop), left: snap(el.scrollLeft), width, height, aside: el.scrollLeft > 0}
    setView((v) => (Object.entries(next).every(([k, n]) => v[k as keyof typeof v] === n) ? v : next))
  }, [])
  useLayoutEffect(() => {
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(box.current!)
    return () => watch.disconnect()
  }, [measure])

  const {width, height} = view
  const plan = useMemo(() => layOut(grid, width, height), [grid, width, height])
  const {numbers, lefts, cols, headRows, headHeight, side} = plan
  const total = {width: numbers + lefts.at(-1)!, height: letterHeight + rows.length * rowHeight}

  // 點到或找到的格子要看得到。大小直接問畫面：旁邊的整列內容同時打開時，這裡已經變小了。
  // 第一次畫還沒量過大小，欄寬是錯的，捲了也會被擋在錯的邊界，所以等量完才捲。
  const target = selected ?? found
  const [row, col, measured] = [target?.row, target?.col, width > 0]
  useLayoutEffect(() => {
    const el = box.current
    if (!el || !measured || row === undefined || col === undefined) return
    const now = layOut(grid, ...sizeOf(el))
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
  }, [grid, row, col, measured])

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
    return (
      <div
        key={at.col}
        role="gridcell"
        id={`${id}${cellName(at)}`}
        aria-colindex={at.col + 1}
        aria-selected={on}
        data-row={n}
        data-col={at.col}
        className={[styles.cell, look.fill || merged ? styles.solid : reach > wide ? styles.over : '', look.fill && !colored(look) ? styles.pale : '', on ? styles.selected : same(found, at) ? styles.found : ''].join(' ')}
        style={{left: numbers + lefts[at.col]!, width: wide, height: tall * rowHeight, '--fill': look.fill, '--ink': ink.light, '--ink-dark': ink.dark} as CSSProperties}
      >
        {c.t ? (
          <span
            style={{
              maxWidth: Math.max(wide, reach),
              ...(look.align ? {textAlign: look.align, width: '100%'} : {}),
              ...(look.bold ? {fontWeight: 700} : {}),
              ...(look.italic ? {fontStyle: 'italic'} : {}),
              ...(look.strike || linkOf(c) ? {textDecoration: [look.strike && 'line-through', linkOf(c) && 'underline'].filter(Boolean).join(' ')} : {}),
            }}
          >
            {markText(c.t.slice(0, 300), query).map((s, i) => (s.hit ? <mark key={i}>{s.text}</mark> : s.text))}
          </span>
        ) : null}
      </div>
    )
  }
  const line = (n: number, top: number) => {
    const cells = grid.cells(n).filter((c) => isShown(c.c))
    // 空白的格子平常不畫，點到或找到時才需要一個可以框起來的。
    for (const at of [selected, found]) if (at?.row === n && !cells.some((c) => c.c === at.col)) cells.push({c: at.col})
    return (
      <div key={n} role="row" aria-rowindex={n} className={styles.row} style={{top: top + (grid.upTo(n) - 1) * rowHeight}}>
        <div role="presentation" className={styles.stick} style={{width: side}}>
          <div role="rowheader" className={styles.number} style={{width: numbers}}>
            {n}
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
        {columnName(c)}
      </div>
    ))
  const range = (a: number, b: number) => Array.from({length: Math.max(0, b - a)}, (_, i) => a + i)
  const ruled = (columns: number[]) => columns.map((c) => <i key={c} className={styles.rule} style={{left: numbers + lefts[c + 1]! - 1}} />)
  const band = (
    <div aria-hidden="true" className={styles.band} style={{width: side}}>
      <i className={styles.rule} style={{left: numbers - 1}} />
      {ruled(range(0, cols - 1))}
    </div>
  )

  return (
    <div
      ref={box}
      role="grid"
      aria-label={`工作表 ${sheet.name}`}
      aria-rowcount={rows.at(-1) ?? 0}
      aria-colcount={sheet.widths.length}
      aria-activedescendant={target ? id + cellName(target) : undefined}
      tabIndex={0}
      className={styles.grid}
      style={{'--numbers': `${numbers}px`} as CSSProperties}
      onScroll={measure}
      onClick={pick}
      onKeyDown={move}
    >
      <div role="presentation" className={styles.canvas} style={total}>
        <div role="rowgroup" className={styles.head} style={{height: headHeight}}>
          {band}
          <div role="row" className={styles.letters}>
            <div role="presentation" className={styles.stick} style={{width: side}}>
              {letters(range(0, cols))}
            </div>
            {letters(range(from, to))}
          </div>
          {ruled(range(from, to))}
          {rows.slice(0, headRows).map((n) => line(n, letterHeight))}
        </div>
        <div role="rowgroup" className={styles.body} style={{height: total.height - headHeight}}>
          {band}
          {ruled(range(from, to))}
          {[...above, ...shown].map((n) => line(n, letterHeight - headHeight))}
        </div>
      </div>
    </div>
  )
}
