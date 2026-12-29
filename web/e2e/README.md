# e2e（Playwright，只用 Chromium）

jsdom 做不到、只有真瀏覽器才驗得到的事：輸入法組字、Ark 下拉與檔案拖放、直接貼網址。

```bash
cd web
corepack pnpm run e2e:install   # 一次性：下載 Chromium 到 <專案>/.local/browsers
corepack pnpm run e2e           # 預設：啟動 Vite 假資料模式再跑
```

- 版本鎖在 `web/package.json`（`@playwright/test` 精確版本）；瀏覽器版本由它決定。
- 瀏覽器路徑由 `PLAYWRIGHT_BROWSERS_PATH` 決定，沒設就是 `.local/browsers`。每個 worktree 各有一份 `.local`，所以各下載一次（約 130 MiB）。
- 測試的失敗追蹤與暫存檔在 `.local/e2e-results`。

## 兩種模式，各跑各的資料夾

| 資料夾 | 目標 | 資料 | 內容 |
|---|---|---|---|
| `e2e/fake/` | Vite 假資料模式（`pnpm run e2e`，預設） | `e2e/fake/data.ts`，對應 `src/api/fake.ts` 的固定回應 | 輸入法、Ark 下拉與檔案拖放、固定連結、必填檢查、「上傳新版」入口。這些在假資料下就能驗，也最快 |
| `e2e/real/` | 真伺服器（設了 `E2E_BASE_URL`） | `e2e/real/data.ts`，對應 `deploy/dev/seed/` | 未登入被帶去登入、alice 搜尋與開舊版、bob 看不到與同一句「找不到」、登出、上傳新版落在第 3 版、原檔下載標頭、管理者撤下後別人看不到再恢復；四個人把一張工單從回報走到結案 |

設了 `E2E_BASE_URL` 就只跑 `e2e/real/`，沒設就只跑 `e2e/fake/`。

### 真伺服器：一個指令

```bash
(cd web && corepack pnpm build)      # 伺服器提供 web/dist
node web/e2e/real/run.mjs            # 編 devidp 與 server、起行程、真的登入、跑 e2e/real/、一定關掉行程
```

它起兩台伺服器：知識庫的測試用記憶體儲存加種子資料；工單與日報的測試（`40-tracker.spec.ts`、`50-tracker-daily.spec.ts`）用空的 PostgreSQL，需要 podman，或用 `GUILDHALL_PG_DSN` 指定一台。

`run.mjs` 用隨機本機埠，不佔 8000／8080；結束（含失敗、被中斷）都會關掉它起的行程。後面的參數會原樣交給 `playwright test`
（例如 `node web/e2e/real/run.mjs -g 登出`）。`tools/checks/web.mjs` 的最後一步就是它。

### 真伺服器：自己一步一步來

不想用 `run.mjs`（例如要留著伺服器用瀏覽器看）時，做的事和它一樣。這一節是唯一的說明；`run.mjs` 的內容就是下面這些步驟的程式版。

1. 建置前端與兩個後端程式（在專案根目錄）：

   ```bash
   (cd web && corepack pnpm build)
   go build -o .local/tmp/devidp ./cmd/devidp
   go build -o .local/tmp/server ./cmd/server
   ```

2. 起假登入服務 devidp（只給開發與測試，用 `login_hint` 直接選帳號；埠自己挑，`-issuer` 要和它的網址完全一樣）：

   ```bash
   .local/tmp/devidp -listen 127.0.0.1:9000 -issuer http://127.0.0.1:9000
   ```

