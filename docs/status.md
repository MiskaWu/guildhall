# 現況與下一步

更新：2026-12-21。這是唯一的交接文件，內容過時就直接改這份。

## 現況

- 公司試用版 v0.2.0（2026-12-21 打 tag）：工作階段存資料庫、權限對抗審查的修正、容器部署與每日備份，Windows 微軟注音由負責人人工測過。正式映像用 `node tools/image.mjs` 從這個 tag 建，還沒放上公司主機。
- 第一版 v0.1.0 完成：負責人 2026-12-19 看過六步示範截圖後簽收。獨立驗收沒有重大問題，其餘都已修。
- 第一版端到端接通，畫面照設計稿 C，兩輪獨立審查的問題都已修（2026-12-18）：登入、群組可見、上傳、搜尋、打開分享當時那一版、下載原檔、管理者撤下，在真伺服器上由瀏覽器測試走過。
  - 領域規則：`internal/knowledge` 照 `port.go`（介面第三版）實作。登入者走 `Upload`（帶觀看者），來源走 `Apply`（帶收錄者）；每筆分享記下 `SharedBy`（原本誰分享的，自由填）與 `RecordedBy`（實際收錄的人，程式庫填）。來源清單只在領域層定義一次。上傳只和上傳者打得開的最新版比。搜尋上限 100 份、候選依編號分批、每個版本只算一次。獨立預期模型 `knowledgetest`（字母表 GRABCMLTSU）在記憶體版跑 111,110 條歷史，十三種故意錯誤都抓得到。
  - 儲存：`internal/store` 的 PostgreSQL 版 Repository 與 `migrations/`，查詢逾時預設 5 秒，逾時回 503；同一套預期模型在 PostgreSQL 上跑長度 2（110 條）。遷移在檔頭宣告會不會破壞舊版。
  - 服務與登入：`cmd/server`、`internal/server`、`internal/auth`。群組變動 10 分鐘內生效（refresh token），登入中的狀態放在加密 cookie。設定錯值或缺值就拒絕啟動（`storage` 必須明寫）。錯誤對照表只有一張，每個請求與回應都對照 `api/openapi.yaml` 驗；每條讀取路由「看不到＝不存在」由路由表產生的測試比對。跨站讀取回 404，全站有 COOP、CSP 與禁止嵌入。
  - 開發與測試：本機 Casdoor 在 `deploy/dev/`；測試用登入提供者 `cmd/devidp` 只聽本機、只導回本機，正式伺服器不連進它（`cmd/server` 的測試檢查依賴樹）。
  - 前端：`web/`，型別與欄位限制由 `api/openapi.yaml` 產生；假資料只是固定回應，不實作規則，正式版建置時換成空殼。網址參數依頁分表、在 core 整理一次，釘版本的參數不合法就是 404。版本號一律用 API 給的可開清單算，不當連續整數。所有表單共用組字防護，離開前提示走路由器。Playwright（只用 Chromium，zh-TW、台北時區）跑假資料與真伺服器兩種模式。Windows 微軟注音已由負責人人工測過（2026-12-21，v0.2.0 前）；macOS 中文輸入法（Safari 與 Chrome）在公司主機上線後用正式網址測。
- 驗收 `node tools/verify.mjs` 約 2 到 4 分鐘（本機實測 137 到 279 秒，看機器忙不忙），目標是 4 分鐘內；開工時訂的兩分鐘，在加入資料庫與兩種瀏覽器測試後已不實際。CI（GitHub Actions）用 PostgreSQL 服務容器，瀏覽器在 CI 連系統函式庫一起裝。第一次實跑（2026-12-21，v0.2.0）紅了一個測試：CI 照 go.mod 的最低版本裝 Go 1.25.0，本機是 1.26.5，測試裡的 cookiejar 對 http 本機網址的 Secure cookie 處理不同。之後 Go 版本只在 `go.mod` 宣告一次（`go 1.26.5`），驗收主程式與 e2e 都設 `GOTOOLCHAIN=go<同一版>`，映像釘同一版，`tools/checks/goversion.mjs` 檢查各處一致。修好後第二次實跑紅在 pnpm：從根目錄經 corepack 呼叫（舊寫法是根目錄加 web 目錄參數）時，corepack 讀不到 `web/package.json` 宣告的版本，乾淨機器上改用最新版而被 pnpm 拒絕，本機因為 corepack 快取記著那一版才沒出事；現在程式與文件一律在 `web` 目錄裡呼叫，`tools/checks/web.mjs` 先驗 corepack 給的版本等於宣告的版本，並掃整個 repo 不准出現舊寫法。第三次實跑全綠（3 分 9 秒）。
- 已知取捨：身分提供者連不上時，該重新確認身分的人會收到「請稍後再試」（不登出，也不沿用舊的群組），提供者恢復後照常；提供者明確拒絕（停權、撤銷）才登出。版本號整份文件共用，看得出別組有版本。

