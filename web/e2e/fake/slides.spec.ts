import {expect, test, type Page} from '@playwright/test'
import {pageColors} from '../../src/api/fakeSlides.ts'

// jsdom 不會畫圖也沒有版面：畫出來的是不是那一張、停在哪、捲動時數到第幾張，只能在真瀏覽器驗。
// 假的 PDF 一頁一種底色，看顏色就知道是第幾頁。
const slide = (page: Page, n: number) => page.locator(`section[data-page="${n}"]`)
const stage = (page: Page) => page.getByRole('group', {name: '投影片的內容'})
const count = (page: Page) => page.getByLabel('正在看第幾張')

// 開發模式沒有打包，機器忙的時候光是載入 PDF.js 就要十秒左右（實測 8～11 秒），所以第一次看到畫面的等待放寬。
// 打包後的速度在 ../real/90-upload.spec.ts 用一般的上限驗。
test.slow()
const drawn = (page: Page, n: number) => expect(slide(page, n).locator('canvas')).toBeVisible({timeout: 40_000})

const colorIn = (canvas: HTMLCanvasElement) => {
  const [r, g, b] = canvas.getContext('2d')!.getImageData(5, 5, 1, 1).data
  return '#' + [r!, g!, b!].map((v) => v.toString(16).padStart(2, '0')).join('')
}
const color = (page: Page, n: number) => slide(page, n).locator('canvas').evaluate(colorIn)

/** 這一張在看得到的範圍裡，上緣貼著上面；最後幾張捲不到那麼上面，就只要求整張露出來。 */
async function onView(page: Page, n: number) {
  const [box, view] = [(await slide(page, n).locator('canvas').boundingBox())!, (await stage(page).boundingBox())!]
  expect(box.y).toBeGreaterThanOrEqual(view.y)
  expect(box.y + box.height).toBeLessThanOrEqual(view.y + view.height + 1)
  expect(box.x).toBeGreaterThanOrEqual(view.x)
  expect(box.x + box.width).toBeLessThanOrEqual(view.x + view.width + 1)
}

