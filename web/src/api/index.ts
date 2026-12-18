import {createFakeApi} from './fake.ts'
import {realApi} from './real.ts'
import type {Api} from './types.ts'

// __API_MODE__ 由 vite.config.ts 依 VITE_API_MODE 決定。
export const api: Api = __API_MODE__ === 'fake' ? createFakeApi() : realApi

export {ApiError, isAbort, isUnauthenticated} from './client.ts'
export type * from './types.ts'
