import {expect, test, type Page} from '@playwright/test'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {seed, stateFor, upload} from './data.ts'
import {dropFileOnto} from '../support.ts'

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
