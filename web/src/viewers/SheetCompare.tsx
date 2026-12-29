import {useLayoutEffect, useMemo, useRef, useState} from 'react'
import {originOf, type At, type Workbook} from '../core/sheet.ts'
import {cellKey, changeAt, compareBooks, marksOf, splitSame, type Change, type SheetDiff, type Side} from '../core/sheetDiff.ts'
import styles from './sheet.module.css'
import {SheetGrid} from './SheetGrid.tsx'

type Props = {before: Workbook; after: Workbook; /** 兩版各叫什麼。 */ names: readonly [before: string, after: string]}

const sideBySide = 1000 // 比這個窄就放不下兩張表，改成一張合在一起的
const listed = 100 // 變更清單一次畫幾處

type Stop = {sheet: number; /** null 是整張工作表。 */ change: Change | null}

/** 兩版試算表的差別：寬的畫面左右各一張、一起捲；窄的合成一張。旁邊（手機在下面）是每一處的前後兩個值。 */
export function SheetCompare({before, after, names}: Props) {
  const diff = useMemo(() => compareBooks(before, after), [before, after])
  // 每一處不同照順序排成一串，可以一直按下一個。整張多出來或消失的工作表算一處。
  const stops = useMemo(() => diff.sheets.flatMap((s, sheet): Stop[] => (s.state === 'both' ? s.changes.map((change) => ({sheet, change})) : [{sheet, change: null}])), [diff])
  const first = stops[0]
  // stop 是停在第幾處；on 是 false 的時候，停在它後面、下一處之前。
  const [place, setPlace] = useState({sheet: first?.sheet ?? 0, at: first?.change?.at ?? null, stop: first ? 0 : -1, on: !!first})
  const [list, setList] = useState(true)
  const area = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(true)
  useLayoutEffect(() => {
    const el = area.current!
    const measure = () => setWide((el.clientWidth || sideBySide) >= sideBySide) // jsdom 量不到大小
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(el)
    return () => watch.disconnect()
  }, [])

  const sheet = diff.sheets[place.sheet]
  const start = stops.findIndex((s) => s.sheet >= place.sheet) // 這張工作表的第一處
  const goTo = (i: number) => {
    const stop = (i + stops.length) % stops.length
    const s = stops[stop]!
    setPlace({sheet: s.sheet, at: s.change?.at ?? null, stop, on: true})
  }
  const open = (i: number) => {
    const next = stops.findIndex((s) => s.sheet >= i)
    if (stops[next]?.sheet === i) goTo(next)
    else setPlace({sheet: i, at: null, stop: (next < 0 ? stops.length : next) - 1, on: false})
  }
  const pick = (at: At) => {
    const own = changeAt(sheet!, at)
    if (own >= 0) return setPlace({...place, at, stop: start + own, on: true})
    const later = stops.findIndex((s) => s.sheet > place.sheet || (s.sheet === place.sheet && s.change && (s.change.at.row > at.row || (s.change.at.row === at.row && s.change.at.col > at.col))))
    setPlace({...place, at, stop: (later < 0 ? stops.length : later) - 1, on: false})
  }
  // 兩張表一起捲。大小一樣，另一張跟上之後位置就相同，不會你追我、我追你。
  const follow = (from: HTMLElement) => {
    for (const el of area.current!.querySelectorAll<HTMLElement>('[role=grid]')) {
      if (Math.abs(el.scrollTop - from.scrollTop) > 1) el.scrollTop = from.scrollTop
      if (Math.abs(el.scrollLeft - from.scrollLeft) > 1) el.scrollLeft = from.scrollLeft
    }
  }

  if (!sheet) return <p className={styles.empty}>這兩版都沒有工作表。</p>
  const cut = diff.sheets.some((s) => s.cut)
  return (
    <div className={styles.viewer}>
      <div className={styles.tools}>
        <div role="group" aria-label="工作表" className={styles.tabs}>
          {diff.sheets.map((s, i) => (
            <button key={i} type="button" aria-pressed={i === place.sheet} onClick={() => open(i)}>
              {s.name}
              {s.state !== 'both' ? (
                <span className={`${styles.tabNote} ${s.state === '+' ? styles.plus : styles.minus}`}>{s.state === '+' ? '＋ 新增' : '－ 刪掉'}</span>
              ) : s.changes.length ? (
                <span className={styles.count}>{s.changes.length}</span>
              ) : null}
            </button>
          ))}
        </div>
        <div role="group" aria-label="不同的地方" className={styles.steps}>
          <output>{!stops.length ? '沒有不同' : place.on ? `第 ${place.stop + 1} 處，共 ${stops.length} 處` : `共 ${stops.length} 處不同`}</output>
          <button type="button" disabled={!stops.length} onClick={() => goTo(place.on ? place.stop - 1 : place.stop)}>
            上一個
          </button>
          <button type="button" disabled={!stops.length} onClick={() => goTo(place.stop + 1)}>
            下一個
          </button>
          <button type="button" aria-expanded={list} onClick={() => setList(!list)}>
            清單
          </button>
        </div>
      </div>
      <div ref={area} className={styles.main}>
        {(wide ? (['before', 'after'] as const) : (['merged'] as const)).map((side) => (
          <Pane key={`${place.sheet} ${side}`} sheet={sheet} side={side} names={names} looks={side === 'before' ? before.styles : side === 'after' ? after.styles : diff.styles} at={place.at} onSelect={pick} onScroll={follow} />
        ))}
        {list ? <ChangeList key={place.sheet} sheet={sheet} at={place.at} current={place.on ? place.stop - start : -1} names={names} onGo={(i) => goTo(start + i)} /> : null}
      </div>
      <p className={styles.note}>
        {cut ? '有一版的表格太大，後面的沒有送來，只比了前面。' : ''}比的是文字、連結與時程的色塊；格式、圖片與圖表沒有比。
      </p>
    </div>
  )
}

