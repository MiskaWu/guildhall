import {test as base, expect, type Locator, type Page} from '@playwright/test'
import {Buffer} from 'node:buffer'
import {stateFor, trackerUrl, type TrackerUser} from './data.ts'

// Team Tracker 的真伺服器故事：四個人把一張 Bug 從回報走到結案。資料在 PostgreSQL，一條測試接著一條，順序不能換。
const test = base.extend<{as: (who: TrackerUser) => Promise<Page>}>({
  /** 這個人自己的瀏覽器。同一個人叫兩次就是兩個分頁。結束時檢查沒有程式錯誤，也沒有被網站的 CSP 擋下的東西。 */
  as: async ({browser}, use) => {
    const contexts = new Map<TrackerUser, Awaited<ReturnType<typeof browser.newContext>>>()
    const problems: string[] = []
    await use(async (who) => {
      const context = contexts.get(who) ?? (await browser.newContext({baseURL: trackerUrl, storageState: stateFor(`tracker-${who}`)}))
      contexts.set(who, context)
      const page = await context.newPage()
      page.on('pageerror', (e) => problems.push(`${who}：${e}`))
      page.on('console', (m) => m.text().includes('Content Security Policy') && problems.push(`${who}：${m.text()}`))
      return page
    })
    await Promise.all([...contexts.values()].map((c) => c.close()))
    expect(problems).toEqual([])
  },
})
test.describe.configure({mode: 'serial'})

const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
const bug = '按下返回鍵後畫面全黑'
let id = 0

const turn = (page: Page) => page.getByRole('region', {name: '現在輪到誰'})
const timeline = (page: Page) => page.getByRole('list', {name: '歷程，新的在前'}).locator(':scope > li')
const facts = (page: Page) => page.getByRole('complementary', {name: '欄位'})
const section = (page: Page, name: string) => page.getByRole('region', {name})
/** 「我的工作」的某一個分頁。 */
async function work(page: Page, tab: string) {
  await page.goto('/tracker')
  await page.getByRole('tab', {name: tab}).click()
  return page.getByRole('tabpanel', {name: tab})
}

async function open(page: Page, ticket = id) {
  await page.goto(`/tracker/${ticket}`)
  await expect(turn(page)).toBeVisible()
}
async function choose(page: Page, within: Locator, label: string, option: string) {
  await within.getByRole('combobox', {name: label}).click()
  await page.getByRole('option', {name: option}).click()
}
/** 直接打接口，像是繞過畫面。改狀態的請求要帶本站的 Origin。 */
const post = (page: Page, path: string, data: unknown) => page.request.post(`/api/tracker${path}`, {data, headers: {Origin: trackerUrl}})

/** 一段真的錄出來的短影片。 */
async function recordVideo(page: Page): Promise<Buffer> {
  const data = await page.evaluate(async () => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 64
    const ctx = canvas.getContext('2d')!
    const recorder = new MediaRecorder(canvas.captureStream(25), {mimeType: 'video/webm;codecs=vp8'})
    const parts: Blob[] = []
    recorder.ondataavailable = (e) => parts.push(e.data)
    const stopped = new Promise((done) => (recorder.onstop = done))
    recorder.start()
    for (let i = 0; i < 20; i++) {
      ctx.fillStyle = `hsl(${i * 18} 80% 50%)`
      ctx.fillRect(0, 0, 64, 64)
      await new Promise((next) => setTimeout(next, 40))
    }
    recorder.stop()
    await stopped
    return [...new Uint8Array(await new Blob(parts).arrayBuffer())]
  })
  return Buffer.from(data)
}

