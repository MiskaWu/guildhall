# Guildhall　團隊內部服務平台

2026-12-18 · 0.1 · 單機開發版

Guildhall（公會大廳）是團隊共用的服務入口。第一個模組 [Knowledge](internal/knowledge/) 負責文件搜尋、閱讀與留存。

現階段採用單一儲存庫與模組化單體。先交付 Knowledge 的 P0～P2。專案、工具和行政等服務有具體需求時再加入，各自維護領域規則。已有的 GitLab 與 NAS 可透過連結或 API 整合。

## 第一個模組 Knowledge

第一個使用情境是「小明上個月在 Discord 分享的升星規格，原連結失效了，我能找回當時的內容嗎？」本版讓開發者用合成資料跑完整個情境。只接受操作者確認過的本機清單。沒有連線任何組織帳號或讀取聊天紀錄。

## 三分鐘試跑

使用 Go 1.25 以上，在專案根目錄執行。無需安裝第三方套件。第一次使用空白資料檔，重做範例時在每條指令的點號之後加上相同的 `-db .local/demo2.json` 並使用新檔名。整批歷史事件重播會再次經過舊版，可能增加版本數。

```sh
go run . apply testdata/demo.json
go run . search -q "升星 HERO_07" -by 小明 -source discord -from 2026-11-01 -to 2026-11-30
go run . read hero
go run . read hero 1
go run . export hero 1 .local/hero-v1.md
```

預期只出現一份文件，分享者小明、作者企劃甲。來源已失效，標記 stale。最後一次收錄的規則需要 12 枚碎片，第 1 版需要 8 枚。匯出不會覆蓋既有檔案。搜尋條件要命中同一筆分享，不能把小明的 Discord 分享和小芳的 NAS 紀錄拼在一起。搜尋命中顯示最新副本，分享日期不代表版本日期。

```sh
go run . apply docs/import.json
go run . search -q "Ark UI"
go run . apply testdata/revoke.json
go run . search -q HERO_07
go run . read hero 1
go run . apply testdata/late.json
```

最後一次搜尋應為空陣列，最後兩條指令預期會失敗。撤權後 CLI 拒絕讀取與舊授權下排程的寫入。已下載的檔案仍在使用者手上。

## 收錄與儲存

- 依照 [demo.json](testdata/demo.json) 新建自己的清單。檔案要在清單所在目錄內。只用自己審核過的事件，清單含有授權操作。ID 由操作者指定，代表同一份邏輯文件。
- 初始沒有權限。grant 讓該文件可讀，revoke 停用。每次授權狀態實際改變時 Epoch 加一。capture 和 missing 要附上排程當時的 Epoch。第一輪為 1，撤權再授權後為 3。重新授權涵蓋全部舊版，會標記待重新確認。這是待確認的組織政策假設。
- capture 保存當次原始位元組、SHA-256 和抽取文字。連續相同內容、標題與作者不增加版本。回到更早內容視為新版本。missing 是顯式來源失效事件，目前按文件紀錄最後一次同步狀態。匯入失敗會取消整批，沒有自動偵測外部刪檔。
- UTF-8 Markdown、純文字、CSV 和部分 PPTX、XLSX 可建立索引，單檔上限 8 MiB。只做大小寫無關、以空白分詞的 AND 子字串搜尋。Office 讀取投影片文字、共享字串和部分儲存格快取值，不計算公式。XML 檔序號不保證是簡報頁碼或工作表名稱。可能含隱藏工作表或投影片。正式上線前需確認索引範圍與完整原檔權限。
- 本機 JSON 位於 `.local/catalog.json`，原文可還原，未加密。單人、單程序、單寫入者使用，不提供使用者層級隔離、密鑰管理、硬碟故障備份或並行同步保證。不要放機密文件、放上共享磁碟或直接對外提供。範例和測試使用虛構人名及合成資料。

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
