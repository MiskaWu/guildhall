# 本機開發環境（僅限本機）

用 rootless podman 跑測試版 Casdoor 當 OIDC 提供者，搭配合成的組織、帳號與群組。
這裡所有帳密與金鑰都是本機假值，**不要用在任何共用或正式環境**。

需要：`podman`、`curl`、`jq`（`smoke.sh` 用）。不想裝這些、或在 CI 跑，改用下面的 devidp。映像 `docker.io/casbin/casdoor:2.404.0`，資料用 SQLite，放在具名 volume，不另起資料庫。

## 起、停

```bash
deploy/dev/casdoor.sh up       # 起（第一次會拉映像），等到可用才返回
deploy/dev/casdoor.sh status   # 看狀態
deploy/dev/casdoor.sh logs     # 看紀錄
deploy/dev/casdoor.sh down     # 停並移除容器，資料保留
deploy/dev/casdoor.sh reset    # 連資料一起清掉；下次 up 會重新匯入 init_data.json
```

Casdoor 只綁 `127.0.0.1:8000`（要換埠：`CASDOOR_PORT=8001`，並把 `server.dev.yaml` 的 `issuer` 改成同一個埠）。
改了 `init_data.json` 後要先 `reset` 再 `up` 才會生效（這次新增了管理者群組與 `:5173` 的回呼網址，舊資料要 reset）。

## 跑 Guildhall：兩種用法

改狀態的請求（POST、PUT…）要帶 `Origin`，而且必須等於後端設定的 `public_url`，否則回 403。
瀏覽器實際連的網址不同，`public_url` 就不同，所以有兩份設定，**挑一份，別混用**：

| 用法 | 啟動 | 瀏覽器開 | 設定檔 |
|---|---|---|---|
| A　直接連後端（前端用建置結果，或只測 API） | `go run ./cmd/server -config deploy/dev/server.dev.yaml` | <http://localhost:8080> | `public_url: http://localhost:8080` |
| B　前端 Vite dev server 代理到後端 | 先 `go run ./cmd/server -config deploy/dev/server.dev-vite.yaml`，再 `VITE_API_MODE=real corepack pnpm --dir web dev` | <http://localhost:5173> | `public_url: http://localhost:5173` |

用法 B 時，瀏覽器連的是 Vite（`:5173`），Vite 把 `/api` 與 `/auth` 原樣轉給後端（`:8080`），
`Origin: http://localhost:5173` 也原樣帶過去，所以後端要認 `:5173`。代理不改寫 Origin；改寫會讓這道檢查形同虛設。
兩份設定只差 `public_url`（`redirect_url` 由它推出，兩個回呼網址都已登記在 Casdoor 的應用程式裡）。

網址一律用 `localhost`，不要換成 `127.0.0.1`：issuer、redirect URL 與 Origin 都是 `localhost`，混用會讓 cookie 與 Origin 對不上。

## 資料從哪來

開發設定的 `seed: deploy/dev/seed/events.json` 會在啟動時把四份合成文件灌進記憶體儲存：
升星規則（企劃組，兩個版本）、配色參考（美術組）、新人手冊（全體）。alice 看得到升星規則與手冊，bob 看得到配色與手冊。
記憶體儲存重啟就清空，所以每次啟動資料都是同一份乾淨的起點。

- **`storage` 必須明寫**：`memory`（記憶體，重啟就沒了，只給開發；可搭 `seed`）或 `postgres`（要設 `database.url`，啟動時自動建表，不准設 `seed`，而且必須有工作階段金鑰 `auth.session_key*`，見下方「設定的啟動規則」）。沒寫、寫錯、或和 `database.url`／`seed` 搭錯都拒絕啟動，不會默默退回記憶體。
- 想換成自己的資料：複製 `deploy/dev/seed/` 改檔案，格式與 `testdata/demo.json` 相同（先 `grant`，再一筆一筆 `capture`；群組要寫成 Casdoor 發出的值，例如 `dev-org/planning`）。
- 上傳、撤下都在記憶體裡，重啟後消失。
- **來源只收固定清單** `discord`、`nas`、`drive`、`other`：清單只在領域層定義一份（`knowledge.Sources()`），契約的 `Source` 照抄，測試逐項比對。上傳不在清單裡回 422（要完全相符，大小寫不同也不行），搜尋時回 400（搜尋不分大小寫）；seed 檔裡的來源也要在清單內（測試會檢查）。
- **收錄者**：每一筆分享都記下「誰收錄的」（`recordedBy`：`subject` 與顯示名稱），由伺服器依登入身分填，不從請求來；`sharedBy` 只是收錄者自己說的「原本是誰分享的」，可以填別人的名字，但改不了收錄者。上傳成功時伺服器紀錄會寫下收錄者的 `subject`（欄位 `recorder`），事後查得到。seed 檔的收錄者固定是 `seed`（顯示名稱「種子資料」）。
- **品牌色**：`branding.colors` 只收 `primary` 與 `accent`，格式 `#RRGGBB`；其他鍵或格式不對都拒絕啟動。其他顏色（含深色模式）由前端推導。
- **群組的顯示名稱由部署決定**：設定檔的 `groups: [{id, name}]`（兩份開發設定都已照 `init_data.json` 的群組顯示名稱寫好，管理群組也命名）。
  `/api/me` 的群組與每筆分享的群組都以 `{id, name}` 送出；設定沒命名的群組，名稱就等於 ID。上傳與篩選仍然只認 ID，顯示名稱不能當群組用。

