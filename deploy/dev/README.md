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
改了 `init_data.json` 後要先 `reset` 再 `up` 才會生效。

## 跑 Guildhall

```bash
go run ./cmd/server -config deploy/dev/server.dev.yaml
```

瀏覽器開 <http://localhost:8080/auth/login> 會導向 Casdoor 登入頁，登入後回到 Guildhall。
網址一律用 `localhost`，不要換成 `127.0.0.1`：issuer 與 redirect URL 都是 `localhost`，混用會讓 cookie 與 issuer 對不上。

不開瀏覽器、直接走一遍登入（登入前 401、登入、`/api/me` 帶出群組與 admin、跨站登出被擋、登出、再 401）：

```bash
deploy/dev/smoke.sh bob
```

## 合成資料

組織 `dev-org`，應用程式 `guildhall-dev`（client id `guildhall-dev-client`，client secret `dev-only-client-secret-not-a-real-secret`），
redirect URL `http://localhost:8080/auth/callback`。

| 帳號 | 密碼 | 群組 |
|---|---|---|
| alice | dev-password | 全體、企劃組 |
| bob | dev-password | 全體、美術組 |
| carol | dev-password | 全體、企劃組、美術組 |
| dave | dev-password | 全體 |

Casdoor 的 ID token 用 `groups` claim 放群組，值是 `<組織>/<群組名>`，例如 `dev-org/planning`
（群組名：`everyone` 全體、`planning` 企劃組、`art` 美術組）。所以開發時 Viewer 的群組長這樣；
換成 Entra 之後值與 claim 名稱由 `auth.groups_claim` 決定，領域層只把群組當成不透明的字串比對。

`admin_groups` 設成 `dev-org/planning`，所以 alice 與 carol 的 `/api/me` 會有 `admin: true`，bob 與 dave 是 false。

Casdoor 管理介面 <http://localhost:8000>：預設管理員 `built-in/admin`，密碼 `123`（Casdoor 內建預設，僅限本機）。

## 疑難排解

- 回呼出現「登入失敗」：看 server 的紀錄，原因在 `reason` 欄位（state 與 cookie 不符、nonce 不符、token 驗證失敗等）。
- 登出後再登入又自動進去同一個帳號：這是 Casdoor 自己的單一登入還在。要換帳號，先到 Casdoor 管理介面登出，或把登入網址加 `?prompt=login`（server 會轉送給 Casdoor；Casdoor 是否照辦還沒實測）。
- `StartLdapServer() failed ... permission denied`：Casdoor 想開 389 埠被 rootless 擋下，與登入無關，可忽略。