## 已定案

- 第一版是網頁加 OIDC 登入，開發與測試用本機 podman 跑的 Casdoor 與假帳號。Discord 右鍵收錄排在 M3。
- 可見性：每次分享屬於一個群組，只有群組成員搜得到、打得開；觀看者的群組來自登入資訊。管理者可整份撤下。
- 前端 React、Vite、TypeScript、Ark UI（見 ADR-001）；pnpm 透過 corepack，版本與雜湊鎖在 `web/package.json`。
- 品牌：名稱、標誌、顏色與首頁文字由部署設定決定。repo 內是中性外觀，不放任何組織的名稱、網址或帳號。
- 只用合成資料。開發用的服務一律跑在本機 podman。
- 畫面走設計稿 C「分享脈絡」（負責人 2026-12-18 拍板）：搜尋寫成一句「誰、在哪、什麼時候分享的」，只露主要條件，更多條件展開成一列下拉篩選；文件頁用「第 1 版／第 2 版」按鈕切換版本；看不到的文件不放「申請權限」按鈕。設計稿在「Guildhall 第一版網頁設計稿」頁的 C 畫板。
- 群組顯示名稱由部署設定給，沒命名的就顯示 ID；來源是契約裡的固定清單，顯示文字由前端對照。

## 里程碑

| 里程碑 | 內容 |
|---|---|
| M1 | 規則改對（分享釘住版本、群組可見、狀態分開），出畫面設計稿 |
| M2 | 網頁版：登入、群組權限、收錄頁、搜尋與閱讀、固定版本連結、品牌設定、PostgreSQL |
| M3 | Discord 右鍵收錄；先在測試伺服器，再進組織試用 |
| M4 | NAS 白名單、簡報與試算表預覽、分割閱讀 |
| M5 | 物件儲存、Google 明確授權同步、備份還原演練 |

開工前要先做的（第二輪獨立審查提出，2026-12-18）：

