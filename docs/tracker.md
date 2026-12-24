# Team Tracker：施工計畫

給接手的 Claude Code 對話看的。整理日期 2026-12-24，依據 Guildhall v0.3.0（`a1a969b`）。

**要做什麼**：在 Guildhall 裡加一個工單模組，名字叫 Team Tracker，取代團隊現在直接在 GitLab 介面上開 Bug 單和工作單的做法。先求能用，畫面之後再設計。

**怎麼做**：同一支程式、同一個資料庫、同一次登入。邊界切乾淨，以後要搬出去時只搬自己的資料夾和 `tracker_` 開頭的資料表。

**目前狀態**：任務 0 完成，任務 1 到 5 可以同時開。每完成一個任務，就把「任務總表」的狀態改掉。

---

## 開工前，負責人先看這三件

1. **這個 repo 是公開的。** 工單模組的程式碼會跟著公開。能接受才開工；不能接受就先把 repo 改成私有。不論哪一種，真實工單、人名、公司名稱和網址都不進 repo。
2. **誰可以用。** 要給一個或多個登入群組，部署時填。開發時用 `dev-org/everyone`，所以不會擋住開工。
3. **狀態流程還沒給團隊看過。** 內建的流程是依需求方雛形整理的預設值。之後改狀態只要改流程檔，不用改程式，所以也不會擋住開工。

---

## 怎麼開始

指令都在 repo 根目錄執行，寫法是 Windows PowerShell（macOS／Linux 把 `$env:E2E_PORT=5181;` 換成 `E2E_PORT=5181`）。

**第一步：把這份檔案存成 `docs/tracker.md`，commit 並推上 `main`。**

**第二步：開一個對話做任務 0。** 這個對話之後兼「負責人對話」，負責合併。

```powershell
claude --model opus --effort high "讀 AGENTS.md 和 docs/tracker.md，做任務 0。"
```

**第三步：任務 0 併進 `main` 並推上去之後，同時開這五個。** 每個各開一個終端機視窗。

```powershell
$env:E2E_PORT=5181; claude -w tracker-engine --model opus   --effort high   "讀 AGENTS.md 和 docs/tracker.md，做任務 1。"
$env:E2E_PORT=5182; claude -w tracker-store  --model opus   --effort high   "讀 AGENTS.md 和 docs/tracker.md，做任務 2。"
$env:E2E_PORT=5183; claude -w tracker-http   --model sonnet --effort high   "讀 AGENTS.md 和 docs/tracker.md，做任務 3。"
$env:E2E_PORT=5184; claude -w tracker-pages  --model sonnet --effort medium "讀 AGENTS.md 和 docs/tracker.md，做任務 4。"
$env:E2E_PORT=5185; claude -w tracker-ticket --model opus   --effort medium "讀 AGENTS.md 和 docs/tracker.md，做任務 5。"
```

**第四步：五個都併回來後，依序做 6、7、8。**

```powershell
$env:E2E_PORT=5186; claude -w tracker-e2e    --model opus  --effort high "讀 AGENTS.md 和 docs/tracker.md，做任務 6。"
$env:E2E_PORT=5187; claude -w tracker-review --model fable --effort high "讀 AGENTS.md 和 docs/tracker.md，做任務 7。只找問題，不修。"
claude --model opus --effort medium "讀 AGENTS.md 和 docs/tracker.md，做任務 8。打 tag 和改部署前都要先問我。"
```

三個容易踩到的地方：

