import {expect, test, type Locator, type Page} from '@playwright/test'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {dropFileOnto, Ime} from '../support.ts'

// 工單內頁。每張假工單各有一種情況，見 src/api/tracker/fakeTicket.ts 開頭。
const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='

const turn = (page: Page) => page.getByRole('region', {name: '現在輪到誰'})
const reply = (page: Page) => page.getByRole('textbox', {name: '回覆'})
const timeline = (page: Page) => page.getByRole('list', {name: '歷程，新的在前'}).locator(':scope > li')
const facts = (page: Page) => page.getByRole('complementary', {name: '欄位'})

async function open(page: Page, id: number) {
  await page.goto(`/tracker/${id}`)
  await expect(turn(page)).toBeVisible()
}

/** 在有焦點的地方貼上：一張 PNG，可以同時帶文字（從試算表複製就是這樣）。 */
async function pasteImage(page: Page, text = '') {
  await page.evaluate(
    ([data, plain]) => {
      const bytes = Uint8Array.from(atob(data!), (c) => c.charCodeAt(0))
      const clipboardData = new DataTransfer()
      clipboardData.items.add(new File([bytes], 'image.png', {type: 'image/png'}))
      if (plain) clipboardData.setData('text/plain', plain)
      ;(document.activeElement ?? document.body).dispatchEvent(new ClipboardEvent('paste', {clipboardData, bubbles: true, cancelable: true}))
    },
    [png, text],
  )
}

async function expectLoaded(image: Locator) {
  await expect(image).toBeVisible()
  await image.scrollIntoViewIfNeeded()
  await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)
  expect(await image.getAttribute('src')).not.toMatch(/^blob:/) // 網站的 CSP 不允許 blob: 圖片
}

test.describe('動作', () => {
  test('缺必填：原地展開要填的欄位，沒填完不送並指到第一個，填完一起送', async ({page}) => {
    await open(page, 111)
    await expect(turn(page)).toContainText('現在輪到你')
    await turn(page).getByRole('button', {name: '送驗', exact: true}).click()
    const form = page.getByRole('form', {name: '送驗'})
    const reviewer = form.getByRole('combobox', {name: '驗收人'})
    const version = form.getByLabel('修正版本')
    await expect(version).toBeFocused()
    await form.getByRole('button', {name: '送出並通知驗收人'}).click()
    await expect(form.getByText('請選驗收人')).toBeVisible()
    await expect(form.getByText('請填修正版本')).toBeVisible()
    await expect(form.getByText('請寫處理說明')).toBeVisible()
    await expect(version).toBeFocused()

    await reviewer.click()
    // Bug 的驗收人不能是一般成員，停用的人也不能選。
    await expect(page.getByRole('option')).toHaveText([/未指定/, /示範使用者/, /示範QA/])
    await page.getByRole('option', {name: '示範QA'}).click()
    await version.fill('v1.2.0')
    await form.getByLabel('處理說明').fill('對齊改用格線。')
    await form.getByRole('button', {name: '送出並通知驗收人'}).click()

    await expect(page.getByText('現在輪到示範QA：驗收')).toBeFocused()
    await expect(form).toHaveCount(0)
    await expect(timeline(page).first()).toContainText('按了「送驗」，從「修正中」到「待複驗」')
    await expect(timeline(page).first()).toContainText('對齊改用格線。')
    await expect(timeline(page).first()).toContainText('修正版本：空白 改成 v1.2.0')
    await expect(facts(page)).toContainText('v1.2.0')
  })

  test('什麼都不缺的動作按下就送', async ({page}) => {
    await open(page, 101)
    await turn(page).getByRole('button', {name: '通過'}).click()
    await expect(page.getByText('這張單已經結束')).toBeVisible()
    await expect(page.getByRole('status').filter({hasText: '已按「通過」'})).toBeVisible()
    await expect(turn(page).getByRole('button', {name: '通過'})).toHaveCount(0)
    await expect(page.getByRole('button', {name: '編輯'})).toHaveCount(0)
  })

  test('沒有權限：沒有動作也沒有編輯，但看得到內容、可以回覆', async ({page}) => {
    await open(page, 113)
    await expect(turn(page)).toContainText('現在輪到示範QA：驗收')
    await expect(turn(page).getByRole('button')).toHaveText(['回覆'])
    await expect(page.getByRole('button', {name: '編輯'})).toHaveCount(0)
    await turn(page).getByRole('button', {name: '回覆'}).click()
    await expect(reply(page)).toBeFocused()
  })

  test('只用鍵盤：退回一張單，焦點不會掉到頁面最外面', async ({page}) => {
    await open(page, 101)
    await turn(page).getByRole('button', {name: '通過'}).focus()
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('form', {name: '退回'}).getByLabel('處理說明')).toBeFocused()
    // 取消後回到原來的按鈕，再打開一次。
    await page.keyboard.press('Tab')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await expect(turn(page).getByRole('button', {name: '退回'})).toBeFocused()
    await page.keyboard.press('Enter')
    await page.keyboard.type('第二關還是會黑。')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await expect(page.getByText('現在輪到示範工程師：看過退回的原因')).toBeFocused()
    await expect(timeline(page).first()).toContainText('第二關還是會黑。')
  })
})

