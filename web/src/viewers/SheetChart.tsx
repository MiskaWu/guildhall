import {useMemo, type CSSProperties} from 'react'
import {fontSize, figureOf, heightFor, kindName, pathOf, tableOf, type Chart, type Ink, type Shape} from '../core/chart.ts'
import styles from './sheet.module.css'

const inkStyle = (ink: Ink) => ({'--light': ink.light, '--dark': ink.dark}) as CSSProperties

/** 同一種、同一個顏色的併成一條路徑：一張圖表可以有幾千個點，格子上只要看得到就好。 */
function merged(shapes: readonly Shape[]) {
  const out = new Map<string, {shape: Shape; d: string}>()
  for (const shape of shapes) {
    if (shape.kind === 'dot' && !shape.size) continue
    const key = [shape.kind, shape.ink.light, shape.kind === 'area' || shape.kind === 'line' ? out.size : ''].join()
    const same = out.get(key)
    if (same) same.d += pathOf(shape)
    else out.set(key, {shape, d: pathOf(shape)})
  }
  return [...out.values()]
}

const mostHints = 600

type Props = {chart: Chart; width: number; height: number; /** 放大看：圖例全列、每個數字停上去看得到。 */ whole?: boolean}

export function SheetChart({chart, width, height, whole = false}: Props) {
  const figure = useMemo(() => figureOf(chart, width, height, whole), [chart, width, height, whole])
  const {plot, shapes} = figure
  const each = whole && shapes.length <= mostHints
  const parts = useMemo(() => (each ? shapes.map((shape) => ({shape, d: pathOf(shape)})) : merged(shapes)), [each, shapes])
  const rule = (l: (typeof figure.lines)[number], i: number) => <line key={i} x1={l.from.x} y1={l.from.y} x2={l.to.x} y2={l.to.y} className={l.zero ? styles.zero : styles.tick} />
  return (
    <svg viewBox={`0 0 ${width} ${height}`} width={width} height={height} className={styles.chart} role="img" aria-label={[kindName(chart), chart.title].filter(Boolean).join('：')} fontSize={fontSize}>
      {/* 裡面這層的邊界就是裁切範圍；多留 3 是線寬的一半 */}
      <svg x={plot.x - 3} y={plot.y - 3} width={plot.width + 6} height={plot.height + 6} viewBox={`-3 -3 ${plot.width + 6} ${plot.height + 6}`}>
        {figure.lines.filter((l) => !l.zero).map(rule)}
        {parts.map(({shape, d}, i) => (
          <path
            key={i}
            d={d}
            className={[styles.ink, styles[shape.kind], shape.kind === 'area' && shape.soft ? styles.soft : ''].join(' ')}
            style={{...inkStyle(shape.ink), ...(shape.kind === 'dot' ? {strokeWidth: shape.size} : {})}}
          />
        ))}
        {figure.lines.filter((l) => l.zero).map(rule)}
        {/* 滑鼠停上去看數字：折線的點很小，另外放一圈看不見的 */}
        {each
          ? shapes.map((shape, i) =>
              shape.kind === 'line' || shape.kind === 'area' ? null : (
                <path key={i} d={pathOf(shape)} className={shape.kind === 'dot' ? styles.near : styles.touch}>
                  <title>{shape.hint}</title>
                </path>
              ),
            )
          : null}
      </svg>
      {figure.legend.map((e, i) => (
        <g key={i}>
          <rect x={e.x} y={e.y} width={10} height={10} rx={2} className={`${styles.ink} ${styles.bar}`} style={inkStyle(e.ink)} />
          <text x={e.x + 15} y={e.y + 9.5}>
            {e.text}
          </text>
        </g>
      ))}
      {figure.words.map((w, i) => (
        <text key={i} x={w.x} y={w.y} textAnchor={w.anchor} className={w.strong ? styles.strong : ''}>
          {w.text}
        </text>
      ))}
    </svg>
  )
}

const mostRows = 200

/** 放大的圖表，下面收著每一個數字。標題寫在圖外面。 */
export function WholeChart({chart}: {chart: Chart}) {
  const untitled = useMemo(() => ({...chart, title: ''}), [chart])
  const {heads, rows} = useMemo(() => tableOf(chart), [chart])
  const width = 290 // 面板的寬度，字才會是原本的大小；手機比較寬，跟著放大
  return (
    <>
      <SheetChart chart={untitled} width={width} height={heightFor(chart, width)} whole />
      <details className={styles.numbers}>
        <summary>看數字</summary>
        <div>
          <table>
            <thead>
              <tr>
                <td />
                {heads.map((h, i) => (
                  <th key={i} scope="col">
                    <Dot ink={h.ink} />
                    {h.text}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.slice(0, mostRows).map((r, i) => (
                <tr key={i}>
                  <th scope="row">
                    <Dot ink={r.ink} />
                    {r.name}
                  </th>
                  {r.values.map((v, n) => (
                    <td key={n}>{v}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          {rows.length > mostRows ? <p className={styles.caption}>還有 {rows.length - mostRows} 列，下載原檔可以看到。</p> : null}
        </div>
      </details>
    </>
  )
}

const Dot = ({ink}: {ink: Ink | undefined}) => (ink ? <i aria-hidden="true" className={styles.swatch} style={inkStyle(ink)} /> : null)
