import {expect, test, type Page} from '@playwright/test'
import {mkdirSync} from 'node:fs'
import {join} from 'node:path'
import {Ime} from '../support.ts'

// 工單的標註、文字格式與關聯工單。假工單見 src/api/tracker/fakeTicket.ts 開頭。
const reply = (page: Page) => page.getByRole('textbox', {name: '回覆'})
const replyForm = (page: Page) => page.getByRole('form', {name: '回覆'})
const timeline = (page: Page) => page.getByRole('list', {name: '歷程，新的在前'}).locator(':scope > li')
const people = (page: Page) => page.getByRole('listbox', {name: '可以標註的同事'})
const links = (page: Page) => page.getByRole('region', {name: '關聯工單'})

async function open(page: Page, id: number) {
  await page.goto(`/tracker/${id}`)
  await expect(reply(page)).toBeVisible()
}

test.describe('標註', () => {
  test('只用鍵盤：上下選、Enter 放進去，接著打；送出後是標籤，「提及我」找得到', async ({page}) => {
    await open(page, 101)
    await reply(page).focus()
    await page.keyboard.type('請 @')
    await expect(people(page).getByRole('option')).toHaveText([/示範使用者/, /示範QA/, /示範工程師/])
    await page.keyboard.press('ArrowUp')
    await expect(people(page).getByRole('option', {selected: true})).toContainText('示範工程師')
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await expect(people(page)).toHaveCount(0)
    await page.keyboard.type('看一下')
    await expect(reply(page)).toHaveValue('請 @示範使用者 看一下')
    await page.keyboard.press('Control+Enter')
    await expect(timeline(page).first().getByText('@示範使用者', {exact: true})).toBeVisible()
    await page.getByRole('button', {name: '提及我（1）'}).click()
    await expect(timeline(page)).toHaveCount(1)
  })

  test('Esc 收起選單、字還在；換一個 @ 又會出現；用滑鼠選，焦點還在輸入框', async ({page}) => {
    await open(page, 101)
    await reply(page).focus()
    await page.keyboard.type('@示')
    await expect(people(page)).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(people(page)).toHaveCount(0)
    await page.keyboard.type('範')
    await expect(people(page)).toHaveCount(0)
    await page.keyboard.press('Enter') // 選單沒開，Enter 就是換行
    await page.keyboard.type('@am')
    await people(page).getByRole('option', {name: /示範QA/}).click()
    await expect(reply(page)).toBeFocused()
    await page.keyboard.type('好')
    await expect(reply(page)).toHaveValue('@示範\n@示範QA 好')
  })

  test('email 裡的 @ 不跳選單；刪到名字，那一段就變回文字', async ({page}) => {
    await open(page, 101)
    await reply(page).focus()
    await page.keyboard.type('a@b')
    await expect(people(page)).toHaveCount(0)
    await reply(page).fill('')
    await page.keyboard.type('@ben')
    await page.keyboard.press('Enter')
    await expect(reply(page)).toHaveValue('@示範工程師 ')
    for (let i = 0; i < 2; i++) await page.keyboard.press('Backspace')
    await expect(people(page)).toBeVisible() // 又變成正在找人
    await page.keyboard.press('Escape')
    await page.keyboard.press('Control+Enter')
    await expect(timeline(page).first()).toContainText('@示範工程')
    await expect(timeline(page).first().getByText('@示範工程', {exact: true})).toHaveJSProperty('tagName', 'DIV')
  })

  test('中文輸入法：組字中的上下鍵、Enter、Esc 都不攔；選好字才照著找', async ({page}) => {
    await open(page, 101)
    const ime = await Ime.attach(page)
    await reply(page).focus()
    await page.keyboard.type('@')
    await expect(people(page)).toBeVisible()
    await ime.compose('示')
    for (const key of ['ArrowDown', 'Enter']) await page.keyboard.press(key)
    await expect(reply(page)).not.toHaveValue(/@示範\S+ /) // 沒有被當成選人
    await ime.commit('示範Q')
    await expect(people(page).getByRole('option')).toHaveText([/示範QA/])
    await page.keyboard.press('Enter')
    // 測試裡組字中的 Enter 會真的打出一個換行（真的輸入法會吃掉它），正好證明我們沒有攔。
    await expect(reply(page)).toHaveValue('@示範QA \n')
  })

  test('按動作時的說明也能標註', async ({page}) => {
    await open(page, 101)
    await page.getByRole('button', {name: '退回', exact: true}).click()
    await expect(page.getByLabel('處理說明')).toBeFocused()
    await page.keyboard.type('@ben')
    await page.keyboard.press('Enter')
    await page.keyboard.type('還是會黑')
    await page.getByRole('button', {name: '送出並退回負責人'}).click()
    await expect(page.getByRole('region', {name: '現在輪到誰'}).getByText('@示範工程師', {exact: true})).toBeVisible()
  })
})