## 不開瀏覽器，走一遍完整的故事

```bash
deploy/dev/smoke.sh                                          # 用法 A
ORIGIN=http://localhost:5173 deploy/dev/smoke.sh bob         # 後端用 server.dev-vite.yaml 啟動時
```

它分兩段，每一步都檢查預期的狀態碼，有任何一步不符就以非零結束，最後印「全部通過」：

1. 登入與登出：登入前 401、登入、`/api/me` 帶出群組與 admin、跨站登出被擋（403）、登出、再 401。
2. 知識庫：alice（企劃組）上傳一份企劃文件；bob（美術組）搜不到、開啟得 404，且兩種 404（看不到、不存在）的本文一模一樣；
   bob 對這份看不到的文件補傳得 404、版本數不變；alice（非管理者）撤下得 403；dave（管理者）撤下後，alice 搜不到、打不開、也不能補傳；dave 恢復後 alice 又看得到、bob 仍看不到。

每次執行用一個新的比對字串，所以重跑、或和種子資料並存都不會互相干擾。

## 不用 Casdoor：假登入服務 devidp

`cmd/devidp` 是只給開發與測試用的假登入服務（OIDC），不需要 podman、不驗密碼，編好就能跑，端對端測試與 CI 用它。
它的預設值就是上面 Casdoor 的設定：聽 `127.0.0.1:8000`、issuer 是 `http://localhost:8000`、client id／secret 相同、
帳號與群組同上表（測試會檢查兩邊一致），所以**後端的設定檔不用改**，二選一啟動即可：

```bash
go run ./cmd/devidp                                          # 取代 deploy/dev/casdoor.sh up，埠 8000
go run ./cmd/server -config deploy/dev/server.dev.yaml       # 與用 Casdoor 時完全相同
```

瀏覽器登入時會看到一頁帳號清單，點一個就以他的身分登入。程式（不開瀏覽器）則在登入網址加 `login_hint=<帳號>`，`deploy/dev/login.mjs` 就是這樣做的。

和 Casdoor 的差別：不驗密碼、沒有單一登入的記憶（每次登入都要再選一次）、金鑰每次啟動重新產生（重啟後舊的登入失效）、
只接受導回本機網址，且**只允許聽本機位址**（`-listen 0.0.0.0:…` 會拒絕啟動）。要確認和真的 Casdoor 相容時仍用 `smoke.sh`。
`cmd/server` 不連結它，這由 `cmd/server` 的測試檢查依賴樹。

前端的 Playwright 對真伺服器跑的做法，只看 `web/e2e/README.md`（那裡是唯一的說明）。

## 合成資料

組織 `dev-org`，應用程式 `guildhall-dev`（client id `guildhall-dev-client`，client secret `dev-only-client-secret-not-a-real-secret`），
redirect URL `http://localhost:8080/auth/callback` 與 `http://localhost:5173/auth/callback`。

| 帳號 | 密碼 | 群組 | `/api/me` 的 admin |
|---|---|---|---|
| alice | dev-password | 全體、企劃組 | false |
| bob | dev-password | 全體、美術組 | false |
| carol | dev-password | 全體、企劃組、美術組 | false |
| dave | dev-password | 全體、管理者 | true |

Casdoor 的 ID token 用 `groups` claim 放群組，值是 `<組織>/<群組名>`，例如 `dev-org/planning`
（`everyone` 全體、`planning` 企劃組、`art` 美術組、`guildhall-admins` 管理者）。
換成 Entra 之後值與 claim 名稱由 `auth.groups_claim` 決定，領域層只把群組當成不透明的字串比對。

管理者群組 `dev-org/guildhall-admins`（設定檔的 `admin_groups`）專屬於管理、只有 dave，不和任何內容群組共用；
測「某組的人不是管理者」時用 alice、bob、carol。

群組或停權的變動最遲 10 分鐘（`auth.claims_max_age`）內生效：server 會用 refresh token 向 Casdoor 重新確認。
想在本機快速看到效果，把設定檔的 `auth.claims_max_age` 暫時改成 `10s`，再到 Casdoor 管理介面改使用者的群組。

Casdoor 管理介面 <http://localhost:8000>：預設管理員 `built-in/admin`，密碼 `123`（Casdoor 內建預設，僅限本機）。

