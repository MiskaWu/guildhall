import {useLayoutEffect, useMemo, useRef, useState, type ReactNode} from 'react'
import {isImeKey} from '../core/ime.ts'
import {cellName, findAll, linkOf, markText, missingNote, originOf, parseCell, rowView, viewOf, type At, type SheetView, type Workbook} from '../core/sheet.ts'
import {Button, CopyLink} from '../ui/index.ts'
import styles from './sheet.module.css'
import {SheetGrid} from './SheetGrid.tsx'

type Props = {
  book: Workbook
  /** 打開時停在哪一格（來自連結或搜尋結果）。 */
  start?: {sheet: string; cell: string}
  /** 某一格的固定連結。 */
  linkTo: (sheet: string, cell: string) => string
  /** 頁面放在旁邊的東西（分享紀錄）；有它就先不顯示整列內容。 */
  aside?: ReactNode
  /** 點了格子：頁面把自己放的東西收起來。 */
  onPick: () => void
}

type Place = {sheet: number; at: At | null}

/** 連結指的工作表與格子。工作表不在這一版裡、或格子在表格外面，就停在第一張。 */
function placeOf(book: Workbook, start: Props['start']): Place & {lost: boolean} {
  const sheet = start ? book.sheets.findIndex((s) => s.name === start.sheet) : 0
  const at = start ? parseCell(start.cell) : null
  const s = book.sheets[sheet]
  if (!start) return {sheet: 0, at: null, lost: false}
  if (!s || !at || at.col >= s.widths.length || at.row > (s.rows.at(-1)?.n ?? 0)) return {sheet: Math.max(sheet, 0), at: null, lost: true}
  return {sheet, at, lost: false}
}

export function SheetViewer({book, start, linkTo, aside, onPick}: Props) {
  const [opened] = useState(() => placeOf(book, start))
  const [place, setPlace] = useState<Place>(opened)
  const [query, setQuery] = useState('')
  const [text, setText] = useState('') // 欄位裡的字；組字中還沒拿去找
  const [hit, setHit] = useState(-1)
  const area = useRef<HTMLDivElement>(null)

  const views = useMemo(() => book.sheets.map((s) => viewOf(s, book.styles)), [book])
  const hits = useMemo(() => findAll(book.sheets, query), [book, query])
  const counts = useMemo(() => {
    const n = book.sheets.map(() => 0)
    for (const h of hits) n[h.sheet]!++
    return n
  }, [book, hits])
  const note = missingNote(book)
  const view = views[place.sheet]
  const selected = view && place.at ? originOf(view.grid, place.at) : null
  const current = hits[hit]
  const found = !selected && current?.sheet === place.sheet && view ? originOf(view.grid, current) : null

  const focusGrid = () => area.current?.querySelector<HTMLElement>('[role=grid]')?.focus({preventScroll: true})
  const goTo = (i: number, list = hits) => {
    if (!list.length) return setHit(-1)
    const n = (i + list.length) % list.length
    setHit(n)
    setPlace({sheet: list[n]!.sheet, at: null})
  }
  const find = (value: string) => {
    if (value.trim() === query.trim()) return
    setQuery(value)
    const list = findAll(book.sheets, value)
    // 先停在正在看的這張工作表裡的第一個；這張沒有才換到別張。
    goTo(Math.max(0, list.findIndex((h) => h.sheet === place.sheet)), list)
  }
  const open = (sheet: number) => {
    setPlace({sheet, at: null})
    setHit(hits.findIndex((h) => h.sheet === sheet))
  }
  const close = () => {
    setPlace({...place, at: null})
    focusGrid()
  }

  if (!view) return <p className={styles.empty}>這份試算表沒有工作表。</p>
  return (
    <div className={styles.viewer}>
      <div className={styles.tools}>
        <div role="group" aria-label="工作表" className={styles.tabs}>
          {book.sheets.map((s, i) => (
            <button key={i} type="button" aria-pressed={i === place.sheet} onClick={() => open(i)}>
              {s.name}
              {counts[i] ? <span className={styles.count}>{counts[i]}</span> : null}
            </button>
          ))}
        </div>
        <div role="search" className={styles.find}>
          <input
            type="search"
            aria-label="在這份表裡找"
            placeholder="在這份表裡找"
            value={text}
            onChange={(e) => {
              setText(e.target.value)
              if (!(e.nativeEvent as InputEvent).isComposing) find(e.target.value)
            }}
            onCompositionEnd={(e) => find(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || isImeKey(e.nativeEvent)) return
              e.preventDefault()
              goTo(hit + (e.shiftKey ? -1 : 1))
            }}
          />
          {query.trim() ? (
            <>
              <output>{!hits.length ? '沒有' : hit < 0 ? `${hits.length} 個` : `${hit + 1}/${hits.length}`}</output>
              <button type="button" disabled={!hits.length} onClick={() => goTo(hit + 1)}>
                下一個
              </button>
            </>
          ) : null}
        </div>
      </div>
      {opened.lost ? (
        <p role="status" className={styles.note}>
          連結指的是工作表「{start!.sheet}」的 {start!.cell}，這一版的表格裡沒有這一格。
        </p>
      ) : null}
      <div
        ref={area}
        className={styles.main}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && place.at && !isImeKey(e.nativeEvent)) close()
        }}
      >
        {view.grid.rows.length ? (
          <SheetGrid
            key={place.sheet}
            grid={view.grid}
            styles={book.styles}
            selected={selected}
            found={found}
            query={query}
            onSelect={(at) => {
              setPlace({...place, at})
              onPick()
            }}
          />
        ) : (
          <p className={styles.empty}>這張工作表是空的。</p>
        )}
        {aside ? (
          <SidePanel label="文件的分享紀錄">{aside}</SidePanel>
        ) : selected ? (
          <SidePanel label="整列內容">
            <RowDetail view={view} book={book} at={selected} query={query} onClose={close} />
            <CopyLink key={cellName(selected)} link={linkTo(view.grid.sheet.name, cellName(selected))}>
              複製這一格的連結
            </CopyLink>
          </SidePanel>
        ) : null}
      </div>
      {note ? <p className={styles.note}>{note}</p> : null}
    </div>
  )
}