test.describe('文字格式', () => {
  test('按鈕與預覽：選字加粗、整行變清單；歷程上照著顯示', async ({page}) => {
    await open(page, 101)
    const form = replyForm(page)
    await reply(page).fill('先存檔\n再離開')
    await reply(page).focus()
    await page.keyboard.press('Control+A')
    await form.getByRole('button', {name: '更多格式'}).click()
    await form.getByRole('button', {name: '編號清單'}).click()
    await expect(reply(page)).toHaveValue('1. 先存檔\n2. 再離開')
    await expect(form.getByRole('button', {name: '編號清單'})).toHaveCount(0)
    await page.keyboard.press('End')
    await form.getByRole('button', {name: '粗體'}).click()
    await page.keyboard.type('重要') // 換掉選起來的範例字
    await expect(reply(page)).toHaveValue('1. 先存檔\n2. 再離開**重要**')
    await form.getByRole('button', {name: '預覽'}).click()
    await expect(form.getByRole('region', {name: '預覽'}).getByRole('listitem')).toHaveText(['1. 先存檔', '2. 再離開重要'])
    await form.getByRole('button', {name: '預覽'}).click()
    await expect(reply(page)).toHaveValue('1. 先存檔\n2. 再離開**重要**')
    await form.getByRole('button', {name: '送出回覆'}).click()
    await expect(timeline(page).first().locator('strong', {hasText: '重要'})).toBeVisible()
  })

  test('開單與編輯也有同一排按鈕；預覽時按「回覆」回到輸入框', async ({page}) => {
    await page.goto('/tracker/new?kind=bug')
    await page.getByLabel('重現步驟').fill('進入第一關')
    await page.getByLabel('重現步驟').press('End')
    await page.getByRole('group', {name: '文字格式'}).first().getByRole('button', {name: '清單', exact: true}).click()
    await expect(page.getByLabel('重現步驟')).toHaveValue('- 進入第一關')
    await page.getByLabel('重現步驟').press('Control+Home')
    await page.keyboard.type('@')
    await expect(page.getByRole('listbox')).toHaveCount(0) // 開單的內文先不做標註
    page.on('dialog', (d) => void d.accept())
    await open(page, 101)
    await reply(page).fill('一段話')
    await replyForm(page).getByRole('button', {name: '預覽'}).click()
    await page.getByRole('region', {name: '現在輪到誰'}).getByRole('button', {name: '回覆'}).click()
    await expect(reply(page)).toBeFocused()
    await expect(replyForm(page).getByRole('region', {name: '預覽'})).toHaveCount(0)
  })
})

