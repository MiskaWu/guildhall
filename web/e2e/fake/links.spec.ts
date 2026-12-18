import {expect, test} from '@playwright/test'
import {seed} from './data.ts'

test.describe('固定連結', () => {
  test('直接貼網址（新分頁、整頁載入）就開在那一版', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    await expect(page.getByLabel('文件內容')).toContainText(seed.v1.text)
    await expect(page.getByRole('link', {name: '第 1 版', exact: true})).toHaveAttribute('aria-current', 'page')
    await page.goto(`/docs/${seed.doc.id}?v=2`)
    await expect(page.getByLabel('文件內容')).toContainText(seed.v2.text)
  })

  test('沒有 v 的網址開最新版，並明講', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}`)
    await expect(page.getByRole('link', {name: `第 ${seed.doc.latest} 版（最新）`})).toHaveAttribute('aria-current', 'page')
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
    await expect(page.getByRole('link', {name: '第 1 版', exact: true})).toHaveAttribute('aria-current', 'page')
  })

  test('找不到或格式不對的網址，顯示說明而不是白畫面', async ({page}) => {
    await page.goto('/docs/no-such-doc?v=1')
    await expect(page.getByRole('alert')).toContainText('找不到')
    await page.goto('/docs/bad%20id')
    await expect(page.getByRole('alert')).toContainText('格式不對')
  })
})

test.describe('版本切換與設計稿 C 的文件頁', () => {
  test('用「第 1 版／第 2 版」切換，網址跟著變成固定連結，說明這一版是誰分享的', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    await expect(page.getByText(/這一版是/)).toContainText(seed.v1.sharedBy)
    await expect(page.getByText(/這不是最新版：之後還有 1 版可以看，最新是第 2 版/)).toBeVisible()
    await page.getByRole('link', {name: '第 2 版（最新）'}).click()
    await expect(page).toHaveURL(new RegExp(`/docs/${seed.doc.id}\\?v=2$`))
    await expect(page.getByLabel('文件內容')).toContainText(seed.v2.text)
    await expect(page.getByText(/這一版是/)).toContainText(seed.v2.sharedBy)
    await expect(page.getByText(/這不是最新版/)).toHaveCount(0)
  })

  test('兩版並排：分享當時與最新同時看', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}?v=1`)
    await page.getByRole('button', {name: '兩版並排'}).click()
    await expect(page.getByRole('region', {name: '較早 · 第 1 版'})).toContainText(seed.v1.text)
    await expect(page.getByRole('region', {name: '最新 · 第 2 版'})).toContainText(seed.v2.text)
  })

  test('看不到的文件只有一句話，沒有「申請權限」按鈕', async ({page}) => {
    await page.goto('/docs/no-such-doc?v=1')
    await expect(page.getByRole('alert')).toContainText('找不到，或你沒有權限查看')
    await expect(page.getByText(/申請/)).toHaveCount(0)
  })
})

test.describe('版本參數不合法', () => {
  for (const v of ['1)', '01', '1.0', '', 'one']) {
    test(`?v=${v} 顯示和找不到同一句話，網址列原樣保留，不會默默開最新版`, async ({page}) => {
      await page.goto(`/docs/${seed.doc.id}?v=${encodeURIComponent(v)}`)
      await expect(page.getByRole('alert')).toHaveText('找不到，或你沒有權限查看')
      await expect(page.getByLabel('文件內容')).toHaveCount(0)
      await expect(page.getByLabel('固定連結')).toHaveCount(0)
      expect(new URL(page.url()).search).toBe(`?v=${encodeURIComponent(v)}`)
    })
  }

  test('可開版本有空號 [1, 3]：兩版並排比的是第 1 版與第 3 版', async ({page}) => {
    await page.goto('/docs/gap?v=3')
    await page.getByRole('button', {name: '兩版並排'}).click()
    await expect(page.getByRole('region', {name: '較早 · 第 1 版'})).toContainText('缺號示範的第一版')
    await expect(page.getByRole('region', {name: '最新 · 第 3 版'})).toContainText('缺號示範的第三版')
    await expect(page.getByRole('alert')).toHaveCount(0)
  })
})

test('「← 回搜尋」回到原本的搜尋條件；直接貼網址進來則帶回最近一次的條件', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.v1.query)}`)
  await page.getByRole('link', {name: seed.doc.title}).first().click()
  await expect(page).toHaveURL(/\/docs\//)
  await page.getByRole('link', {name: '← 回搜尋'}).click()
  await expect(page).toHaveURL(/\/search\?/)
  await expect(page.getByRole('searchbox', {name: /關鍵字/})).toHaveValue(seed.v1.query)
  // 沒有上一頁（新分頁貼網址）：同一個分頁記得最近一次的條件
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  await page.getByRole('link', {name: '← 回搜尋'}).click()
  await expect(page.getByRole('searchbox', {name: /關鍵字/})).toHaveValue(seed.v1.query)
})

test('被分享過的地方每一筆都寫由誰收錄；收錄者和分享者不同時，搜尋結果也多一句', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  const aside = page.getByRole('complementary')
  await expect(aside.getByText(/^由 .+ 收錄$/)).toHaveCount(2)
  await expect(aside.locator('li').filter({hasText: '小芳'})).toContainText('由 上傳者乙 收錄')
  await page.goto(`/search?q=${encodeURIComponent('12 枚')}`)
  await expect(page.getByText('（上傳者乙 收錄）')).toBeVisible()
})