test('dave 把 carol 設成 QA；一般成員沒有人員頁', async ({as}) => {
  // 用過工單的人才會出現在人員頁。
  for (const who of ['alice', 'bob', 'carol'] as const) {
    const page = await as(who)
    await page.goto('/')
    await page.getByRole('navigation', {name: '功能'}).getByRole('link', {name: 'Team Tracker'}).click()
    await expect(page.getByRole('heading', {level: 1})).toHaveText('我的工作')
    await expect(page.getByRole('link', {name: '人員'})).toHaveCount(0)
  }
  const [dave, late] = [await as('dave'), await as('dave')]
  await dave.goto('/tracker/people')
  await late.goto('/tracker/people')
  const stale = late.getByRole('listitem', {name: 'carol'})
  await expect(stale).toBeVisible()
  await expect(dave.getByRole('listitem', {name: 'dave'})).toContainText('不能停用自己')
  const carol = dave.getByRole('listitem', {name: 'carol'})
  await choose(dave, carol, '角色', 'QA')
  await carol.getByRole('button', {name: '儲存'}).click()
  await expect(carol.getByRole('status')).toHaveText('已儲存。')
  await dave.reload()
  await expect(carol.getByRole('combobox', {name: '角色'})).toContainText('QA')

  // 早就開著的另一個分頁只改名稱：先說別人改了什麼，再存一次，角色還是 QA。
  await stale.getByLabel('顯示名稱').fill('卡蘿')
  await stale.getByRole('button', {name: '儲存'}).click()
  await expect(stale.getByRole('alert')).toContainText('角色從「成員」改成「QA」')
  await stale.getByRole('button', {name: '儲存'}).click()
  await expect(stale.getByRole('status')).toHaveText('已儲存。')
  await expect(stale.getByRole('combobox', {name: '角色'})).toContainText('QA')
  await stale.getByLabel('顯示名稱').fill('')
  await stale.getByRole('button', {name: '儲存'}).click()
  await expect(stale.getByRole('status')).toHaveText('已儲存。')
  await expect(stale.locator('strong')).toHaveText('carol')
})

test('一般成員打開人員頁的網址：說要找誰', async ({as}) => {
  const bob = await as('bob')
  await bob.goto('/tracker/people')
  await expect(bob.getByText(/只有管理者能設定人員。.*請找：dave。/)).toBeVisible()
})

