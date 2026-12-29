import {describe, expect, it} from 'vitest'
import {findSlides, isDeck, slideAt} from './slides.ts'

describe('簡報', () => {
  it('認副檔名', () => {
    expect(['a.pptx', 'A.PPTX', 'a.ppt', 'pptx', 'a.pptx.md'].map(isDeck)).toEqual([true, true, false, false, false])
  })

  it('找字：回第幾張，不分大小寫；沒有字就是沒在找', () => {
    const slides = ['HERO_07 升星', '', '升星 hero_07'].map((text) => ({text, hidden: false}))
    expect(findSlides(slides, ' hero_07 ')).toEqual([1, 3])
    expect(findSlides(slides, '沒有')).toEqual([])
    expect(findSlides(slides, ' ')).toEqual([])
  })

  it('捲到哪裡算第幾張：第一張與最後一張都輪得到，一次露出好幾張也一樣', () => {
    const tops = [0, 100, 200, 300, 400] // 五張，每張 100 高，畫面一次看得到兩張半
    const at = (top: number) => slideAt(tops, {top, height: 250, full: 500})
    expect([0, 50, 125, 175, 250].map(at)).toEqual([1, 2, 3, 4, 5])
    expect(slideAt([0, 100], {top: 0, height: 500, full: 200})).toBe(1) // 不必捲
    expect(slideAt([8, 100], {top: 0, height: 100, full: 200})).toBe(1) // 第一張上面有留白
  })
})
