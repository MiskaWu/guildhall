import {expect, test, type Page} from '@playwright/test'
import {openCompare, openAccountMenu} from '../support.ts'
import {seed} from './data.ts'

// 手機寬度（約 380px）：不能橫向捲動、主要操作都按得到、點擊範圍夠大。
test.use({viewport: {width: 380, height: 800}, hasTouch: true})

async function noHorizontalScroll(page: Page) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(over).toBeLessThanOrEqual(0)
}

async function expectTapTarget(_page: Page, locator: ReturnType<Page['locator']>) {
  const box = await locator.boundingBox()
  expect(box, '元素要看得到').not.toBeNull()
  expect(box!.height).toBeGreaterThanOrEqual(40)
  expect(box!.x).toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width).toBeLessThanOrEqual(380)
}

test('文件首頁：一句話條件與關鍵字都在畫面內，可以直接搜尋', async ({page}) => {
  await page.goto('/docs')
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('searchbox', {name: /關鍵字/}))
  await expectTapTarget(page, page.getByRole('button', {name: '找'}))
  await expectTapTarget(page, page.getByRole('combobox', {name: '在哪裡'}))
  await page.getByRole('searchbox', {name: /關鍵字/}).fill(seed.v1.query)
  await page.getByRole('button', {name: '找'}).tap()
  await expect(page).toHaveURL(/\/search\?q=/)
})

test('搜尋頁：結果一列一次分享，不橫向捲動', async ({page}) => {
  await page.goto(`/search?q=${encodeURIComponent(seed.keyword)}`)
  await expect(page.getByRole('link', {name: seed.doc.title}).first()).toBeVisible()
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('link', {name: seed.doc.title}).first())
})

test('更多篩選展開後仍在畫面內', async ({page}) => {
  await page.goto('/search')
  await page.getByRole('button', {name: '更多篩選'}).tap()
  await expectTapTarget(page, page.getByLabel('頻道或資料夾'))
  await noHorizontalScroll(page)
})

test('文件頁：版本按鈕、固定連結、被分享過的地方都在畫面內', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  await expect(page.getByLabel('文件內容')).toBeVisible()
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('link', {name: '第 1 版', exact: true}).first())
  await expectTapTarget(page, page.getByRole('button', {name: '複製固定連結'}))
  await expect(page.getByRole('heading', {name: '這份文件被分享過的地方'})).toBeVisible()
})

test('文件頁抓不到新內容：按鈕與原因都在畫面內', async ({page}) => {
  await page.goto('/docs/gap')
  const button = page.getByRole('button', {name: '重新抓取'})
  await expectTapTarget(page, button)
  await button.tap()
  await expectTapTarget(page, page.getByRole('alert').filter({hasText: '這裡的副本還在'}))
  await noHorizontalScroll(page)
})

test('收錄頁：欄位都在畫面內', async ({page}) => {
  await page.goto('/capture')
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('combobox', {name: '誰看得到（群組）'}))
  await expectTapTarget(page, page.getByRole('button', {name: '收錄這些連結'}))
  await page.getByRole('button', {name: '上傳檔案'}).click()
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('button', {name: '送出收錄'}))
})

test('頁首最多兩行：品牌、收錄與帳號選單一行，搜尋列另一行；群組與登出收在選單裡', async ({page}) => {
  await page.goto(`/docs/${seed.doc.id}?v=1`)
  await expect(page.getByLabel('文件內容')).toBeVisible()
  const box = await page.locator('header').boundingBox()
  expect(box!.height).toBeLessThanOrEqual(2 * 60 + 16) // 兩行，每行約 44~60px
  await expect(page.getByRole('button', {name: '登出'})).toBeHidden()
  await openAccountMenu(page)
  await expect(page.getByText('你所在的群組')).toBeVisible()
  await expectTapTarget(page, page.getByRole('button', {name: '登出'}))
  await noHorizontalScroll(page)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', {name: '登出'})).toBeHidden()
})

