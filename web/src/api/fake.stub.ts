// 正式 build 用來頂替 fake.ts 的空殼（vite.config.ts 把 '#fake-api' 指到這裡）。
// 假資料帶著管理者身分與 example.invalid 網址，不能出現在可部署的檔案裡；
// 這個空殼讓它在模組圖裡根本不存在，而不是靠「引用不到就會被摘掉」。
import type {Api} from './types.ts'

export function createFakeApi(): Api {
  throw new Error('正式 build 不含假資料')
}
