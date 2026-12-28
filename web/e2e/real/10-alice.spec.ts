import {expect, test} from '@playwright/test'
import {brand, seed, stateFor} from './data.ts'
import {openAccountMenu} from '../support.ts'

// 真伺服器模式。alice 屬於企劃組。
test.use({storageState: stateFor('alice')})

test('進站先看到 Team Tracker；文件首頁顯示部署設定的名稱與首頁文字，並顯示登入的人', async ({page}) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/tracker$/)
  await page.getByRole('navigation', {name: '功能'}).getByRole('link', {name: '文件'}).click()
  await expect(page.getByRole('link', {name: brand.brandName})).toBeVisible()
  await expect(page.getByText(brand.homeText)).toBeVisible()
  await openAccountMenu(page)
  await expect(page.getByRole('button', {name: '登出'})).toBeVisible()
  await expect(page.getByText('你所在的群組')).toBeVisible()
  await expect(page).toHaveTitle(brand.brandName)
})

test('頁尾看得到線上是哪一版，和 /healthz 回的一致', async ({page, request}) => {
  const {version} = (await (await request.get('/healthz')).json()) as {version: string}
  // 版本的格式由契約（不得為空）與 cmd/server 的 versionFrom 測試管；打了 tag 又有未提交修改時是 v0.1.0+dirty。這裡只驗頁尾照實顯示。
  expect(version).not.toBe('')
  await page.goto('/')
  await expect(page.getByTestId('build-version')).toHaveText(`${brand.brandName} ${version}`)
})

test('搜尋找得到企劃組的文件，一次分享一列，分清每次分享與版本', async ({page}) => {
  await page.goto('/docs')
  await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.rules.keyword)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/search\?q=/)
  await expect(page.getByText(/有 2 次分享符合，共 1 份文件/)).toBeVisible()
  const rows = page.getByRole('listitem').filter({has: page.getByRole('link', {name: seed.rules.title})})
  await expect(rows).toHaveCount(2)
  await expect(rows.filter({hasText: seed.rules.v1.sharedBy})).toContainText('這次分享的是第 1 版，之後有新版（最新是第 2 版）')
  await expect(rows.filter({hasText: seed.rules.v2.sharedBy})).toContainText('這次分享的是第 2 版，目前最新')
  await expect(rows.first()).toContainText(seed.rules.group) // 群組顯示名稱
})

test('分享者、日期區間這些條件是針對分享當時的那一版', async ({page}) => {
  await page.goto(`/search?sharedBy=${encodeURIComponent(seed.rules.v1.sharedBy)}`)
  const rows = page.getByRole('listitem').filter({has: page.getByRole('link', {name: seed.rules.title})})
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText('這次分享的是第 1 版')
})

test('在哪裡：用下拉挑來源，網址帶的是契約的來源代號，結果只剩那個地方的分享', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.rules.keyword)}`)
  await page.getByRole('combobox', {name: '在哪裡'}).click()
  await page.getByRole('option', {name: seed.rules.v2.sourceLabel}).click()
  await page.getByRole('button', {name: '找'}).click()
  await expect(page).toHaveURL(new RegExp(`source=${seed.rules.v2.source}`))
  const rows = page.getByRole('listitem').filter({has: page.getByRole('link', {name: seed.rules.title})})
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText(seed.rules.v2.sharedBy)
})

test('舊版：搜到第一版的字，點進去開的是分享當時的那一版，不是最新版', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.rules.v1.query)}`)
  await page.getByRole('link', {name: seed.rules.title}).click()
  await expect(page).toHaveURL(new RegExp(`/docs/${seed.rules.id}\\?v=1$`))
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await expect(page.getByLabel('文件內容')).not.toContainText(seed.rules.v2.text)
  await expect(page.getByRole('link', {name: '第 1 版', exact: true})).toHaveAttribute('aria-current', 'page')
  await expect(page.getByText(/這不是最新版：之後還有 1 版可以看，最新是第 2 版/)).toBeVisible()
  await expect(page.getByText(/這一版是/)).toContainText(seed.rules.v1.sharedBy)
})

test('沒指定版本時開最新版；用版本按鈕切到舊版，網址變成固定連結', async ({page}) => {
  await page.goto(`/docs/${seed.rules.id}`)
  await expect(page.getByRole('link', {name: `第 ${seed.rules.latest} 版（最新）`})).toHaveAttribute('aria-current', 'page')
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v2.text)
  await page.getByRole('link', {name: '第 1 版', exact: true}).click()
  await expect(page).toHaveURL(new RegExp(`/docs/${seed.rules.id}\\?v=1$`))
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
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
  await expect(page.getByRole('link', {name: seed.handbook.title})).toBeVisible()
})
