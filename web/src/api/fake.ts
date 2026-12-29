import {searchToParams, withDefaults, type SearchQuery} from '../core/search.ts'
import {problemError} from './client.ts'
import {scheduleBook, scheduleV1Book, textOf} from './fakeSheets.ts'
import {colorPdf, deckText, plannedDeck, plannedV1Deck} from './fakeSlides.ts'
import {createFakeTracker} from './tracker/fake.ts'
import type {Api, CaptureInput, Deck, DiscordLink, Group, LinkInput, Page, RefetchInput, Result, SearchResult, Sharing, Version, Workbook} from './types.ts'
import {wait} from './wait.ts'

// 假資料只放「固定的回應」：給什麼請求，就回事先寫好的那一份，沒有任何搜尋、過濾、去重或權限規則。
// 規則由後端負責，會在整合時用 Playwright 對真後端驗；這裡只讓畫面有東西可看、可測。
// 情境取自 testdata/：小明 2026-11-18 在 Discord #玩法設計分享第 1 版（8 枚），小芳 2026-12-02 在 NAS 放第 2 版（12 枚）。

const V1 = '# 升星規格 v1\n\nHERO_07 從二星升到三星需要 8 枚碎片。\n'
const V2 = '# 升星規格 v2\n\nHERO_07 從二星升到三星需要 12 枚碎片，改為在營地確認。\n'
const digest = (c: string) => c.repeat(64)
const sid = (c: string) => c.repeat(32)

const planning: Group = {id: 'planning', name: '企劃組'}
const art: Group = {id: 'art', name: '美術組'}

const xiaoming: Sharing = {id: sid('1'), group: planning, source: 'discord', channel: '玩法設計', sharedBy: '小明', sharedOn: '2026-11-18', url: 'https://example.invalid/discord/messages/1', version: 1, recordedBy: {subject: 'u-小明', name: '小明'}, recorded: '2026-11-19T02:10:00Z'}
const xiaofang: Sharing = {id: sid('2'), group: planning, source: 'nas', channel: '企劃目錄', sharedBy: '小芳', sharedOn: '2026-12-02', url: 'https://example.invalid/nas/planning/hero.md', version: 2, recordedBy: {subject: 'u-bob', name: '上傳者乙'}, recorded: '2026-12-03T01:20:00Z'}
const balanceSharing: Sharing = {id: sid('3'), group: planning, source: 'nas', channel: '企劃目錄', sharedBy: '小芳', sharedOn: '2026-12-05', url: '', version: 1, recordedBy: {subject: 'u-小芳', name: '小芳'}, recorded: '2026-12-06T03:00:00Z'}
const legacySharing: Sharing = {id: sid('4'), group: planning, source: 'discord', channel: '玩法設計', sharedBy: '小芳', sharedOn: '2026-11-25', url: '', version: 1, recordedBy: {subject: 'u-小芳', name: '小芳'}, recorded: '2026-11-26T05:00:00Z'}

