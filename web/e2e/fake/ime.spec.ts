import {expect, test} from '@playwright/test'
import {seed} from './data.ts'
import {Ime, openUpload} from '../support.ts'

// jsdom 不會做輸入法與隱含送出，這些只能在真瀏覽器驗。
// 限制：CDP 模擬的 Escape 是一般的 Escape 按鍵；真的輸入法通常自己吃掉它（keyCode 229）。
// 真實的 Windows 微軟注音、macOS 中文輸入法仍要人工複測（見 e2e/README.md）。

test.describe('搜尋框的中文輸入法', () => {
  test('組字中按 Enter 不送出；確認候選字後再按 Enter 才送出', async ({page}) => {
    await page.goto('/docs')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.compose(seed.keyword)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/docs$/)
    await ime.commit(seed.keyword)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search\?q=/)
    await expect(page.getByRole('heading', {name: seed.doc.title}).first()).toBeVisible()
  })

  test('輸入法吃掉的按鍵（keyCode 229，Safari 的組字結束）不送出', async ({page}) => {
    await page.goto('/docs')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.commit(seed.keyword)
    // Chromium 自己不會對 keyCode 229 的 Enter 做隱含送出，所以只看網址不會變紅（拿掉防護照樣過）。
    // 改成看事件：這顆 Enter 到達頁面時，防護有沒有把它取消（Safari 沒取消就會送出）。
    await page.evaluate(() => {
      const seen: {key: string; keyCode: number; prevented: boolean}[] = []
      Object.assign(window, {__enters: seen})
      window.addEventListener('keydown', (e) => seen.push({key: e.key, keyCode: e.keyCode, prevented: e.defaultPrevented}))
    })
    await ime.processEnter()
    const seen = await page.evaluate(() => (window as unknown as {__enters: {key: string; keyCode: number; prevented: boolean}[]}).__enters)
    expect(seen).toEqual([{key: 'Enter', keyCode: 229, prevented: true}])
    await expect(page).toHaveURL(/\/docs$/)
    await expect(box).toHaveValue(seed.keyword)
  })

  test('組字中按 Escape 不會清空整個欄位', async ({page}) => {
    await page.goto('/docs')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.commit('abc')
    await ime.compose('升')
    await page.keyboard.press('Escape')
    await expect(box).toHaveValue(/^abc/)
  })

  test('沒有組字時 Escape 照瀏覽器原本的行為清空搜尋欄', async ({page}) => {
    await page.goto('/docs')
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    await box.fill('abc')
    await page.keyboard.press('Escape')
    await expect(box).toHaveValue('')
  })

  test('一般輸入按 Enter 直接送出', async ({page}) => {
    await page.goto('/docs')
    await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.v1.query)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search\?q=/)
    await expect(page.getByText(seed.v1.sharedBy, {exact: true})).toBeVisible()
  })
})

// 每個表單都要測一次：防護放在 ui 的 Form，所有表單共用，但「有沒有真的用 Form」只有逐個表單測才知道。
test.describe('每個表單的組字防護', () => {
  test('收錄頁的「頻道或資料夾」：組字中按 Enter 不送出表單（不會跳出欄位錯誤），keyCode 229 的 Enter 也不送出', async ({page}) => {
    await openUpload(page)
    const box = page.getByLabel(/頻道或資料夾/)
    const ime = await Ime.attach(page)
    await box.click()
    await ime.compose('玩法')
    await page.keyboard.press('Enter')
    await expect(page.getByText('請選一個檔案')).toHaveCount(0)
    await ime.commit('玩法')
    await ime.processEnter()
    await expect(page.getByText('請選一個檔案')).toHaveCount(0)
    await page.keyboard.press('Enter') // 一般的 Enter 才送出，欄位錯誤這時才出現
    await expect(page.getByText('請選一個檔案')).toBeVisible()
  })

  test('頁首的搜尋列（文件頁）：組字中按 Enter 不送出', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    const box = page.getByRole('searchbox', {name: /關鍵字/})
    const ime = await Ime.attach(page)
    await box.click()
    await ime.compose(seed.keyword)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/docs\//)
    await ime.commit(seed.keyword)
    await ime.processEnter()
    await expect(page).toHaveURL(/\/docs\//)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search\?q=/)
  })

  test('搜尋頁的「誰分享的」「頻道」：組字中按 Enter 不送出', async ({page}) => {
    await page.goto('/search')
    const who = page.getByLabel('誰分享的')
    const ime = await Ime.attach(page)
    await who.click()
    await ime.compose('小')
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/search$/)
    await ime.commit('小明')
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/sharedBy=/)
  })
})