type PaneProps = {sheet: SheetDiff; side: Side; names: Props['names']; looks: Workbook['styles']; at: At | null; onSelect: (at: At) => void; onScroll: (el: HTMLElement) => void}

function Pane({sheet, side, names, looks, at, onSelect, onScroll}: PaneProps) {
  const grid = sheet[side]
  const marks = useMemo(() => marksOf(sheet, side), [sheet, side])
  const [old, now] = names
  const name = side === 'before' ? old : side === 'after' ? now : `${now}，標出和${old}不同的地方`
  const missing = (side === 'before' && sheet.state === '+') || (side === 'after' && sheet.state === '-')
  return (
    <section aria-label={name} className={styles.pane}>
      <p className={styles.paneName}>{name}</p>
      {missing ? (
        <p className={styles.empty}>這一版沒有「{sheet.name}」這張工作表。</p>
      ) : grid.rows.length ? (
        <SheetGrid grid={grid} styles={looks} selected={at ? originOf(grid, at) : null} found={null} query="" onSelect={onSelect} label={`${name}的工作表 ${sheet.name}`} marks={marks} onScroll={onScroll} />
      ) : (
        <p className={styles.empty}>這張工作表是空的。</p>
      )}
    </section>
  )
}

const signs = {'+': ['＋', styles.signPlus], '-': ['－', styles.signMinus], '≠': ['≠', styles.signDiffers]} as const

function ChangeList({sheet, at, current, names, onGo}: {sheet: SheetDiff; at: At | null; current: number; names: Props['names']; onGo: (i: number) => void}) {
  const {changes, state} = sheet
  const box = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const item = box.current!.querySelector('[aria-current]')
    if (item && 'scrollIntoView' in item) item.scrollIntoView({block: 'nearest'}) // jsdom 沒有
  }, [current])
  const from = Math.floor(Math.max(0, current) / listed) * listed
  const shown = changes.slice(from, from + listed)
  // 點到的格子字太長看不完，這裡寫出整段；停在某一處的時候，清單裡已經有了。
  const now = changes[current]?.at
  const text = at && cellKey(now ?? {row: 0, col: 0}) !== cellKey(at) ? sheet.merged.at(originOf(sheet.merged, at))?.t : undefined
  return (
    <aside ref={box} aria-label="變更清單" className={`${styles.panel} ${styles.changes}`}>
      <h2>{state === '+' ? `「${sheet.name}」是${names[1]}才有的` : state === '-' ? `「${sheet.name}」在${names[1]}已經沒有了` : changes.length ? `這張工作表有 ${changes.length} 處不同` : '這張工作表兩版一樣'}</h2>
      {text ? <p className={styles.whole}>{text}</p> : null}
      {from ? (
        <button type="button" onClick={() => onGo(from - 1)}>
          前面還有 {from} 處
        </button>
      ) : null}
      <ol start={from + 1}>
        {shown.map((c, i) => (
          <li key={from + i}>
            <button type="button" className={styles.change} aria-current={from + i === current || undefined} onClick={() => onGo(from + i)}>
              <ChangeText change={c} />
            </button>
          </li>
        ))}
      </ol>
      {from + listed < changes.length ? (
        <button type="button" onClick={() => onGo(from + listed)}>
          後面還有 {changes.length - from - listed} 處
        </button>
      ) : null}
    </aside>
  )
}

function ChangeText({change: c}: {change: Change}) {
  if (c.kind === 'row' || c.kind === 'col') {
    const [sign, tone] = signs[c.sign]
    const unit = c.kind === 'row' ? '列' : '欄'
    return (
      <>
        <b className={tone} aria-hidden="true">
          {sign}
        </b>
        <span>
          <span className={styles.where}>
            {c.names.slice(0, 5).join('、')}
            {c.count > 5 ? `…等 ${c.count} ${unit}` : ''}
          </span>
          <small>
            {c.sign === '+' ? '多了' : '少了'} {c.count} {unit}，{c.place}
          </small>
        </span>
      </>
    )
  }
  const [sign, tone] = signs['≠']
  const parts = c.kind === 'cell' && c.before && c.after ? splitSame(c.before, c.after) : [c.before, c.after].map((t): [string, string, string] => [t, '', ''])
  return (
    <>
      <b className={tone} aria-hidden="true">
        {sign}
      </b>
      <span>
        <span className={styles.where}>{c.where}</span>
        <small>
          {c.kind === 'paint' ? '色塊改了' : c.link ? '連結改了' : '改了'}，{c.place}
        </small>
        {parts.map(([head, changed, tail], i) => (
          <span key={i} className={styles.value}>
            <i>{i ? '後' : '前'}</i>
            <span>
              {head}
              {changed ? <mark>{changed}</mark> : null}
              {tail}
              {head || changed || tail ? '' : '（空白）'}
            </span>
          </span>
        ))}
      </span>
    </>
  )
}
