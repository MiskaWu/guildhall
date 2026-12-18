import {expect, test} from '@playwright/test'
import {seed} from './data.ts'

test.describe('固定連結', () => {
  test('直接貼網址（新分頁、整頁載入）就開在那一版', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    await expect(page.getByLabel('文件內容')).toContainText(seed.v1.text)
    await expect(page.getByText('固定在第 1 版')).toBeVisible()
    await page.goto(`/docs/${seed.doc.id}?v=2`)
    await expect(page.getByLabel('文件內容')).toContainText(seed.v2.text)
  })

  test('沒有 v 的網址開最新版，並明講', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}`)
    await expect(page.getByText(`目前最新版（第 ${seed.doc.latest} 版）`)).toBeVisible()
  })

  test('頁碼與儲存格定位跟著網址；沒有固定版本的定位會被丟掉', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1&page=3`)
    await expect(page.getByText('定位：第 3 頁')).toBeVisible()
    await page.goto(`/docs/${seed.doc.id}?page=3`)
    await expect(page.getByText(/定位：/)).toHaveCount(0)
  })

  test('「複製固定連結」複製的網址，貼到網址列會開出同一頁', async ({page, context, baseURL}) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    await page.getByRole('button', {name: '複製固定連結'}).click()
    await expect(page.getByText('已複製')).toBeVisible()
    const copied = await page.evaluate(() => navigator.clipboard.readText())
    expect(copied).toBe(`${baseURL}/docs/${seed.doc.id}?v=1`)
    const fresh = await context.newPage()
    await fresh.goto(copied)
    await expect(fresh.getByLabel('文件內容')).toContainText(seed.v1.text)
  })

  test('站內點出來的網址和複製的是同一種形式，上一頁回到原本的搜尋', async ({page}) => {
    await page.goto(`/search?q=${encodeURIComponent(seed.v1.query)}`)
    await page.getByRole('link', {name: seed.doc.title}).first().click()
    await expect(page).toHaveURL(new RegExp(`/docs/${seed.doc.id}\\?v=1$`))
    await expect(page.getByLabel('文件內容')).toContainText(seed.v1.text)
    await page.goBack()
    await expect(page).toHaveURL(/\/search\?q=/)
    await expect(page.getByRole('searchbox', {name: /關鍵字/})).toHaveValue(seed.v1.query)
    await page.goForward()
    await expect(page.getByText('固定在第 1 版')).toBeVisible()
  })

  test('找不到或格式不對的網址，顯示說明而不是白畫面', async ({page}) => {
    await page.goto('/docs/no-such-doc?v=1')
    await expect(page.getByRole('alert')).toContainText('找不到')
    await page.goto('/docs/bad%20id')
    await expect(page.getByRole('alert')).toContainText('格式不對')
  })
})
