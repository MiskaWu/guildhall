import {defineConfig, devices} from '@playwright/test'
import {resolve} from 'node:path'

// 瀏覽器放在專案的 .local/browsers（不進版控）。安裝見 e2e/README.md。
process.env.PLAYWRIGHT_BROWSERS_PATH ??= resolve(import.meta.dirname, '../.local/browsers')

// 目標由環境變數切換，兩種模式各跑各的資料夾：
// - 沒設 E2E_BASE_URL：啟動 Vite 的假資料模式（VITE_API_MODE=fake），只跑 e2e/fake/，資料見 e2e/fake/data.ts。
// - 設了 E2E_BASE_URL：直接打那個網址（真伺服器加種子資料），不啟動任何東西，只跑 e2e/real/，資料見 e2e/real/data.ts。
//   登入狀態檔放在 E2E_STATE_DIR（alice.json、bob.json…），IdP 網址用 E2E_IDP_URL。
//   一般由 tools/checks/web.mjs 的真伺服器步驟（e2e/real/run.mjs）準備好這些再呼叫。
const external = process.env.E2E_BASE_URL
const port = Number(process.env.E2E_PORT ?? 5174)

export default defineConfig({
  // 真伺服器的資料會被上傳改動，檔案依名稱（00-、10-、…）一個接一個跑；假資料模式各檔平行。
  fullyParallel: !external,
  workers: external ? 1 : undefined,
  forbidOnly: !!process.env.CI,
  reporter: [['list']],
  outputDir: resolve(import.meta.dirname, '../.local/e2e-results'),
  use: {
    baseURL: external ?? `http://localhost:${port}`,
    // 使用者在台灣：語言設 zh-TW（影響 navigator.language 與 Intl 的日期格式，實測 2026/12/19），日期相關的測試也在台北時區跑。
    // 但 <input type=date> 的外觀由瀏覽器內建控制項決定：這台的無頭 Chromium 實測仍顯示 mm/dd/yyyy（2026-12-19 顯示成 12/19/2026），
    // 所以測試不依賴欄位上的顯示格式，填值一律用 YYYY-MM-DD。
    locale: 'zh-TW',
    timezoneId: 'Asia/Taipei',
    trace: 'retain-on-failure',
  },
  projects: [{name: external ? 'real' : 'fake', testDir: external ? './e2e/real' : './e2e/fake', use: {...devices['Desktop Chrome']}}],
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