test.describe('關聯工單', () => {
  test('用標題找、用編號找已結束的，點過去也看得到這一張，移除後兩邊都沒有', async ({page}) => {
    await open(page, 101)
    await expect(links(page)).toContainText('關聯工單 0')
    await links(page).getByRole('button', {name: '加關聯'}).click()
    await expect(page.getByLabel('用編號或標題找')).toBeFocused()
    await page.keyboard.type('沒有這種單')
    await expect(links(page).getByText('已經結束的單要用編號找')).toBeVisible()
    await page.getByLabel('用編號或標題找').fill('教學')
    await links(page).getByRole('button', {name: '關聯工單 #112'}).click()
    await expect(page.getByRole('status').filter({hasText: '已關聯工單 #112'})).toBeVisible()
    await page.getByLabel('用編號或標題找').fill('114')
    await expect(links(page).getByRole('button', {name: '關聯工單 #114', exact: true})).toBeVisible()
    await page.keyboard.press('Enter') // 只剩一張可選
    const list = page.getByRole('list', {name: '關聯工單清單'})
    await expect(list.getByRole('listitem')).toHaveText([/#112.*處理中/, /#114.*已結案/])
    await expect(timeline(page).first()).toContainText('關聯了工單 #114「示範工單：已經結案的單」')
    await list.getByRole('link', {name: /#112/}).click()
    await expect(page).toHaveURL(/\/tracker\/112$/)
    await list.getByRole('link', {name: /#101/}).click()
    await page.getByRole('button', {name: '移除關聯工單 #112'}).click()
    await expect(list.getByRole('listitem')).toHaveCount(1)
    await expect(page.getByRole('heading', {name: '關聯工單'})).toBeFocused()
  })
})

const shots = join(import.meta.dirname, '../../../.local/screenshots')
for (const scheme of ['light', 'dark'] as const)
  for (const [name, viewport] of [['desktop', {width: 1280, height: 900}], ['mobile', {width: 390, height: 844}]] as const) {
    test.describe(`${name} ${scheme}`, () => {
      test.use({viewport, colorScheme: scheme, hasTouch: name === 'mobile'})

      test('輸入框、選單、預覽與關聯：不橫向捲動、按鈕夠高、格式按鈕只有一行', async ({page}) => {
        mkdirSync(shots, {recursive: true})
        const least = name === 'mobile' ? 44 : 40
        const check = async (shot: string) => {
          expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), shot).toBeLessThanOrEqual(0)
          // 一次量完：一顆一顆問瀏覽器，機器忙的時候會超過測試的時間上限。藏起來的量不到，算紅。
          const buttons = await page.getByRole('main').locator('button, [role=option]').evaluateAll((all) => all.map((el) => ({name: (el.textContent || el.getAttribute('aria-label') || '').trim(), height: el.getBoundingClientRect().height})))
          expect(buttons.length, shot).toBeGreaterThan(0)
          expect(buttons.filter((b) => b.height < least), shot).toEqual([])
          for (const g of await page.getByRole('group', {name: '文字格式'}).all()) expect((await g.boundingBox())!.height, '格式按鈕排成兩行').toBeLessThan(least * 1.5)
          await page.screenshot({path: join(shots, `${name}-${scheme}-rich-${shot}.png`), fullPage: true})
        }
        await open(page, 101)
        await links(page).getByRole('button', {name: '加關聯'}).click()
        await page.getByLabel('用編號或標題找').fill('教學')
        await links(page).getByRole('button', {name: '關聯工單 #112'}).click()
        await expect(page.getByRole('list', {name: '關聯工單清單'})).toBeVisible()
        await page.getByLabel('用編號或標題找').fill('教學')
        await expect(links(page).getByText('已經關聯')).toBeVisible()
        await reply(page).fill('**結論**：先存檔再離開，見 [規格](https://example.invalid/spec)。\n1. 進入第一關，這一行故意寫得很長很長，看折行以後有沒有對齊第一個字，以及會不會撐破版面\n2. 按 `Esc`\n- 甲\n  - 乙\n> 他說 ' + 'x'.repeat(120) + '\n')
        await reply(page).focus()
        await page.keyboard.press('Control+End')
        await page.keyboard.type('@')
        await expect(people(page)).toBeVisible()
        await check('menu')
        await page.keyboard.press('Enter')
        await replyForm(page).getByRole('button', {name: '更多格式'}).click()
        await check('more')
        await page.keyboard.press('Escape')
        await replyForm(page).getByRole('button', {name: '預覽'}).click()
        await check('preview')
        await replyForm(page).getByRole('button', {name: '送出回覆'}).click()
        await expect(timeline(page).first()).toContainText('結論：先存檔')
        await check('sent')
        await page.goto('/tracker/new?kind=bug')
        await expect(page.getByLabel('重現步驟')).toBeVisible()
        await check('new')
      })
    })
  }