test.describe('別人同時改了', () => {
  test('編輯：打的字還在，指出別人改了哪些欄位，看過再送才成功', async ({page}) => {
    await open(page, 112)
    await page.getByRole('button', {name: '編輯'}).click()
    const form = page.getByRole('form', {name: '編輯工單'})
    await expect(form.getByLabel('標題')).toBeFocused()
    await form.getByLabel('說明').fill('我寫的說明')
    await form.getByLabel('標題').fill('示範工單：我改的標題')
    await form.getByLabel('為什麼改').fill('補清楚')
    await form.getByRole('button', {name: '儲存修改'}).click()

    const notice = form.getByRole('alert')
    await expect(notice).toBeFocused()
    await expect(notice).toContainText('示範工程師 剛改過這張單')
    await expect(notice).toContainText('說明（你也改了這一欄')
    await expect(notice).toContainText('這週只做前兩關')
    await expect(notice).toContainText('優先順序：中 改成 高')
    await expect(notice).not.toContainText('標題')
    await expect(form.getByLabel('說明')).toHaveValue('我寫的說明')
    await expect(form.getByLabel('標題')).toHaveValue('示範工單：我改的標題')
    await expect(form.getByLabel('為什麼改')).toHaveValue('補清楚')
    // 我沒動過的欄位換成別人改的，送出時不會被舊的值蓋回去。
    await expect(form.getByRole('combobox', {name: '優先順序'})).toContainText('高')

    await form.getByRole('button', {name: '說明改用對方的'}).click()
    await expect(form.getByLabel('說明')).toHaveValue(/這週只做前兩關/)
    await form.getByRole('button', {name: '儲存修改'}).click()
    await expect(page.getByRole('heading', {level: 1})).toHaveText('示範工單：我改的標題')
    await expect(form).toHaveCount(0)
    await expect(facts(page)).toContainText('高')
    await expect(timeline(page).first()).toContainText('改了標題')
    await expect(timeline(page).first()).not.toContainText('說明')
  })

  test('動作：說明還在，看過再按一次就成功', async ({page}) => {
    await open(page, 112)
    await turn(page).getByRole('button', {name: '不做了'}).click()
    const form = page.getByRole('form', {name: '不做了'})
    await form.getByLabel('處理說明').fill('改版後用不到了')
    await form.getByRole('button', {name: '確認不做了'}).click()
    await expect(form.getByRole('alert')).toContainText('優先順序：中 改成 高')
    await expect(form.getByLabel('處理說明')).toHaveValue('改版後用不到了')
    await form.getByRole('button', {name: '確認不做了'}).click()
    await expect(page.getByText('這張單已經結束')).toBeVisible()
  })
})

