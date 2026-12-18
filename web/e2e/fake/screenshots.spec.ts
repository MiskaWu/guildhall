import {test} from '@playwright/test'
import {mkdirSync} from 'node:fs'
import {join} from 'node:path'
import {seed} from './data.ts'

// 給負責人看的畫面截圖（桌面與手機各一張搜尋頁、一張文件頁），放在 .local/screenshots/，不進版控。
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
  })
}
