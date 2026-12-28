import {createMemoryHistory, createRootRoute, createRoute, createRouter, type RouterHistory} from '@tanstack/react-router'
import {parseSearchString, searchRules, stringifySearchObject, strictly} from './core/urlSearch.ts'
import {CapturePage} from './features/CapturePage.tsx'
import {ConnectPage} from './features/ConnectPage.tsx'
import {DocPage} from './features/DocPage.tsx'
import {DocsHomePage} from './features/DocsHomePage.tsx'
import {EntryPage} from './features/EntryPage.tsx'
import {Layout} from './features/Layout.tsx'
import {SearchPage} from './features/search/SearchPage.tsx'
import {MyDailyPage} from './features/tracker/daily/MyDailyPage.tsx'
import {StandupPage} from './features/tracker/daily/StandupPage.tsx'
import {TeamDailyPage} from './features/tracker/daily/TeamDailyPage.tsx'
import {ListPage} from './features/tracker/ListPage.tsx'
import {NewPage} from './features/tracker/NewPage.tsx'
import {OverviewPage} from './features/tracker/overview/OverviewPage.tsx'
import {PeoplePage} from './features/tracker/PeoplePage.tsx'
import {TicketPage} from './features/tracker/TicketPage.tsx'
import {TrackerHomePage} from './features/tracker/TrackerHomePage.tsx'
import {TrackerLayout} from './features/tracker/TrackerLayout.tsx'

const rootRoute = createRootRoute({component: Layout, notFoundComponent: () => <p>找不到這個頁面。</p>})
const entryRoute = createRoute({getParentRoute: () => rootRoute, path: '/', component: EntryPage})
const docsRoute = createRoute({getParentRoute: () => rootRoute, path: '/docs', component: DocsHomePage})
const searchRoute = createRoute({getParentRoute: () => rootRoute, path: '/search', validateSearch: strictly(searchRules.search), component: SearchPage})
const docRoute = createRoute({getParentRoute: () => rootRoute, path: '/docs/$id', validateSearch: strictly(searchRules.doc), component: DocPage})
const captureRoute = createRoute({getParentRoute: () => rootRoute, path: '/capture', validateSearch: strictly(searchRules.capture), component: CapturePage})
const connectRoute = createRoute({getParentRoute: () => rootRoute, path: '/connect/discord', validateSearch: strictly(searchRules.connect), component: ConnectPage})

// Team Tracker：能不能用由 TrackerLayout 一處決定。
const trackerRoute = createRoute({getParentRoute: () => rootRoute, path: '/tracker', component: TrackerLayout})
const trackerRoutes = [
  createRoute({getParentRoute: () => trackerRoute, path: '/', validateSearch: strictly(searchRules.trackerHome), component: TrackerHomePage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/list', validateSearch: strictly(searchRules.trackerList), component: ListPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/new', validateSearch: strictly(searchRules.trackerNew), component: NewPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/people', component: PeoplePage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/overview', validateSearch: strictly(searchRules.trackerOverview), component: OverviewPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/daily', component: MyDailyPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/daily/team', validateSearch: strictly(searchRules.trackerTeamDaily), component: TeamDailyPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/daily/standup', validateSearch: strictly(searchRules.trackerStandup), component: StandupPage}),
  createRoute({getParentRoute: () => trackerRoute, path: '/$id', component: TicketPage}),
] as const

const routeTree = rootRoute.addChildren([entryRoute, docsRoute, searchRoute, docRoute, captureRoute, connectRoute, trackerRoute.addChildren(trackerRoutes)])

export function makeRouter(history?: RouterHistory) {
  // 查詢字串用純 URLSearchParams（?v=1），不用預設的 JSON（?v=%221%22）。
  // 參數的整理規則一頁一張表（core/urlSearch.ts 的 searchRules），頁面直接讀 Route.useSearch()。
  return createRouter({routeTree, history, parseSearch: parseSearchString, stringifySearch: stringifySearchObject})
}

/** 測試用：從指定網址開始的記憶體歷史。 */
export function makeTestRouter(url: string) {
  return makeRouter(createMemoryHistory({initialEntries: [url]}))
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof makeRouter>
  }
}
