import {createMemoryHistory, createRootRoute, createRoute, createRouter, type RouterHistory} from '@tanstack/react-router'
import {parseDocQuery} from './core/docQuery.ts'
import {parseSearch} from './core/search.ts'
import {parseCaptureQuery, parseSearchString, stringifySearchObject} from './core/urlSearch.ts'
import {CapturePage} from './features/CapturePage.tsx'
import {DocPage} from './features/DocPage.tsx'
import {HomePage} from './features/HomePage.tsx'
import {Layout} from './features/Layout.tsx'
import {SearchPage} from './features/search/SearchPage.tsx'

const rootRoute = createRootRoute({component: Layout, notFoundComponent: () => <p>找不到這個頁面。</p>})
const homeRoute = createRoute({getParentRoute: () => rootRoute, path: '/', component: HomePage})
const searchRoute = createRoute({getParentRoute: () => rootRoute, path: '/search', validateSearch: parseSearch, component: SearchPage})
const docRoute = createRoute({getParentRoute: () => rootRoute, path: '/docs/$id', validateSearch: parseDocQuery, component: DocPage})
const captureRoute = createRoute({getParentRoute: () => rootRoute, path: '/capture', validateSearch: parseCaptureQuery, component: CapturePage})

const routeTree = rootRoute.addChildren([homeRoute, searchRoute, docRoute, captureRoute])

export function makeRouter(history?: RouterHistory) {
  // 查詢字串用純 URLSearchParams（?v=1），不用預設的 JSON（?v=%221%22）；parseSearchString 同時是網址參數的唯一關口。
  // 各頁的 validateSearch 只負責型別，頁面直接讀 Route.useSearch()，不必再整理一次。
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