const heroV1: Version = {n: 1, digest: digest('a'), title: '角色升星設計', author: '企劃甲', name: 'hero.md', text: V1, captured: '2026-11-19T02:10:00Z'}
const heroV2: Version = {n: 2, digest: digest('b'), title: '角色升星設計', author: '企劃甲', name: 'hero.md', text: V2, captured: '2026-12-03T01:20:00Z'}
const balanceV1: Version = {n: 1, digest: digest('c'), title: '平衡數值表', author: '企劃乙', name: 'balance.xlsx', text: '等級 碎片 1 12', captured: '2026-12-06T03:00:00Z'}
const legacyV1: Version = {n: 1, digest: digest('d'), title: '舊任務表', author: '企劃丙', name: 'quests.md', text: '# 舊任務表\n\n已停用的任務清單。\n', captured: '2026-11-26T05:00:00Z'}
// 中間版本（第 2 版）分享給了別的群組：這位觀看者能開的版本是 [1, 3]，版本號有空號。
const gapSharing1: Sharing = {id: sid('5'), group: planning, source: 'nas', channel: '企劃目錄', sharedBy: '小芳', sharedOn: '2026-12-08', url: '', version: 1, recordedBy: {subject: 'u-小芳', name: '小芳'}, recorded: '2026-12-09T03:00:00Z'}
const gapSharing3: Sharing = {id: sid('6'), group: planning, source: 'discord', channel: '玩法設計', sharedBy: '小明', sharedOn: '2026-12-12', url: '', version: 3, recordedBy: {subject: 'u-小明', name: '小明'}, recorded: '2026-12-13T03:00:00Z'}
const gapV1: Version = {n: 1, digest: digest('f'), title: '缺號示範', author: '企劃丁', name: 'gap.md', text: '# 缺號 v1\n\n缺號示範的第一版。\n', captured: '2026-12-09T03:00:00Z'}
const gapV3: Version = {n: 3, digest: digest('g'), title: '缺號示範', author: '企劃丁', name: 'gap.md', text: '# 缺號 v3\n\n缺號示範的第三版。\n', captured: '2026-12-13T03:00:00Z'}

// 試算表：第 1 版只有一張工作表，第 2 版加了甘特圖等三張。平衡數值表（balance）則是讀不出表格的例子。
const scheduleSharing1: Sharing = {id: sid('7'), group: planning, source: 'drive', channel: '排程', sharedBy: '米娜', sharedOn: '2026-12-10', url: 'https://example.invalid/sheets/schedule', version: 1, recordedBy: {subject: 'u-米娜', name: '米娜'}, recorded: '2026-12-10T03:00:00Z'}
const scheduleSharing2: Sharing = {id: sid('8'), group: planning, source: 'discord', channel: '排程', sharedBy: '小安', sharedOn: '2026-12-18', url: 'https://example.invalid/sheets/schedule', version: 2, recordedBy: {subject: 'demo', name: '示範使用者'}, recorded: '2026-12-18T03:00:00Z'}
const scheduleV1: Version = {n: 1, digest: digest('8'), title: '春季改版排程', author: '', name: 'schedule.xlsx', text: textOf(scheduleV1Book), captured: '2026-12-10T03:00:00Z'}
const scheduleV2: Version = {n: 2, digest: digest('9'), title: '春季改版排程', author: '', name: 'schedule.xlsx', text: textOf(scheduleBook), captured: '2026-12-18T03:00:00Z'}
const schedulePage = (version: Version): Page => ({doc: 'schedule', version, versions: [1, 2], sharings: [scheduleSharing2, scheduleSharing1], missing: false, restored: false, checked: '2026-12-18T03:00:00Z', refetchable: true})
// 按過「重新抓取」才有的第 3 版：分享沿用第 2 版那次，收錄的人是按的人。
const scheduleSharing3: Sharing = {...scheduleSharing2, id: sid('9'), sharedOn: '2026-12-28', version: 3, recorded: '2026-12-28T03:00:00Z'}
const scheduleV3: Version = {...scheduleV2, n: 3, digest: digest('0'), captured: '2026-12-28T03:00:00Z'}
const refetchedPage = (version: number | null): Page => ({
  ...schedulePage(version === 1 ? scheduleV1 : version === 2 ? scheduleV2 : scheduleV3),
  versions: [1, 2, 3],
  sharings: [scheduleSharing3, scheduleSharing2, scheduleSharing1],
  checked: '2026-12-28T03:00:00Z',
})
/** 試算表裡的那張圖片：夜裡的港口與燈塔。 */
const harbor =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 150"><path fill="#243b6b" d="M0 0h240v150H0z"/><circle cx="52" cy="34" r="14" fill="#f6e7b0"/><path fill="#ffe599" opacity=".5" d="M184 50 40 78v22z"/><path fill="#fff" d="M178 56h16l6 60h-28z"/><path fill="#c0504d" d="M176 44h20v12h-20zM175 76h22l1 14h-24z"/><path fill="#16264a" d="M0 112h240v38H0z"/><path fill="#8a5a3c" d="M52 104h56l-9 16H62z"/><path fill="#e8e2d4" d="M80 66v36H60z"/></svg>'
const books: Record<string, Workbook> = {'schedule@1': scheduleV1Book, 'schedule@2': scheduleBook, 'schedule@3': scheduleBook}

