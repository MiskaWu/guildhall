import {defineConfig, devices} from '@playwright/test'
import {resolve} from 'node:path'

// 瀏覽器放在專案的 .local/browsers（不進版控）。安裝見 e2e/README.md。
process.env.PLAYWRIGHT_BROWSERS_PATH ??= resolve(import.meta.dirname, '../.local/browsers')

// 目標由環境變數切換：
// - 沒設 E2E_BASE_URL：啟動 Vite 的假資料模式（VITE_API_MODE=fake），資料見 e2e/data.ts。
// - 設了 E2E_BASE_URL：直接打那個網址（真伺服器加種子資料），不啟動任何東西；
//   需要登入時用 E2E_STORAGE_STATE 指向事先存好的登入狀態檔。
const external = process.env.E2E_BASE_URL
const port = Number(process.env.E2E_PORT ?? 5174)

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: [['list']],
  outputDir: resolve(import.meta.dirname, '../.local/e2e-results'),
  use: {
    baseURL: external ?? `http://localhost:${port}`,
    ...(process.env.E2E_STORAGE_STATE ? {storageState: process.env.E2E_STORAGE_STATE} : {}),
    trace: 'retain-on-failure',
  },
  projects: [{name: 'chromium', use: {...devices['Desktop Chrome']}}],
  ...(external
    ? {}
    : {
        webServer: {
          command: `corepack pnpm exec vite --port ${port} --strictPort`,
          url: `http://localhost:${port}`,
          env: {VITE_API_MODE: 'fake'},
          reuseExistingServer: false,
          timeout: 60_000,
        },
      }),
})