for (const [name, viewport] of [['桌面', {width: 1280, height: 800}], ['手機', {width: 380, height: 800}]] as const) {
  test.describe(name, () => {
    test.use({viewport})

    test('打開先有文字，接著換成畫面；整張看得完，整頁不捲動', async ({page}) => {
      await page.goto('/docs/plan')
      await expect(stage(page)).toContainText('升星規則')
      await drawn(page, 1)
      expect(await color(page, 1)).toBe(pageColors[0])
      await onView(page, 1)
      await expect(page.getByText('正在產生畫面')).toHaveCount(0)
      await expect(page.getByRole('navigation', {name: '投影片'})).toBeVisible({visible: name === '桌面'})
      expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
      const {ratio, sharp} = await slide(page, 1).locator('canvas').evaluate((c: HTMLCanvasElement) => ({ratio: c.clientWidth / c.clientHeight, sharp: c.width / c.clientWidth}))
      expect(ratio).toBeCloseTo(16 / 9, 1)
      expect(sharp).toBeGreaterThanOrEqual(0.99) // 畫的像素不比顯示的少，不會糊
      if (name === '手機') expect((await count(page).boundingBox())!.y).toBeLessThan((await page.getByLabel('在這份簡報裡找').boundingBox())!.y + 40) // 同一列
    })

    test('連結與搜尋結果停在那一張，文字換成畫面之後也還在那一張', async ({page}) => {
      await page.goto('/search?q=' + encodeURIComponent('里程碑'))
      await page.getByRole('link', {name: '春季改版企劃'}).click()
      await expect(page).toHaveURL(/\/docs\/plan\?v=2&page=7$/)
      await drawn(page, 7)
      expect(await color(page, 7)).toBe(pageColors[6])
      await onView(page, 7)
      await expect(count(page)).toHaveText('7 / 8')
    })

    test('自己捲：數字跟著走，最後一張也數得到；翻頁從那裡接下去', async ({page}) => {
      await page.goto('/docs/plan')
      await drawn(page, 1)
      await expect(slide(page, 8).locator('canvas')).toHaveCount(0) // 遠的先不畫
      await stage(page).hover()
      await page.mouse.wheel(0, 20_000)
      await expect(count(page)).toHaveText('8 / 8')
      await drawn(page, 8)
      await expect(slide(page, 1).locator('canvas')).toHaveCount(0) // 捲遠了就放掉
      await page.getByRole('button', {name: '上一張'}).click()
      await expect(count(page)).toHaveText('7 / 8')
      await drawn(page, 7)
      await onView(page, 7)
      await page.getByRole('button', {name: '下一張'}).click()
      await expect(count(page)).toHaveText('8 / 8')
      await expect(page.getByRole('button', {name: '下一張'})).toBeDisabled()
      await stage(page).hover()
      await page.mouse.wheel(0, -20_000)
      await expect(count(page)).toHaveText('1 / 8')
    })

    test('點一張：文字在旁邊（手機在下面），那一張還看得到', async ({page}) => {
      await page.goto('/docs/plan?v=2&page=3')
      await drawn(page, 3)
      await page.getByRole('button', {name: '看第 3 張的文字'}).click()
      const words = page.getByRole('complementary', {name: '這一張的文字'})
      await expect(words).toContainText('確認升星')
      await drawn(page, 3)
      const [box, side] = [(await slide(page, 3).locator('canvas').boundingBox())!, (await words.boundingBox())!]
      if (name === '桌面') expect(side.x).toBeGreaterThanOrEqual(box.x + box.width)
      else {
        expect(side.y).toBeGreaterThan(box.y + box.height / 2)
        expect(box.width).toBeGreaterThan(340)
      }
      expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
      await page.keyboard.press('Escape')
      await expect(words).toHaveCount(0)
      await expect(stage(page)).toBeFocused()
    })

    test('轉不出畫面的那一版：逐張的文字，說明為什麼', async ({page}) => {
      await page.goto('/docs/plan?v=1')
      await expect(page.getByText(/這份簡報轉不出畫面/)).toBeVisible()
      await expect(slide(page, 2)).toContainText('改為在營地確認')
      await expect(page.locator('canvas')).toHaveCount(0)
    })
  })
}

test.describe('桌面', () => {
  test('縮圖點了就到那一張；視窗變窄，縮圖收起來、投影片重畫成新的大小', async ({page}) => {
    await page.setViewportSize({width: 1280, height: 800})
    await page.goto('/docs/plan')
    const thumb = page.getByRole('navigation', {name: '投影片'}).getByRole('button', {name: '第 5 張'})
    await expect(thumb.locator('canvas')).toBeVisible({timeout: 40_000})
    expect(await thumb.locator('canvas').evaluate(colorIn)).toBe(pageColors[4])
    await thumb.click()
    await expect(count(page)).toHaveText('5 / 8')
    await drawn(page, 5)
    await onView(page, 5)
    await page.setViewportSize({width: 600, height: 800})
    await expect(thumb).toBeHidden()
    await expect.poll(() => slide(page, 5).locator('canvas').evaluate((c: HTMLCanvasElement) => Math.abs(c.width - c.clientWidth * devicePixelRatio))).toBeLessThanOrEqual(1)
    expect(await color(page, 5)).toBe(pageColors[4])
    await expect(count(page)).toHaveText('5 / 8')
    await onView(page, 5)
    // 自己捲過之後再變寬，也還在看同一張。
    await stage(page).hover()
    await page.mouse.wheel(0, -400)
    await expect(count(page)).not.toHaveText('5 / 8')
    const now = Number((await count(page).textContent())!.split('/')[0])
    await page.setViewportSize({width: 1280, height: 800})
    await expect(thumb).toBeVisible()
    await drawn(page, now)
    await expect(count(page)).toHaveText(`${now} / 8`)
    await onView(page, now)
  })
})