function SidePanel({label, children}: {label: string; children: ReactNode}) {
  return (
    <aside aria-label={label} className={styles.panel}>
      {children}
    </aside>
  )
}

/** 格子上的連結。寫出會到哪個網站：格子裡的字不一定說得準。 */
function OutLink({to}: {to: string | undefined}) {
  if (!to) return null
  return (
    <a href={to} target="_blank" rel="noreferrer noopener" className={styles.out}>
      打開連結<small>{new URL(to).host}</small>
    </a>
  )
}

function RowDetail({view, book, at, query, onClose}: {view: SheetView; book: Workbook; at: At; query: string; onClose: () => void}) {
  const isHeader = view.header !== null && at.row <= view.header
  const {title, link, fields, bars} = rowView(view, book.styles, at.row)
  const marked = (text: string) => markText(text, query).map((s, i) => (s.hit ? <mark key={i}>{s.text}</mark> : s.text))
  // 欄位多、面板矮（手機）的時候，點的那一欄和它的連結要直接看得到；點名稱那一格就回到最上面。
  const head = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const panel = head.current!.parentElement!
    const now = panel.querySelector<HTMLElement>('[data-now]')
    if (!now) panel.scrollTop = 0
    else if ('scrollIntoView' in now) now.scrollIntoView({block: 'nearest'}) // jsdom 沒有
  }, [view, at.row, at.col])
  return (
    <>
      <div ref={head} className={styles.panelHead}>
        <h2>
          {isHeader ? '標題列' : title ? marked(title) : '這一列沒有字'}
          <small>{cellName(at)}</small>
        </h2>
        <Button onClick={onClose}>關閉</Button>
      </div>
      {isHeader ? (
        <>
          <p className={styles.whole}>{marked(view.grid.at(at)?.t ?? '')}</p>
          <OutLink to={linkOf(view.grid.at(at))} />
        </>
      ) : (
        <>
          <OutLink to={link} />
          {fields.length ? (
            <dl className={styles.fields}>
              {fields.map((f) => (
                <div key={f.col} style={{display: 'contents'}}>
                  <dt>{f.label}</dt>
                  <dd data-now={f.col === at.col || undefined}>
                    {f.fill ? (
                      <span className={styles.chip} style={{background: f.fill, color: f.ink}}>
                        {marked(f.text)}
                      </span>
                    ) : (
                      marked(f.text)
                    )}
                    <OutLink to={f.link} />
                  </dd>
                </div>
              ))}
            </dl>
          ) : null}
          {bars ? (
            <div>
              <div className={styles.bars} aria-hidden="true" style={bars.fills.length > 60 ? {gap: 0} : undefined}>
                {bars.fills.map((fill, i) => (
                  <i key={i} style={{background: fill}} />
                ))}
              </div>
              <p className={styles.caption}>有底色：{bars.ranges}</p>
            </div>
          ) : null}
        </>
      )}
    </>
  )
}
