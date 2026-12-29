import {expect, test, type Page} from '@playwright/test'
import {seed} from './data.ts'

// 管理者在文件頁上撤下與恢復。真的權限在 ../real/95-withdraw.spec.ts 驗；這裡驗版面、焦點、上一頁與快取。
const ask = (page: Page) => page.getByRole('group', {name: /^要撤下/})
const main = (page: Page) => page.locator('main')
const noSideScroll = (page: Page) => expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)

async function tappable(page: Page, name: string) {
  const box = (await page.getByRole('button', {name, exact: true}).boundingBox())!
  expect(box.height).toBeGreaterThanOrEqual(40)
  expect(box.x).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width)
}

for (const [name, viewport] of [['桌面', {width: 1280, height: 800}], ['手機', {width: 380, height: 800}]] as const) {
  test.describe(name, () => {
    test.use({viewport})

    test('撤下、這個分頁再也看不到、從收錄頁恢復', async ({page}) => {
      await page.goto(`/search?q=${encodeURIComponent(seed.keyword)}`)
      await page.getByRole('link', {name: seed.doc.title}).first().click()
      await page.getByRole('button', {name: '撤下'}).click()
      await expect(ask(page).getByRole('heading')).toHaveText(`要撤下「${seed.doc.title}」嗎？`)
      await expect(ask(page)).toBeInViewport({ratio: 1})
      await expect(page.getByRole('button', {name: '取消'})).toBeFocused()
      for (const b of ['撤下', '確定撤下', '取消']) await tappable(page, b)
      await noSideScroll(page)
      await page.keyboard.press('Escape')
      await expect(ask(page)).toHaveCount(0)
      await expect(page.getByRole('button', {name: '撤下'})).toBeFocused()

      await page.getByRole('button', {name: '撤下'}).click()
      await page.getByRole('button', {name: '確定撤下'}).click()
      await expect(page.getByRole('heading', {name: `「${seed.doc.title}」已經撤下`})).toBeFocused()
      await expect(page.getByLabel('文件編號')).toHaveValue(seed.doc.id)
      for (const b of ['複製編號', '恢復']) await tappable(page, b)
      await noSideScroll(page)

      await page.getByRole('link', {name: '← 回搜尋'}).click()
      await expect(page).toHaveURL(/\/search\?q=/)
      await expect(page.getByText('沒有符合的分享紀錄。')).toBeVisible()
      await expect(main(page)).not.toContainText(seed.doc.title)
      await page.goForward()
      await expect(page.getByRole('alert')).toHaveText('找不到，或你沒有權限查看')
      await expect(main(page)).not.toContainText(/撤下|恢復|升星/)

      await page.getByRole('link', {name: '收錄', exact: true}).click()
      const panel = page.getByRole('region', {name: '授權管理'})
      await panel.getByLabel('文件編號').fill(seed.doc.id)
      await panel.getByRole('button', {name: '恢復授權'}).click()
      await expect(panel.getByRole('status')).toContainText('已恢復授權')
      await page.goBack()
      await expect(page.getByLabel('文件內容')).toContainText('枚碎片')
      await expect(page.getByText('已恢復待確認')).toBeVisible()
    })

    test('試算表：頁首還是一行，問的時候表格露得出來；撤下後直接恢復，回到表格', async ({page}) => {
      await page.goto('/docs/schedule')
      await expect(page.getByRole('grid')).toBeVisible()
      const records = page.getByRole('button', {name: /^分享紀錄/})
      const row = (await records.boundingBox())!.y
      const withdraw = page.getByRole('button', {name: '撤下', exact: true})
      if (name === '手機') {
        await expect(withdraw).toHaveCount(0) // 手機的頁首放不下，收在分享紀錄裡
        await records.click()
        await withdraw.scrollIntoViewIfNeeded()
      }
      await expect(withdraw).toHaveCount(1)
      if (name === '桌面') expect((await withdraw.boundingBox())!.y).toBe(row)
      expect((await records.boundingBox())!.y).toBe(row)
      await tappable(page, '撤下')

      await withdraw.click()
      await expect(ask(page)).toBeInViewport({ratio: 1})
      for (const b of ['確定撤下', '取消']) await tappable(page, b)
      expect((await page.getByRole('grid').boundingBox())!.height).toBeGreaterThan(60)
      expect(await page.evaluate(() => [document.documentElement.scrollHeight - innerHeight, document.documentElement.scrollWidth - innerWidth])).toEqual([0, 0])
      await page.getByRole('button', {name: '取消'}).click()
      await expect(withdraw).toBeFocused()

      await withdraw.click()
      await page.getByRole('button', {name: '確定撤下'}).click()
      await expect(page.getByRole('heading', {name: '「春季改版排程」已經撤下'})).toBeVisible()
      await expect(page.getByRole('grid')).toHaveCount(0)
      await noSideScroll(page)
      await page.getByRole('button', {name: '恢復', exact: true}).click()
      await expect(page.getByRole('grid')).toBeVisible()
      await expect(page.getByText('已恢復待確認')).toBeVisible()
    })
  })
}
