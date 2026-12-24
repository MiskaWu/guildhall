import {createFakeApi} from '#fake-api'
import {realApi} from './real.ts'
import type {Api} from './types.ts'

// __API_MODE__ 由 vite.config.ts 依 VITE_API_MODE 決定；'#fake-api' 在真 API 模式下被換成空殼（fake.stub.ts），假資料不會進 build。
export const api: Api = __API_MODE__ === 'fake' ? createFakeApi() : realApi

export {ApiError, isAbort, isUnauthenticated} from './client.ts'
export type * from './types.ts'
export type * from './tracker/types.ts'