test('alice 回報 Bug：截圖和影片傳得上去，假冒副檔名的檔案被拒絕', async ({as}) => {
  const alice = await as('alice')
  await alice.goto('/tracker/new')
  await alice.getByRole('button', {name: 'Bug'}).click()
  await expect(alice.getByText('不用填等級、負責人和驗收人')).toBeVisible()
  await alice.getByRole('textbox', {name: '標題（必填）'}).fill(bug)
  await alice.getByRole('textbox', {name: '重現步驟'}).fill('進設定頁\n按返回')
  await alice.locator('input[type=file]').setInputFiles([
    {name: '全黑.png', mimeType: 'image/png', buffer: png},
    {name: '過程.webm', mimeType: 'video/webm', buffer: await recordVideo(alice)},
    {name: '假的.png', mimeType: 'image/png', buffer: Buffer.from('<script>alert(1)</script>')},
  ])
  await alice.getByRole('button', {name: '建立 Bug'}).click()
  // 單已經開好；好的兩個傳上去了，假的那個說明原因，可以拿掉。
  // 送出前的表單上也有狀態提示，所以認內容，不認「唯一的那一個」：回應慢一點就會同時看到兩個。
  await expect(alice.getByRole('status').filter({hasText: '已經開好了'})).toBeVisible()
  const files = alice.getByRole('list', {name: '附件'}).getByRole('listitem')
  await expect(files.filter({hasText: '全黑.png'})).toContainText('已上傳')
  await expect(files.filter({hasText: '過程.webm'})).toContainText('已上傳')
  await expect(files.filter({hasText: '假的.png'})).toContainText('只收圖片')
  alice.once('dialog', (d) => void d.accept()) // 還有一個檔案沒傳上去，離開前會問
  await alice.getByRole('link', {name: /前往工單/}).click()

  await expect(alice.getByRole('heading', {level: 1})).toHaveText(bug)
  id = Number(new URL(alice.url()).pathname.split('/').pop())
  expect(id).toBeGreaterThan(0)
  await expect(turn(alice)).toContainText('現在輪到全體 QA：確認這個問題')
  await expect(turn(alice)).toContainText('這一步要由 QA 處理。QA 不在的話，請找 PM、製作人或管理者。')
  const shot = timeline(alice).getByRole('img', {name: '全黑.png'})
  await shot.scrollIntoViewIfNeeded()
  await expect.poll(() => shot.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(1)
  const video = timeline(alice).getByLabel('過程.webm')
  expect(await video.evaluate(async (el: HTMLVideoElement) => {
    el.muted = true
    await el.play()
    await new Promise((played) => el.addEventListener('timeupdate', () => el.currentTime > 0 && played(null)))
    return el.videoWidth
  })).toBe(64)
  await expect(alice.getByRole('list', {name: '附件清單'}).getByRole('listitem')).toHaveCount(2)
})

test('alice 標註 bob：bob 收到通知，點得進去，也找得到提到他的那一則', async ({as}) => {
  // bob 和這張單還沒有關係，只有被標註才會收到。
  const [alice, bob] = [await as('alice'), await as('bob')]
  await open(alice)
  const reply = alice.getByRole('textbox', {name: '回覆'})
  await reply.fill('**先看這裡**，👍 @carol 只是打字，')
  await reply.press('Control+End')
  await alice.keyboard.type('@bo')
  await expect(alice.getByRole('option')).toHaveText([/bob/])
  await alice.keyboard.press('Enter')
  await alice.keyboard.type('看一下')
  await alice.getByRole('button', {name: '送出回覆'}).click()
  await expect(timeline(alice).first().getByText('@bob', {exact: true})).toBeVisible()
  await expect(timeline(alice).first().locator('strong', {hasText: '先看這裡'})).toBeVisible()

  await bob.goto('/')
  await bob.getByRole('button', {name: '通知，1 則未讀'}).click()
  const notice = bob.getByRole('region', {name: '通知清單'}).getByRole('link').first()
  await expect(notice).toContainText('有人提到你：alice 留言')
  await notice.click()
  await expect(bob).toHaveURL(new RegExp(`/tracker/${id}$`))
  await bob.getByRole('button', {name: '提及我（1）'}).click()
  await expect(timeline(bob)).toHaveCount(1)
  await expect(timeline(bob)).toContainText('@bob 看一下')
  await expect(bob.getByRole('button', {name: '通知，0 則未讀'}).or(bob.getByRole('button', {name: '通知', exact: true}))).toBeVisible()
  // 只是打字的 @carol 不算標註。
  const said = (await (await bob.request.get(`/api/tracker/tickets/${id}`)).json()).events.at(-1)
  expect(said.mentions.map((m: {at: number; length: number; person: {name: string}}) => [[...said.note].slice(m.at, m.at + m.length).join(''), m.person.name])).toEqual([['@bob', 'bob']])
})

test('carol 認證並指派 bob', async ({as}) => {
  const carol = await as('carol')
  await (await work(carol, '輪到我處理')).getByRole('link', {name: new RegExp(bug)}).click()
  await expect(turn(carol)).toContainText('現在輪到你')
  await turn(carol).getByRole('button', {name: '確認有效'}).click()
  const form = carol.getByRole('form', {name: '確認有效'})
  await choose(carol, form, '負責人', 'bob')
  await choose(carol, form, '等級', 'A')
  await form.getByRole('button', {name: '確認有效'}).click()
  await expect(turn(carol)).toContainText('現在輪到bob')
  await expect(facts(carol)).toContainText('bob')
})

test('bob 不能驗收自己的單：不能選自己、看得到原因，直接打接口也被拒絕', async ({as}) => {
  const bob = await as('bob')
  await (await work(bob, '輪到我處理')).getByRole('link', {name: new RegExp(bug)}).click()
  await turn(bob).getByRole('button', {name: '開始修正'}).click()
  await expect(turn(bob)).toContainText('繼續處理')

  // dave 是管理者，可以替 bob 送驗，但誰送驗誰就不能驗收：畫面不給選，接口也拒絕。
  const dave = await as('dave')
  await open(dave)
  await turn(dave).getByRole('button', {name: '送驗'}).click()
  const instead = dave.getByRole('form', {name: '送驗'})
  await expect(instead).toContainText('這次由你送驗，驗收人要選別人。')
  await instead.getByRole('combobox', {name: '驗收人'}).click()
  await expect(dave.getByRole('option', {name: 'dave（這次由你送驗，要由別人驗收）'})).toBeDisabled()
  const {person: other} = await (await dave.request.get('/api/tracker/me')).json()
  const {rev: seen} = await (await dave.request.get(`/api/tracker/tickets/${id}`)).json()
  const byDave = await post(dave, `/tickets/${id}/actions/submit`, {rev: seen, fields: {reviewer: other.subject, fixedVersion: 'v1.2'}, note: '代送'})
  expect([byDave.status(), (await byDave.json()).reason]).toEqual([422, 'self_review'])
  await dave.close()

  await turn(bob).getByRole('button', {name: '送驗'}).click()
  const form = bob.getByRole('form', {name: '送驗'})
  await form.getByRole('combobox', {name: '驗收人'}).click()
  await expect(bob.getByRole('option', {name: 'carol'})).toBeVisible()
  await expect(bob.getByRole('option', {name: 'bob'})).toHaveCount(0) // bob 是成員，本來就不能驗收 Bug
  await expect(form).toContainText('能驗收的角色是')

  const {person} = await (await bob.request.get('/api/tracker/me')).json()
  const {rev} = await (await bob.request.get(`/api/tracker/tickets/${id}`)).json()
  const self = await post(bob, `/tickets/${id}/actions/submit`, {rev, fields: {reviewer: person.subject, fixedVersion: 'v1.2'}, note: '修好了'})
  expect(self.status()).toBe(422)

  await bob.getByRole('option', {name: 'carol'}).click()
  await form.getByLabel('修正版本').fill('v1.2')
  await form.getByLabel('處理說明').fill('返回時重畫底圖。')
  await form.getByRole('button', {name: '送出並通知驗收人'}).click()
  await expect(turn(bob)).toContainText('現在輪到carol：驗收')

  // 送驗之後：沒有「通過」按鈕，直接打接口也不行，單沒有被動到。
  await expect(turn(bob).getByRole('button')).toHaveText(['回覆'])
  await expect(turn(bob)).toContainText('你是負責人，不能驗收自己的單。驗收人不在的話，請找 PM、製作人或管理者換一位。')
  const sent = await (await bob.request.get(`/api/tracker/tickets/${id}`)).json()
  const pass = await post(bob, `/tickets/${id}/actions/pass`, {rev: sent.rev})
  expect(pass.status()).toBe(403)
  expect((await pass.json()).reason).toBe('forbidden')
  expect(await (await bob.request.get(`/api/tracker/tickets/${id}`)).json()).toEqual(sent)
})

test('carol 退回一次，bob 重修，再通過', async ({as}) => {
  const [carol, bob] = [await as('carol'), await as('bob')]
  await (await work(carol, '等我驗收')).getByRole('link', {name: new RegExp(bug)}).click()
  await turn(carol).getByRole('button', {name: '退回'}).click()
  await carol.getByLabel('處理說明').fill('第二關還是會黑。')
  await carol.getByRole('button', {name: '送出並退回負責人'}).click()
  await expect(turn(carol)).toContainText('現在輪到bob')

  // 首頁的列上就看得到退回的原因；還沒打開過，所以是未讀，打開之後就不是了。
  const mine = await work(bob, '輪到我處理')
  await expect(mine.getByRole('listitem')).toContainText(['退回：第二關還是會黑。'])
  await expect(mine.getByRole('listitem')).toContainText(['未讀'])
  await expect(bob.getByRole('tab', {name: '輪到我處理'})).toContainText('未讀 1')
  await mine.getByRole('link', {name: new RegExp(bug)}).click()
  await expect(turn(bob)).toBeVisible()
  await expect(bob.getByRole('button', {name: '通知', exact: true})).toBeVisible()
  await work(bob, '輪到我處理')
  await expect(bob.getByRole('tab', {name: '輪到我處理'})).toContainText('未讀 0')

  await open(bob)
  await expect(timeline(bob).first()).toContainText('第二關還是會黑。')
  await turn(bob).getByRole('button', {name: '送驗'}).click()
  const form = bob.getByRole('form', {name: '送驗'})
  await form.getByLabel('處理說明').fill('第二關也重畫了。')
  await form.getByRole('button', {name: '送出並通知驗收人'}).click()
  await expect(turn(bob)).toContainText('現在輪到carol')

  await open(carol)
  await turn(carol).getByRole('button', {name: '通過'}).click()
  await expect(turn(carol)).toContainText('這張單已經結束')
  await expect(turn(carol)).toContainText('已經結束的單不能再改，只能回覆。')
  await expect(section(carol, '附件')).toContainText('不能再加或移除')
  await carol.goto('/tracker/list')
  await expect(carol.getByText('沒有符合條件的工單。')).toBeVisible() // 清單預設只列還沒結束的
  await carol.goto(`/tracker/list?q=${id}`)
  await expect(carol.getByRole('list', {name: '符合的工單'}).getByRole('link')).toContainText([bug])
})

test('alice 看到通知：同一張單合成一則，點了到那張單，那張單的都變成已讀', async ({as}) => {
  const alice = await as('alice')
  await alice.goto('/')
  const bell = alice.getByRole('button', {name: /^通知/})
  await expect(bell).toHaveAccessibleName(/則未讀/)
  const unread = Number((await bell.getAttribute('aria-label'))!.match(/\d+/)![0])
  expect(unread).toBeGreaterThan(1)
  await bell.click()
  const panel = alice.getByRole('region', {name: '通知清單'})
  await expect(panel.getByRole('link')).toHaveCount(1)
  await expect(panel.getByRole('link').first()).toContainText('通過')
  await expect(panel.getByRole('link').first()).toContainText(/共 \d+ 則/)
  await panel.getByRole('link').first().click()
  await expect(alice).toHaveURL(new RegExp(`/tracker/${id}$`))
  await expect(turn(alice)).toContainText('這張單已經結束')
  await expect(bell).toHaveAccessibleName('通知')
})

test('清單的數字、篩選和排序是伺服器算的', async ({as}) => {
  const alice = await as('alice')
  const made: number[] = []
  for (const fields of [{title: '期限早就過了', due: '2026-01-02'}, {title: '期限還很久', due: '2099-01-02'}, {title: '沒有期限'}]) {
    made.push((await (await post(alice, '/tickets', {kind: 'improvement', fields})).json()).id)
  }
  await alice.goto('/tracker/list')
  const rows = alice.getByRole('list', {name: '符合的工單'}).getByRole('listitem')
  const card = (name: string) => alice.getByRole('region', {name: '全部工單的數字'}).getByRole('button', {name: new RegExp(`^${name}`)})
  await expect(card('未完成')).toHaveAccessibleName('未完成 3')
  await expect(card('逾期')).toHaveAccessibleName('逾期 1')
  const numbers = made.map((n) => new RegExp(`#${n} `))
  await alice.getByRole('button', {name: /^期限/}).click()
  await expect(rows).toHaveText([numbers[0]!, numbers[1]!, numbers[2]!])
  await alice.getByRole('button', {name: /^期限/}).click()
  await expect(rows).toHaveText([numbers[1]!, numbers[0]!, numbers[2]!]) // 沒有期限的還是最後
  await card('逾期').click()
  await expect(rows).toHaveText([numbers[0]!])
})

test('兩個分頁同時改同一張單：後送的看到別人改了什麼，打的字還在', async ({as}) => {
  const [first, second] = [await as('alice'), await as('alice')]
  await first.goto('/tracker/new?kind=task')
  await first.getByRole('textbox', {name: '標題（必填）'}).fill('整理關卡表')
  // 伺服器開好了，回應在路上斷掉：畫面說不確定，再按一次到同一張，不會多一張。
  let opened = 0
  await first.route('**/api/tracker/tickets', async (route) => {
    if (route.request().method() !== 'POST' || opened) return route.fallback()
    opened = (await (await route.fetch()).json()).id
    await route.abort()
  })
  await first.getByRole('button', {name: '建立工作任務'}).click()
  await expect(first.getByRole('alert')).toContainText('再按一次剛才的按鈕就好')
  await first.getByRole('button', {name: '建立工作任務'}).click()
  await expect(first).toHaveURL(new RegExp(`/tracker/${opened}$`))
  await expect(turn(first)).toBeVisible()
  const task = Number(new URL(first.url()).pathname.split('/').pop())
  await open(second, task)

  const edit = async (page: Page, fields: Record<string, string>) => {
    await page.getByRole('button', {name: '編輯'}).click()
    const form = page.getByRole('form', {name: '編輯工單'})
    for (const [label, text] of Object.entries(fields)) await form.getByLabel(label, {exact: true}).fill(text)
    return form
  }
  const late = await edit(second, {說明: '第二個分頁寫的說明', 為什麼改: '補說明'})
  const early = await edit(first, {標題: '整理前三關的關卡表', 為什麼改: '縮小範圍'})
  await early.getByRole('button', {name: '儲存修改'}).click()
  await expect(first.getByRole('heading', {level: 1})).toHaveText('整理前三關的關卡表')

  await late.getByRole('button', {name: '儲存修改'}).click()
  await expect(late.getByRole('alert').first()).toContainText('整理前三關的關卡表')
  await expect(late.getByLabel('說明', {exact: true})).toHaveValue('第二個分頁寫的說明')
  await expect(late.getByLabel('為什麼改')).toHaveValue('補說明')
  await late.getByRole('button', {name: '儲存修改'}).click()
  await expect(late).toHaveCount(0)
  // 兩邊改的都在。
  await first.reload()
  await expect(first.getByRole('heading', {level: 1})).toHaveText('整理前三關的關卡表')
  await expect(section(first, '內容')).toContainText('第二個分頁寫的說明')
})

test('關聯工單：已經結束的單用編號找得到；兩邊都看得到，移除後兩邊都沒有', async ({as}) => {
  const alice = await as('alice')
  await alice.goto('/tracker/list?q=關卡表')
  await alice.getByRole('list', {name: '符合的工單'}).getByRole('link').first().click()
  await expect(turn(alice)).toBeVisible()
  const task = Number(new URL(alice.url()).pathname.split('/').pop())
  await section(alice, '關聯工單').getByRole('button', {name: '加關聯'}).click()
  await alice.getByLabel('用編號或標題找').fill(`#${id}`)
  await section(alice, '關聯工單').getByRole('button', {name: `關聯工單 #${id}`, exact: true}).click()
  const linked = alice.getByRole('list', {name: '關聯工單清單'}).getByRole('listitem')
  await expect(linked).toHaveText([new RegExp(`#${id}.*${bug}`)])
  await linked.getByRole('link').click()
  // 對面是已經結束的單：看得到關聯與紀錄，但不能從這邊改。
  await expect(alice).toHaveURL(new RegExp(`/tracker/${id}$`))
  await expect(linked).toHaveText([new RegExp(`#${task}.*關卡表`)])
  await expect(section(alice, '關聯工單')).toContainText('不能再加或移除')
  await expect(timeline(alice).first()).toContainText(`關聯了工單 #${task}`)
  expect((await alice.request.put(`/api/tracker/tickets/${id}/links/${task}`, {headers: {Origin: trackerUrl}})).status()).toBe(403)
  await linked.getByRole('link').click()
  await alice.getByRole('button', {name: `移除關聯工單 #${id}`}).click()
  await expect(section(alice, '關聯工單')).toContainText('關聯工單 0')
  await open(alice)
  await expect(section(alice, '關聯工單')).toHaveCount(0)
})
