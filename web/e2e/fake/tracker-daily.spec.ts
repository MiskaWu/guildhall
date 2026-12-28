// 日報、團隊日報與朝會模式（假資料）。
import {expect, test, type Page} from '@playwright/test'
import {Ime} from '../support.ts'

const box = (page: Page, name: string) => page.getByRole('textbox', {name})
const status = (page: Page) => page.getByRole('form', {name: /的日報$/}).getByRole('status').last()

test('填日報：帶入計畫、卡住要寫阻礙、連結工單，提交後首頁與團隊日報都看得到', async ({page}) => {
  await page.goto('/tracker')
  await expect(page.getByText('今天的日報還沒寫。')).toBeVisible()
  await page.getByRole('link', {name: '填寫日報'}).click()
  await expect(page.getByRole('heading', {name: '12 月 24 日（四）的日報'})).toBeVisible()
  await page.getByRole('button', {name: '帶入前次計畫'}).click()
  await expect(box(page, '昨日成果（必填）')).toHaveValue('整理測試清單\n約時間對版本內容')
  await box(page, '今日計畫（必填）').fill('跑完整輪測試')
  await page.getByRole('radio', {name: '卡住'}).check()
  await page.getByRole('button', {name: '正式提交'}).click()
  await expect(box(page, '阻礙（必填）')).toBeFocused()
  await box(page, '阻礙（必填）').fill('測試機壞了')
  await page.getByRole('combobox', {name: /請誰幫忙/}).click()
  await expect(page.getByRole('option')).toHaveText([/不用/, /示範QA/, /示範工程師/]) // 沒有自己，也沒有停用的人
  await page.getByRole('option', {name: '示範QA'}).click()
  await expect(page.getByText('提交後會通知這位同事。')).toBeVisible()

  await page.getByRole('button', {name: '＋ 連結工單'}).click()
  const found = page.getByRole('list', {name: '可以連結的工單'})
  await expect(found.getByRole('button')).toHaveCount(2) // 我手上的
  await box(page, '找工單').fill('設定')
  await expect(found.getByRole('button')).toHaveText([/#103/])
  await box(page, '找工單').press('Enter') // 不是要交日報
  await found.getByRole('button').click()
  await expect(page.getByRole('list', {name: '已連結'})).toContainText('#103')
  await expect(page.getByRole('button', {name: '正式提交'})).toBeVisible()

  await page.getByRole('button', {name: '正式提交'}).click()
  await expect(status(page)).toHaveText('提交好了，大家看得到了。')
  await expect(page.getByRole('button', {name: '更新日報'})).toBeVisible()
  await expect(page.getByRole('button', {name: '儲存草稿'})).toHaveCount(0)
  await page.getByRole('navigation', {name: '日報'}).getByRole('link', {name: '團隊日報'}).click()
  await expect(page.getByText('7 位要交，已交 6 位。')).toBeVisible()
  await page.getByRole('link', {name: '我的工作'}).click()
  await expect(page.getByText('今天的日報已在 10:20 提交。')).toBeVisible()
})

test('草稿：團隊日報只看得到還沒交；中文組字中不會送出', async ({page}) => {
  await page.goto('/tracker/daily')
  const ime = await Ime.attach(page)
  await page.getByRole('button', {name: '＋ 連結工單'}).click()
  await box(page, '找工單').click()
  await ime.compose('設定')
  await page.keyboard.press('Enter')
  await ime.commit('設定')
  await ime.processEnter()
  await expect(page.getByRole('list', {name: '可以連結的工單'}).getByRole('button')).toHaveText([/#103/])
  await expect(page.locator('[aria-invalid="true"]')).toHaveCount(0) // 沒有被當成提交
  await box(page, '今日計畫（必填）').fill('寫到一半')
  await page.getByRole('button', {name: '儲存草稿'}).click()
  await expect(status(page)).toHaveText('草稿存好了，只有你看得到。')
  await page.getByRole('navigation', {name: '日報'}).getByRole('link', {name: '團隊日報'}).click()
  await expect(page.getByText('還沒交（2 位）：示範製作人、示範使用者')).toBeVisible()
  await expect(page.getByText('寫到一半')).toHaveCount(0)
})

test('團隊日報：有狀況的攤開在最前面，其他收成一行點了才展開；可以換日期', async ({page}) => {
  await page.goto('/tracker/daily/team')
  await expect(page.getByRole('article')).toHaveCount(2)
  await expect(page.getByRole('article').first()).toContainText('示範工程師')
  await expect(page.getByRole('article').first()).toContainText('想請示範使用者幫忙')
  const amy = page.getByRole('group').filter({hasText: '示範QA'})
  await expect(amy.getByText('複驗兩個問題')).toBeHidden()
  await amy.getByText('示範QA').click()
  await expect(amy.getByText('複驗兩個問題')).toBeVisible()
  await expect(page.getByRole('group').filter({hasText: '示範離職者'})).toContainText('已停用')

  await page.getByRole('button', {name: '前一天'}).click()
  await expect(page).toHaveURL(/team\?day=2026-12-23$/)
  await expect(page.getByText(/沒有交（7 位）/)).toBeVisible()
  await page.getByLabel('日期').fill('2026-12-01')
  await expect(page).toHaveURL(/day=2026-12-01$/)
  await page.getByLabel('日期').fill('2026-12-25')
  await expect(page.getByText('還沒到的日子沒有日報')).toBeVisible()
  await expect(page).toHaveURL(/day=2026-12-01$/)
  await page.getByRole('button', {name: '回到今天'}).click()
  await expect(page).toHaveURL(/\/team$/)
})

test('朝會：左右鍵換人，在日期欄裡按不換；可以略過沒交的、只看有狀況的', async ({page}) => {
  await page.goto('/tracker/daily/standup')
  const name = page.getByRole('region').getByRole('heading', {level: 2})
  const step = page.getByRole('region').getByRole('status')
  await expect(name).toHaveText('示範工程師')
  await expect(page.getByRole('button', {name: '← 上一位'})).toBeDisabled()
  await page.keyboard.press('ArrowRight')
  await expect(name).toHaveText('示範美術')
  await page.getByLabel('日期').focus()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Shift+ArrowRight')
  await expect(step).toContainText('第 2 位，共 8 位')
  await page.getByLabel('略過還沒交的人').check()
  await expect(step).toContainText('第 2 位，共 6 位')
  await page.keyboard.press('ArrowLeft') // 焦點在勾選框，不算打字
  await expect(name).toHaveText('示範工程師')
  await page.getByLabel('只看卡住與有風險的').check()
  await expect(step).toContainText('第 1 位，共 2 位')
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('ArrowRight') // 到底就停
  await expect(name).toHaveText('示範美術')
  await page.getByLabel('只看卡住與有風險的').uncheck()
  await page.getByLabel('略過還沒交的人').uncheck()
  await page.getByRole('navigation', {name: '這一天的人'}).getByRole('button', {name: /示範製作人/}).click()
  await expect(page.getByRole('region').getByText('還沒有交今天的日報')).toBeVisible()
  await page.reload() // 正在看誰寫在網址上
  await expect(name).toHaveText('示範製作人')
})

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(`手機寬度（${colorScheme}）`, () => {
    test.use({viewport: {width: 390, height: 844}, hasTouch: true, colorScheme})
    for (const [name, url, ready] of [
      ['首頁那一行', '/tracker', '填寫日報'],
      ['我的日報', '/tracker/daily', '帶入前次計畫'],
      ['團隊日報', '/tracker/daily/team', '示範美術'],
      ['朝會', '/tracker/daily/standup', '下一位 →'],
    ] as const) {
      test(`${name}：不橫向捲動，按得到的至少 44px 高`, async ({page}) => {
        await page.goto(url)
        await expect(page.getByText(ready).first()).toBeVisible()
        if (url === '/tracker/daily') {
          await page.getByRole('radio', {name: '有風險'}).check()
          await page.getByRole('button', {name: '＋ 連結工單'}).click()
          await expect(page.getByRole('list', {name: '可以連結的工單'})).toBeVisible()
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
        const small = await page.evaluate(() =>
          [...document.querySelectorAll<HTMLElement>('main a[href], main button, main summary, main textarea, main input:not([type=radio]):not([type=checkbox]), main label:has(input)')]
            .filter((el) => {
              const r = el.getBoundingClientRect()
              return r.width > 1 && r.height > 1 && r.height < 43.5
            })
            .map((el) => el.outerHTML.slice(0, 80)),
        )
        expect(small).toEqual([])
      })
    }
  })
}

test('手機的分頁列放得下五個分頁，「＋ 開單」整顆看得到', async ({page}) => {
  await page.setViewportSize({width: 390, height: 844})
  await page.goto('/tracker')
  const nav = page.getByRole('navigation', {name: 'Team Tracker'})
  await expect(nav.getByRole('link')).toHaveText(['我的工作', '我的日報', '清單', '人員', '＋ 開單'])
  // 團隊總覽還沒做，先放一個一樣長的，免得加進來那天才發現擠破。
  await nav.getByRole('link', {name: '我的日報'}).evaluate((el) => {
    const more = el.cloneNode(true) as HTMLElement
    more.textContent = '團隊總覽'
    more.removeAttribute('aria-current')
    el.after(more)
  })
  const tabs = await nav.locator(':scope > div').evaluate((el) => el.scrollWidth - el.clientWidth)
  expect(tabs).toBeLessThanOrEqual(0)
  const add = (await nav.getByRole('link', {name: '＋ 開單'}).boundingBox())!
  expect(add.x + add.width).toBeLessThanOrEqual(390)
  expect(add.height).toBeGreaterThanOrEqual(44)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
})
