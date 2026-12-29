// 簡報：哪些檔案是簡報、在裡面找字。資料的樣子見契約的 Deck。
import type {components} from '../api/schema.gen.ts'

export type Deck = components['schemas']['Deck']
export type Slide = Deck['slides'][number]

export const isDeck = (name: string): boolean => /\.pptx$/i.test(name)

/** 有這段字的投影片，從 1 算起；不分大小寫，和表格裡的找法相同。 */
export function findSlides(slides: readonly Slide[], text: string): number[] {
  const want = text.trim().toLowerCase()
  return want ? slides.flatMap((s, i) => (s.text.toLowerCase().includes(want) ? [i + 1] : [])) : []
}

/** 捲到這裡時，正在看的是第幾張（從 1 算起）。tops 是每一張的上緣。參考線隨著捲動從畫面頂端移到底端，所以第一張與最後一張都輪得到。 */
export function slideAt(tops: readonly number[], view: {top: number; height: number; full: number}): number {
  const room = view.full - view.height
  const line = view.top + (room > 0 ? view.height * Math.min(1, view.top / room) : 0)
  return Math.max(1, tops.filter((t) => t <= line + 1).length)
}
