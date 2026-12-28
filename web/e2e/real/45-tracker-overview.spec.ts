import {expect, test} from '@playwright/test'
import {stateFor, trackerUrl} from './data.ts'

// 團隊總覽在真伺服器上：接在 40-tracker 那張走完全程的 Bug 後面。
test('總覽：數字從資料庫算出來', async ({browser}) => {
  const context = await browser.newContext({baseURL: trackerUrl, storageState: stateFor('tracker-carol')})
  const page = await context.newPage()
  await page.goto('/tracker/overview')
  await expect(page.getByRole('heading', {name: '團隊總覽'})).toBeVisible()
  await expect(page.getByRole('link', {name: '人員進度'})).toHaveAttribute('aria-current', 'page')
  await expect(page.getByText(/每張沒結案的單只算一次/)).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  // 每一格的數字點過去，清單就是那麼多張。
  const numbers = await page.getByRole('table', {name: '人員進度'}).getByRole('link', {name: / 張$/}).evaluateAll((all) => all.map((a) => ({url: a.getAttribute('href')!, name: a.getAttribute('aria-label')!})))
  expect(numbers.length).toBeGreaterThan(0)
  for (const {url, name} of numbers) {
    await page.goto(url)
    await expect(page.getByRole('list', {name: '符合的工單'}).getByRole('listitem'), name).toHaveCount(Number(name.match(/ (\d+) 張$/)![1]))
  }
  await page.goto('/tracker/overview')
  await page.getByRole('link', {name: '品質分析'}).click()
  const back = page.getByRole('region', {name: '退回次數多的 Bug'})
  await expect(back).toContainText('按下返回鍵後畫面全黑')
  await expect(back).toContainText(/退回 \d+ 次/)
  await expect(page.getByRole('region', {name: '近四週新開與結案'})).toContainText(/新開 [1-9]/)
  await context.close()
})
