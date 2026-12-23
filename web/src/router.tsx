import {createMemoryHistory, createRootRoute, createRoute, createRouter, type RouterHistory} from '@tanstack/react-router'
import {parseSearchString, searchRules, stringifySearchObject, strictly} from './core/urlSearch.ts'
import {CapturePage} from './features/CapturePage.tsx'
import {ConnectPage} from './features/ConnectPage.tsx'
import {DocPage} from './features/DocPage.tsx'
import {HomePage} from './features/HomePage.tsx'
import {Layout} from './features/Layout.tsx'
import {SearchPage} from './features/search/SearchPage.tsx'

const rootRoute = createRootRoute({component: Layout, notFoundComponent: () => <p>找不到這個頁面。</p>})
const homeRoute = createRoute({getParentRoute: () => rootRoute, path: '/', component: HomePage})
const searchRoute = createRoute({getParentRoute: () => rootRoute, path: '/search', validateSearch: strictly(searchRules.search), component: SearchPage})
const docRoute = createRoute({getParentRoute: () => rootRoute, path: '/docs/$id', validateSearch: strictly(searchRules.doc), component: DocPage})
const captureRoute = createRoute({getParentRoute: () => rootRoute, path: '/capture', validateSearch: strictly(searchRules.capture), component: CapturePage})
const connectRoute = createRoute({getParentRoute: () => rootRoute, path: '/connect/discord', validateSearch: strictly(searchRules.connect), component: ConnectPage})

const routeTree = rootRoute.addChildren([homeRoute, searchRoute, docRoute, captureRoute, connectRoute])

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
