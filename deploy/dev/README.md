# 本機開發環境（僅限本機）

用 rootless podman 跑測試版 Casdoor 當 OIDC 提供者，搭配合成的組織、帳號與群組。
這裡所有帳密與金鑰都是本機假值，**不要用在任何共用或正式環境**。

需要：`podman`、`curl`、`jq`（`smoke.sh` 用）。映像 `docker.io/casbin/casdoor:2.404.0`，資料用 SQLite，放在具名 volume，不另起資料庫。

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

不開瀏覽器、直接走一遍登入（登入前 401、登入、`/api/me` 帶出群組與 admin、跨站登出被擋、登出、再 401）：

```bash
deploy/dev/smoke.sh bob                                      # 用法 A
ORIGIN=http://localhost:5173 deploy/dev/smoke.sh bob         # 後端用 server.dev-vite.yaml 啟動時
```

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

## 疑難排解

- 回呼出現「登入失敗」：看 server 的紀錄，原因在 `reason` 欄位（登入用 cookie 無效或過期、nonce 不符、token 驗證失敗、提供者沒發 refresh token 等）。
- 寫入（POST、PUT）全部回 403：`public_url` 與瀏覽器實際的網址不同，確認用的是上表對應的那份設定。
- 重啟 server 後被登出：工作階段放在記憶體，重啟就沒了，這是預期的。
- 登出後再登入又自動進去同一個帳號：這是 Casdoor 自己的單一登入還在。要換帳號，先到 Casdoor 管理介面登出，或把登入網址加 `?prompt=login`（server 會轉送給 Casdoor；Casdoor 是否照辦還沒實測）。
- `StartLdapServer() failed ... permission denied`：Casdoor 想開 389 埠被 rootless 擋下，與登入無關，可忽略。
