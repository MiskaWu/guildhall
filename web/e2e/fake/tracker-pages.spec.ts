// Team Tracker 的首頁、清單、開單、人員與通知（假資料）。
import {expect, test, type Page} from '@playwright/test'
import {Ime} from '../support.ts'

const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')

test('首頁：每列說得出是什麼、要做什麼、什麼時候到期；整列都能點，按上一頁回到同一個分頁', async ({page}) => {
  await page.goto('/tracker')
  const tab = (name: string) => page.getByRole('tab', {name})
  const row = (id: number) => page.getByRole('tabpanel').getByRole('listitem').filter({has: page.getByRole('link', {name: new RegExp(`#${id} `)})})
  await expect(tab('輪到我處理')).toHaveAttribute('aria-selected', 'true')
  await expect(row(102)).toContainText('處理完成後可送驗')
  await expect(row(102)).toContainText('依排程處理')
  // 方向鍵換分頁，焦點跟著走。
  await tab('輪到我處理').focus()
  await page.keyboard.press('ArrowRight')
  await expect(tab('等我驗收')).toBeFocused()
  await expect(page).toHaveURL(/\/tracker\?tab=review$/)
  await expect(page.getByRole('navigation', {name: 'Team Tracker'}).getByRole('link', {name: '我的工作'})).toHaveAttribute('aria-current', 'page')
  for (const text of ['Bug', 'A 級', '示範工單：按下返回鍵後畫面全黑', '待複驗', '待你驗收', '高優先', '期限 2026-12-31']) await expect(row(101)).toContainText(text)
  // 點列的空白處也會打開；一列只有一個連結。
  await expect(row(101).getByRole('link')).toHaveCount(1)
  const box = (await row(101).boundingBox())!
  await page.mouse.click(box.x + box.width - 20, box.y + box.height / 2)
  await expect(page).toHaveURL(/\/tracker\/101$/)
  await page.goBack()
  await expect(tab('等我驗收')).toHaveAttribute('aria-selected', 'true')
  await expect(row(101)).toBeVisible()
  await tab('等別人').click()
  await expect(row(103)).toContainText('等全體 QA 確認這個問題')
  await expect(row(103)).toContainText('沒有期限')
  await tab('輪到我處理').click()
  await expect(page).toHaveURL(/\/tracker$/)
})

test('首頁的入口：回報問題先選好 Bug', async ({page}) => {
  await page.goto('/tracker')
  await page.getByRole('navigation', {name: '快速入口'}).getByRole('link', {name: /^回報問題/}).click()
  await expect(page).toHaveURL(/\/tracker\/new\?kind=bug$/)
})

test('開單：選類型、填欄位、貼截圖，開完到那張單', async ({page}) => {
  const violations: string[] = []
  page.on('console', (m) => m.text().includes('Content Security Policy') && violations.push(m.text()))
  await page.goto('/tracker/new')
  await page.getByRole('button', {name: 'Bug', exact: true}).click()
  await page.getByRole('textbox', {name: '標題（必填）'}).fill('按暫停會閃退')
  await page.getByRole('textbox', {name: '重現步驟'}).fill('按暫停')
  await page.locator('input[type=file]').setInputFiles({name: '截圖.png', mimeType: 'image/png', buffer: png})
  await expect(page.getByRole('list', {name: '附件'}).locator('img')).toHaveAttribute('src', /^data:image\/png/)
  // 貼上的圖片加進同一份清單
  await page.getByRole('textbox', {name: '重現步驟'}).evaluate((el) => {
    const data = new DataTransfer()
    data.items.add(new File(['x'], '貼上.png', {type: 'image/png'}))
    el.dispatchEvent(new ClipboardEvent('paste', {clipboardData: data, bubbles: true}))
  })
  await expect(page.getByRole('list', {name: '附件'}).getByRole('listitem')).toHaveCount(2)
  await page.getByRole('button', {name: '移除 貼上.png'}).click()
  await page.getByRole('button', {name: '建立 Bug'}).click()
  await expect(page).toHaveURL(/\/tracker\/\d+$/)
  expect(violations).toEqual([])
})

test('開單：中文輸入法組字中按 Enter 不送出；沒存就離開會問', async ({page}) => {
  await page.goto('/tracker/new?kind=task')
  const title = page.getByRole('textbox', {name: '標題（必填）'})
  const ime = await Ime.attach(page)
  await title.click()
  await ime.compose('整理')
  await page.keyboard.press('Enter')
  await ime.commit('整理')
  await ime.processEnter()
  await expect(page).toHaveURL(/\/tracker\/new/)

  page.once('dialog', (d) => void d.dismiss())
  await page.getByRole('link', {name: '清單'}).click()
  await expect(title).toHaveValue('整理')

  await title.press('Enter')
  await expect(page).toHaveURL(/\/tracker\/\d+$/)
})

