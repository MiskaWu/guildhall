# 現況與下一步

更新：2026-12-18。這是唯一的交接文件，內容過時就直接改這份。

## 現況

- M1 骨架已併進 main，並依第一次程式碼審查改過（介面第二版）；服務已掛上知識路由，前端還只對假資料跑過：
  - 領域規則：`internal/knowledge` 照 `port.go` 實作。登入者走 `Upload`（帶觀看者），來源走 `Apply`；搜尋上限 100 份、候選依編號分批；讀取不帶全文。獨立預期模型 `knowledgetest`（字母表 GRABCMLTSU）在記憶體版跑 111,110 條歷史，十種故意錯誤都抓得到。
  - 儲存：`internal/store` 的 PostgreSQL 版 Repository 與 `migrations/`，查詢逾時預設 5 秒；同一套預期模型在 PostgreSQL 上跑長度 2（110 條）。
  - 服務與登入：`cmd/server`、`internal/server`、`internal/auth`，本機 Casdoor 在 `deploy/dev/`。群組變動 10 分鐘內生效（refresh token），登入中的狀態放在加密 cookie。知識路由已掛上：錯誤對照表只有一張，每個請求與回應都對照 `api/openapi.yaml` 驗；記憶體儲存可載入 `deploy/dev/seed/` 的合成資料。
  - 前端：`web/`，型別由 `api/openapi.yaml` 產生；假資料只是固定回應，不實作規則。Playwright（只用 Chromium）在假資料模式跑 16 條，含組字中的 Enter 與 Escape；Windows 微軟注音與 macOS 中文輸入法上線前要人工各複測一次。
- 驗收 `node tools/verify.mjs` 約 2 到 4 分鐘（本機實測 110 到 235 秒，看機器忙不忙）。CI 用 PostgreSQL 服務容器，瀏覽器在 CI 連系統函式庫一起裝。
- 進行中：服務實連 PostgreSQL 跑完整情境、讓 Playwright 能對真服務跑（需要不上線的測試用登入提供者）。
- 等負責人：畫面方向（設計稿三版）。
- 已知取捨：身分提供者連續 10 分鐘以上連不到時，所有人會被登出（安全優先）。版本號整份文件共用，看得出別組有版本。

## 已定案

- 第一版是網頁加 OIDC 登入，開發與測試用本機 podman 跑的 Casdoor 與假帳號。Discord 右鍵收錄排在 M3。
- 可見性：每次分享屬於一個群組，只有群組成員搜得到、打得開；觀看者的群組來自登入資訊。管理者可整份撤下。
- 前端 React、Vite、TypeScript、Ark UI（見 ADR-001）；pnpm 透過 corepack，版本與雜湊鎖在 `web/package.json`。
- 品牌：名稱、標誌、顏色與首頁文字由部署設定決定。repo 內是中性外觀，不放任何組織的名稱、網址或帳號。
- 只用合成資料。開發用的服務一律跑在本機 podman。

## 里程碑

| 里程碑 | 內容 |
|---|---|
| M1 | 規則改對（分享釘住版本、群組可見、狀態分開），出畫面設計稿 |
| M2 | 網頁版：登入、群組權限、收錄頁、搜尋與閱讀、固定版本連結、品牌設定、PostgreSQL |
| M3 | Discord 右鍵收錄；先在測試伺服器，再進組織試用 |
| M4 | NAS 白名單、簡報與試算表預覽、分割閱讀 |
| M5 | 物件儲存、Google 明確授權同步、備份還原演練 |

## 分工與目錄負責

先把功能骨架做出來，再集中審程式碼與架構；不做文件審查循環。

| 工作 | 負責的目錄 |
|---|---|
| 負責人：規格、預期模型、介面、API 契約、CI、驗收主程式、整合 | `docs/`、`api/`、`internal/knowledge/port.go`、`internal/knowledge/knowledgetest/`、`.github/`、`tools/verify.mjs` |
| 後端骨架與登入 | `cmd/server/`、`internal/server/`、`internal/auth/`、`deploy/dev/`、`tools/checks/server.mjs` |
| 前端骨架 | `web/`、`tools/checks/web.mjs` |
| 領域實作（M1 期間也負責命令列與突變檢查） | `internal/knowledge/`（不含 `port.go` 與 `knowledgetest/`）、根目錄 `main.go` 與 `main_test.go`、`tools/mutation.mjs` |
| 儲存層 | `internal/store/`、`migrations/`、`tools/checks/store.mjs` |

## 共同規矩

- 只改自己負責的目錄；要動共用檔，先回報負責人。
- 兩個工作都可能加 Go 套件，`go.mod` 與 `go.sum` 的衝突由負責人在併回時處理。
- commit 前跑 `node tools/verify.mjs`，綠了才 commit。訊息用 Conventional Commits，繁體中文。
- 在自己的 worktree 與分支上只 commit 不推，由負責人接上 main 最新後快轉併入。
- 新的檢查放 `tools/checks/<名稱>.mjs`：從專案根目錄執行、失敗時以非 0 結束，驗收主程式會依檔名順序全部跑。
