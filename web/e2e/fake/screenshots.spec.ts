import {test} from '@playwright/test'
import {mkdirSync} from 'node:fs'
import {join} from 'node:path'
import {openCompare} from '../support.ts'
import {seed} from './data.ts'

// 給負責人看的畫面截圖（桌面與手機各一張搜尋頁、文件頁與連結 Discord 的頁面），放在 .local/screenshots/，不進版控。
const dir = join(import.meta.dirname, '../../../.local/screenshots')

for (const [name, viewport] of [
  ['desktop', {width: 1280, height: 900}],
  ['mobile', {width: 380, height: 800}],
] as const) {
  test.describe(name, () => {
    test.use({viewport})
    test.beforeAll(() => mkdirSync(dir, {recursive: true}))

    test(`${name} 搜尋頁`, async ({page}) => {
      await page.goto(`/search?q=${encodeURIComponent(seed.keyword)}`)
      await page.getByRole('link', {name: seed.doc.title}).first().waitFor()
      await page.screenshot({path: join(dir, `${name}-search.png`), fullPage: true})
    })

    test(`${name} 文件頁`, async ({page}) => {
      await page.goto(`/docs/${seed.doc.id}?v=1`)
      await page.getByLabel('文件內容').waitFor()
      await page.screenshot({path: join(dir, `${name}-doc.png`), fullPage: true})
    })

    test(`${name} 試算表`, async ({page}) => {
      await page.goto('/docs/schedule?v=2&sheet=甘特圖&cell=B12')
      await page.getByRole('complementary').waitFor()
      await page.screenshot({path: join(dir, `${name}-sheet.png`)})
    })

    test(`${name} 試算表的圖表`, async ({page}) => {
      await page.goto('/docs/schedule?v=2&sheet=圖表&cell=F22')
      await page.getByRole('complementary').waitFor()
      await page.screenshot({path: join(dir, `${name}-sheet-charts.png`)})
    })

    test(`${name} 試算表的兩版並排`, async ({page}) => {
      await openCompare(page)
      for (let i = 0; i < 3; i++) await page.getByRole('button', {name: '下一個'}).click()
      await page.screenshot({path: join(dir, `${name}-sheet-compare.png`)})
    })

    test(`${name} 貼連結收錄`, async ({page}) => {
      await page.goto('/capture')
      await page.getByLabel('連結', {exact: true}).fill('https://docs.google.com/document/d/1AbCdEfGhIjKlMnOpQrStUvWxYz/edit\nhttps://docs.google.com/document/d/1private-private-private/edit')
      await page.getByRole('combobox', {name: '群組'}).click()
      await page.getByRole('option', {name: seed.group}).click()
      await page.getByRole('button', {name: '收錄這些連結'}).click()
      await page.getByText('收好 1 個').waitFor()
      await page.screenshot({path: join(dir, `${name}-capture.png`), fullPage: true})
    })

    test(`${name} 連結 Discord`, async ({page}) => {
      await page.goto('/connect/discord?ticket=demo-ticket')
      await page.getByRole('button', {name: '是我的帳號，連結'}).waitFor()
      await page.getByRole('heading', {name: '已連結的 Discord 帳號'}).waitFor()
      await page.screenshot({path: join(dir, `${name}-connect.png`), fullPage: true})
    })
  })
}