3. 寫伺服器設定（例如存成 `.local/tmp/server.yaml`）。`listen` 必填，`public_url` 要和瀏覽器實際連的網址完全相同（含主機名稱與埠），否則改狀態的請求會因 Origin 不符回 403；`storage` 必須明寫；`seed` 灌入四份合成文件：

   ```yaml
   listen: 127.0.0.1:8080
   public_url: http://127.0.0.1:8080
   web_dir: <專案絕對路徑>/web/dist
   admin_groups: [dev-org/guildhall-admins]
   storage: memory
   groups:
     - { id: dev-org/everyone, name: 全體 }
     - { id: dev-org/planning, name: 企劃組 }
     - { id: dev-org/art, name: 美術組 }
     - { id: dev-org/guildhall-admins, name: 管理者 }
   seed: <專案絕對路徑>/deploy/dev/seed/events.json
   branding:
     name: 知識入口
     colors: { accent: "#3b5bdb" }   # 只收 primary、accent，格式 #RRGGBB
   auth:
     issuer: http://127.0.0.1:9000   # 同 devidp 的 -issuer
     client_id: guildhall-dev-client
     client_secret: dev-only-client-secret-not-a-real-secret
     groups_claim: groups
     cookie_secure: false
   ```

   標誌（選用）：部署提供一個檔案，伺服器在 `/branding/logo.<副檔名>` 送出；兩份開發設定與這裡都沒放標誌檔，所以預設沒有標誌。

4. 起伺服器，等 `/healthz` 回 200：

   ```bash
   .local/tmp/server -config .local/tmp/server.yaml
   ```

5. 真的登入並存登入狀態（網址的主機名稱要和 `public_url` 相同，cookie 才對得上；檔案權限 600，放在不進版控的 `.local/`）。`alice-logout` 是另一個工作階段，專給登出的測試用：

   ```bash
   for who in alice bob dave; do node deploy/dev/login.mjs http://127.0.0.1:8080 $who .local/e2e/states/$who.json; done
   node deploy/dev/login.mjs http://127.0.0.1:8080 alice .local/e2e/states/alice-logout.json
   ```

6. 設環境變數後跑測試：

   - `E2E_BASE_URL`：伺服器網址（`http://127.0.0.1:8080`）。
   - `E2E_STATE_DIR`：放 `alice.json`、`bob.json`、`dave.json`、`alice-logout.json` 的資料夾（絕對路徑）。
   - `E2E_IDP_URL`：devidp 的網址（「未登入被帶去登入」與登出的測試用）。

   ```bash
   (export E2E_BASE_URL=http://127.0.0.1:8080 E2E_STATE_DIR="$PWD/.local/e2e/states" E2E_IDP_URL=http://127.0.0.1:9000; cd web && corepack pnpm exec playwright test 00- 10- 20- 30- 90- 95-)
   ```

   工單與日報的測試（40-、50-）要另一台空的 PostgreSQL 伺服器與四個帳號的登入狀態，用 `node web/e2e/real/run.mjs 40-tracker 50-tracker` 跑。

合成帳號（devidp 不驗密碼）：alice（全體、企劃組）、bob（全體、美術組）、carol（全體、企劃組、美術組）、dave（全體、管理者，`admin: true`）。

`e2e/real/` 會改資料（上傳、撤下），所以檔案依名稱前綴（00、10、20、30、40、90、95）一個接一個跑，改資料的排最後；
`alice-logout` 是另一個工作階段，登出它不會影響其他測試。

## 還要人工複測的

- CDP 的 `Input.imeSetComposition` 能做出真的組字事件（compositionstart/update、`isComposing`），
  但按鍵是一般的 Escape／Enter，不是真輸入法送出的 keyCode 229。真實的 Windows 微軟注音與 macOS 中文輸入法，
  在上線前還是要各用一次。

## 畫面截圖與手機寬度

- `e2e/fake/responsive.spec.ts`：380px 寬度下，首頁、搜尋頁、文件頁、收錄頁都不橫向捲動，主要控制項高度至少 40px。
- `e2e/fake/screenshots.spec.ts`：桌面（1280）與手機（380）各截一張搜尋頁、文件頁與連結 Discord 的頁面，存到 `.local/screenshots/`（不進版控）。每次跑假資料 e2e 都會重截。
