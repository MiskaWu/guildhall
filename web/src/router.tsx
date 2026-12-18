import {createMemoryHistory, createRootRoute, createRoute, createRouter, type RouterHistory} from '@tanstack/react-router'
import {parseDocQuery} from './core/docQuery.ts'
import {parseSearch} from './core/search.ts'
import {CapturePage} from './features/CapturePage.tsx'
import {DocPage} from './features/DocPage.tsx'
import {HomePage} from './features/HomePage.tsx'
import {Layout} from './features/Layout.tsx'
import {SearchPage} from './features/search/SearchPage.tsx'

const rootRoute = createRootRoute({component: Layout, notFoundComponent: () => <p>找不到這個頁面。</p>})
const homeRoute = createRoute({getParentRoute: () => rootRoute, path: '/', component: HomePage})
const searchRoute = createRoute({getParentRoute: () => rootRoute, path: '/search', validateSearch: parseSearch, component: SearchPage})
const docRoute = createRoute({getParentRoute: () => rootRoute, path: '/docs/$id', validateSearch: parseDocQuery, component: DocPage})
const captureRoute = createRoute({getParentRoute: () => rootRoute, path: '/capture', component: CapturePage})

const routeTree = rootRoute.addChildren([homeRoute, searchRoute, docRoute, captureRoute])

export function makeRouter(history?: RouterHistory) {
  return createRouter({routeTree, history})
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
