# Guildhall　團隊內部服務平台

2026-12-18 · 0.1 · 單機開發版

Guildhall（公會大廳）是團隊共用的服務入口。第一個模組 [Knowledge](internal/knowledge/) 負責文件搜尋、閱讀與留存。

現階段採用單一儲存庫與模組化單體。先交付 Knowledge 的 P0～P2。專案、工具和行政等服務有具體需求時再加入，各自維護領域規則。已有的 GitLab 與 NAS 可透過連結或 API 整合。

## 第一個模組 Knowledge

第一個使用情境是「小明上個月在 Discord 分享的升星規格，原連結失效了，我能找回當時的內容嗎？」本版讓開發者用合成資料跑完整個情境。只接受操作者確認過的本機清單。沒有連線任何組織帳號或讀取聊天紀錄。

## 三分鐘試跑

使用 Go 1.25 以上，在專案根目錄執行。無需安裝第三方套件。命令列以管理者身分使用，看得到所有群組。第一次使用空白資料檔，重做範例時在每條指令的點號之後加上 `-db .local/demo2.json` 並使用新檔名。

```sh
go run . apply testdata/demo.json
go run . search -by 小明
go run . search -by 小明 -q 營地
go run . search -q "升星 HERO_07" -by 小明 -source discord -from 2026-11-01 -to 2026-11-30
go run . read hero
go run . read hero 1
go run . export hero 1 .local/hero-v1.md
```

清單裡小明在 Discord 分享的是第 1 版，小芳之後在 NAS 分享的是第 2 版。前三條搜尋預期如下：

- 限定小明，找到一筆分享，釘住第 1 版，摘要是「需要 8 枚碎片」。
- 限定小明再搜「營地」，`Docs` 是空陣列 `[]`。「營地」只出現在第 2 版，而小明沒有分享過第 2 版。
- 輸出是 `Docs`（文件清單）加 `Truncated`（符合的文件是否多過 `-limit`，預設與上限都是 100 份）。這份文件的 `Latest` 是 2、`Missing` 是 true：文件最新到第 2 版，來源已失效，保留最後一次成功收錄的副本。

`read hero` 印出第 2 版（12 枚），`read hero 1` 印出第 1 版（8 枚）。匯出不會覆蓋既有檔案，內容與 `testdata/v1.md` 逐位元組相同。

```sh
go run . apply testdata/revoke.json
go run . search -q HERO_07
go run . read hero 1
go run . apply testdata/late.json
```

撤權後搜尋的 `Docs` 是空陣列，`read` 回報 `not found`，`late.json` 是撤權前排程的收錄，會以 `unavailable or expired grant` 失敗。已下載的檔案仍在使用者手上。

## 收錄與儲存

- 依照 [demo.json](testdata/demo.json) 新建自己的清單。檔案要在清單所在目錄內。只用自己審核過的事件，清單含有授權操作。ID 由操作者指定，代表同一份邏輯文件。
- 收錄事件的 `Group` 必填，所有字串必須是 UTF-8 且不含 NUL，文件編號只能用英數與 `.` `_` `~` `:` `-`（最長 200 字），是這次分享的群組：只有該群組的成員（和管理者）看得到這筆分享，也只能打開分享釘住的那幾版。`Source` 與 `Date`（YYYY-MM-DD）同樣必填。
- 初始沒有權限。grant 讓該文件可讀，revoke 停用，連同標題、摘要與所有版本對所有人隱藏。每次授權狀態實際改變時 Epoch 加一；撤下的文件可以再授權。capture 和 missing 要附上排程當時的 Epoch。第一輪為 1，撤權再授權後為 3，舊 Epoch 的工作會被拒絕。
- capture 保存當次原始位元組、SHA-256 和抽取文字，並記下一筆分享，釘住這次收錄的版本。與最新版內容、標題、作者都相同時不增加版本，分享釘住最新版；與更早的版本相同則視為新版本。完全相同的分享只記一次。
- 搜尋一次比對一筆分享：篩選條件與關鍵字都對著那筆分享釘住的版本，不會拿別筆分享或最新版湊合。
- missing 是顯式來源失效事件，保留最後一次成功的副本，結果上標示 `Missing`。撤權後再授權、而文件已有版本時，標示 `Restored`，表示保留的歷史待組織重新確認。這是待確認的組織政策假設。下一次成功的 capture 兩者都清除。匯入失敗會取消整批，沒有自動偵測外部刪檔。
- UTF-8 Markdown、純文字、CSV 和部分 PPTX、XLSX 可建立索引，單檔上限 8 MiB，抽取文字上限 24 MiB。只做大小寫無關、以空白分詞的 AND 子字串搜尋。Office 讀取投影片文字、共享字串和部分儲存格快取值，不計算公式。XML 檔序號不保證是簡報頁碼或工作表名稱。可能含隱藏工作表或投影片。正式上線前需確認索引範圍與完整原檔權限。
- 本機 JSON 位於 `.local/catalog.json`，記錄通過規則的每一筆事件（含原始位元組），每次執行重播一遍重建狀態。原文可還原，未加密。單人、單程序、單寫入者使用，不提供使用者層級隔離、密鑰管理、硬碟故障備份或並行同步保證。不要放機密文件、放上共享磁碟或直接對外提供。範例和測試使用虛構人名及合成資料。

## 驗收

安裝 Go 1.25 以上和 Node 24，於專案根目錄執行。

```sh
node tools/verify.mjs
```

工具會檢查 Go 格式、靜態分析、完整模型、落檔與讀寫、Office 片段、TypeScript 連結，以及兩個故意注入的錯誤。Go 測試事件保存在 `.local/acceptance.jsonl`，完整結果以整條指令的結束碼為準。工具清除局部重播條件，將測試暫存放到專案下。詳見 [模型與 AI 驗收](docs/acceptance.md)。GitHub Actions 在推送到 main 與每個 PR 執行同一條完整指令，含突變檢查；失敗時保留 Go 測試事件檔 7 天。

## 下一步

現況、里程碑、分工與目錄負責人寫在 [現況與下一步](docs/status.md)。架構沿用 [ADR-001](docs/ADR-001.md)。現有 Go 領域程式不依賴框架；前端目前只有 [連結函式](web/src/core/target.mts) 與測試。匯入測試用到的 ADR 保留決策原文。

## 授權

MIT，見 [LICENSE](LICENSE)。
