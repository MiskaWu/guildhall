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
  await expect(row(102)).not.toContainText('退回：') // 沒被退回、也不是等驗收，就沒有說明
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
  await expect(rows).toHaveCount(5)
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

test('首頁：退回與交付的說明直接寫在列上；沒看過的單有未讀，打開之後只有那一張變成已讀', async ({page}) => {
  await page.goto('/tracker')
  const tab = (name: string) => page.getByRole('tab', {name})
  const row = (id: number) => page.getByRole('tabpanel').getByRole('listitem').filter({has: page.getByRole('link', {name: new RegExp(`#${id} `)})})
  await expect(tab('輪到我處理')).toContainText('未讀 2')
  await expect(tab('等我驗收')).toContainText('未讀 1')
  await expect(tab('等別人')).toContainText('未讀 0')
  await expect(row(115)).toContainText('退回：第二次進場仍會發生')
  await expect(row(115)).toContainText('● 未讀')
  // 說明再長也只露兩行。
  const lines = await row(115).getByText('第二次進場仍會發生').evaluate((el) => el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight))
  expect(Math.round(lines)).toBe(2)
  await row(115).getByRole('link').click()
  await expect(page.getByRole('heading', {level: 1})).toContainText('多人連線')
  await expect(page.getByRole('button', {name: '通知，2 則未讀'})).toBeVisible() // 這張單的兩則一起
  await page.goBack()
  await expect(tab('輪到我處理')).toContainText('未讀 1')
  await expect(row(115)).not.toContainText('未讀')
  await expect(row(102)).toContainText('未讀')
  await tab('等我驗收').click()
  await expect(row(101)).toContainText('交付：改成先存檔再離開。')
  await expect(row(101)).toContainText('未讀')
})

test('清單：上方的數字就是篩選，再點一次取消，條件的標籤跟著變', async ({page}) => {
  await page.goto('/tracker/list')
  const numbers = page.getByRole('region', {name: '全部工單的數字'})
  const card = (name: string) => numbers.getByRole('button', {name: new RegExp(`^${name}`)})
  const rows = page.getByRole('list', {name: '符合的工單'}).getByRole('listitem')
  const chips = page.getByRole('group', {name: '正在用的條件'})
  for (const [name, n] of [['未完成', 5], ['待驗收', 1], ['逾期', 2], ['V／S 未結案', 1]] as const) {
    await expect(card(name)).toHaveAccessibleName(`${name} ${n}`)
    await card(name).click()
    await expect(card(name)).toHaveAttribute('aria-pressed', 'true')
    await expect(numbers.locator('[aria-pressed=true]')).toHaveCount(1)
    await expect(rows).toHaveCount(n) // 數字就是點進去的張數
  }
  await expect(page).toHaveURL(/\?scope=severe$/)
  await card('逾期').click()
  await expect(chips.getByRole('button')).toHaveText([/只看逾期/, '清除條件'])
  await page.reload()
  await expect(card('逾期')).toHaveAttribute('aria-pressed', 'true')
  await page.goBack()
  await expect(card('V／S 未結案')).toHaveAttribute('aria-pressed', 'true')
  await card('V／S 未結案').click()
  await expect(page).toHaveURL(/\/tracker\/list$/)
  await expect(numbers.locator('[aria-pressed=true]')).toHaveCount(0)
  await card('逾期').click()
  await chips.getByRole('button', {name: /^只看逾期/}).click()
  await expect(page).toHaveURL(/\/tracker\/list$/)
})

test('清單：按欄位標題排序，寫在網址上，下一頁接著同一個順序；焦點留在標題上', async ({page}) => {
  await page.goto('/tracker/list')
  const rows = page.getByRole('list', {name: '符合的工單'}).getByRole('listitem')
  const due = page.getByRole('group', {name: '排序'}).getByRole('button', {name: /^期限/})
  await expect(page.getByRole('combobox', {name: '排序'})).toBeHidden() // 有欄位標題時不用選單
  await due.focus()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\?sort=due$/)
  await expect(rows).toHaveCount(3)
  await expect(rows.first()).toContainText('#99')
  await expect(due).toHaveAccessibleName('期限，目前近到遠，再按一下改成遠到近')
  await expect(due).toBeFocused()
  await page.getByRole('button', {name: '載入更多'}).click()
  await expect(rows.last()).toContainText('#102')
  await expect(rows).toHaveCount(5)
  await due.click()
  await expect(rows.first()).toContainText('#101')
  await expect(page).toHaveURL(/\?sort=-due$/)
  await page.goBack()
  await expect(rows.first()).toContainText('#99')
  await page.reload()
  await expect(rows.first()).toContainText('#99')
  // 清除條件不動排序。
  await page.getByRole('button', {name: /^逾期/}).click()
  await expect(page).toHaveURL(/scope=late/)
  await expect(rows).toHaveCount(2)
  await page.getByRole('button', {name: '清除條件'}).click()
  await expect(page).toHaveURL(/\?sort=due$/)
  await due.click()
  await due.click()
  await expect(page).toHaveURL(/\/tracker\/list$/)
})

test('通知：同一張單合成一則，點了到那張單，只有那一張的變成已讀', async ({page}) => {
  await page.goto('/tracker')
  await page.getByRole('button', {name: '通知，4 則未讀'}).click()
  const panel = page.getByRole('region', {name: '通知清單'})
  await expect(panel.getByRole('link')).toHaveText([/未讀 #115.*共 2 則/, /未讀 #102/, /未讀 #101/])
  await panel.getByRole('link', {name: /#115/}).click()
  await expect(page).toHaveURL(/\/tracker\/115$/)
  await expect(panel).toHaveCount(0)
  await page.getByRole('button', {name: '通知，2 則未讀'}).click()
  await expect(panel.getByRole('link', {name: /未讀 #102/})).toBeVisible()
  await expect(panel.getByRole('link', {name: /未讀 #101/})).toBeVisible()
  await expect(panel.getByRole('link', {name: /未讀 #115/})).toHaveCount(0)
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
    ['清單：只看逾期、有排序', '/tracker/list?scope=late&sort=due', '示範工單：更新安裝說明'],
    ['開單', '/tracker/new?kind=bug', '重現步驟'],
    ['人員', '/tracker/people', '帳號 ben'],
  ] as const) {
    test(`${name}：不橫向捲動、按得到`, async ({page}) => {
      await page.goto(url)
      await expect(page.getByText(ready).first()).toBeVisible()
      await fits(page)
    })
  }

  test('清單：沒有欄位標題，用選單排序', async ({page}) => {
    await page.goto('/tracker/list')
    await expect(page.getByRole('group', {name: '排序'})).toBeHidden()
    await page.getByRole('combobox', {name: '排序'}).tap()
    await page.getByRole('option', {name: '期限：遠到近'}).tap()
    await expect(page).toHaveURL(/\?sort=-due$/)
    await expect(page.getByRole('list', {name: '符合的工單'}).getByRole('listitem').first()).toContainText('#101')
    await page.getByRole('combobox', {name: '排序'}).tap()
    await page.getByRole('option', {name: '最近更新的在前'}).tap()
    await expect(page).toHaveURL(/\/tracker\/list$/)
  })

  test('通知面板整個在畫面內', async ({page}) => {
    await page.goto('/tracker')
    await page.getByRole('button', {name: /^通知/}).tap()
    const box = (await page.getByRole('region', {name: '通知清單'}).boundingBox())!
    expect(box.x).toBeGreaterThanOrEqual(0)
    expect(box.x + box.width).toBeLessThanOrEqual(380)
    await fits(page)
  })
})
