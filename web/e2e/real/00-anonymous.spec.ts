import {expect, test} from '@playwright/test'
import {idpUrl} from './data.ts'

// 真伺服器模式。沒有登入狀態的人打開任何頁面，都會被帶去登入服務，不會看到半個畫面或錯誤。
test('未登入：被帶去登入服務', async ({page}) => {
  await page.goto('/search?q=升星')
  await page.waitForURL((u) => u.href.startsWith(idpUrl))
  await expect(page.getByText('alice')).toBeVisible()
})

test('未登入：API 回 401，不洩漏任何內容', async ({request}) => {
  const res = await request.get('/api/search?q=升星')
  expect(res.status()).toBe(401)
})

test('品牌是公開的，登入前就拿得到（登入頁要用）', async ({request}) => {
  const res = await request.get('/api/branding')
  expect(res.status()).toBe(200)
  expect(await res.json()).toMatchObject({name: expect.any(String)})
})
