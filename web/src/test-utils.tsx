import {QueryClientProvider, type QueryClient} from '@tanstack/react-query'
import {RouterProvider} from '@tanstack/react-router'
import {render} from '@testing-library/react'
import type {Api} from './api/index.ts'
import {createFakeApi} from './api/fake.ts'
import {ApiContext} from './features/apiContext.tsx'
import {makeQueryClient} from './features/queries.ts'
import {makeTestRouter} from './router.tsx'

export function renderAt(url: string, api: Api = createFakeApi(0)): {router: ReturnType<typeof makeTestRouter>; qc: QueryClient} {
  const router = makeTestRouter(url)
  const qc = makeQueryClient()
  render(
    <ApiContext.Provider value={api}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </ApiContext.Provider>,
  )
  return {router, qc}
}
