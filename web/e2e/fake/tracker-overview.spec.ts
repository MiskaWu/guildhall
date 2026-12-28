// Team Tracker 的團隊總覽（假資料）。
import {expect, test, type Page} from '@playwright/test'

const rows = (page: Page) => page.getByRole('table', {name: '人員進度'}).locator('tbody tr')
const row = (page: Page, name: string) => rows(page).filter({has: page.getByRole('rowheader', {name: new RegExp(name)})})
/** 整頁不能橫向捲動。 */
const noSideScroll = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

test('人員進度：每人一列，數字開對應的清單，沒有負責人的那一列不能點', async ({page}) => {
  await page.goto('/tracker')
  await page.getByRole('navigation', {name: 'Team Tracker'}).getByRole('link', {name: '團隊總覽'}).click()
  await expect(page).toHaveURL(/\/tracker\/overview$/)
  await expect(page.getByRole('link', {name: '人員進度'})).toHaveAttribute('aria-current', 'page')
  await expect(rows(page)).toHaveCount(4)
  await expect(row(page, '示範離職者')).toContainText('已停用')
  await expect(row(page, '示範離職者')).toContainText('61 天')
  await expect(rows(page).last()).toContainText('未指定')
  await expect(rows(page).last().getByRole('link')).toHaveCount(1) // 只有停最久的那張單
  await expect(page.getByText('手上沒有工單：示範工程師')).toBeVisible()
  await page.getByText('每個數字怎麼算').click()
  await expect(page.getByText(/留言和改欄位不重新計算/)).toBeVisible()
  await page.getByRole('link', {name: '示範使用者，被退回 1 張'}).click()
  await expect(page).toHaveURL(/\/tracker\/list\?category=returned&assignee=demo$|\/tracker\/list\?assignee=demo&category=returned$/)
  await page.goBack()
  // 清單不能照驗收人篩選：開到他負責的單，不帶分類。
  await page.getByRole('link', {name: '示範QA，等他驗收 1 張'}).click()
  await expect(page).toHaveURL(/\/tracker\/list\?assignee=amy$/)
  await page.goBack()
  await row(page, '示範使用者').getByRole('link', {name: /#99 /}).click()
  await expect(page).toHaveURL(/\/tracker\/99$/)
})

test('品質分析：分頁寫在網址，每一條都有名稱與數字', async ({page}) => {
  await page.goto('/tracker/overview?tab=quality')
  await expect(page.getByText('V／S 級還有 3 張 Bug 沒結案（V 1、S 2）。')).toBeVisible()
  const section = (name: string) => page.getByRole('region', {name})
  await expect(section('未結案的等級分布').getByRole('listitem')).toHaveCount(6)
  await expect(section('停在各分類多久')).toContainText('中間值 8 天・最久 11 天・2 張')
  await expect(section('近四週新開與結案')).toContainText('12/21 起')
  await expect(section('近四週新開與結案')).toContainText('新開 5')
  await expect(section('退回次數多的 Bug')).toContainText('退回 3 次')
  await section('未結案的等級分布').getByRole('link', {name: 'S 級 2 張'}).click()
  await expect(page).toHaveURL(/\/tracker\/list\?kind=bug&rank=S$/)
  await page.goBack()
  await page.getByRole('link', {name: '人員進度'}).click()
  await expect(page).toHaveURL(/\/tracker\/overview\?tab=people$/)
  await page.goto('/tracker/overview?tab=nonsense')
  await expect(page.getByRole('table', {name: '人員進度'})).toBeVisible()
})

test('手機寬度：不橫向捲動，按得到的東西至少 44px 高', async ({page}) => {
  await page.setViewportSize({width: 390, height: 844})
  for (const url of ['/tracker/overview', '/tracker/overview?tab=quality']) {
    await page.goto(url)
    await expect(page.getByRole('heading', {name: '團隊總覽'})).toBeVisible()
    await expect(page.locator('main a[href*="/tracker/"]').last()).toBeVisible()
    await noSideScroll(page)
    for (const target of await page.locator('main a, main summary').all()) {
      const box = await target.boundingBox()
      if (box) expect(box.height, `${url} ${await target.innerText()}`).toBeGreaterThanOrEqual(44)
    }
  }
})
