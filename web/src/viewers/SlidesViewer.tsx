import {useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode} from 'react'
import {isImeKey} from '../core/ime.ts'
import {markText} from '../core/sheet.ts'
import {findSlides, slideAt, type Slide} from '../core/slides.ts'
import {Button, CopyLink} from '../ui/index.ts'
import {FindBox} from './FindBox.tsx'
import {openPdf, warmUp, type Pdf} from './pdf.ts'
import frame from './sheet.module.css'
import styles from './slides.module.css'

/** 畫面的狀況：還在產生、拿到了 PDF、或沒有（說明為什麼，可以的話給重試）。 */
export type Pictures = {state: 'loading'} | {state: 'ready'; pdf: ArrayBuffer} | {state: 'none'; why: string; retry?: () => void}

type Props = {
  slides: readonly Slide[]
  pictures: Pictures
  /** 打開時停在第幾張（來自連結或搜尋結果）。 */
  start?: number
  /** 某一張的固定連結。 */
  linkTo: (page: number) => string
  /** 頁面放在旁邊的東西（分享紀錄）；有它就先不顯示這一張的文字。 */
  aside?: ReactNode
  /** 點了投影片：頁面把自己放的東西收起來。 */
  onPick: () => void
}

/** 把 PDF 打開。張數對不上時不用它：圖和文字會差一張，寧可只給文字。 */
function usePdf(pictures: Pictures, count: number): {pdf: Pdf | null; broken: boolean} {
  const data = pictures.state === 'ready' ? pictures.pdf : null
  const [opened, setOpened] = useState<{data: ArrayBuffer; pdf: Pdf | null} | null>(null)
  const waiting = pictures.state === 'loading'
  useEffect(() => {
    if (waiting) warmUp()
  }, [waiting])
  useEffect(() => {
    if (!data) return
    let gone = false
    let pdf: Pdf | null = null
    openPdf(data).then(
      (p) => {
        pdf = p
        if (gone || p.pages !== count) p.close()
        if (!gone) setOpened({data, pdf: p.pages === count ? p : null})
      },
      () => {
        if (!gone) setOpened({data, pdf: null})
      },
    )
    return () => {
      gone = true
      pdf?.close()
    }
  }, [data, count])
  const mine = opened && opened.data === data ? opened : null
  return {pdf: mine?.pdf ?? null, broken: !!mine && !mine.pdf}
}

