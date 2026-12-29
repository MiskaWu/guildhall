// PDF.js 的外殼：很大，所以打開簡報時才載入。用 legacy 版，手機上舊一點的瀏覽器也能跑。
// 不設 cMap、標準字型與 wasm 的位置：轉檔服務會把字型嵌進 PDF，用不到；網站的安全設定也不讓它編譯 wasm。
export type Pdf = {
  pages: number
  /** 第一頁的寬除以高；簡報的每一張都一樣大。 */
  ratio: number
  /** 把一頁畫成這麼寬（實際像素）的新畫布。signal 取消時丟出 AbortError。 */
  draw(page: number, width: number, signal: AbortSignal): Promise<HTMLCanvasElement>
  close(): void
}

const load = () => Promise.all([import('pdfjs-dist/legacy/build/pdf.mjs'), import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')])

/** 先載入 PDF.js：等轉檔的那幾秒就做，PDF 一到就能畫。載不到不要緊，openPdf 會再試一次並回報。 */
export const warmUp = (): void => void load().catch(() => {})

export async function openPdf(data: ArrayBuffer): Promise<Pdf> {
  const [pdfjs, worker] = await load()
  pdfjs.GlobalWorkerOptions.workerSrc = worker.default
  // 複製一份：PDF.js 會把資料整塊移交給它的執行緒，原本那份就空了。
  const task = pdfjs.getDocument({data: data.slice(0), useWasm: false, verbosity: pdfjs.VerbosityLevel.ERRORS})
  try {
    const doc = await task.promise
    const size = (await doc.getPage(1)).getViewport({scale: 1})
    return {
      pages: doc.numPages,
      ratio: size.width / size.height,
      async draw(n, width, signal) {
        const page = await doc.getPage(n)
        signal.throwIfAborted()
        const viewport = page.getViewport({scale: width / page.getViewport({scale: 1}).width})
        const canvas = document.createElement('canvas')
        canvas.width = Math.round(viewport.width)
        canvas.height = Math.round(viewport.height)
        const render = page.render({canvas, viewport})
        const stop = () => render.cancel()
        signal.addEventListener('abort', stop, {once: true})
        try {
          await render.promise
        } catch (e) {
          signal.throwIfAborted()
          throw e
        } finally {
          signal.removeEventListener('abort', stop)
        }
        return canvas
      },
      close: () => void task.destroy(),
    }
  } catch (e) {
    void task.destroy()
    throw e
  }
}
