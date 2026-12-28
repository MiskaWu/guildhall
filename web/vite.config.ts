import {fileURLToPath} from 'node:url'
import {defineConfig} from 'vitest/config'
import react from '@vitejs/plugin-react'

// VITE_API_MODE=fake|real 選資料來源。沒設時：dev 用假資料，build 用真 API。
// build 一律拒絕 fake。真 API 模式下，dev server 把 /api 與 /auth 轉給後端（GUILDHALL_API，預設 :8080）。
export default defineConfig(({command}) => {
  const apiMode = process.env.VITE_API_MODE ?? (command === 'serve' ? 'fake' : 'real')
  if (apiMode !== 'fake' && apiMode !== 'real') throw new Error('VITE_API_MODE 只能是 fake 或 real')
  // 假資料帶著管理者身分，絕不能被打包成可部署的網站。
  if (command === 'build' && apiMode === 'fake') throw new Error('正式 build 不能用 VITE_API_MODE=fake')
  const backend = process.env.GUILDHALL_API ?? 'http://localhost:8080'
  return {
    plugins: [react()],
    define: {__API_MODE__: JSON.stringify(apiMode)},
    // 假資料只在 fake 模式存在：真 API 模式把 '#fake-api' 換成空殼，打包時假資料檔根本不會被讀進來。
    resolve: {alias: {'#fake-api': fileURLToPath(new URL(apiMode === 'fake' ? './src/api/fake.ts' : './src/api/fake.stub.ts', import.meta.url))}},
    server: {proxy: {'/api': backend, '/auth': backend}},
    test: {
      environment: 'jsdom',
      env: {TZ: 'Asia/Taipei'}, // 和瀏覽器測試同一個時區，不跟著機器走：CI 是 UTC，日期會差一天
      include: ['src/**/*.test.{ts,tsx}'],
      setupFiles: ['src/test-setup.ts'],
      testTimeout: 30_000, // 理由見 src/test-setup.ts
    },
  }
})
