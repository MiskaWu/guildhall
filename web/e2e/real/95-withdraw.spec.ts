import {expect, test, type Page} from '@playwright/test'
import {seed, stateFor} from './data.ts'

// 真伺服器模式：管理者 dave 在文件頁上撤下與恢復。每一條結束時文件都恢復了，不影響別的測試。
test.use({storageState: stateFor('dave')})

const url = `/docs/${seed.rules.id}?v=1`
const gone = `「${seed.rules.title}」已經撤下`
const find = `/search?q=${encodeURIComponent(seed.rules.v1.query)}`

/** 打開一份看不到的文件時，頁首以下的整個畫面。 */
async function refusal(page: Page, path: string): Promise<string> {
  await page.goto(path)
  await expect(page.getByRole('alert')).toHaveText('找不到，或你沒有權限查看')
  return page.locator('main').innerHTML()
}

test('撤下、別人看不到、恢復：每一步都是伺服器說了算', async ({page, browser}) => {
  const other = await browser.newContext({storageState: stateFor('alice')})
  const alice = await other.newPage()
  await alice.goto(url)
  await expect(alice.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await expect(alice.getByRole('button', {name: '撤下'})).toHaveCount(0) // alice 不是管理者

  // dave 不在企劃組，但管理者看得到每一份沒撤下的文件。
  await page.goto(find)
  await page.getByRole('link', {name: seed.rules.title}).first().click()
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await page.getByRole('button', {name: '撤下'}).click()
  await expect(page.getByRole('group', {name: `要撤下「${seed.rules.title}」嗎？`})).toContainText('所有人（包含管理者）都看不到')
  await page.getByRole('button', {name: '確定撤下'}).click()
  await expect(page.getByRole('heading', {name: gone})).toBeVisible()
  await expect(page.getByLabel('文件編號')).toHaveValue(seed.rules.id)

  // 別人搜不到；打開的畫面與回應，和不存在的文件一模一樣。
  await alice.goto(find)
  await expect(alice.getByText('沒有符合的分享紀錄。')).toBeVisible()
  const missing = await refusal(alice, '/docs/no-such-document?v=1')
  expect(await refusal(alice, url)).toBe(missing)
  for (const path of ['', '/versions/1', '/versions/1/raw']) {
    const [hidden, none] = [await alice.request.get(`/api/docs/${seed.rules.id}${path}`), await alice.request.get(`/api/docs/no-such-document${path}`)]
    expect([hidden.status(), await hidden.text()]).toEqual([404, await none.text()])
  }

  // 恢復：dave 回到文件頁，alice 又看得到，標著待確認。
  await page.getByRole('button', {name: '恢復', exact: true}).click()
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await expect(page.getByText('已恢復待確認')).toBeVisible()
  await alice.goto(url)
  await expect(alice.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await expect(alice.getByText('已恢復待確認')).toBeVisible()
  await other.close()
})

test('撤下後重新整理：管理者看到的也和不存在一樣；到收錄頁照編號恢復', async ({page}) => {
  const missing = await refusal(page, '/docs/no-such-document?v=1')
  await page.goto(url)
  await page.getByRole('button', {name: '撤下'}).click()
  await page.getByRole('button', {name: '確定撤下'}).click()
  await expect(page.getByRole('heading', {name: gone})).toBeVisible()
  await page.reload()
  await expect(page.getByRole('alert')).toBeVisible()
  expect(await page.locator('main').innerHTML()).toBe(missing)

  await page.goto('/capture')
  await page.getByLabel('文件編號').fill(seed.rules.id)
  await page.getByRole('button', {name: '恢復授權'}).click()
  await expect(page.getByRole('status').filter({hasText: '已恢復授權'})).toBeVisible()
  await page.goto(url)
  await expect(page.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
})

test('斷線時按下去：馬上說不確定，文件還在；連上了再按一次才撤下', async ({page, context}) => {
  await page.goto(url)
  await page.getByRole('button', {name: '撤下'}).click()
  await context.setOffline(true)
  await page.getByRole('button', {name: '確定撤下'}).click()
  await expect(page.getByRole('alert')).toContainText('不確定有沒有撤下：連不上伺服器')
  await context.setOffline(false)
  await page.waitForTimeout(500) // 給「連上了自己送出去」一點時間：不該發生
  expect((await page.request.get(`/api/docs/${seed.rules.id}`)).status()).toBe(200)
  await page.getByRole('button', {name: '確定撤下'}).click()
  await expect(page.getByRole('heading', {name: gone})).toBeVisible()
  await page.getByRole('button', {name: '恢復', exact: true}).click()
  await expect(page.getByLabel('文件內容')).toBeVisible()
})

test('不是管理者直接打接口：撤下與恢復都被拒絕，什麼都沒改', async ({browser}) => {
  const other = await browser.newContext({storageState: stateFor('alice')})
  const alice = await other.newPage()
  await alice.goto(url)
  for (const allowed of [false, true]) {
    const status = await alice.evaluate(
      ([id, body]) => fetch(`/api/docs/${id}/access`, {method: 'PUT', headers: {'Content-Type': 'application/json'}, body}).then((r) => r.status),
      [seed.rules.id, JSON.stringify({allowed})] as const,
    )
    expect(status).toBe(403)
  }
  await alice.reload()
  await expect(alice.getByLabel('文件內容')).toContainText(seed.rules.v1.text)
  await other.close()
})
