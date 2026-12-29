import {expect, test, type Page} from '@playwright/test'
import {Ime, openCompare} from '../support.ts'

// jsdom 沒有版面與捲動，表格「停在哪、什麼固定不動、顏色對不對」只能在真瀏覽器驗。
const url = (sheet: string, cell: string) => `/docs/schedule?v=2&sheet=${encodeURIComponent(sheet)}&cell=${cell}`
const grid = (page: Page) => page.getByRole('grid')
const cell = (page: Page, row: number, col: number) => page.locator(`[data-row="${row}"][data-col="${col}"]`)
const box = async (page: Page, row: number, col: number) => (await cell(page, row, col).boundingBox())!
const colorOf = (page: Page, row: number, col: number) => cell(page, row, col).evaluate((e) => [getComputedStyle(e).backgroundColor, getComputedStyle(e).color])

/** 整格都露在外面：格子四個角附近按下去都是它自己，沒有被固定的列、欄或旁邊的面板蓋住。 */
async function fullyVisible(page: Page, row: number, col: number) {
  const {x, y, width, height} = await box(page, row, col)
  const hits = await page.evaluate(
    (points) => points.map(([px, py]) => document.elementFromPoint(px!, py!)?.closest<HTMLElement>('[role=gridcell]')?.id),
    [[x + 4, y + 4], [x + width - 5, y + 4], [x + 4, y + height - 5], [x + width - 5, y + height - 5]],
  )
  const id = await cell(page, row, col).getAttribute('id')
  expect(hits).toEqual([id, id, id, id])
}

