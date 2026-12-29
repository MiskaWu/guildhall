import {expect, test, type Page} from '@playwright/test'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {brand, seed, stateFor, upload} from './data.ts'
import {dropFileOnto, openCompare, openUpload} from '../support.ts'
import {deck} from './pptx.ts'
import {linked, workbook} from './xlsx.ts'

// 真伺服器模式。會改資料（記憶體儲存），所以檔名排在最後；整個資料夾一個接一個跑。
test.use({storageState: stateFor('alice')})

async function pick(page: Page, label: string, option: string) {
  await page.getByRole('combobox', {name: label}).click()
  await page.getByRole('option', {name: option}).click()
  await expect(page.getByRole('combobox', {name: label})).toContainText(option)
}

test('從文件頁上傳新版，落在新的第 3 版，舊版不受影響', async ({page, request, browser}, testInfo) => {
  mkdirSync(testInfo.outputDir, {recursive: true})
  const file = join(testInfo.outputDir, upload.file.name)
  writeFileSync(file, upload.file.text)

  await page.goto(`/docs/${seed.rules.id}`)
  await page.getByRole('link', {name: '上傳新版'}).click()
  await expect(page).toHaveURL(new RegExp(`/capture\\?doc=${seed.rules.id}$`))
  await expect(page.getByText(`替「${seed.rules.title}」上傳新版`)).toBeVisible()

  await dropFileOnto(page, '[data-part="dropzone"]', file)
  await expect(page.getByText(upload.file.name)).toBeVisible()
  await pick(page, '群組', seed.rules.group)
  await pick(page, '來源', upload.source)
  await page.getByLabel(/頻道或資料夾/).fill(upload.channel)
  // 防冒名：分享者可以自由填成別人，但收錄者是伺服器依登入身分記的。
  await page.getByLabel(/分享者/).fill('小芳')
  await page.getByRole('button', {name: '送出收錄'}).click()

  const done = page.getByRole('status').filter({hasText: /已收錄為第 3 版/})
  await expect(done).toBeVisible()
  // 不重新載入頁面、用上一頁回到剛才看過的文件頁（沒有 v）：快取裡那份「最新是第 2 版」必須已經作廢。
  await page.goBack()
  await expect(page).toHaveURL(new RegExp(`/docs/${seed.rules.id}$`))
  await expect(page.getByRole('link', {name: '第 3 版（最新）'})).toHaveAttribute('aria-current', 'page')
  await page.getByRole('link', {name: '第 3 版（最新）'}).click()
  await expect(page).toHaveURL(new RegExp(`/docs/${seed.rules.id}\\?v=3$`))
  await expect(page.getByLabel('文件內容')).toContainText(upload.marker)
  await expect(page.getByRole('button', {name: '重新抓取'})).toHaveCount(0) // 沒有 Google 連結可以抓
  await expect(page.getByRole('link', {name: '第 3 版（最新）'})).toHaveAttribute('aria-current', 'page')

  // 分享者顯示填的「小芳」，收錄者是登入的 alice，兩個都看得到。
  const aside = page.getByRole('complementary')
  const mine = aside.locator('li').filter({hasText: '第 3 版'})
  await expect(mine).toContainText('小芳')
  await expect(mine).toContainText('由 alice 收錄')

  // 事後更正分享者：收錄者不動，重新打開頁面後還是新的名字。別人收錄的那幾筆，alice 沒有按鈕。
  await expect(aside.getByRole('button', {name: /^改分享者/})).toHaveCount(1)
  await mine.getByRole('button', {name: '改分享者（現在是 小芳）'}).click()
  await mine.getByLabel('分享者').fill('小美')
  await mine.getByRole('button', {name: '儲存'}).click()
  await expect(mine.getByRole('button', {name: '改分享者（現在是 小美）'})).toBeVisible()
  await page.reload()
  await expect(mine).toContainText('小美')
  await expect(mine).toContainText('由 alice 收錄')

  // 舊版不變；最新版變成第 3 版。
  await page.goto(`/docs/${seed.rules.id}?v=1`)
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await page.goto(`/docs/${seed.rules.id}`)
  await expect(page.getByRole('link', {name: '第 3 版（最新）'})).toHaveAttribute('aria-current', 'page')

  // 同一份位元組再傳一次：不新增版本，這次分享記在既有的第 3 版。
  await page.goto(`/capture?doc=${seed.rules.id}`)
  await dropFileOnto(page, '[data-part="dropzone"]', file)
  await pick(page, '群組', seed.rules.group)
  await pick(page, '來源', upload.source)
  await page.getByRole('button', {name: '送出收錄'}).click()
  await expect(page.getByRole('status').filter({hasText: /沒有新增版本.*第 3 版/})).toBeVisible()

  // 美術組的 bob 還是看不到。
  const bob = await browser.newContext({storageState: stateFor('bob')})
  const res = await bob.request.get(`/api/docs/${seed.rules.id}/versions/3`)
  expect(res.status()).toBe(404)
  await bob.close()
  void request
})