test('清單：條件寫在網址上、重新整理還在、可以載入更多', async ({page}) => {
  await page.goto('/tracker/list')
  const rows = page.getByRole('list', {name: '符合的工單'}).getByRole('listitem')
  await expect(rows).toHaveCount(3)
  await page.getByRole('button', {name: '載入更多'}).click()
  await expect(rows).toHaveCount(4)
  await expect(page.getByRole('button', {name: '載入更多'})).toHaveCount(0)

  await page.getByRole('combobox', {name: '類型'}).click()
  await page.getByRole('option', {name: 'Bug'}).click()
  await expect(page).toHaveURL(/\?kind=bug$/)
  await expect(rows).toHaveCount(2)

  const q = page.getByRole('searchbox', {name: '關鍵字或編號'})
  const ime = await Ime.attach(page)
  await q.click()
  await ime.compose('設定')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\?kind=bug$/)
  await ime.commit('設定')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/q=/)
  await expect(q).toBeFocused()
  await expect(rows).toHaveCount(1)

  await page.reload()
  await expect(q).toHaveValue('設定')
  await expect(rows).toHaveCount(1)
  // 條件一個一顆，點掉只拿掉那一個。
  const chips = page.getByRole('group', {name: '正在用的條件'})
  await expect(chips.getByRole('button')).toHaveText([/關鍵字：設定/, /類型：Bug/, '清除條件'])
  await chips.getByRole('button', {name: /^關鍵字：設定/}).click()
  await expect(page).toHaveURL(/\?kind=bug$/)
  await expect(q).toHaveValue('')
  await expect(rows).toHaveCount(2)
  await page.getByRole('button', {name: '清除條件'}).click()
  await expect(page).toHaveURL(/\/tracker\/list$/)
  await expect(q).toHaveValue('')
})

test('清單：次要的條件收在「更多條件」，用了幾個寫在按鈕上；版本按搜尋才生效', async ({page}) => {
  await page.goto('/tracker/list?rank=S')
  const more = page.getByRole('button', {name: /^更多條件/})
  await expect(more).toHaveText(/更多條件（1）/)
  const version = page.getByRole('textbox', {name: '版本'})
  await expect(version).toBeHidden()
  await more.click()
  await version.fill('v1.2')
  await expect(page).toHaveURL(/\?rank=S$/)
  await page.getByRole('button', {name: '搜尋'}).click()
  await expect(page).toHaveURL(/milestone=v1\.2/)
  await expect(more).toHaveText(/更多條件（2）/)
  await more.click()
  await expect(version).toBeHidden()
  await expect(page.getByRole('group', {name: '正在用的條件'})).toContainText('版本：v1.2')
})

test('通知：未讀數、點了到那張單，只有那一則變成已讀', async ({page}) => {
  await page.goto('/tracker')
  await page.getByRole('button', {name: '通知，2 則未讀'}).click()
  const panel = page.getByRole('region', {name: '通知清單'})
  await expect(panel.getByRole('link')).toHaveCount(2)
  // 點比較新的那一則；比它舊的還沒看過，不能跟著變成已讀。
  await panel.getByRole('link', {name: /#102/}).click()
  await expect(page).toHaveURL(/\/tracker\/102$/)
  await expect(panel).toHaveCount(0)
  await page.getByRole('button', {name: '通知，1 則未讀'}).click()
  await expect(panel.getByRole('link', {name: /未讀 #101/})).toBeVisible()
  await expect(panel.getByRole('link', {name: /未讀 #102/})).toHaveCount(0)
  await panel.getByRole('button', {name: '全部標成已讀'}).click()
  await expect(page.getByRole('button', {name: '通知', exact: true})).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)
})

test('人員：改角色與停用，沒存就離開會問', async ({page}) => {
  await page.goto('/tracker/people')
  const ben = page.getByRole('listitem', {name: 'ben'})
  await expect(ben.getByRole('button', {name: '儲存'})).toBeDisabled()
  await ben.getByRole('textbox', {name: '顯示名稱'}).fill('阿工')
  page.once('dialog', (d) => void d.dismiss())
  await page.getByRole('link', {name: '我的工作'}).click()
  await expect(page).toHaveURL(/\/tracker\/people$/)
  await ben.getByRole('button', {name: '停用'}).click()
  await ben.getByRole('button', {name: '儲存'}).click()
  await expect(ben.getByRole('status')).toHaveText('已儲存。')
  await expect(ben).toContainText('阿工')
  await expect(ben).toContainText('已停用')
  const me = page.getByRole('listitem', {name: 'demo'})
  await expect(me).toContainText('不能停用自己')
  await expect(me.getByRole('button', {name: '停用'})).toHaveCount(0)
})

test.describe('手機寬度', () => {
  test.use({viewport: {width: 380, height: 800}, hasTouch: true})

  async function fits(page: Page) {
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    const small = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('main a[href], main button, main input:not([type=hidden]):not([type=file]), main textarea, header button, [role=region] a')]
        .filter((el) => {
          const r = el.getBoundingClientRect()
          return r.width > 0 && r.height > 1 && r.height < 39.5
        })
        .map((el) => el.outerHTML.slice(0, 80)),
    )
    expect(small).toEqual([])
  }

  for (const [name, url, ready] of [
    ['首頁', '/tracker', '示範工單：整理測試清單'],
    ['首頁：等我驗收', '/tracker?tab=review', '示範工單：按下返回鍵後畫面全黑'],
    ['清單', '/tracker/list', '示範工單：整理測試清單'],
    ['清單：有條件', '/tracker/list?kind=bug&rank=S&milestone=v1.2', '清除條件'],
    ['開單', '/tracker/new?kind=bug', '重現步驟'],
    ['人員', '/tracker/people', '帳號 ben'],
  ] as const) {
    test(`${name}：不橫向捲動、按得到`, async ({page}) => {
      await page.goto(url)
      await expect(page.getByText(ready).first()).toBeVisible()
      await fits(page)
    })
  }

  test('通知面板整個在畫面內', async ({page}) => {
    await page.goto('/tracker')
    await page.getByRole('button', {name: /^通知/}).tap()
    const box = (await page.getByRole('region', {name: '通知清單'}).boundingBox())!
    expect(box.x).toBeGreaterThanOrEqual(0)
    expect(box.x + box.width).toBeLessThanOrEqual(380)
    await fits(page)
  })
})
