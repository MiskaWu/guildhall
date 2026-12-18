# e2e（Playwright，只用 Chromium）

jsdom 做不到、只有真瀏覽器才驗得到的事：輸入法組字、Ark 下拉與檔案拖放、直接貼網址。

```bash
corepack pnpm --dir web run e2e:install   # 一次性：下載 Chromium 到 <專案>/.local/browsers
corepack pnpm --dir web run e2e           # 預設：啟動 Vite 假資料模式再跑
```

- 版本鎖在 `web/package.json`（`@playwright/test` 精確版本）；瀏覽器版本由它決定。
- 瀏覽器路徑由 `PLAYWRIGHT_BROWSERS_PATH` 決定，沒設就是 `.local/browsers`。每個 worktree 各有一份 `.local`，所以各下載一次（約 130 MiB）。
- 測試的失敗追蹤與暫存檔在 `.local/e2e-results`。

## 打真伺服器

```bash
E2E_BASE_URL=https://localhost:8080 E2E_STORAGE_STATE=.local/e2e-auth.json corepack pnpm --dir web run e2e
```

- 設了 `E2E_BASE_URL` 就不啟動 Vite，直接打那個網址。
- 需要登入時，事先存好登入狀態檔，用 `E2E_STORAGE_STATE` 指過去。
- 對資料的全部依賴都在 `e2e/data.ts`。種子資料要照那份建立（testdata 的情境，測試帳號在「企劃組」）。

## 還要人工複測的

- CDP 的 `Input.imeSetComposition` 能做出真的組字事件（compositionstart/update、`isComposing`），
  但按鍵是一般的 Escape／Enter，不是真輸入法送出的 keyCode 229。真實的 Windows 微軟注音與 macOS 中文輸入法，
  在上線前還是要各用一次。