- **任務 0 一定要先推上遠端再開第三步。** `claude -w` 預設從遠端的主分支開新的工作目錄，不是從本機的 `main`（[官方說明](https://code.claude.com/docs/en/worktrees)）。沒推的話，五個對話都看不到任務 0 的成果。
- **每個對話的 `E2E_PORT` 不能一樣。** 假資料的瀏覽器測試預設固定用 5174，而且不肯共用，兩個對話同時驗收會有一個失敗。
- **機器跑不動就先開 1、2、5。** 這三個最花時間。每個新工作目錄第一次驗收會各下載一次瀏覽器（約 130 MiB）。

在 Claude 桌面版開也可以：每個對話勾選獨立 worktree、選好模型和思考等級，貼引號裡的那句話，再加一句「驗收前先設環境變數 E2E_PORT=518x」。

---

## 任務總表

### 第一版：工單可以用

| # | 任務 | 模型 | 思考等級 | 什麼時候做 | 狀態 |
|---|---|---|---|---|---|
| 0 | 骨架與契約 | Opus 5.6 | high | 最先，單獨 | 完成（2026-12-24） |
| 1 | 規則與流程引擎 | Opus 5.6 | high | 0 之後，並行 | 未開始 |
| 2 | 資料庫儲存 | Opus 5.6 | high | 0 之後，並行 | 未開始 |
| 3 | HTTP 接口 | Sonnet 5.6 | high | 0 之後，並行 | 未開始 |
| 4 | 首頁、清單、開單、人員、通知 | Sonnet 5.6 | medium | 0 之後，並行 | 未開始 |
| 5 | 工單內頁 | Opus 5.6 | medium | 0 之後，並行 | 未開始 |
| 6 | 串起來、真瀏覽器走一遍 | Opus 5.6 | high | 1 到 5 都併回後 | 未開始 |
| 7 | 獨立審查，只找不修 | Fable 5.2 | high | 6 之後 | 未開始 |
| 8 | 發版與部署 | Opus 5.6 | medium | 最後，人在場 | 未開始 |

### 第二版：各自獨立，可以同時開

| # | 任務 | 模型 | 思考等級 | 狀態 |
|---|---|---|---|---|
| 9 | 日報與朝會 | Opus 5.6 | medium | 未開始 |
| 10 | 團隊總覽 | Sonnet 5.6 | medium | 未開始 |
| 11 | GitLab 舊單匯入 | Opus 5.6 | high | 未開始 |
| 12 | 流程設定畫面 | Opus 5.6 | high | 未開始 |
| 13 | Discord 通知 | Sonnet 5.6 | high | 未開始 |
| 14 | 畫面重新設計 | Opus 5.6 | high | 未開始 |

### 為什麼這樣配

| 判斷 | 配法 |
|---|---|
| 做錯了別人會跟著錯，或錯了很難發現（契約、規則、並行寫入、匯入） | Opus，high |
| 範圍清楚，但漏一種情況就是漏洞（接口的每一種拒絕） | Sonnet，high |
| 範圍清楚，錯了看畫面就知道（清單、表單） | Sonnet，medium |
| 畫面互動多，要自己拿主意（工單內頁） | Opus，medium |
| 換一個沒寫過這份程式的模型來挑錯 | Fable，high |

依據是官方的[模型設定](https://code.claude.com/docs/en/model-config)與[模型總覽](https://platform.claude.com/docs/en/models/overview)（2026-12-24 查）：medium 適合範圍清楚的日常功能，high 適合驗證重要、容易漏掉邊界的工作，xhigh 與 max 更貴而且報酬遞減，所以這裡都不用當預設。

- **Fable 不在任何方案的預設裡，可能要另外付使用額度。** 不想用就把任務 7 換成 `--model opus --effort xhigh`，但一定要開新對話，不要沿用寫程式的那個。
- **卡住時先升思考等級，再換模型。** 同一個問題修兩次還沒過，就 `/effort xhigh`；還是不行再把失敗紀錄交給新對話。
- 對話中可以用 `/model`、`/effort` 看目前的設定。環境變數 `CLAUDE_CODE_EFFORT_LEVEL` 會蓋過指令上的等級，先確認沒設。

---

## 每個對話都要守的事

AGENTS.md 的規定照舊，這裡只寫這個模組多出來的。

1. **只改自己任務列出的檔案。** 要動別的檔案，或覺得契約、規則、資料表有錯，停下來在回報裡寫清楚，由負責人對話改。
2. **工單模組不匯入 `internal/knowledge`，反過來也不行。** 兩邊要互相參照就用網址。
3. **完成前**：接上最新的 `main`（`git rebase main`），從根目錄跑 `node tools/verify.mjs`，綠了才 commit。開發途中只跑自己那幾個測試就好，完整驗收一次要幾分鐘。
4. **commit 後不推。** 回報四件事：改了什麼、驗收指令與結束碼、試過哪些會失敗的情況、還有什麼沒驗。
5. 文件和程式不一致時以程式為準，並把這份文件改對。

**負責人對話怎麼合併**：任務回報完成後看過差異，`git merge --ff-only worktree-tracker-<名稱>`，推上 `main`，更新任務總表。合不進去就請那個對話再 rebase 一次並重跑驗收。1 到 5 誰先好就先併，順序沒有關係。

**和其他進行中的 Guildhall 工作會撞到的檔案**：`server.go`、`config.go`、`library.go`、`cmd/server/main.go`、`router.tsx`、`Layout.tsx`、`CHANGELOG.md`、遷移編號。這些只有任務 0、6、8 會改。別的工作先用掉 0010 的話，任務 0 改用下一個空號。

---

## 已經定案的設計

### 程式放哪裡

| 位置 | 內容 | 誰寫 |
|---|---|---|
| `internal/tracker/port.go` | 規則說明、型別、`Service` 與 `Repository` 介面 | 0 |
| `internal/tracker/default_flow.json` | 預設流程，編進程式 | 0 |
| `internal/tracker/{flow,service,memory}.go` | 流程引擎、規則、記憶體版儲存 | 1 |
| `internal/tracker/trackertest/` | `model.go` 預期模型；`repository.go` 儲存一致性測試 | 1；2 |
| `internal/store/tracker*.go` | PostgreSQL 版儲存 | 2 |
| `migrations/0010_tracker.sql` | 資料表 | 0 |
| `api/tracker.yaml` | 接口契約，和 `openapi.yaml` 分開 | 0 |
| `internal/server/tracker*.go` | 路由、錯誤對照 | 3 |
| `web/src/api/tracker/` | 請求層與假資料 | 0；假資料分給 4、5 |
| `web/src/features/tracker/` | 頁面 | 4、5 |

契約獨立一份，是因為現有的契約測試要求 `openapi.yaml` 與路由完全一致、每個狀態碼都走過。分開之後，現有檔案和測試不必動，五個任務也不必搶同一份檔案。

### 開關

```yaml
tracker: # 整段不寫就不啟用：路由不註冊，選單不出現
  groups: [example-org/everyone] # 這些群組的成員才能用
  # flow_file: /etc/guildhall/tracker-flow.json # 選填；不寫用內建流程
```

比照現有的 `discord` 區段。設定寫錯就拒絕啟動，和其他設定一致。出事時把這一段拿掉重新部署，Guildhall 其他功能照常，工單資料留在資料庫。

`GET /api/me` 多一個布林值 `tracker`：有開這個功能、而且這個人能用時才是 `true`，前端靠它決定要不要顯示選單。

### 規則

規則一到二十九都在 `internal/tracker/port.go` 的檔頭，編號和這份文件提到的「規則 N」相同；要改規則就改那裡。

任務 0 寫規則時，原計畫沒寫清楚的地方定成這樣：

- 開單算進入第一個狀態，所以會發通知（新 Bug 會通知全體 QA）。
- 只改欄位、沒換狀態時不發通知。改派負責人時，新負責人只會在首頁看到那張單。
- 每種類型有自己的欄位（`FieldsOf`）：重現步驟、實際與預期結果、等級、發現與修正版本只有 Bug 有，完成條件只有改善需求與工作任務有。
- 首頁的「等我驗收」只放「我就是驗收人」的單；驗收人空缺而輪到管理職的，放在「輪到我處理」。
- 更新時間是最後一筆歷程的時間，留言和附件也算，而且不會倒退。
- 已結束的單連附件也不能加減。
- 什麼都沒改的修改算成功，不留紀錄。
- 找編號時，已結束的單也找得到。

### 第一版不做

日報、總覽、匯入舊單、流程設定畫面、Discord 通知、@提及、編輯或刪除留言、遊戲化。前五項在第二版。

---

## 第一版的任務

### 任務 0：骨架與契約（完成）

後面五個任務要知道的：

- **還沒做的地方都標了「任務 N」**：Go 的空殼回 `errUnbuilt`，路由回 501，前端是空頁。把自己那一份換成真的，標記就拿掉。
- **`Repository` 每次寫入就是一個交易**，把工單、歷程、通知一起收下；規則全部在 `Service`。時間一律截到微秒，和資料庫存的一樣。
- **`Service` 給的是看的人看得懂的東西**（`Row`、`Detail`、`EventView`）：狀態與按鈕已經是名稱，人已經是顯示名稱。HTTP 層只轉成 JSON。
- **誰能用只有一處決定**：後端是 `Server.trackerVisitor`，前端是 `TrackerLayout`。
- **前端**：請求走 `useApi().tracker`，查詢的 key 用 `trackerKey`，共用元件在 `parts.tsx`，代碼對中文在 `core/tracker/labels.ts`，長度上限與清單在 `core/tracker/contract.gen.ts`。頁首的通知是 `HeaderNotices.tsx`，`Layout.tsx` 已經掛好，任務 4 只要填內容。清單頁的網址參數已經整理好（`core/tracker/listQuery.ts`）。
- **契約與 `port.go` 重複的清單和長度上限**由 `internal/server/tracker_test.go` 比對，只改一邊會紅。

`port.go`、`parts.tsx` 的函式簽名與契約要改時，由負責人對話改並通知大家。

### 任務 1：規則與流程引擎

Opus 5.6／high。工作目錄 `tracker-engine`，埠 5181。

**可以改**：`internal/tracker/{flow,service,memory}.go` 和它們的測試、`internal/tracker/trackertest/model.go`、`tools/checks/tracker.mjs`。

**目標**：`port.go` 的規則全部成真，用記憶體版儲存就能跑完整個流程。

**做法**：

1. 先寫預期模型並單獨 commit，再寫實作。模型從完整歷程回頭推「現在是什麼狀態、誰能做什麼、輪到誰、該有哪些通知」，不能呼叫受測的程式，也不能讀流程檔來決定答案；預設流程的期望值用手寫的表。
2. 流程檔讀取與檢查，再做動作、修改、首頁分類、通知。
3. `Service` 回傳工單時，連同「這個人現在能做的動作」和「能改的欄位」。開單時能填和必填的欄位也由後端給（`createFields`、`createNeeds`）。前端只照著顯示，不自己判斷。
4. `tools/checks/tracker.mjs` 比照 `tools/mutation.mjs`，故意改壞至少八處，每一處都要被模型抓到。至少包含：拿掉驗收人不等於負責人、讓負責人能按通過、忽略 `rev`、通知發給做動作的人自己、停用的人仍能指派、必填檢查早於套用欄位。

**完成條件**：每個狀態 × 每種身分 × 每個動作都有明確預期；壞掉的流程檔（到不了的狀態、死路、繞過驗收、刪掉使用中的狀態）逐一被拒絕，訊息說得出是哪一條。

### 任務 2：資料庫儲存

Opus 5.6／high。工作目錄 `tracker-store`，埠 5182。

**可以改**：`internal/store/tracker*.go`、`internal/tracker/trackertest/repository.go`、`tools/checks/store.mjs` 裡和工單有關的部分。

**目標**：PostgreSQL 版的 `Repository`，和記憶體版行為相同。

**做法**：

1. 先寫 `repository.go`：一套對任何 `Repository` 都能跑的測試。任務 1 的記憶體版還沒併進來時，只對 PostgreSQL 跑。
2. 沿用現有的連線池、語句逾時和 `ErrTimeout`。手寫 SQL，不加套件。
3. `rev` 用一句 `UPDATE … WHERE id = $1 AND rev = $2` 判斷，不要先讀再寫。
4. 清單用「更新時間 + 編號」當游標翻頁，不用 `OFFSET`。清單和工單查詢不讀附件內容。
5. 關鍵字查標題與內文，第一版用 `ILIKE` 就好，記得跳脫 `%`、`_` 和反斜線。

**完成條件**：

- 二十個同時送出、帶同一個 `rev` 的修改，只有一個成功，歷程只多一筆。
- 寫歷程或通知失敗時，工單也沒變。
- 灌 20,000 張合成工單，首頁和清單的查詢都用得到索引，把實測時間寫進回報。

**注意**：資料表已由任務 0 放好。覺得要加欄位或索引就回報，不要自己改遷移檔。

### 任務 3：HTTP 接口

Sonnet 5.6／high。工作目錄 `tracker-http`，埠 5183。

**可以改**：`internal/server/tracker*.go`（含測試）。

**目標**：`api/tracker.yaml` 的每個操作都能用。這一層只做轉換：讀請求、呼叫 `Service`、寫回應，不放規則。

**做法**：

1. 用現有的 `handle` 註冊，拿到登入檢查和同源檢查。工單有自己的錯誤對照表，不要用 `errors.go` 那張，也不要沿用它的 `op`。
2. 真的 `Service` 還沒併進來，測試裡放一個照劇本回答的假 `Service`，讓每一種錯誤都走得到。
3. 契約測試比照 `contract_test.go`，對象換成 `tracker.yaml`：路由與契約雙向一致、每個請求與回應都合契約、每種 `reason` 都出現過。
4. 請求本文限制大小，不認得的欄位拒絕。
5. 附件下載回伺服器自己判斷的類型，加上 `nosniff`、`Content-Security-Policy: sandbox`、`Cache-Control: private, no-store`；影片支援分段讀取（`http.ServeContent`）。

**完成條件**：沒登入 401、不在群組 404、沒開功能 404、停用 403、跨站寫入 403，都有測試；超過 8 MiB 和假冒副檔名的檔案被拒絕。

### 任務 4：首頁、清單、開單、人員、通知

Sonnet 5.6／medium。工作目錄 `tracker-pages`，埠 5184。

**可以改**：`web/src/features/tracker/` 裡除了工單內頁以外的檔案、`web/src/core/tracker/`（清單與篩選）、`web/src/api/tracker/fakeLists.ts`、`web/e2e/fake/tracker-pages.spec.ts`。`parts.tsx` 可以改外觀，不改用法。

**目標**：打開 Team Tracker 就知道現在該做什麼，而且能很快開一張單。

**畫面**：

- **首頁**：三個清單，順序是輪到我處理、等我驗收、等別人。每列有編號、標題、狀態、等級、輪到誰、期限。直接列出工單，不要只放數字。空的清單寫一句現在沒有事。
- **清單**：關鍵字、類型、分類、等級、負責人、版本篩選，條件存在網址上可以分享；載入更多。
- **開單**：先選類型，再填欄位，欄位跟著類型變。Bug 要有重現步驟、實際結果、預期結果、發現版本。可以貼上或拖放截圖。開完直接到那張單。
- **人員**：名單、角色、顯示名稱、停用。能改的人才看得到入口。
- **通知**：頁首的未讀數和清單，點了就到那張單並標成已讀。

**做法**：用現有的 `ui` 元件和 `theme.css` 變數，不加新套件，不另外做一套色彩。樣式放自己的 `.module.css`。頁面之後會重新設計，所以把資料整理放在 `core/tracker`，畫面只管排版。

**完成條件**：中文輸入法組字時按 Enter 不會送出；離開沒存的表單會提醒；手機寬度能用；假資料的瀏覽器測試走過開單、篩選、讀通知。

**注意**：網站的 CSP 不允許 `blob:` 圖片，截圖預覽要用 `data:` 或先上傳。開單時附件要等工單建立後才能傳，傳失敗要留在畫面上讓人重試，不能讓人以為單沒開成。

### 任務 5：工單內頁

Opus 5.6／medium。工作目錄 `tracker-ticket`，埠 5185。

**可以改**：`web/src/features/tracker/TicketPage.tsx` 和它專用的檔案、`web/src/core/tracker/`（草稿、衝突合併；檔名以 `ticket` 開頭）、`web/src/api/tracker/fakeTicket.ts`、`web/e2e/fake/tracker-ticket.spec.ts`。

**目標**：一張單從開到結案都在這頁完成。

**畫面**：

- 最上面一句話說明現在輪到誰、要做什麼，旁邊就是這個人能按的按鈕。按鈕完全照 `actions`，沒有就不顯示。
- 左邊是內容、附件和時間軸，右邊是欄位。回覆框要容易找到，不能只在很長的頁面最底下。
- 狀態只顯示中文名稱。紅色只留給真的需要注意的事。

**做法**：

1. 按下動作時，如果 `needs` 還缺東西，就在原地展開要填的欄位，填完一起送。
2. 收到 409 `conflict` 時重新載入，保留使用者打的字，指出哪些欄位被別人改了，讓他看過再送。
3. 沒送出的留言和說明暫存在瀏覽器，依工單和登入者分開，送出後清掉。`localStorage` 可能不能用，讀寫都要能失敗。
4. 貼上或拖放圖片就上傳並顯示在時間軸；影片可以直接播。

**完成條件**：假資料的瀏覽器測試走過：缺必填時展開欄位、衝突後文字還在、沒有權限時沒有按鈕、貼圖、中文輸入法。鍵盤可以完成所有操作。

### 任務 6：串起來

Opus 5.6／high。工作目錄 `tracker-e2e`，埠 5186。1 到 5 都併回 `main` 之後才開始。

**可以改**：工單模組的所有檔案、`web/e2e/real/`、`tools/checks/`、`deploy/dev/`、文件。

**目標**：在真伺服器、真資料庫、真瀏覽器上走完整個流程。

**做這些**：

1. 本機與測試設定打開 `tracker`。`web/e2e/real/` 加工單故事，用現有的四個開發帳號：dave 把 carol 設成 QA；alice 回報 Bug；carol 認證並指派 bob；bob 修正送驗；carol 退回一次、再通過；alice 看到通知；bob 試著驗收自己的單，沒有按鈕，直接呼叫接口也被拒絕。
2. 任務 1 的預期模型在 PostgreSQL 版上也跑一遍。
3. `tools/checks/server.mjs` 加：沒開功能是 404、重啟後資料還在。
4. 兩個分頁同時改同一張單，後送的那個看到衝突、文字還在。
5. 用 `pg_dump -t 'tracker_*'` 倒出來，還原到空資料庫，筆數相同。這是「以後搬得走」的證明。
6. 用瀏覽器看過每一頁，修掉明顯不順的地方，不重新設計。

**完成條件**：驗收全綠，並列出還沒驗的事。

### 任務 7：獨立審查

Fable 5.2／high，或 Opus 5.6／xhigh。工作目錄 `tracker-review`，埠 5187。一定要新對話。

**可以改**：只能新增會失敗的測試，不改程式。

**目標**：假設上面每一步都有錯，把錯找出來。

**照這個順序找**：

1. 繞過驗收：負責人有沒有任何辦法讓自己的單變成完成？換人、換角色、改流程檔、重開、同時送出都試。
2. 權限：不在群組、停用、登入過期的人，還能讀到或寫入什麼？附件網址呢？
3. 資料：同時修改、交易中斷、資料庫逾時後重送，會不會少歷程、重複通知或覆蓋別人的修改？
4. 附件：假冒類型、超大檔、奇怪檔名、直接打開網址，會不會在本站執行內容？
5. 邊界：工單模組壞掉或流程檔寫錯時，Guildhall 原本的功能會不會跟著壞？
6. 流程檔：能不能寫出一份檢查會過、實際卻卡死的流程？

**回報**：每個問題寫嚴重程度、重現步驟、會失敗的測試、影響誰。沒問題的項目也要寫試了什麼。結果記進 `docs/acceptance.md`。修正由負責人對話做，嚴重的修完才能進任務 8。

### 任務 8：發版與部署

Opus 5.6／medium。在主工作目錄做，**人要在場**。打 tag、推映像、改部署宣告之前都要先問。

1. `CHANGELOG.md` 加一段，版本號用下一個（預計 v0.4.0）。寫明多一個遷移、不破壞舊版、預設不啟用。
2. 確認要打 tag 的 commit 在 GitHub Actions 全綠，再推 tag，等 GitLab 建好映像並印出 digest。
3. **先只換版本，不開功能。** 改部署宣告的 digest，確認 `/healthz` 是新版、登入和找文件正常。
4. **再開功能。** 部署宣告加上 `tracker` 區段。開之前先確認部署方式會等新的起來才停舊的；如果不是，設定寫錯會讓整個網站停擺，要先在本機用同一份設定啟動過。
5. 第一個管理者登入，打開 Team Tracker。請大家各登入一次，再到人員頁設角色。沒登入過的人不能被指派。
6. 開一張真的單，走完一輪。

**退回**：功能有問題就拿掉 `tracker` 區段重新部署；整版有問題就換回舊的 digest，這次的遷移不破壞舊版。兩種做法工單資料都會留著。

**還沒查證**：部署宣告在另一個 repo，寫這份計畫時沒有看過。第 4 點的部署方式要在這時候確認。

---

## 第二版的任務

第一版上線後再開。每個任務都從規則、資料表、接口做到畫面，彼此不相依。開工前由負責人對話先做三件事：排好各自的遷移編號、在 `tracker.yaml` 留好各自的區塊、把下面的摘要補成和第一版一樣細的任務說明。

### 任務 9：日報與朝會（Opus 5.6／medium）

每人每天一份，日期以 Asia/Taipei 計。

- 出勤：出席、缺席朝會、休假。出席和缺席都要寫昨日成果和今日計畫，休假可以不寫。
- 工作狀況：正常、有風險、卡住。後兩種一定要寫阻礙，可以指定誰來幫忙，送出後通知他。
- 草稿只有本人看得到。每段最多 2,000 字。改過之後保留第一次送出的時間。
- 可以連結工單，但不會改變工單狀態。
- 朝會畫面左邊是人、右邊是內容；有風險和卡住的排最前面，還沒交的看得出來。

### 任務 10：團隊總覽（Sonnet 5.6／medium）

每個人手上有什麼、卡在哪個分類多久、哪些快到期或已過期。只讀現有資料，不加資料表。

### 任務 11：GitLab 舊單匯入（Opus 5.6／high）

做成管理者執行的指令，不是網頁功能。

- 先試跑只出報告：幾張、對不到的人、對不到的標籤、太大的附件。確認後才寫入。
- 來源與編號記在 `source`、`source_ref`，重跑不會重複。
- 對不到或沒登入過的人先建成停用的人員，之後能對到本人。
- 已結案的單、留言和附件也要帶過來。舊的編號要查得到。
- 權杖只從環境變數或檔案讀。測試用合成的回應，真實資料不進 repo。

### 任務 12：流程設定畫面（Opus 5.6／high）

讓管理者在網頁上改狀態名稱、按鈕、誰能按、必填什麼。沿用任務 1 的檢查；規則 17 不開放修改。存成新版本，看得到誰改了什麼，能退回上一版；發布前列出哪些工單會受影響。

### 任務 13：Discord 通知（Sonnet 5.6／high）

把 `turn` 通知也送到 Discord，沿用現有的帳號連結；沒連結的人只收站內通知。Discord 連不上時不能影響工單存檔。先等 Guildhall 的 Discord 收錄接過真的 Discord 再做。

### 任務 14：畫面重新設計（Opus 5.6／high）

以需求方的雛形為基準重新設計，先出設計稿給人看過再寫程式。沿用雛形的「目前需要做什麼」欄、送驗按鈕、開單三步驟、朝會左右版面；改掉內頁太長、中英文狀態名並列、說明文字和色塊太多。雛形截圖放 `.local/`，不進版控。

---

## 這份計畫驗過什麼、沒驗什麼

**驗過**（2026-12-24）：

- 預設流程：沒有到不了的狀態、沒有死路，輪到的人都有動作可按，完成都經過驗收。
- 資料表：接在現有九個遷移之後，在 PostgreSQL 16 的空資料庫上能依序套用；灌 20,000 張合成工單後，用 `pg_dump -t 'tracker_*'` 搬到另一個資料庫，筆數相同，編號能接續。
- 接口契約：能用專案鎖定的 `openapi-typescript` 7.13.0 產生型別，並通過嚴格型別檢查；Go 端的契約測試套件讀得進去。
- 文中提到的現有檔案和測試，都對過 `a1a969b`。

**沒驗**：

- 正式環境用的 PostgreSQL 版本。
- 部署宣告的 repo。
- 流程細節和權限規則還沒給團隊看過。

---

## 附錄

原本的三份附錄已經是檔案，以檔案為準：

- 預設流程：`internal/tracker/default_flow.json`。`who` 可以寫參與身分（`reporter`、`assignee`、`reviewer`）、角色（`member`、`qa`、`pm`、`producer`、`admin`）或 `manager`（三種管理職）。
- 資料表：`migrations/0010_tracker.sql`。比原附錄多一個 `(kind, state)` 索引，給「輪到全體 QA」與「輪到管理職」的查詢用。
- 接口契約：`api/tracker.yaml`。比原附錄多一個 `turn`（輪到誰、是不是我），首頁、清單與內頁都要顯示它，而前端不自己判斷。附件被拒絕時看狀態碼：413 太大、415 類型不收、409 已經 20 個。
