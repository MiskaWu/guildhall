# e2e（Playwright，只用 Chromium）

jsdom 做不到、只有真瀏覽器才驗得到的事：輸入法組字、Ark 下拉與檔案拖放、直接貼網址。

```bash
corepack pnpm --dir web run e2e:install   # 一次性：下載 Chromium 到 <專案>/.local/browsers
corepack pnpm --dir web run e2e           # 預設：啟動 Vite 假資料模式再跑
```

- 版本鎖在 `web/package.json`（`@playwright/test` 精確版本）；瀏覽器版本由它決定。
- 瀏覽器路徑由 `PLAYWRIGHT_BROWSERS_PATH` 決定，沒設就是 `.local/browsers`。每個 worktree 各有一份 `.local`，所以各下載一次（約 130 MiB）。
- 測試的失敗追蹤與暫存檔在 `.local/e2e-results`。

## 兩種模式，各跑各的資料夾

| 資料夾 | 目標 | 資料 | 內容 |
|---|---|---|---|
| `e2e/fake/` | Vite 假資料模式（`pnpm run e2e`，預設） | `e2e/fake/data.ts`，對應 `src/api/fake.ts` 的固定回應 | 輸入法、Ark 下拉與檔案拖放、固定連結、必填檢查、「上傳新版」入口。這些在假資料下就能驗，也最快 |
| `e2e/real/` | 真伺服器（設了 `E2E_BASE_URL`） | `e2e/real/data.ts`，對應 `deploy/dev/seed/` | 未登入被帶去登入、alice 搜尋與開舊版、bob 看不到與同一句「找不到」、登出、上傳新版落在第 3 版、原檔下載標頭 |

設了 `E2E_BASE_URL` 就只跑 `e2e/real/`，沒設就只跑 `e2e/fake/`。

### 真伺服器：一個指令

```bash
corepack pnpm --dir web build        # 伺服器提供 web/dist
node web/e2e/real/run.mjs            # 編 devidp 與 server、起行程、真的登入、跑 e2e/real/、一定關掉行程
```

`run.mjs` 用隨機本機埠，不佔 8000／8080；結束（含失敗、被中斷）都會關掉它起的行程。後面的參數會原樣交給 `playwright test`
（例如 `node web/e2e/real/run.mjs -g 登出`）。`tools/checks/web.mjs` 的最後一步就是它。

自己起伺服器、自己存登入狀態的做法見 `deploy/dev/README.md`；接上之後設：

- `E2E_BASE_URL`：伺服器網址（主機名稱要和設定的 `public_url` 相同）。
- `E2E_STATE_DIR`：放 `alice.json`、`bob.json`、`dave.json`、`alice-logout.json` 的資料夾（`login.mjs` 產生）。
- `E2E_IDP_URL`：登入服務的網址（「未登入被帶去登入」與登出的測試用）。

`e2e/real/` 會改資料（上傳），所以檔案依名稱前綴（00、10、20、30、90）一個接一個跑，改資料的排最後；
`alice-logout` 是另一個工作階段，登出它不會影響其他測試。

## 還要人工複測的

- CDP 的 `Input.imeSetComposition` 能做出真的組字事件（compositionstart/update、`isComposing`），
  但按鍵是一般的 Escape／Enter，不是真輸入法送出的 keyCode 229。真實的 Windows 微軟注音與 macOS 中文輸入法，
  在上線前還是要各用一次。

## 畫面截圖與手機寬度

- `e2e/fake/responsive.spec.ts`：380px 寬度下，首頁、搜尋頁、文件頁、收錄頁都不橫向捲動，主要控制項高度至少 40px。
- `e2e/fake/screenshots.spec.ts`：桌面（1280）與手機（380）各截一張搜尋頁、一張文件頁，存到 `.local/screenshots/`（不進版控）。每次跑假資料 e2e 都會重截。
