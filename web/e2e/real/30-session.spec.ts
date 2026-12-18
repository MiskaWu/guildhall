import {expect, test} from '@playwright/test'
import {openAccountMenu} from '../support.ts'
import {idpUrl, stateFor} from './data.ts'

// 真伺服器模式。用另一個工作階段（alice-logout），登出不會影響其他測試。
test.use({storageState: stateFor('alice-logout')})

test('登出：伺服器端的工作階段結束，再開頁面會被帶去登入', async ({page}) => {
  await page.goto('/')
  await openAccountMenu(page)
  await expect(page.getByRole('button', {name: '登出'})).toBeVisible()
  expect((await page.request.get('/api/me')).status()).toBe(200)
  await page.getByRole('button', {name: '登出'}).click()
  await page.waitForURL((u) => u.href.startsWith(idpUrl))
  // 同一份 cookie 再打 API，伺服器已不認得這個工作階段。
  expect((await page.request.get('/api/me')).status()).toBe(401)
})