export function SlidesViewer({slides, pictures, start, linkTo, aside, onPick}: Props) {
  const {pdf, broken} = usePdf(pictures, slides.length)
  const lost = !!start && start > slides.length
  const [page, setPage] = useState(start && !lost ? start : 1)
  const [picked, setPicked] = useState(false)
  const [query, setQuery] = useState('')
  const [hit, setHit] = useState(-1)
  const stage = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLElement>(null)
  // 按鈕或找字帶去的那一張，在自己動手捲之前都算數：畫面裡同時有好幾張時，光看捲到哪裡分不出是哪一張。
  const held = useRef(true)
  const shown = useRef(page)

  const hits = useMemo(() => findSlides(slides, query), [slides, query])
  const marked = (text: string) => markText(text, query).map((s, i) => (s.hit ? <mark key={i}>{s.text}</mark> : s.text))
  const why = broken ? '這份簡報的畫面打不開，先列出每一張的文字；下載原檔可以看到完整的樣子。' : pictures.state === 'none' ? pictures.why : null
  const slide = slides[page - 1]

  const show = (n: number) => {
    held.current = true
    setPage(Math.min(Math.max(n, 1), slides.length))
  }
  const goTo = (i: number, found = hits) => {
    if (!found.length) return setHit(-1)
    const n = (i + found.length) % found.length
    setHit(n)
    show(found[n]!)
  }
  const find = (text: string) => {
    if (text.trim() === query.trim()) return
    setQuery(text)
    // 從正在看的這一張往後找；後面沒有才回到最前面。
    const found = findSlides(slides, text)
    goTo(Math.max(0, found.findIndex((n) => n >= page)), found)
  }

  // 換了一張、或文字換成畫面（高度全變了），都把這一張捲到眼前。
  useLayoutEffect(() => {
    shown.current = page
    if (held.current) reveal(stage.current, page, 'start')
    reveal(list.current, page, 'nearest')
  }, [page, pdf])

  // 寬度變了（旁邊打開文字、手機轉向、拉視窗），每一張的高度都跟著變，正在看的那一張會跑掉，把它帶回來。
  // 只看寬度：手機捲動時網址列收起來只改高度，那時不能動它。
  const any = slides.length > 0
  useEffect(() => {
    const el = stage.current
    if (!any || !el) return
    let width = el.clientWidth
    const sized = new ResizeObserver(() => {
      if (el.clientWidth === width) return
      width = el.clientWidth
      reveal(el, shown.current, 'start')
    })
    sized.observe(el)
    return () => sized.disconnect()
  }, [any])

  const onScroll = () => {
    const el = stage.current!
    if (held.current) return
    const tops = [...el.querySelectorAll<HTMLElement>('[data-page]')].map((s) => s.offsetTop)
    setPage(slideAt(tops, {top: el.scrollTop, height: el.clientHeight, full: el.scrollHeight}))
  }
  const letGo = () => {
    held.current = false
  }

  if (!slide) return <p className={frame.empty}>這份簡報沒有投影片。</p>
  return (
    <div className={frame.viewer}>
      <div className={frame.tools}>
        <div className={styles.pager}>
          <button type="button" aria-label="上一張" disabled={page <= 1} onClick={() => show(page - 1)}>
            ‹
          </button>
          <output aria-label="正在看第幾張">
            {page} / {slides.length}
          </output>
          <button type="button" aria-label="下一張" disabled={page >= slides.length} onClick={() => show(page + 1)}>
            ›
          </button>
        </div>
        <FindBox label="在這份簡報裡找" query={query} total={hits.length} at={hit} onFind={find} onGo={goTo} />
      </div>
      {lost ? (
        <p role="status" className={frame.note}>
          連結指的是第 {start} 張，這一版只有 {slides.length} 張。
        </p>
      ) : null}
      {pictures.state !== 'none' && !pdf && !broken ? (
        <p role="status" className={frame.note}>
          正在產生畫面，第一次打開要等幾秒。先看文字。
        </p>
      ) : why ? (
        <p role="status" className={frame.note}>
          {why}
          {pictures.state === 'none' && pictures.retry ? (
            <>
              {' '}
              <Button onClick={pictures.retry}>再試一次</Button>
            </>
          ) : null}
        </p>
      ) : null}
      <div
        className={frame.main}
        onKeyDown={(e) => {
          if (e.key !== 'Escape' || !picked || isImeKey(e.nativeEvent)) return
          setPicked(false)
          stage.current?.focus({preventScroll: true})
        }}
      >
        {pdf ? (
          <nav ref={list} aria-label="投影片" className={styles.list} data-scroll>
            {slides.map((s, i) => (
              <button key={i} type="button" data-page={i + 1} aria-label={`第 ${i + 1} 張`} aria-current={i + 1 === page || undefined} data-hit={hits.includes(i + 1) || undefined} onClick={() => show(i + 1)}>
                <span>{i + 1}</span>
                <Picture pdf={pdf} page={i + 1} dim={s.hidden} />
              </button>
            ))}
          </nav>
        ) : null}
        <div ref={stage} className={styles.stage} tabIndex={0} role="group" aria-label="投影片的內容" data-scroll onScroll={onScroll} onWheel={letGo} onTouchMove={letGo} onPointerDown={letGo} onKeyDown={letGo}>
          {slides.map((s, i) => {
            const n = i + 1
            const title = `第 ${n} 張${s.hidden ? '（放映時隱藏）' : ''}`
            return (
              <section key={i} data-page={n} aria-label={title} data-found={hits[hit] === n || undefined}>
                {pdf ? (
                  <button
                    type="button"
                    className={styles.slide}
                    aria-label={`看第 ${n} 張的文字`}
                    aria-expanded={!aside && picked && page === n}
                    onClick={() => {
                      held.current = true
                      setPage(n)
                      setPicked(true)
                      onPick()
                    }}
                  >
                    <Picture pdf={pdf} page={n} />
                  </button>
                ) : (
                  <div className={styles.words}>{s.text ? marked(s.text) : <em>這一張沒有字</em>}</div>
                )}
                <p>{title}</p>
              </section>
            )
          })}
        </div>
        {aside ? (
          <aside aria-label="文件的分享紀錄" className={frame.panel}>
            {aside}
          </aside>
        ) : pdf && picked ? (
          <aside aria-label="這一張的文字" className={frame.panel}>
            <div className={frame.panelHead}>
              <h2>
                第 {page} 張{slide.hidden ? <small>放映時隱藏</small> : null}
              </h2>
              <Button onClick={() => setPicked(false)}>關閉</Button>
            </div>
            <p className={frame.whole}>{slide.text ? marked(slide.text) : '這一張沒有字。'}</p>
            <CopyLink key={page} link={linkTo(page)}>
              複製這一張的連結
            </CopyLink>
          </aside>
        ) : null}
      </div>
    </div>
  )
}

