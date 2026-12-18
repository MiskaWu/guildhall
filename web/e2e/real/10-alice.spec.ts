import {expect, test} from '@playwright/test'
import {brand, seed, stateFor} from './data.ts'

// 真伺服器模式。alice 屬於企劃組。
test.use({storageState: stateFor('alice')})

test('首頁顯示部署設定的名稱與首頁文字，並顯示登入的人', async ({page}) => {
  await page.goto('/')
  await expect(page.getByRole('link', {name: brand.brandName})).toBeVisible()
  await expect(page.getByText(brand.homeText)).toBeVisible()
  await expect(page.getByRole('button', {name: '登出'})).toBeVisible()
  await expect(page).toHaveTitle(brand.brandName)
})

test('搜尋找得到企劃組的文件，並分清每次分享與版本', async ({page}) => {
  await page.goto('/')
  await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.rules.keyword)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/search\?q=/)
  const card = page.getByRole('listitem').filter({has: page.getByRole('heading', {name: seed.rules.title})})
  await expect(card).toBeVisible()
  await expect(card.getByText(`分享者：${seed.rules.v1.sharedBy}`)).toBeVisible()
  await expect(card.getByText(`分享者：${seed.rules.v2.sharedBy}`)).toBeVisible()
  await expect(card.getByText('這次分享的是第 1 版')).toBeVisible()
  await expect(card.getByText('這次分享的是第 2 版')).toBeVisible()
  await expect(card.getByText(`最新是第 ${seed.rules.latest} 版`, {exact: true})).toBeVisible()
})

test('分享者、日期區間這些條件是針對分享當時的那一版', async ({page}) => {
  await page.goto(`/search?sharedBy=${encodeURIComponent(seed.rules.v1.sharedBy)}`)
  const card = page.getByRole('listitem').filter({has: page.getByRole('heading', {name: seed.rules.title})})
  await expect(card.getByText('這次分享的是第 1 版')).toBeVisible()
  await expect(card.getByText('這次分享的是第 2 版')).toHaveCount(0)
})

test('舊版：搜到第一版的字，點進去開的是分享當時的那一版，不是最新版', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.rules.v1.query)}`)
  await page.getByRole('link', {name: seed.rules.title}).click()
  await expect(page).toHaveURL(new RegExp(`/docs/${seed.rules.id}\\?v=1$`))
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await expect(page.getByLabel('文件內容')).not.toContainText(seed.rules.v2.text)
  await expect(page.getByText('固定在第 1 版')).toBeVisible()
  await expect(page.getByText(/之後有新版（最新是第 2 版）/)).toBeVisible()
})

test('沒指定版本時開最新版，並明講是最新版', async ({page}) => {
  await page.goto(`/docs/${seed.rules.id}`)
  await expect(page.getByText(`目前最新版（第 ${seed.rules.latest} 版）`)).toBeVisible()
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v2.text)
})

test('原檔下載：附件、不內嵌顯示', async ({page}) => {
  await page.goto(`/docs/${seed.rules.id}?v=1`)
  const href = await page.getByRole('link', {name: '下載原檔'}).first().getAttribute('href')
  const res = await page.request.get(href!)
  expect(res.status()).toBe(200)
  expect(res.headers()['content-disposition']).toMatch(/^attachment/)
  expect(res.headers()['x-content-type-options']).toBe('nosniff')
  expect(await res.text()).toContain(seed.rules.v1.text)
})

test('全體可見的文件也搜得到', async ({page}) => {
  await page.goto('/search')
  await expect(page.getByRole('heading', {name: seed.handbook.title})).toBeVisible()
})