test('上傳試算表：打開就是有底色的表格；搜尋結果停在那一格；別組的人連表格都要不到', async ({page, browser}, testInfo) => {
  mkdirSync(testInfo.outputDir, {recursive: true})
  const file = join(testInfo.outputDir, 'e2e-schedule.xlsx')
  const marker = '合成的燈塔機關'
  writeFileSync(file, workbook(marker))

  await openUpload(page)
  await dropFileOnto(page, '[data-part="dropzone"]', file)
  await expect(page.getByText('e2e-schedule.xlsx')).toBeVisible()
  await pick(page, '群組', seed.rules.group)
  await pick(page, '來源', upload.source)
  await page.getByLabel(/原連結/).fill('https://docs.google.com/spreadsheets/d/1AbCdEfGhIjKlMnOpQrStUvWxYz_-synthetic/edit')
  await page.getByRole('button', {name: '送出收錄'}).click()
  await page.getByRole('link', {name: '開啟這一版'}).click()
  await expect(page.getByRole('grid', {name: '工作表 說明'})).toContainText('這是自動測試產生的試算表')
  await expect(page.getByRole('button', {name: '重新抓取'})).toBeVisible() // 只看有沒有；按下去會真的連到 Google
  const doc = new URL(page.url()).pathname.split('/').pop()!

  await page.goto(`/search?q=${encodeURIComponent(marker)}`)
  await page.getByRole('link', {name: 'e2e-schedule'}).click()
  await expect(page.getByRole('grid', {name: '工作表 排程'})).toBeVisible()
  const row = page.getByRole('complementary', {name: '整列內容'})
  await expect(row).toContainText(marker)
  await expect(row).toContainText('B40')
  await expect(row).toContainText('狀態完成')
  await expect(row.getByRole('link')).toHaveAttribute('href', linked)
  await expect(page.getByText('未顯示 1 張圖片、1 個在這裡打不開的連結，下載原檔可以看到。')).toBeVisible()
  await expect(page.getByRole('gridcell', {name: '完成'})).toHaveCSS('background-color', 'rgb(147, 196, 125)')

  const table = `/api/docs/${doc}/versions/1/sheets`
  expect((await page.request.get(table)).status()).toBe(200)
  const bob = await browser.newContext({storageState: stateFor('bob')})
  expect((await bob.request.get(table)).status()).toBe(404)

  // 圖片從本站的路由來，過得了頁面的安全政策；圖表的數字就是檔案裡存的。
  await page.goto(`/docs/${doc}?v=1&sheet=${encodeURIComponent('排程')}&cell=F5`)
  const shown = row.getByRole('img', {name: '合成的草圖'})
  await expect.poll(() => shown.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBe(1)
  const picture = `/api/docs/${doc}/versions/1/pictures/1`
  await expect(shown).toHaveAttribute('src', picture)
  const res = await page.request.get(picture)
  expect([res.status(), res.headers()['content-type'], res.headers()['content-security-policy'], res.headers()['cache-control']]).toEqual([200, 'image/png', 'sandbox', 'private, no-store'])
  expect((await bob.request.get(picture)).status()).toBe(404)
  expect((await page.request.get(`/api/docs/${doc}/versions/1/pictures/2`)).status()).toBe(404) // SVG
  await page.goto(`/docs/${doc}?v=1&sheet=${encodeURIComponent('排程')}&cell=F18`)
  await expect(row.getByRole('heading')).toContainText('合成的銷量')
  await row.getByText('看數字').click()
  await expect(row.getByRole('row')).toHaveText([/合成的銷量/, '一月12', '二月30'])

  // 上傳改過一格的新版：兩版並排只有那一格不同，前後兩個值都看得到。
  writeFileSync(file, workbook(`${marker}（改）`))
  await page.goto(`/capture?doc=${doc}`)
  await dropFileOnto(page, '[data-part="dropzone"]', file)
  await pick(page, '群組', seed.rules.group)
  await pick(page, '來源', upload.source)
  await page.getByRole('button', {name: '送出收錄'}).click()
  await expect(page.getByRole('status').filter({hasText: /已收錄為第 2 版/})).toBeVisible()
  await openCompare(page, `/docs/${doc}`)
  await expect(page.getByRole('grid')).toHaveCount(2)
  await expect(page.getByText('第 1 處，共 1 處')).toBeVisible()
  await expect(page.getByRole('complementary', {name: '變更清單'})).toContainText(`前${marker}後${marker}（改）`)
  await bob.close()
})

test('上傳簡報：打開就是一張一張的畫面；搜尋結果停在那一張；別組的人連畫面都要不到', async ({page, browser}, testInfo) => {
  mkdirSync(testInfo.outputDir, {recursive: true})
  const file = join(testInfo.outputDir, 'e2e-deck.pptx')
  const marker = '合成的風車機關'
  writeFileSync(file, deck(marker))

  await openUpload(page)
  await dropFileOnto(page, '[data-part="dropzone"]', file)
  await expect(page.getByText('e2e-deck.pptx')).toBeVisible()
  await pick(page, '群組', seed.rules.group)
  await pick(page, '來源', upload.source)
  await page.getByRole('button', {name: '送出收錄'}).click()
  await page.getByRole('link', {name: '開啟這一版'}).click()
  await expect(page.locator('section[data-page="1"] canvas')).toBeVisible()
  await expect(page.getByLabel('正在看第幾張')).toHaveText('1 / 3')
  const doc = new URL(page.url()).pathname.split('/').pop()!

  await page.goto(`/search?q=${encodeURIComponent(marker)}`)
  await page.getByRole('link', {name: 'e2e-deck'}).click()
  await expect(page.getByLabel('正在看第幾張')).toHaveText('2 / 3')
  const canvas = page.locator('section[data-page="2"] canvas')
  await expect(canvas).toBeVisible()
  // 網站的安全設定（CSP）真的有送出來的情況下，PDF 也畫得出來：第二頁的底色對得上。
  const color = await canvas.evaluate((c: HTMLCanvasElement) => [...c.getContext('2d')!.getImageData(5, 5, 1, 1).data.slice(0, 3)])
  expect('#' + color.map((v) => v.toString(16).padStart(2, '0')).join('')).toBe(brand.slideColors[1])
  await page.getByRole('button', {name: '看第 2 張的文字'}).click()
  await expect(page.getByRole('complementary', {name: '這一張的文字'})).toContainText(marker)

  const bob = await browser.newContext({storageState: stateFor('bob')})
  for (const path of ['slides', 'slides/preview']) {
    const url = `/api/docs/${doc}/versions/1/${path}`
    expect((await page.request.get(url)).status()).toBe(200)
    expect((await bob.request.get(url)).status()).toBe(404)
  }
  await bob.close()
})