## 設定的啟動規則（給部署的人）

設定有錯或缺值會直接拒絕啟動，每一條都有反例測試。非本機（不是 localhost、127.0.0.1、::1）的網站另外有更嚴的要求：

- `public_url` 只能是 `https://主機` 或 `https://主機:非預設埠`：不能帶路徑、結尾斜線、查詢、帳密，也不能寫 `:443`；不是本機的網址不能用 http。
- `storage` 不能是 `memory`（重啟資料全沒），要用 `postgres`。
- `auth.issuer` 不是本機就必須是 https。
- `auth.login_state_key` 有設的話至少 32 個位元組（例如 `openssl rand -base64 32`）；不設就每次啟動隨機產生。
- 工作階段金鑰（`storage: postgres` 時必填）：登入的工作階段存在資料庫裡，重啟後同一個 cookie 仍是登入狀態；refresh token 用這把金鑰加密後才存，金鑰不在資料庫裡。來源和 `client_secret` 一樣有三種、只能設一個：`auth.session_key_env`（環境變數名稱）、`auth.session_key_file`（檔案路徑，內容去掉頭尾空白），或直接寫 `auth.session_key`（只有本機開發准）。至少 32 個位元組（例如 `openssl rand -base64 32`），**不能和 `auth.login_state_key` 相同**（兩把金鑰各管各的）。`storage: memory` 時寫了就拒絕啟動，記憶體裡的工作階段用不到金鑰。**兩台伺服器共用同一個資料庫時，兩台的這把金鑰都要一致**，不然一台寫的工作階段另一台解不開，使用者會隨機被登出（紀錄會有一行「工作階段的 refresh token 解不開」）。換金鑰等於讓所有人重新登入，資料不受影響。兩台之間 `auth.login_state_key` 也建議設成一致，否則登入從一台開始、回呼落在另一台就會失敗。
- `listen` 必須明寫（例如 `127.0.0.1:8080` 只聽本機、`:8080` 聽所有網卡），沒寫就拒絕啟動，不會默默聽所有網卡。
- `branding.logo_file` 指向部署者提供的標誌圖檔（png、svg、webp、jpg；上限 1 MiB）。伺服器在固定路徑 `/branding/logo.<副檔名>` 送出它，`/api/branding` 的 `logoUrl` 就是那個路徑，沒設是 `null`。檔案不存在、副檔名不在清單或內容不是那種格式都拒絕啟動。舊的 `logo_url` 已移除（頁面的 CSP 只載入本站的圖片，外部網址會被擋成空白），寫了會拒絕啟動並提示改用 `logo_file`。
- `database.connect_timeout`（例如 `30s`，預設 30 秒）是啟動時連上資料庫並完成遷移的時間上限；超過就以非 0 結束並說「連不上」。連線之前紀錄會先寫一行正在連哪一台（只有主機與埠，沒有密碼）。啟動紀錄也會列出管理者群組：`admin_groups` 若寫成一般內容群組，那個群組的所有成員都會變成管理者，伺服器分不出來，請在紀錄裡核對。
- `client_secret` 不准寫在設定檔，也不准用本專案公開的開發用值；改用 `auth.client_secret_env`（環境變數名稱）或 `auth.client_secret_file`（檔案路徑，內容去掉頭尾空白）。三種來源只能設一個。本機開發可以照舊寫在設定檔。

## 疑難排解

- 回呼出現「登入失敗」：看 server 的紀錄，原因在 `reason` 欄位（登入用 cookie 無效或過期、nonce 不符、token 驗證失敗、提供者沒發 refresh token 等）。
- 寫入（POST、PUT）全部回 403：`public_url` 與瀏覽器實際的網址不同，確認用的是上表對應的那份設定。
- 重啟 server 後被登出：`storage: memory` 的工作階段放在記憶體，重啟就沒了，這是預期的。`storage: postgres` 不該被登出；若還是被登出，看紀錄有沒有「工作階段的 refresh token 解不開」：有就是 `auth.session_key` 換過，或兩台伺服器的金鑰不一致。
- 登出後再登入又自動進去同一個帳號：這是 Casdoor 自己的單一登入還在。要換帳號，先到 Casdoor 管理介面登出，或把登入網址加 `?prompt=login`（server 會轉送給 Casdoor；Casdoor 是否照辦還沒實測）。
- `StartLdapServer() failed ... permission denied`：Casdoor 想開 389 埠被 rootless 擋下，與登入無關，可忽略。
- 啟動就失敗並說 `storage` 的事：照訊息改。開發用 `storage: memory` 加 `seed`，正式用 `storage: postgres` 加 `database.url`。
- 上傳回 413：檔案超過 8 MiB；回 503 並帶 `Retry-After`：同一份文件同時有太多人寫入，稍後重試。