- 公司試用前已完成（2026-12-19）：`storage: postgres` 時工作階段存在資料庫，重啟不登出、可以開多台；行為規格在 `internal/auth/sessiontest`，記憶體版與資料庫版跑同一套；資料庫裡工作階段 ID 只存雜湊、refresh token 加密，金鑰 `auth.session_key` 與 `login_state_key` 分開，多台的兩把金鑰都要一致。頁尾顯示品牌名與版本（讀 `/healthz`，建置時帶入 git tag）；之後只部署打了 tag 的 commit，每版在 `CHANGELOG.md` 記一段。
- 公司試用前已完成（2026-12-21）：權限對抗審查（結果見 `docs/acceptance.md`）的修正。搜尋在資料庫裡先確定版本看得到才比對文字（每個版本寫入時算好三字組指紋，取代全域的 trigram 索引），看不到的文件不影響花的時間；同一個工作階段在多台之間只由拿到 `SessionStore.Claim` 的一台向提供者重新確認；`claims_max_age` 不超過 1 小時，公開網站的回呼網址必須是本站的 https；同站台其他子網域的讀取也擋，加上 Cross-Origin-Resource-Policy 與 HSTS；`-revoke-subject` 強制登出（PostgreSQL 才有）；收錄者與登入者名稱用帳號名稱（Casdoor 的 `name`，使用者自己改不了），不用能自改的顯示名稱。
- 部署（負責人 2026-12-21 拍板）：公司現有的一台 Linux 主機用 compose 跑 Guildhall 與 PostgreSQL 兩個容器（podman 或 docker），掛在公司既有的反向代理後面、用公司的內網憑證；每天匯出資料庫到主機上另一顆備份硬碟、留 14 天（NAS 還沒串好，串好後換目錄），試用前演練一次還原。映像只從打了 tag 的 commit 建置（`node tools/image.mjs`）；冒煙測試 `node tools/image-smoke.mjs` 約 2 分鐘，不在驗收主程式裡。步驟與上線前清單在 `deploy/README.md`。原始碼正本在 GitHub（跑驗收），公司 GitLab 放一份鏡像，本機推一次同時送兩邊；GitLab 只在推上版本 tag 時建映像並推到該專案的映像庫（`.gitlab-ci.yml`，參數與 `tools/image.mjs` 相同，`tools/checks/gitlab-ci.mjs` 比對）。
- 部署方式改走公司平台（負責人 2026-12-21 拍板）：公司主機上的 k3s 由 ArgoCD 讀部署宣告的 repo 部署，資料庫用平台共用的 PostgreSQL（平台每晚匯出到備份硬碟），秘密放平台的秘密庫、以檔案掛進容器；登入不給 client secret，以 PKCE 公開用戶端登入（公司的身分提供者規定應用程式的 secret 不離開它的主機）。部署宣告與平台設定不在這個 repo。上面的 compose 與備份腳本留作沒有平台時的做法。
- 公司試用前還要：照 `deploy/README.md` 的上線前清單準備主機、反向代理、Casdoor 的回呼網址與備份硬碟（用 `lsblk` 確認是另一顆實體硬碟，備份腳本只分得出檔案系統）；打下一版 tag，讓公司 GitLab 建第一個映像（v0.2.0 那一顆沒有 GitLab 的建置設定）；主機若用 docker，第一次啟動就是 docker 引擎的實測（目前只在 podman 驗過）；上線後在正式網址用 macOS 中文輸入法（Safari 與 Chrome）試一次搜尋框，有問題修成 v0.2.1（負責人 2026-12-21 同意這個順序）。
- 之後再排：管理者撤下要手打編號、自己又看不到文件；等試用有人真的要撤時再改入口。
- M3 開工前：定好服務身分的形狀，也就是機器人代表哪位使用者收錄、權限只到收錄，並在 `port.go` 寫成規則。跨站防護只套在用 cookie 認證的請求。
- 資料量變大前：搜尋的成本現在隨「觀看者看得到的版本數」線性成長（3,000 個版本時稀有詞約 24 毫秒、連讀回文件 160 到 200 毫秒；推算約 60 萬個版本會碰到 5 秒上限，沒實灌）；超過時要把群組併進索引，存檔成本另外評估。0004、0005 建的 `pg_trgm` 已不再使用，留在遷移歷史裡（已套用的遷移不改）；沒有指紋的舊版本搜尋時讀全文，只讀看得到的。
- 資料量變大前：PostgreSQL 的搜尋欄位與索引照儲存層的量測結果調整；遷移只加不破，舊版遇到會破壞它的遷移才拒絕啟動。

## 分工與目錄負責

先把功能骨架做出來，再集中審程式碼與架構；不做文件審查循環。

| 工作 | 負責的目錄 |
|---|---|
| 負責人：規格、預期模型、介面、API 契約、CI、驗收主程式、整合 | `docs/`、`api/`、`internal/knowledge/port.go`、`internal/knowledge/knowledgetest/`、`internal/auth/sessiontest/`、`.github/`、`tools/verify.mjs` |
| 後端骨架與登入 | `cmd/server/`、`cmd/devidp/`、`internal/server/`、`internal/auth/`、`deploy/dev/`、`tools/checks/server.mjs`、`tools/checks/serverdb/` |
| 前端骨架 | `web/`、`tools/checks/web.mjs` |
| 領域實作（M1 期間也負責命令列與突變檢查） | `internal/knowledge/`（不含 `port.go` 與 `knowledgetest/`）、根目錄 `main.go` 與 `main_test.go`、`tools/mutation.mjs` |
| 儲存層 | `internal/store/`、`migrations/`、`tools/checks/store.mjs` |

## 共同規矩

- 只改自己負責的目錄；要動共用檔，先回報負責人。
- 兩個工作都可能加 Go 套件，`go.mod` 與 `go.sum` 的衝突由負責人在併回時處理。
- commit 前跑 `node tools/verify.mjs`，綠了才 commit。訊息用 Conventional Commits，繁體中文。
- 在自己的 worktree 與分支上只 commit 不推，由負責人接上 main 最新後快轉併入。
- 新的檢查放 `tools/checks/<名稱>.mjs`：從專案根目錄執行、失敗時以非 0 結束，驗收主程式會依檔名順序全部跑。
