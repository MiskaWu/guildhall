import {expect, test, type Page} from '@playwright/test'
import {openAccountMenu} from '../support.ts'
import {seed} from './data.ts'

// 手機寬度（約 380px）：不能橫向捲動、主要操作都按得到、點擊範圍夠大。
test.use({viewport: {width: 380, height: 800}, hasTouch: true})

async function noHorizontalScroll(page: Page) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(over).toBeLessThanOrEqual(0)
}

async function expectTapTarget(_page: Page, locator: ReturnType<Page['locator']>) {
  const box = await locator.boundingBox()
  expect(box, '元素要看得到').not.toBeNull()
  expect(box!.height).toBeGreaterThanOrEqual(40)
  expect(box!.x).toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width).toBeLessThanOrEqual(380)
}

test('首頁：一句話條件與關鍵字都在畫面內，可以直接搜尋', async ({page}) => {
  await page.goto('/')
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('searchbox', {name: /關鍵字/}))
  await expectTapTarget(page, page.getByRole('button', {name: '找'}))
  await expectTapTarget(page, page.getByRole('combobox', {name: '在哪裡'}))
  await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.v1.query)
  await page.getByRole('button', {name: '找'}).tap()
  await expect(page).toHaveURL(/\/search\?q=/)
})

test('搜尋頁：結果一列一次分享，不橫向捲動', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.keyword)}`)
  await expect(page.getByRole('link', {name: seed.doc.title}).first()).toBeVisible()
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('link', {name: seed.doc.title}).first())
})

test('更多篩選展開後仍在畫面內', async ({page}) => {
  await page.goto('/search')
  await page.getByRole('button', {name: '更多篩選'}).tap()
  await expectTapTarget(page, page.getByLabel('頻道或資料夾'))
  await noHorizontalScroll(page)
})

test('文件頁：版本按鈕、固定連結、被分享過的地方都在畫面內', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  await expect(page.getByLabel('文件內容')).toBeVisible()
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('link', {name: '第 1 版', exact: true}).first())
  await expectTapTarget(page, page.getByRole('button', {name: '複製固定連結'}))
  await expect(page.getByRole('heading', {name: '這份文件被分享過的地方'})).toBeVisible()
})

test('收錄頁：欄位都在畫面內', async ({page}) => {
  await page.goto('/capture')
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('combobox', {name: '誰看得到（群組）'}))
  await expectTapTarget(page, page.getByRole('button', {name: '送出收錄'}))
})

test('頁首最多兩行：品牌、收錄與帳號選單一行，搜尋列另一行；群組與登出收在選單裡', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  await expect(page.getByLabel('文件內容')).toBeVisible()
  const box = await page.locator('header').boundingBox()
  expect(box!.height).toBeLessThanOrEqual(2 * 60 + 16) // 兩行，每行約 44~60px
  await expect(page.getByRole('button', {name: '登出'})).toBeHidden()
  await openAccountMenu(page)
  await expect(page.getByText('你所在的群組')).toBeVisible()
  await expectTapTarget(page, page.getByRole('button', {name: '登出'}))
  await noHorizontalScroll(page)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', {name: '登出'})).toBeHidden()
})
