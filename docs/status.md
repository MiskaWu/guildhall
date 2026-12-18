# 現況與下一步

更新：2026-12-18。這是唯一的交接文件，內容過時就直接改這份。

## 現況

- M1 骨架已併進 main，各自能跑、還沒接在一起：
  - 領域規則：`internal/knowledge` 照 `port.go` 實作，獨立預期模型 `knowledgetest` 列舉 137,256 條歷史全過，六個故意錯誤都抓得到；命令列改用新介面。
  - 儲存：`internal/store` 的 PostgreSQL 版 Repository 與 `migrations/`；同一套預期模型在 PostgreSQL 上跑長度 3（399 條歷史）。
  - 服務與登入：`cmd/server`、`internal/server`、`internal/auth`，本機 Casdoor 在 `deploy/dev/`；知識路由還沒掛上（登入後回 404）。
  - 前端：`web/`，型別由 `api/openapi.yaml` 產生，只用假資料測過。
- 驗收 `node tools/verify.mjs` 約 3 到 4 分鐘（本機在高負載下實測 208 與 241 秒；最慢的是 PostgreSQL 上的預期模型，約 40 到 90 秒）。CI 用 PostgreSQL 服務容器。
- 下一步：程式碼與架構審查（進行中）、畫面方向等負責人挑、接著整合（把 Library 與 PostgreSQL 掛進服務、前端接真後端、Playwright 端到端）。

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