test('工單頁的頁首只有一行，放得下通知按鈕', async ({page}) => {
  await page.goto('/tracker')
  await expect(page.getByRole('navigation', {name: 'Team Tracker'})).toBeVisible()
  // 通知按鈕還沒做時先放一顆一樣大的，免得做好那天才發現擠成兩行。
  await page.getByRole('link', {name: '收錄', exact: true}).evaluate((el) => {
    if (el.parentElement!.children.length > 2) return
    const box = document.createElement('span')
    box.style.cssText = 'width:40px;height:40px;flex:none'
    el.after(box)
  })
  expect((await page.locator('header').boundingBox())!.height).toBeLessThanOrEqual(60 + 16)
  await noHorizontalScroll(page)
  await expectTapTarget(page, page.getByRole('link', {name: '文件', exact: true}))
  await expectTapTarget(page, page.getByRole('link', {name: 'Team Tracker'}))
})

// 點擊範圍：不挑清單，掃頁面上所有看得到、按得下去的元素，每一個都要夠大。
// 例外只有一種：隱藏的檔案輸入（Ark 的 HiddenInput，視覺上由 dropzone 代替）。
async function tooSmall(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const sel = 'a[href], button, summary, input:not([type=hidden]), select, textarea, [role=button], [role=combobox], [role=option], [role=tab]'
    const bad: string[] = []
    for (const el of document.querySelectorAll<HTMLElement>(sel)) {
      const r = el.getBoundingClientRect()
      const style = getComputedStyle(el)
      if (r.width === 0 || r.height === 0 || style.visibility === 'hidden' || style.display === 'none') continue
      if (el.closest('.sr-only') || el.matches('input[type=file]') || el.matches('select[aria-hidden=true], select[hidden]')) continue
      if (r.height <= 1 && el.tagName === 'SELECT') continue // Ark 的原生 select 只是表單資料的影子，使用者點的是旁邊的下拉
      if (r.height < 40 - 0.5) bad.push(`${el.tagName.toLowerCase()}「${(el.textContent || el.getAttribute('aria-label') || '').trim().slice(0, 20)}」高 ${Math.round(r.height)}px`)
    }
    return bad
  })
}

// 第三欄是「內容載入完成」的標記：沒等到它就掃，掃到的是載入中的空殼。
const pages: [string, string, RegExp][] = [
  ['文件首頁', '/docs', /你記得什麼/],
  ['搜尋頁', `/search?q=${encodeURIComponent(seed.keyword)}`, /次分享符合/],
  ['文件頁（最新）', `/docs/${seed.doc.id}`, /這份文件被分享過的地方/],
  ['文件頁（舊版）', `/docs/${seed.doc.id}?v=1`, /這不是最新版/],
  ['試算表', '/docs/schedule', /第一章劇本/],
  ['試算表（停在某一格）', '/docs/schedule?v=2&sheet=甘特圖&cell=B12', /複製這一格的連結/],
  ['試算表（有連結的格子）', '/docs/schedule?v=2&sheet=甘特圖&cell=B6', /打開連結/],
  ['試算表（圖表放大）', '/docs/schedule?v=2&sheet=圖表&cell=B12', /看數字/],
  ['試算表（圖片放大）', '/docs/schedule?v=2&sheet=圖表&cell=L21', /打開原圖/],
  ['試算表（舊版）', '/docs/schedule?v=1', /這不是最新版/],
  ['簡報', '/docs/plan', /1 \/ 8/],
  ['簡報（沒有畫面）', '/docs/plan?v=1', /轉不出畫面/],
  ['找不到', '/docs/not-exist', /找不到，或你沒有權限查看/],
  ['收錄頁', '/capture', /收錄一次分享/],
  ['連結 Discord：確認', '/connect/discord?ticket=demo-ticket', /要把 Discord 帳號/],
  ['連結 Discord：已連結', '/connect/discord?result=linked', /已連結的 Discord 帳號/],
  ['從文件頁來的收錄頁', `/capture?doc=${seed.doc.id}`, /上傳新版/],
]
test('試算表的兩版並排：所有可點的元素高度至少 40px', async ({page}) => {
  await openCompare(page)
  expect(await tooSmall(page)).toEqual([])
  await noHorizontalScroll(page)
})
for (const [name, url, ready] of pages) {
  test(`${name}：所有可點的元素高度至少 40px`, async ({page}) => {
    await page.goto(url)
    await expect(page.getByText(ready).first()).toBeVisible()
    expect(await tooSmall(page)).toEqual([])
    await noHorizontalScroll(page)
  })
}
