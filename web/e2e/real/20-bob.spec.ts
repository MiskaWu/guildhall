import {expect, test} from '@playwright/test'
import {seed, stateFor} from './data.ts'

// 真伺服器模式。bob 屬於美術組，不在企劃組。
test.use({storageState: stateFor('bob')})

test('搜不到企劃組的文件，自己組的與全體的看得到', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.rules.keyword)}`)
  await expect(page.getByText('沒有符合的分享紀錄。')).toBeVisible()
  await page.goto('/search')
  await expect(page.getByRole('link', {name: seed.palette.title})).toBeVisible()
  await expect(page.getByRole('link', {name: seed.handbook.title})).toBeVisible()
  await expect(page.getByRole('link', {name: seed.rules.title})).toHaveCount(0)
})

test('直接打開企劃組文件的固定連結：顯示「找不到，或你沒有權限查看」', async ({page}) => {
  await page.goto(`/docs/${seed.rules.id}?v=1`)
  await expect(page.getByRole('alert')).toContainText('找不到，或你沒有權限查看')
  await expect(page.getByLabel('文件內容')).toHaveCount(0)
  await expect(page.getByText(/申請/)).toHaveCount(0) // 只有一句話，不放「申請權限」
})

test('看不到的文件與根本不存在的文件，畫面上一模一樣', async ({page}) => {
  await page.goto(`/docs/${seed.rules.id}`)
  const hidden = await page.getByRole('alert').innerText()
  await page.goto('/docs/no-such-document')
  await expect(page.getByRole('alert')).toBeVisible()
  expect(await page.getByRole('alert').innerText()).toBe(hidden)
})

test('API 也一樣：看不到的與不存在的，狀態碼與本文相同', async ({request}) => {
  const hidden = await request.get(`/api/docs/${seed.rules.id}`)
  const missing = await request.get('/api/docs/no-such-document')
  expect(hidden.status()).toBe(404)
  expect(missing.status()).toBe(404)
  expect(await hidden.text()).toBe(await missing.text())
})

test('原檔下載同樣不給：404', async ({request}) => {
  expect((await request.get(`/api/docs/${seed.rules.id}/versions/1/raw`)).status()).toBe(404)
})
