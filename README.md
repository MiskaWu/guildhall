# Guildhall　團隊內部服務平台

2026-12-18 · 0.1 · 開發版

Guildhall（公會大廳）是團隊共用的服務入口。第一個模組 [Knowledge](internal/knowledge/) 用「誰分享的、在哪、什麼時候」找回分享當時的那一版文件。

現階段是單一儲存庫的模組化單體：Go 伺服器（OIDC 登入、PostgreSQL）加 React 網頁。其他服務有具體需求時再加入，各自維護領域規則。

## 第一個模組 Knowledge

第一個使用情境是「小明上個月在 Discord 分享的升星規格，原連結失效了，我能找回當時的內容嗎？」登入的人可以貼上 Google 文件的連結或上傳檔案來收錄，每次收錄記下一筆分享：給哪個群組、誰分享的、在哪、哪一天，並釘住那一版。之後用這幾個條件搜尋，打開的就是當時那一版，固定連結永遠指向它。只有群組成員看得到；管理者可以整份撤下。

repo 內只放合成資料與本機假帳號，品牌（名稱、標誌、主色與首頁文字）由部署設定決定。

## 在本機跑起來

需要 Go（版本只寫在 go.mod 一處；主機的 Go 版本不同時，驗收會自動下載那一版）、Node 24 以上（pnpm 透過 corepack）與 rootless podman。步驟、測試用帳號與兩種啟動方式寫在 [本機開發環境](deploy/dev/README.md)：

- 不想起 Casdoor：用 `cmd/devidp`（只聽本機的測試用登入服務，帳號與群組和開發設定相同，正式伺服器不會連進它）。
- 想照真的登入流程跑：`deploy/dev/casdoor.sh up` 起本機 Casdoor。
- `deploy/dev/smoke.sh` 不開瀏覽器走一遍完整故事：alice 上傳、bob 看不到、管理者撤下。

## 命令列

命令列直接讀寫本機檔 `.local/catalog.json`，以管理者身分使用，看得到所有群組。每次 `apply` 都要說明是誰收錄的：`-recorder-subject` 必填，`-recorder-name` 選填。第一次使用空白資料檔；重做範例時在 `.` 之後加上 `-db .local/demo2.json` 並換新檔名。舊格式的本機檔會被拒絕，刪掉重建即可。

```sh
go run . apply -recorder-subject me -recorder-name 我 testdata/demo.json
go run . search -by 小明
go run . search -by 小明 -q 營地
go run . search -q "升星 HERO_07" -by 小明 -source discord -from 2026-11-01 -to 2026-11-30
go run . read hero
go run . read hero 1
go run . export hero 1 .local/hero-v1.md
```

清單裡小明在 Discord 分享的是第 1 版，小芳之後在 NAS 分享的是第 2 版：

- 限定小明，找到一筆分享，釘住第 1 版，摘要是「需要 8 枚碎片」，`RecordedBy` 是 `me`。
- 限定小明再搜「營地」，`Docs` 是空陣列：「營地」只出現在第 2 版，而小明沒有分享過第 2 版。
- 這份文件的 `Latest` 是 2、`Missing` 是 true：最新到第 2 版，來源已失效，保留最後一次成功收錄的副本。

`read hero` 印出第 2 版（12 枚），`read hero 1` 印出第 1 版（8 枚）。匯出不會覆蓋既有檔案，內容與 `testdata/v1.md` 逐位元組相同。

```sh
go run . apply -recorder-subject me testdata/revoke.json
go run . search -q HERO_07
go run . read hero 1
go run . apply -recorder-subject me testdata/late.json
```

撤權後搜尋的 `Docs` 是空陣列，`read` 回報 `not found`；`late.json` 是撤權前排程的收錄，會以 `unavailable or expired grant` 失敗。

## 規則摘要

完整規則寫在 [port.go](internal/knowledge/port.go) 開頭，那份是唯一定義；這裡只摘要。

- 每筆分享屬於一個群組：只有群組成員（和管理者）看得到這筆分享，也只能打開分享釘住的那幾版。版本號整份文件共用，所以看得出中間有別組的版本，這是已接受的取捨。
- 收錄時與最新版內容、標題、作者都相同就不增版，分享釘住最新版。登入者上傳時，「最新版」指他自己打得開的最新版，所以收據不會透露別組的版本內容。
- 每筆分享記下兩個人：`SharedBy` 是收錄的人說的「原本誰分享的」，可自由填，幫別人上傳時忘了填也能事後在文件頁更正（收錄的人和管理者才行）；`RecordedBy` 是實際收錄的人，由伺服器從登入身分填，表單改不了。
- 來源只有 `discord`、`nas`、`drive`、`other`，在領域層定義一次，API 契約照抄。
- 搜尋一次比對一筆分享：篩選條件與關鍵字都對著那筆分享釘住的版本，不拿別筆分享或最新版湊合。最多回 100 份文件。
- 「不存在」與「看不到」的回應完全相同。撤下的文件連標題、摘要與所有版本都對所有人隱藏，位元組保留。
- 來源回報失效（missing）時保留最後一次成功的副本並標示；撤下後再授權、而文件已有版本時標示待確認。這兩個標示與「最後確認時間」是整份文件的狀態，看得到的人看到的都一樣。
- UTF-8 Markdown、純文字、CSV 與部分 PPTX、XLSX 可建立索引，單檔上限 8 MiB，抽取文字上限 24 MiB。只做大小寫無關、以空白分詞的 AND 子字串搜尋。

## 驗收

```sh
node tools/verify.mjs
```

一條指令跑完 Go 格式與靜態分析、Go 測試（含獨立預期模型）、故意注入錯誤的突變檢查，再依序跑 `tools/checks/` 下的伺服器、儲存與前端檢查：真的伺服器在記憶體與 PostgreSQL 上各走一遍完整故事，前端跑單元測試、假資料與真伺服器兩種瀏覽器測試。結果以整條指令的結束碼為準，本機約 2 到 4 分鐘。做法與範圍見 [模型與 AI 驗收](docs/acceptance.md)。GitHub Actions 在推送到 main 與每個 PR 跑同一條指令。

## 下一步

現況、里程碑、分工與目錄負責人寫在 [現況與下一步](docs/status.md)。架構見 [ADR-001](docs/ADR-001.md)，HTTP 契約見 [api/openapi.yaml](api/openapi.yaml)。

## 授權

MIT，見 [LICENSE](LICENSE)。
