import {expect, test, type Page} from '@playwright/test'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {seed, upload} from './data.ts'
import {dropFileOnto} from '../support.ts'

async function pick(page: Page, label: string, option: string) {
  await page.getByRole('combobox', {name: label}).click()
  await page.getByRole('option', {name: option}).click()
  await expect(page.getByRole('combobox', {name: label})).toContainText(option)
}

async function dropFile(page: Page, dir: string) {
  const path = join(dir, upload.file.name)
  writeFileSync(path, upload.file.text)
  await dropFileOnto(page, '[data-part="dropzone"]', path)
}

test.describe('收錄頁', () => {
  test('預設分享日期是台北時區的今天，日期欄用 yyyy/mm/dd 顯示', async ({page}) => {
    await page.goto('/capture')
    const today = new Intl.DateTimeFormat('sv-SE', {timeZone: 'Asia/Taipei'}).format(new Date())
    await expect(page.getByLabel('分享日期')).toHaveValue(today)
    expect(await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone)).toBe('Asia/Taipei')
    expect(await page.evaluate(() => navigator.language)).toBe('zh-TW')
  })

  test('拖檔、用 Ark 下拉選群組與來源、送出，成功後連到釘住的版本', async ({page}, testInfo) => {
    mkdirSync(testInfo.outputDir, {recursive: true})
    await page.goto('/capture')
    await dropFile(page, testInfo.outputDir)
    await expect(page.getByText(upload.file.name)).toBeVisible()
    await pick(page, '群組', seed.group)
    await pick(page, '來源', upload.source)
    await page.getByLabel(/頻道或資料夾/).fill(upload.channel)
    await page.getByRole('button', {name: '送出收錄'}).click()
    const done = page.getByRole('status').filter({hasText: /已收錄為第 \d+ 版|沒有新增版本/})
    await expect(done).toBeVisible()
    const href = await done.getByRole('link', {name: '開啟這一版'}).getAttribute('href')
    expect(href).toMatch(/^\/docs\/[^/?]+\?v=\d+$/)
    await done.getByRole('link', {name: '開啟這一版'}).click()
    await expect(page).toHaveURL(new RegExp(href!.replace('?', '\\?') + '$'))
    await expect(page.getByLabel('固定連結')).toHaveValue(new RegExp(href!.replace('?', '\\?') + '$'))
  })

  test('下拉可以用鍵盤操作', async ({page}) => {
    await page.goto('/capture')
    const group = page.getByRole('combobox', {name: '群組'})
    await group.focus()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await expect(group).not.toContainText('請選擇')
  })

  test('也可以點擊檔案區選檔', async ({page}) => {
    await page.goto('/capture')
    const chooser = page.waitForEvent('filechooser')
    await page.locator('[data-part="dropzone"]').click()
    await (await chooser).setFiles({name: upload.file.name, mimeType: upload.file.mimeType, buffer: Buffer.from(upload.file.text)})
    await expect(page.getByText(upload.file.name)).toBeVisible()
  })

  test('沒填完不能送出，並標出缺哪些；填了一半時關閉分頁會被攔', async ({page}) => {
    await page.goto('/capture')
    await page.getByRole('button', {name: '送出收錄'}).click()
    await expect(page.getByText('請選一個檔案')).toBeVisible()
    await expect(page.getByText('請選群組')).toBeVisible()
    await expect(page.getByText('請選來源')).toBeVisible()
    await page.getByLabel(/頻道或資料夾/).fill('還沒送出')
    const dialog = page.waitForEvent('dialog')
    await page.close({runBeforeUnload: true})
    expect((await dialog).type()).toBe('beforeunload')
  })

  test('從文件頁「上傳新版」帶著那份文件進來', async ({page}) => {
    await page.goto(`/docs/${seed.doc.id}`)
    await page.getByRole('link', {name: '上傳新版'}).click()
    await expect(page).toHaveURL(new RegExp(`/capture\\?doc=${seed.doc.id}$`))
    await expect(page.getByText(`替「${seed.doc.title}」上傳新版`)).toBeVisible()
  })
})

test.describe('離開前的提示', () => {
  test('填過東西後按取消：先問；選留下就留在原地，欄位還在；選離開才走', async ({page}) => {
    await page.goto('/capture')
    await page.getByLabel(/頻道或資料夾/).fill('還沒送出')
    const seen: {type: string; message: string}[] = []
    page.once('dialog', (d) => {
      seen.push({type: d.type(), message: d.message()})
      void d.dismiss()
    })
    await page.getByRole('link', {name: '取消'}).click()
    await expect.poll(() => seen.length).toBe(1)
    expect(seen[0]!.type).toBe('confirm')
    expect(seen[0]!.message).toContain('還有沒送出的內容')
    await expect(page).toHaveURL(/\/capture$/)
    await expect(page.getByLabel(/頻道或資料夾/)).toHaveValue('還沒送出')
    page.once('dialog', (d) => void d.accept())
    await page.getByRole('link', {name: '取消'}).click()
    await expect(page).toHaveURL(/\/$/)
  })

  test('什麼都沒填就離開，不會有任何提示', async ({page}) => {
    let asked = false
    page.on('dialog', (d) => {
      asked = true
      void d.dismiss()
    })
    await page.goto('/capture')
    await page.getByRole('link', {name: '取消'}).click()
    await expect(page).toHaveURL(/\/$/)
    expect(asked).toBe(false)
  })
})