test.describe('附件', () => {
  test('貼上截圖就上傳，顯示在歷程；加的人可以移除', async ({page}) => {
    await open(page, 111)
    await reply(page).focus()
    await pasteImage(page)
    await expect(timeline(page).first()).toContainText('加了附件「貼上的圖片')
    await expectLoaded(timeline(page).first().getByRole('img', {name: /貼上的圖片/}))
    page.once('dialog', (d) => void d.accept())
    await page.getByRole('button', {name: /^移除附件/}).click()
    await expect(timeline(page).first()).toContainText('移除附件')
    await expect(timeline(page).nth(1)).toContainText('這個附件已經移除')
    await expect(page.getByRole('heading', {name: '附件'})).toBeFocused()
  })

  test('從試算表複製的內容同時有文字和圖片：打字時不上傳', async ({page}) => {
    await open(page, 111)
    await reply(page).focus()
    await pasteImage(page, '等級 碎片')
    await page.waitForTimeout(500) // 假資料的回應要 120 毫秒，真的有上傳早就出現了
    await expect(timeline(page)).toHaveCount(1)
    await expect(page.getByRole('list', {name: '上傳中的附件'})).toHaveCount(0)
  })

  test('把圖片拖進頁面就上傳', async ({page}, testInfo) => {
    mkdirSync(testInfo.outputDir, {recursive: true})
    const path = join(testInfo.outputDir, '對齊.png')
    writeFileSync(path, Buffer.from(png, 'base64'))
    await open(page, 111)
    await dropFileOnto(page, 'h1', path)
    await expectLoaded(timeline(page).first().getByRole('img', {name: '對齊.png'}))
    await expect(page).toHaveURL(/\/tracker\/111$/)
  })

  test('一次選幾個：好的加上去，太大和類型不收的說原因並留著', async ({page}) => {
    await open(page, 111)
    const chooser = page.waitForEvent('filechooser')
    await page.getByRole('button', {name: '加附件'}).click()
    await (await chooser).setFiles([
      {name: 'big.mp4', mimeType: 'video/mp4', buffer: Buffer.alloc(8 * 1024 * 1024 + 1)},
      {name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('x')},
      {name: 'ok.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64')},
    ])
    const waiting = page.getByRole('list', {name: '上傳中的附件'}).getByRole('listitem')
    await expect(waiting.filter({hasText: 'big.mp4'})).toContainText('檔案太大（上限 8 MiB）')
    await expect(waiting.filter({hasText: 'notes.txt'})).toContainText('只收圖片')
    await expect(page.getByRole('list', {name: '附件清單'})).toContainText('ok.png')
    await expect(waiting).toHaveCount(2)
  })

  test('結案的單：圖片看得到、影片可以播，但不能再加', async ({page}) => {
    await open(page, 114)
    await expectLoaded(timeline(page).getByRole('img', {name: '修好的畫面.png'}))
    await expect(timeline(page).locator('video[controls]')).toHaveCount(1)
    await expect(page.getByRole('button', {name: '加附件'})).toHaveCount(0)
    await pasteImage(page)
    await expect(page.getByRole('status').filter({hasText: '不能再加附件'})).toBeVisible()
  })
})

test.describe('草稿', () => {
  test('重新整理後，回覆與寫到一半的動作都還在；別張單看不到；送出後清掉', async ({page}) => {
    await open(page, 101)
    await reply(page).fill('寫到一半的回覆')
    await turn(page).getByRole('button', {name: '退回'}).click()
    await page.getByRole('form', {name: '退回'}).getByLabel('處理說明').fill('寫到一半的原因')
    await page.reload()
    await expect(reply(page)).toHaveValue('寫到一半的回覆')
    await expect(page.getByRole('form', {name: '退回'}).getByLabel('處理說明')).toHaveValue('寫到一半的原因')
    await open(page, 111)
    await expect(reply(page)).toHaveValue('')

    await open(page, 101)
    await page.getByRole('button', {name: '送出回覆'}).click()
    await expect(timeline(page).first()).toContainText('寫到一半的回覆')
    await expect(reply(page)).toHaveValue('')
    await page.reload()
    await expect(page.getByRole('form', {name: '退回'}).getByLabel('處理說明')).toHaveValue('寫到一半的原因')
    await expect(reply(page)).toHaveValue('')
  })

  test('瀏覽器不給存：照樣能寫能送，離開前會問', async ({page}) => {
    await page.addInitScript(() => {
      Object.defineProperty(window, 'localStorage', {
        get() {
          throw new DOMException('denied', 'SecurityError')
        },
      })
    })
    await open(page, 101)
    await reply(page).fill('存不進去的回覆')
    let asked = ''
    page.once('dialog', (d) => {
      asked = d.message()
      void d.dismiss()
    })
    await page.getByRole('link', {name: '清單'}).click()
    await expect.poll(() => asked).toContain('還有沒送出的內容')
    await expect(reply(page)).toHaveValue('存不進去的回覆')
    await page.getByRole('button', {name: '送出回覆'}).click()
    await expect(timeline(page).first()).toContainText('存不進去的回覆')
    await page.getByRole('link', {name: '清單'}).click()
    await expect(page).toHaveURL(/\/tracker\/list$/)
  })
})