/** 把第 n 張捲到眼前；只捲這一塊，不動整頁。 */
function reveal(box: HTMLElement | null, page: number, where: 'start' | 'nearest') {
  const at = box?.querySelector<HTMLElement>(`[data-page="${page}"]`)
  if (!box || !at) return
  const [top, bottom] = [at.offsetTop, at.offsetTop + at.offsetHeight]
  if (where === 'start' || top < box.scrollTop) box.scrollTop = top - 8
  else if (bottom > box.scrollTop + box.clientHeight) box.scrollTop = bottom - box.clientHeight + 8
}

const maxWidth = 2560 // 像素；再大也看不出差別，手機的記憶體會不夠

/** 一張投影片的畫面。只畫眼前與前後一個畫面內的，捲遠了就放掉：幾十張一起留著，手機的記憶體放不下。 */
function Picture({pdf, page, dim}: {pdf: Pdf; page: number; dim?: boolean}) {
  const box = useRef<HTMLSpanElement>(null)
  const [near, setNear] = useState(false)
  const [width, setWidth] = useState(0)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const el = box.current!
    const seen = new IntersectionObserver((all) => setNear(all.at(-1)!.isIntersecting), {root: el.closest('[data-scroll]'), rootMargin: '100% 0px'})
    const sized = new ResizeObserver(() => setWidth(Math.min(maxWidth, Math.round(el.clientWidth * Math.min(3, devicePixelRatio)))))
    seen.observe(el)
    sized.observe(el)
    return () => {
      seen.disconnect()
      sized.disconnect()
    }
  }, [])
  useEffect(() => {
    if (!near) {
      box.current!.replaceChildren()
      return
    }
    if (!width) return
    const stop = new AbortController()
    pdf.draw(page, width, stop.signal).then(
      (canvas) => {
        if (!stop.signal.aborted) box.current!.replaceChildren(canvas) // 畫好才換上去，調整視窗大小時不會閃
      },
      () => {
        if (!stop.signal.aborted) setFailed(true)
      },
    )
    return () => stop.abort()
  }, [pdf, page, near, width])
  return (
    <>
      <span ref={box} className={styles.picture} style={{aspectRatio: pdf.ratio, ['--ratio' as string]: pdf.ratio}} data-dim={dim || undefined} />
      {failed ? <span className={styles.failed}>這一張畫不出來，點一下看文字</span> : null}
    </>
  )
}