// 簡報：第 2 版有畫面，第 1 版轉不出畫面。
const plannedSharing1: Sharing = {id: sid('a'), group: planning, source: 'drive', channel: '企劃', sharedBy: '米娜', sharedOn: '2026-12-11', url: '', version: 1, recordedBy: {subject: 'u-米娜', name: '米娜'}, recorded: '2026-12-11T03:00:00Z'}
const plannedSharing2: Sharing = {id: sid('b'), group: planning, source: 'drive', channel: '企劃', sharedBy: '小安', sharedOn: '2026-12-20', url: 'https://example.invalid/slides/plan', version: 2, recordedBy: {subject: 'demo', name: '示範使用者'}, recorded: '2026-12-20T03:00:00Z'}
const plannedV1: Version = {n: 1, digest: digest('b'), title: '春季改版企劃', author: '', name: 'plan.pptx', text: deckText(plannedV1Deck), captured: '2026-12-11T03:00:00Z'}
const plannedV2: Version = {n: 2, digest: digest('c'), title: '春季改版企劃', author: '', name: 'plan.pptx', text: deckText(plannedDeck), captured: '2026-12-20T03:00:00Z'}
const plannedPage = (version: Version): Page => ({doc: 'plan', version, versions: [1, 2], sharings: [plannedSharing2, plannedSharing1], missing: false, restored: false, checked: '2026-12-20T03:00:00Z', refetchable: false})
const decks: Record<string, Deck> = {'plan@1': plannedV1Deck, 'plan@2': plannedDeck}

const newV1: Version = {n: 1, digest: digest('e'), title: '新收錄的文件', author: '', name: 'new.md', text: '# 新收錄的文件\n', captured: '2026-12-18T01:00:00Z'}

const ok = {missing: false, restored: false}
const heroPage = (version: Version): Page => ({doc: 'hero', version, versions: [1, 2], sharings: [xiaoming, xiaofang], ...ok, checked: '2026-12-03T01:20:00Z', refetchable: false})
const pages: Record<string, Page> = {
  'hero@latest': heroPage(heroV2),
  'hero@1': heroPage(heroV1),
  'hero@2': heroPage(heroV2),
  'balance@latest': {doc: 'balance', version: balanceV1, versions: [1], sharings: [balanceSharing], missing: true, restored: false, checked: '2026-12-08T00:00:00Z', refetchable: false},
  'legacy@latest': {doc: 'legacy', version: legacyV1, versions: [1], sharings: [legacySharing], missing: false, restored: true, checked: null, refetchable: false},
  'gap@latest': {doc: 'gap', version: gapV3, versions: [1, 3], sharings: [gapSharing1, gapSharing3], ...ok, checked: '2026-12-13T03:00:00Z', refetchable: true},
  'schedule@latest': schedulePage(scheduleV2),
  'schedule@2': schedulePage(scheduleV2),
  'schedule@1': schedulePage(scheduleV1),
  'plan@latest': plannedPage(plannedV2),
  'plan@2': plannedPage(plannedV2),
  'plan@1': plannedPage(plannedV1),
  'doc-100@latest': {doc: 'doc-100', version: newV1, versions: [1], sharings: [], ...ok, checked: '2026-12-18T01:00:00Z', refetchable: false},
}
pages['balance@1'] = pages['balance@latest']!
pages['legacy@1'] = pages['legacy@latest']!
pages['gap@3'] = pages['gap@latest']!
pages['gap@1'] = {...pages['gap@latest']!, version: gapV1}
pages['doc-100@1'] = pages['doc-100@latest']!

