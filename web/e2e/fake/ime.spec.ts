import {expect, test} from '@playwright/test'
import {seed} from './data.ts'
import {Ime} from '../support.ts'

// jsdom 不會做輸入法與隱含送出，這些只能在真瀏覽器驗。
// 限制：CDP 模擬的 Escape 是一般的 Escape 按鍵；真的輸入法通常自己吃掉它（keyCode 229）。
// 真實的 Windows 微軟注音、macOS 中文輸入法仍要人工複測（見 e2e/README.md）。

test.describe('搜尋框的中文輸入法', () => {
  test('組字中按 Enter 不送出；確認候選字後再按 Enter 才送出', async ({page}) => {
    await page.goto('/')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.compose(seed.keyword)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/$/)
    await ime.commit(seed.keyword)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search\?q=/)
    await expect(page.getByRole('heading', {name: seed.doc.title}).first()).toBeVisible()
  })

  test('輸入法吃掉的按鍵（keyCode 229，Safari 的組字結束）不送出', async ({page}) => {
    await page.goto('/')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.commit(seed.keyword)
    await ime.processKey()
    await expect(page).toHaveURL(/\/$/)
    await expect(box).toHaveValue(seed.keyword)
  })

  test('組字中按 Escape 不會清空整個欄位', async ({page}) => {
    await page.goto('/')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.commit('abc')
    await ime.compose('升')
    await page.keyboard.press('Escape')
    await expect(box).toHaveValue(/^abc/)
  })

  test('沒有組字時 Escape 照瀏覽器原本的行為清空搜尋欄', async ({page}) => {
    await page.goto('/')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    await box.fill('abc')
    await page.keyboard.press('Escape')
    await expect(box).toHaveValue('')
  })

  test('一般輸入按 Enter 直接送出', async ({page}) => {
    await page.goto('/')
    await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.v1.query)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search\?q=/)
    await expect(page.getByText(seed.v1.sharedBy, {exact: true})).toBeVisible()
  })
})