for (const [name, viewport] of [['桌面', {width: 1280, height: 800}], ['手機', {width: 380, height: 800}]] as const) {
  test.describe(name, () => {
    test.use({viewport})

    test('整頁不捲動，表格自己捲；標題列與第一欄固定在原位', async ({page}) => {
      await page.goto('/docs/schedule')
      await expect(cell(page, 3, 1)).toBeVisible()
      expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
      await page.getByRole('button', {name: '每日紀錄'}).click()
      const [corner, title, first] = [await box(page, 1, 0), await box(page, 1, 1), await box(page, 9, 0)]
      await grid(page).evaluate((g) => (g.scrollTop = 30 * 700))
      await expect(cell(page, 705, 0)).toBeVisible()
      await expect(cell(page, 9, 0)).toHaveCount(0) // 只畫看得到的，1,500 列不會整份塞進頁面
      expect(await page.locator('[role=gridcell]').count()).toBeLessThan(400)
      await page.getByRole('button', {name: '甘特圖'}).click()
      const [head, group] = [await box(page, 2, 1), await box(page, 3, 0)]
      await grid(page).evaluate((g) => (g.scrollLeft = 60))
      await expect.poll(async () => (await box(page, 2, 1)).x).toBeCloseTo(head.x - 60, 0)
      expect((await box(page, 3, 0)).x).toBe(group.x)
      expect(title.y).toBe(corner.y)
      expect(first.x).toBe(corner.x)
    })

    test('連結打開就停在那一格，整格露在外面；旁邊是整列內容', async ({page}) => {
      await page.goto(url('每日紀錄', 'D1402'))
      await expect(page.getByRole('complementary', {name: '整列內容'})).toContainText('伺服器維護')
      await fullyVisible(page, 1402, 3)
      await page.goto(url('甘特圖', 'AE2'))
      await expect(page.getByRole('complementary')).toBeVisible()
      await fullyVisible(page, 2, 30)
    })

    test('重新抓取：按鈕在畫面內，抓到就換到新的一版；「回搜尋」直接回到搜尋', async ({page}) => {
      await page.goto('/search?q=' + encodeURIComponent('配音'))
      await page.getByRole('link', {name: '春季改版排程'}).click()
      const button = page.getByRole('button', {name: '重新抓取'})
      const at = (await button.boundingBox())!
      const records = page.getByRole('button', {name: /^分享紀錄/})
      expect((await records.boundingBox())!.y).toBe(at.y) // 頁首的按鈕排在同一行，不多占表格的高度
      if (name === '手機') await records.click() // 手機的頁首放不下，下載在分享紀錄裡
      await expect(page.getByRole('link', {name: '下載原檔'})).toHaveCount(1)
      const download = (await page.getByRole('link', {name: '下載原檔'}).boundingBox())!
      expect(download.height).toBeGreaterThanOrEqual(40)
      if (name === '桌面') expect(download.y).toBe(at.y)
      expect(at.height).toBeGreaterThanOrEqual(40)
      expect(at.x + at.width).toBeLessThanOrEqual(viewport.width)
      await button.click()
      await expect(page.getByRole('status').filter({hasText: '抓到新的內容，收成第 3 版。'})).toBeVisible()
      await expect(page).toHaveURL(/\/docs\/schedule\?v=3$/)
      await expect(button).toBeFocused()
      await expect(cell(page, 3, 1)).toBeVisible() // 多了一行說明，表格還是露得出來
      expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
      await page.getByRole('link', {name: '← 回搜尋'}).click()
      await expect(page).toHaveURL(/\/search\?q=/)
    })

    test('整列內容裡的連結開在新分頁，表格留在原位', async ({page, context}) => {
      await context.route('https://example.invalid/**', (route) => route.fulfill({contentType: 'text/html; charset=utf-8', body: '<p>別的網站</p>'}))
      await page.goto(url('甘特圖', 'B6'))
      const opened = context.waitForEvent('page')
      await page.getByRole('complementary', {name: '整列內容'}).getByRole('link', {name: '打開連結'}).click()
      const other = await opened
      await expect(other.getByText('別的網站')).toBeVisible()
      expect(other.url()).toBe('https://example.invalid/art/hero#v3')
      expect(await other.evaluate(() => [window.opener, document.referrer])).toEqual([null, ''])
      await fullyVisible(page, 6, 1)
    })

    test('點的那一欄和它的連結不用捲就看得到；點名稱那一格回到最上面', async ({page}) => {
      await page.goto(url('甘特圖', 'G4'))
      const panel = page.getByRole('complementary', {name: '整列內容'})
      await expect(panel.getByRole('link', {name: '打開連結'})).toBeInViewport({ratio: 1})
      await cell(page, 4, 1).click()
      await expect(panel.getByRole('heading', {name: '第二章劇本'})).toBeInViewport({ratio: 1})
    })

    test('圖片蓋在它的格子上，跟著捲；點下去選到底下的格子並放大', async ({page}) => {
      await page.goto('/docs/schedule')
      await page.getByRole('button', {name: '圖表', exact: true}).click()
      const shown = grid(page).locator('img').first()
      await grid(page).evaluate((g) => ((g.scrollLeft = 640), (g.scrollTop = 420)))
      await expect(shown).toBeVisible()
      expect(await shown.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBeGreaterThan(0)
      // 從 K19 的左邊 5%、上面 20% 開始（見假資料），寬到 M 欄
      const start = async () => {
        const [k, m] = [(await grid(page).getByRole('columnheader', {name: 'K', exact: true}).boundingBox())!, (await grid(page).getByRole('columnheader', {name: 'M', exact: true}).boundingBox())!]
        const r = (await grid(page).getByRole('rowheader', {name: '19', exact: true}).boundingBox())!
        return {x: k.x + 4, y: r.y + 6, width: m.x + 76 - k.x - 4}
      }
      const at = (await shown.boundingBox())!
      const want = await start()
      expect([at.x - want.x, at.y - want.y, at.width - want.width].map(Math.round)).toEqual([0, 0, 0])
      const moved = await grid(page).evaluate((g) => { // 電腦的寬度放得下整張表，左右不會動
        const [x, y] = [g.scrollLeft, g.scrollTop]
        g.scrollBy(-50, -40)
        return [x - g.scrollLeft, y - g.scrollTop]
      })
      expect(moved).toEqual([name === '桌面' ? 0 : 50, 40])
      await expect.poll(async () => (await shown.boundingBox())!.y).toBeCloseTo(at.y + 40, 0)
      expect((await shown.boundingBox())!.x).toBeCloseTo(at.x + moved[0]!, 0)

      const now = (await shown.boundingBox())!
      await page.mouse.click(now.x + 30, now.y + 15) // K19 那一列的下半
      const panel = page.getByRole('complementary', {name: '整列內容'})
      await expect(panel.getByRole('heading')).toHaveText('港口的草圖K19')
      const whole = panel.getByRole('img', {name: '港口的草圖'})
      await expect(whole).toBeInViewport({ratio: name === '桌面' ? 1 : 0.4})
      expect((await whole.boundingBox())!.width).toBeGreaterThan(200)
    })

    test('跨過固定欄的圖表：沒捲時完整，捲動後從固定欄底下滑過去，不會變成兩半', async ({page}) => {
      await page.goto('/docs/schedule?v=2&sheet=圖表&cell=A1')
      await expect(page.getByRole('complementary')).toBeVisible()
      await page.keyboard.press('Escape')
      const title = grid(page).getByText('每月人數', {exact: true})
      const onTop = () =>
        title.last().evaluate((e) => {
          const r = e.getBoundingClientRect()
          const layers = [...document.querySelectorAll<HTMLElement>('[class*=drawing], [class*=band]')]
          layers.forEach((l) => l.style.setProperty('pointer-events', 'auto'))
          const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
          layers.forEach((l) => l.style.removeProperty('pointer-events'))
          return !!top?.closest('[class*=drawing]')
        })
      await grid(page).evaluate((g) => (g.scrollTop = 150))
      await expect(title.first()).toBeAttached()
      expect(await onTop()).toBe(true)
      await grid(page).evaluate((g) => (g.scrollLeft = 1)) // 手機、電腦都捲得動
      await expect(title).toHaveCount(1)
      const bar = (await grid(page).getByRole('columnheader', {name: 'A', exact: true}).boundingBox())!
      const chart = (await title.boundingBox())!
      expect(chart.x).toBeLessThan(bar.x + bar.width) // 還在固定欄的位置，但畫在它底下
      expect(await onTop()).toBe(false)
    })

    test('方向鍵走到畫面外，表格跟著捲；Escape 收起整列內容，還能接著走', async ({page}) => {
      await page.goto('/docs/schedule')
      await cell(page, 4, 1).click()
      for (let i = 0; i < 12; i++) await page.keyboard.press('ArrowRight')
      for (let i = 0; i < 8; i++) await page.keyboard.press('ArrowDown')
      await expect(page.getByRole('complementary')).toContainText('N12')
      await fullyVisible(page, 12, 13)
      await page.keyboard.press('Escape')
      await expect(page.getByRole('complementary')).toHaveCount(0)
      await expect(grid(page)).toBeFocused()
    })
  })
}

test('深色模式：有底色的照原檔配深字，沒有底色的是深底淺字；淺色模式兩種都照原檔', async ({page}) => {
  await page.emulateMedia({colorScheme: 'dark'})
  await page.goto('/docs/schedule')
  await expect(cell(page, 3, 3)).toBeVisible()
  expect(await colorOf(page, 3, 3)).toEqual(['rgb(182, 215, 168)', 'rgb(27, 28, 31)'])
  const [, ink] = await colorOf(page, 3, 1)
  expect(Math.min(...ink!.match(/\d+/g)!.slice(0, 3).map(Number))).toBeGreaterThan(200)
  await page.getByRole('button', {name: '內容規劃'}).click()
  expect((await colorOf(page, 2, 4))[1]).toBe('rgb(132, 170, 228)') // 原檔是深藍字
  expect(await colorOf(page, 4, 4)).toEqual(['rgb(27, 65, 123)', 'rgb(255, 255, 255)'])
  await page.emulateMedia({colorScheme: 'light'})
  expect((await colorOf(page, 2, 4))[1]).toBe('rgb(27, 65, 123)')
})

test('在表裡找：打字就停在找到的那一格，組字中不動；按 Enter 換下一個', async ({page}) => {
  await page.goto('/docs/schedule')
  const input = page.getByLabel('在這份表裡找')
  const ime = await Ime.attach(page)
  await input.click()
  await ime.compose('維護')
  await expect(page.getByRole('group', {name: '工作表'}).getByRole('button', {pressed: true})).toHaveText('甘特圖')
  await ime.commit('維護')
  const result = page.getByRole('search').locator('output')
  await expect(result).toHaveText('1/1')
  await fullyVisible(page, 1402, 3)
  await input.fill('港口')
  await expect(result).toHaveText(/^1\/[2-9]$/)
  await input.press('Enter')
  await expect(result).toHaveText(/^2\/[2-9]$/)
  await expect(input).toBeFocused()
})

test.describe('兩版並排', () => {
  const at = (row: number, col: number) => `[data-row="${row}"][data-col="${col}"]`
  /** 頁首的東西都在同一行。 */
  const oneLine = async (page: Page) => {
    const parts = [page.getByRole('button', {name: '回到表格'}), page.getByRole('heading', {level: 1}), page.getByText(/^第 1 版 → 第 2 版/)]
    const middles = (await Promise.all(parts.map((p) => p.boundingBox()))).map((b) => b!.y + b!.height / 2)
    expect(Math.max(...middles) - Math.min(...middles)).toBeLessThan(4)
    expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
  }

  test.describe('桌面', () => {
    test.use({viewport: {width: 1280, height: 600}})

    test('左右兩張，同一件事在同一個高度；捲哪一張，另一張都跟著', async ({page}) => {
      await openCompare(page)
      await oneLine(page)
      const [old, now] = [page.getByRole('grid', {name: /^第 1 版的/}), page.getByRole('grid', {name: /^第 2 版（最新）的/})]
      // 第 5 列是新的那一版才有的，舊的那一版留一列空的，後面的才對得齊。
      const y = async (g: typeof old, text: string) => Math.round((await g.getByText(text, {exact: true}).boundingBox())!.y)
      for (const text of ['第二章劇本', '主角立繪', '存檔重做', '配音錄製']) expect(await y(old, text), text).toBe(await y(now, text))
      const [a, b] = [(await old.boundingBox())!, (await now.boundingBox())!]
      expect(b.x).toBeGreaterThanOrEqual(a.x + a.width)
      expect(b.width).toBeCloseTo(a.width, -1)

      const where = (g: typeof old) => g.evaluate((e) => [e.scrollLeft, e.scrollTop])
      await now.evaluate((e) => e.scrollTo(700, 40))
      await expect.poll(() => where(old)).toEqual([700, 40])
      await old.evaluate((e) => e.scrollTo(300, 20))
      await expect.poll(() => where(now)).toEqual([300, 20])
      expect(await where(old)).toEqual([300, 20])
    })

    test('下一個：兩邊都捲到那一格，前後的值都看得到；多的、少的、改過的不只靠顏色', async ({page}) => {
      await openCompare(page)
      const [old, now] = [page.getByRole('grid').first(), page.getByRole('grid').last()]
      await expect(now.getByRole('rowheader', {name: '＋5'})).toBeVisible()
      await expect(old.getByRole('rowheader', {name: '－8'})).toBeVisible()
      for (let i = 0; i < 3; i++) await page.getByRole('button', {name: '下一個'}).click()
      await expect(old.getByText('共 48 個，已完成 8 個')).toBeInViewport()
      await expect(now.getByText('共 48 個，已完成 20 個')).toBeInViewport()
      for (const g of [old, now]) {
        const changed = g.locator(at(8, 6))
        expect(await changed.evaluate((e) => getComputedStyle(e, '::after').borderTopWidth)).toBe('0px')
        expect(await changed.evaluate((e) => getComputedStyle(e, '::after').borderRightWidth)).toBe('9px') // 右上角的折角
        expect(await g.locator(at(6, 1)).evaluate((e) => getComputedStyle(e, '::after').content)).toBe('none')
      }
      // 一千多列以後的地方也捲得到，兩邊停在同一個高度。
      await page.getByRole('button', {name: /^每日紀錄/}).click()
      await expect(now.locator(at(1402, 0))).toBeInViewport()
      await expect.poll(async () => (await old.evaluate((e) => e.scrollTop)) - (await now.evaluate((e) => e.scrollTop))).toBe(0)
      expect(await now.evaluate((e) => e.scrollTop)).toBeGreaterThan(30 * 1300)
    })
  })

  test.describe('手機', () => {
    test.use({viewport: {width: 380, height: 800}})

    test('一張表標出多的、少的、改過的，刪掉的字畫線；下面是前後兩個值；頁首一行', async ({page}) => {
      await openCompare(page)
      await oneLine(page)
      const only = page.getByRole('grid')
      await expect(only).toHaveCount(1)
      const [added, removed] = [only.getByRole('row').filter({hasText: '＋5'}), only.getByRole('row').filter({hasText: '－8'})]
      const line = (row: typeof added, text: string) => row.getByText(text, {exact: true}).evaluate((e) => getComputedStyle(e).textDecorationLine)
      expect([await line(added, '旁白校對'), await line(removed, '字型挑選')]).toEqual(['none', 'line-through'])

      for (let i = 0; i < 3; i++) await page.getByRole('button', {name: '下一個'}).click()
      const now = page.getByRole('complementary', {name: '變更清單'}).locator('[aria-current]')
      await expect(now).toContainText('前共 48 個，已完成 8 個')
      await expect(now).toBeInViewport({ratio: 0.99})
      await expect(only.getByText('共 48 個，已完成 20 個')).toBeInViewport()
      const [table, list] = [(await only.boundingBox())!, (await page.getByRole('complementary').boundingBox())!]
      expect(list.y).toBeGreaterThanOrEqual(table.y + table.height - 1)
      expect(table.height).toBeGreaterThan(200) // 清單打開的時候，表格還看得到幾列
      await page.getByRole('button', {name: '清單'}).click()
      expect((await only.boundingBox())!.height).toBeGreaterThan(table.height + 150)
    })
  })
})