const heroMatch = (sharing: Sharing, v: Version) => ({sharing, title: v.title, author: v.author, snippet: v.text.replace(/^#.*\n+/, '').trim(), sheet: '', cell: '', page: 0})
const heroResult = (...matches: ReturnType<typeof heroMatch>[]): Result => ({doc: 'hero', latest: 2, ...ok, checked: '2026-12-03T01:20:00Z', matches})
const balanceResult: Result = {doc: 'balance', latest: 1, missing: true, restored: false, checked: '2026-12-08T00:00:00Z', matches: [heroMatch(balanceSharing, balanceV1)]}
const legacyResult: Result = {doc: 'legacy', latest: 1, missing: false, restored: true, checked: null, matches: [heroMatch(legacySharing, legacyV1)]}

const gapResult: Result = {doc: 'gap', latest: 3, ...ok, checked: '2026-12-13T03:00:00Z', matches: [heroMatch(gapSharing3, gapV3), heroMatch(gapSharing1, gapV1)]}

const scheduleResult: Result = {
  doc: 'schedule',
  latest: 2,
  ...ok,
  checked: '2026-12-18T03:00:00Z',
  matches: [{sharing: scheduleSharing2, title: scheduleV2.title, author: '', snippet: '[甘特圖 B12] 配音錄製 [甘特圖 C12] 小路', sheet: '甘特圖', cell: 'B12', page: 0}],
}
const plannedResult: Result = {
  doc: 'plan',
  latest: 2,
  ...ok,
  checked: '2026-12-20T03:00:00Z',
  matches: [{sharing: plannedSharing2, title: plannedV2.title, author: '', snippet: '[第 7 張] 里程碑 3/2 內部試玩 3/16 送審', sheet: '', cell: '', page: 7}],
}

const key = (q: Partial<SearchQuery>) => searchToParams(withDefaults(q)).toString()
const searches = new Map<string, SearchResult>([
  [key({}), {results: [balanceResult, heroResult(heroMatch(xiaofang, heroV2), heroMatch(xiaoming, heroV1)), legacyResult], truncated: false}],
  [key({q: '升星'}), {results: [heroResult(heroMatch(xiaofang, heroV2), heroMatch(xiaoming, heroV1))], truncated: false}],
  [key({q: '配音'}), {results: [scheduleResult], truncated: false}],
  [key({q: '里程碑'}), {results: [plannedResult], truncated: false}],
  [key({q: '缺號'}), {results: [gapResult], truncated: false}],
  [key({q: '8 枚'}), {results: [heroResult(heroMatch(xiaoming, heroV1))], truncated: false}],
  [key({q: '12 枚'}), {results: [heroResult(heroMatch(xiaofang, heroV2))], truncated: false}],
])

/** 測試用：記下畫面送了什麼。 */
export type FakeApi = Api & {calls: {capture: CaptureInput[]; captureLink: LinkInput[]; refetch: ({id: string} & RefetchInput)[]; setAccess: {id: string; allowed: boolean}[]; setSharedBy: {id: string; sharing: string; sharedBy: string}[]; logout: number; startLink: string[]; unlink: number}}

export function createFakeApi(delayMs = 120): FakeApi {
  const calls: FakeApi['calls'] = {capture: [], captureLink: [], refetch: [], setAccess: [], setSharedBy: [], logout: 0, startLink: [], unlink: 0}
  let refetched = false
  // 撤下與恢復過的文件：沒有權限規則，只是讓回應跟著上一次的 setAccess 走。
  const access = new Map<string, boolean>()
  let links: DiscordLink[] = [{handle: 'demo_dc', linked: '2026-12-20T02:00:00Z'}]
  return {
    calls,
    tracker: createFakeTracker(delayMs),
    async me(signal) {
      await wait(delayMs, signal)
      return {subject: 'demo', name: '示範使用者', groups: [planning, art], admin: true, discord: true, tracker: true}
    },
    async branding(signal) {
      await wait(delayMs, signal)
      return {name: '知識入口', homeText: ''}
    },
    async health(signal) {
      await wait(delayMs, signal)
      return {status: 'ok', version: 'dev'}
    },
    async search(query, signal) {
      await wait(delayMs, signal)
      const found = searches.get(key(query)) ?? {results: [], truncated: false}
      return {...found, results: found.results.filter((r) => access.get(r.doc) !== false)}
    },
    async page(id, version, signal) {
      await wait(delayMs, signal)
      if (access.get(id) === false) throw problemError(404)
      if (id === 'schedule' && refetched && (version ?? 3) <= 3) return refetchedPage(version)
      const page = pages[`${id}@${version ?? 'latest'}`]
      if (!page) throw problemError(404)
      return access.get(id) ? {...page, restored: true} : page
    },
    async sheets(id, n, signal) {
      await wait(delayMs, signal)
      const book = access.get(id) === false ? undefined : books[`${id}@${n}`]
      if (!book) throw problemError(404)
      return book
    },
    pictureUrl: () => `data:image/svg+xml,${encodeURIComponent(harbor)}`,
    async slides(id, n, signal) {
      await wait(delayMs, signal)
      const deck = access.get(id) === false ? undefined : decks[`${id}@${n}`]
      if (!deck) throw problemError(404)
      return deck
    },
    async preview(id, n, signal) {
      await wait(delayMs * 5, signal)
      if (access.get(id) === false || `${id}@${n}` !== 'plan@2') throw problemError(404)
      return colorPdf()
    },
    rawUrl: (id, n) => `data:text/plain;charset=utf-8,${encodeURIComponent(`${id} v${n}`)}`,
    async capture(input, signal) {
      await wait(delayMs, signal)
      calls.capture.push(input)
      // hero 已有第 1、2 版，再上傳新內容就是第 3 版（回應不可能是已存在的第 2 版）。
      return input.doc ? {doc: input.doc, version: 3, created: true} : {doc: 'doc-100', version: 1, created: true}
    },
    async captureLink(input, signal) {
      await wait(delayMs, signal)
      calls.captureLink.push(input)
      if (!input.url.startsWith('https://docs.google.com/')) throw problemError(422, 'unsupported_link')
      if (input.url.includes('private')) throw problemError(422, 'not_public')
      return {doc: 'doc-100', version: 1, created: true, title: '新收錄的文件', textOnly: false}
    },
    async refetch(id, input, signal) {
      await wait(delayMs, signal)
      calls.refetch.push({id, ...input})
      // 春季改版排程第一次抓到新的內容，之後就沒再改；缺號示範的連結已經不公開。
      if (id !== 'schedule') throw problemError(422, id === 'gap' ? 'not_public' : 'unsupported_link')
      const created = !refetched
      refetched = true
      return {version: 3, created, textOnly: false}
    },
    async setAccess(id, allowed, signal) {
      await wait(delayMs, signal)
      calls.setAccess.push({id, allowed})
      access.set(id, allowed)
    },
    async setSharedBy(id, sharing, sharedBy, signal) {
      await wait(delayMs, signal)
      calls.setSharedBy.push({id, sharing, sharedBy})
    },
    async links(signal) {
      await wait(delayMs, signal)
      return links
    },
    async linkTicket(ticket, signal) {
      await wait(delayMs, signal)
      if (ticket !== 'demo-ticket') throw problemError(404)
      return {handle: 'demo_dc'}
    },
    async startLink(ticket, signal) {
      await wait(delayMs, signal)
      if (ticket !== 'demo-ticket') throw problemError(422)
      calls.startLink.push(ticket)
      return {location: '/connect/discord?result=linked'} // 真的伺服器回的是登入服務的網址，登入完才回到這裡
    },
    async unlink(signal) {
      await wait(delayMs, signal)
      calls.unlink++
      links = []
    },
    async logout(signal) {
      await wait(delayMs, signal)
      calls.logout++
    },
  }
}
