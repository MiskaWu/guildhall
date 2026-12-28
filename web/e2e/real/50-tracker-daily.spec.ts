import {expect, test as base, type Page} from '@playwright/test'
import {stateFor, trackerUrl, type TrackerUser} from './data.ts'

// 日報的真伺服器故事：alice 寫草稿，bob 看不到；alice 提交並請 bob 幫忙，bob 收到通知，朝會看得到。
// 和 40-tracker 同一台伺服器。日期是跑測試當天，所以不寫死。
const test = base.extend<{as: (who: TrackerUser) => Promise<Page>}>({
  as: async ({browser}, use) => {
    const contexts: Awaited<ReturnType<typeof browser.newContext>>[] = []
    const problems: string[] = []
    await use(async (who) => {
      const context = await browser.newContext({baseURL: trackerUrl, storageState: stateFor(`tracker-${who}`)})
      contexts.push(context)
      const page = await context.newPage()
      page.on('pageerror', (e) => problems.push(`${who}：${e}`))
      page.on('console', (m) => m.text().includes('Content Security Policy') && problems.push(`${who}：${m.text()}`))
      return page
    })
    await Promise.all(contexts.map((c) => c.close()))
    expect(problems).toEqual([])
  },
})
test.describe.configure({mode: 'serial'})

const box = (page: Page, name: string) => page.getByRole('textbox', {name})
const people = (page: Page) => page.getByRole('navigation', {name: '這一天的人'})
const unread = async (page: Page) => Number((await page.getByRole('button', {name: /^通知/}).getAttribute('aria-label'))!.match(/\d+/)?.[0] ?? 0)

test('alice 存草稿：重新整理還在；bob 只看得到還沒交', async ({as}) => {
  const [alice, bob] = [await as('alice'), await as('bob')]
  await bob.goto('/tracker') // 用過工單的人才選得到
  await expect(bob.getByText('今天的日報還沒寫。')).toBeVisible()
  await alice.goto('/tracker/daily')
  await box(alice, '今日計畫（必填）').fill('草稿裡的計畫')
  await alice.getByRole('button', {name: '儲存草稿'}).click()
  await expect(alice.getByText('草稿存好了，只有你看得到。')).toBeVisible()
  await alice.reload()
  await expect(box(alice, '今日計畫（必填）')).toHaveValue('草稿裡的計畫')

  await bob.goto('/tracker/daily/standup')
  await people(bob).getByRole('button', {name: /alice/}).click()
  await expect(people(bob).getByRole('button', {name: /alice/})).toContainText('還沒交')
  await expect(bob.getByRole('region').getByText('還沒有交今天的日報')).toBeVisible()
  const raw = await (await bob.request.get('/api/tracker/daily/team')).text()
  expect(raw).toContain('alice')
  expect(raw).not.toContain('草稿裡的計畫')
})

test('alice 提交並請 bob 幫忙：bob 收到通知，點了就到朝會裡 alice 的那一份', async ({as}) => {
  const [alice, bob] = [await as('alice'), await as('bob')]
  await bob.goto('/tracker')
  await expect(bob.getByRole('tab').first()).toBeVisible()
  const before = await unread(bob)

  await alice.goto('/tracker/daily')
  await box(alice, '昨日成果（必填）').fill('整理關卡表')
  await alice.getByRole('radio', {name: '卡住'}).check()
  await box(alice, '阻礙（必填）').fill('第二關重現不出來')
  await alice.getByRole('combobox', {name: /請誰幫忙/}).click()
  await expect(alice.getByRole('option', {name: 'alice'})).toHaveCount(0)
  await alice.getByRole('option', {name: 'bob'}).click()
  await alice.getByRole('button', {name: '正式提交'}).click()
  await expect(alice.getByText('提交好了，大家看得到了。')).toBeVisible()
  // 改了再送，不會多一則通知。
  await box(alice, '今日計畫（必填）').fill('找出原因')
  await alice.getByRole('button', {name: '更新日報'}).click()
  await expect(alice.getByText('更新好了。')).toBeVisible()

  await bob.reload()
  await expect(bob.getByRole('button', {name: `通知，${before + 1} 則未讀`})).toBeVisible()
  await bob.getByRole('button', {name: /^通知/}).click()
  const notice = bob.getByRole('region', {name: '通知清單'}).getByRole('link', {name: /alice的日報/})
  await expect(notice).toHaveCount(1)
  await expect(notice).toContainText('請你幫忙')
  await notice.click()
  await expect(bob).toHaveURL(/\/tracker\/daily\/standup\?/)
  await expect(bob.getByRole('heading', {level: 2, name: 'alice'})).toBeVisible()
  for (const text of ['第二關重現不出來', '想請bob幫忙', '整理關卡表', '找出原因']) await expect(bob.getByRole('region').getByText(text)).toBeVisible()
  await expect(people(bob).getByRole('button').first()).toContainText('alice') // 卡住的排最前面
  await expect.poll(() => unread(bob)).toBe(before)
})

test('兩個分頁同時改：後送的被擋下，字還在；過去的日期伺服器不收', async ({as}) => {
  const [first, second] = [await as('alice'), await as('alice')]
  for (const page of [first, second]) {
    await page.goto('/tracker/daily')
    await expect(box(page, '今日計畫（必填）')).toHaveValue('找出原因')
  }
  // 不讓第二個分頁自己先跟上，才造得出真的衝突。
  await box(second, '今日計畫（必填）').fill('第二個分頁的計畫')
  await box(first, '今日計畫（必填）').fill('第一個分頁的計畫')
  await first.getByRole('button', {name: '更新日報'}).click()
  await expect(first.getByText('更新好了。')).toBeVisible()
  await second.getByRole('button', {name: '更新日報'}).click()
  await expect(second.getByRole('alert')).toContainText('第一個分頁的計畫')
  await expect(box(second, '今日計畫（必填）')).toHaveValue('第二個分頁的計畫')
  await second.getByRole('button', {name: '更新日報'}).click()
  await expect(second.getByText('更新好了。')).toBeVisible()

  const {mine} = await (await first.request.get('/api/tracker/daily')).json()
  expect(mine.plan).toBe('第二個分頁的計畫')
  const put = (day: string) =>
    first.request.put('/api/tracker/daily', {headers: {Origin: trackerUrl}, data: {day, rev: 0, submit: true, attendance: 'present', health: 'normal', yesterday: '補寫', plan: '補寫', blockers: '', helper: '', tickets: []}})
  const late = await put('2020-01-02')
  expect([late.status(), (await late.json()).reason]).toEqual([409, 'not_today'])
})