test.describe('中文輸入法', () => {
  test('補欄位時，組字中按 Enter 不送出；選好字再按才送', async ({page}) => {
    await open(page, 111)
    await turn(page).getByRole('button', {name: '送驗', exact: true}).click()
    const form = page.getByRole('form', {name: '送驗'})
    const version = form.getByLabel('修正版本')
    const ime = await Ime.attach(page)
    await version.click()
    await ime.compose('測試版')
    await page.keyboard.press('Enter')
    await expect(form.getByText('請選驗收人')).toHaveCount(0) // 有送出的話會標出缺的欄位
    await ime.commit('測試版')
    await expect(version).toHaveValue('測試版')
    await page.keyboard.press('Enter')
    await expect(form.getByText('請選驗收人')).toBeVisible()
  })

  test('回覆：組字中按 Ctrl+Enter 不送出，選好字再按才送；單按 Enter 是換行', async ({page}) => {
    await open(page, 101)
    const ime = await Ime.attach(page)
    await reply(page).click()
    await ime.compose('收到')
    await page.keyboard.press('Control+Enter')
    await page.waitForTimeout(500)
    await expect(timeline(page)).toHaveCount(2)
    await ime.commit('收到')
    await page.keyboard.press('Enter')
    await page.keyboard.type('ok')
    await expect(reply(page)).toHaveValue(/收到\nok$/)
    await page.keyboard.press('Control+Enter')
    await expect(timeline(page)).toHaveCount(3)
    await expect(timeline(page).first()).toContainText('收到')
  })
})

const shots = join(import.meta.dirname, '../../../.local/screenshots')
for (const [name, viewport] of [
  ['desktop', {width: 1280, height: 900}],
  ['mobile', {width: 380, height: 800}],
] as const) {
  test.describe(`${name} 寬度`, () => {
    test.use({viewport})

    test('看單、補欄位、編輯、衝突都不橫向捲動，按鈕夠大', async ({page}) => {
      mkdirSync(shots, {recursive: true})
      const check = async (shot: string) => {
        expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), shot).toBeLessThanOrEqual(0)
        for (const b of await page.getByRole('main').getByRole('button').all()) expect((await b.boundingBox())!.height, await b.innerText()).toBeGreaterThanOrEqual(40)
        await page.screenshot({path: join(shots, `${name}-ticket-${shot}.png`), fullPage: true})
      }
      await open(page, 114)
      await expectLoaded(timeline(page).getByRole('img', {name: '修好的畫面.png'}))
      await check('closed')
      await open(page, 111)
      await turn(page).getByRole('button', {name: '送驗', exact: true}).click()
      await page.getByRole('button', {name: '送出並通知驗收人'}).click()
      await check('needs')
      await open(page, 112)
      await page.getByRole('button', {name: '編輯'}).click()
      await page.getByLabel('說明').fill('沒有空格的長字串'.repeat(3) + 'x'.repeat(120))
      await page.getByLabel('為什麼改').fill('補清楚')
      await page.getByRole('button', {name: '儲存修改'}).click()
      await expect(page.getByText('剛改過這張單')).toBeVisible()
      await check('conflict')
    })
  })
}
