import {expect, test} from '@playwright/test'
import {openAccountMenu, openUpload} from '../support.ts'
import {seed} from './data.ts'

test('收錄頁送出失敗：每個錯誤訊息都接在欄位上，焦點移到第一個有問題的欄位', async ({page}) => {
  await openUpload(page)
  await page.getByRole('button', {name: '送出收錄'}).click()
  const invalid = page.locator('[aria-invalid="true"]')
  await expect(invalid.first()).toBeFocused()
  const count = await invalid.count()
  expect(count).toBeGreaterThanOrEqual(3) // 檔案、來源、日期、群組都沒填
  for (let i = 0; i < count; i++) {
    const field = invalid.nth(i)
    const ids = ((await field.getAttribute('aria-describedby')) ?? '').split(/\s+/).filter(Boolean)
    expect(ids.length, `第 ${i + 1} 個有問題的欄位沒有接錯誤訊息`).toBeGreaterThan(0)
    const texts = await Promise.all(ids.map((id) => page.locator(`[id="${id}"]`).innerText()))
    expect(texts.join('').trim().length, `第 ${i + 1} 個欄位指到的訊息是空的`).toBeGreaterThan(0)
  }
})

test('改分享者：打開就能直接打字，組字中按 Enter 不送出，取消後焦點回到按鈕', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}`)
  const open = page.getByRole('button', {name: /^改分享者/}).first()
  await open.click()
  const box = page.getByRole('textbox', {name: '分享者'})
  await expect(box).toBeFocused()
  await box.fill('小美')
  await box.dispatchEvent('keydown', {key: 'Enter', isComposing: true, keyCode: 229})
  await expect(box).toBeVisible()
  await page.getByRole('button', {name: '取消'}).click()
  await expect(box).toHaveCount(0)
  await expect(open).toBeFocused()
})

test('搜尋頁送出後，焦點還在剛才輸入的欄位（表單不會被整個重建）', async ({page}) => {
  await page.goto('/search')
  const box = page.getByRole('searchbox', {name: /關鍵字/})
  await box.fill(seed.v1.query)
  await box.press('Enter')
  await expect(page).toHaveURL(/q=/)
  await expect(box).toBeFocused()
  await expect(box).toHaveValue(seed.v1.query)
})

test('搜尋頁按上一頁：欄位跟著網址換，不必重建表單', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.v1.query)}`)
  const box = page.getByRole('searchbox', {name: /關鍵字/})
  await box.fill('別的字')
  await box.press('Enter')
  await expect(page).toHaveURL(/%E5%88%A5/)
  await page.goBack()
  await expect(box).toHaveValue(seed.v1.query)
})

test('帳號選單：點「連結 Discord 帳號」會到那一頁，選單自己收起來', async ({page}) => {
  await page.goto('/')
  await openAccountMenu(page)
  await page.getByRole('link', {name: '連結 Discord 帳號'}).click()
  await expect(page.getByRole('heading', {name: '連結 Discord 帳號'})).toBeVisible()
  await expect(page.locator('details[open]')).toHaveCount(0)
})

test('帳號選單：按 Escape 收起來，焦點回到開關', async ({page}) => {
  await page.goto('/')
  await openAccountMenu(page)
  await page.getByRole('link', {name: '換帳號'}).focus()
  await page.keyboard.press('Escape')
  await expect(page.locator('details[open]')).toHaveCount(0)
  await expect(page.locator('details summary').first()).toBeFocused()
})
