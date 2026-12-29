# 部署

這份文件寫公司試用的部署：**同一台 Linux 主機**跑 Guildhall 與 PostgreSQL 兩個容器（compose），掛在公司既有的反向代理後面（HTTPS 在代理那邊結束，代理到 Guildhall 走主機內部），
每天把資料庫匯出到主機上**另一顆實體硬碟**，保留 14 天；上線前演練一次還原。容器引擎 podman 與 docker 都可以。
文件與範例裡的主機名稱、網域、路徑都是範例值（`example.invalid`、`/mnt/backup/guildhall`），換成你們自己的，不寫死任何真的名稱。本機開發看 [dev/README.md](dev/README.md)。

| 檔案 | 用途 |
|---|---|
| [Containerfile](Containerfile) | 映像（由 `node tools/image.mjs` 建） |
| [compose.yaml](compose.yaml)、[compose.env.example](compose.env.example) | Guildhall 與 PostgreSQL 的 compose 檔與它的變數 |
| [config.example.yaml](config.example.yaml) | Guildhall 的設定檔範本 |
| [nginx.example.conf](nginx.example.conf) | 反向代理的 nginx 範例 |
| [backup.sh](backup.sh)、[systemd/](systemd/) | 每日備份腳本與 systemd timer 範例 |
| [restore-drill.sh](restore-drill.sh) | 還原演練腳本 |

## 上線前清單

寫給公司的資訊人員與負責人。逐項做完、勾掉，再開放使用者。

### 1. 主機要有什麼

- [ ] Linux 主機一台，有 systemd；主機時間用 NTP 校準（登入的 token 與 cookie 都看時間）。
- [ ] 容器引擎二選一：**podman**（實測 5.7，加上 docker-compose 外掛 2.40，`podman compose` 會自己呼叫它）或 **docker**（Compose v2）。rootless podman 與 root 的 docker 都可以，金鑰檔的權限做法不同（見「金鑰檔」）。
- [ ] 腳本要用的基本工具：`bash`、`jq`、`curl`、coreutils。不需要 python。
- [ ] 磁碟：資料庫放在系統碟（具名 volume），容量依文件量估（單一文件上限 8 MiB，原始檔與搜尋用的文字各存一份）；備份放在**另一顆實體硬碟**，容量至少是一份匯出的 15 倍（保留 14 天加一份餘裕）。
- [ ] 這台主機連得到身分提供者（Casdoor）的 issuer 網址（Guildhall 在伺服器端向它做探索、換 token）。**若 Casdoor 的憑證是公司內網 CA 簽的**，要讓容器信任那個 CA：把 CA 憑證檔（PEM，要含必要的根憑證）放在主機上，
  在 `compose.yaml` 的 `guildhall` 服務下加兩行：`environment: {SSL_CERT_FILE: /etc/ssl/company-ca.pem}` 與 `volumes:` 多一項 `/path/to/company-ca.pem:/etc/ssl/company-ca.pem:ro`
  （Go 會讀 `SSL_CERT_FILE`；它取代系統預設的信任清單，所以這份檔要涵蓋 Casdoor 用到的所有根憑證）。沒做這項，登入時紀錄會出現 `x509: certificate signed by unknown authority`。

### 2. 反向代理

- [ ] 用 [nginx.example.conf](nginx.example.conf) 當起點（用 nginx 1.29 檢查過語法；`http2 on;` 需要 1.25.1 以上，舊版改成 `listen 443 ssl http2;`）：
  把 `server_name` 換成 `public_url` 的主機，`ssl_certificate` 與 `ssl_certificate_key` 換成公司內網憑證，`proxy_pass` 保持 `http://127.0.0.1:8080`（compose 只把 Guildhall 綁在本機）。
- [ ] 轉送、標頭、上傳大小與逾時的要求看下面「反向代理」一節。**HSTS 由 Guildhall 送，代理不要再加。**
- [ ] 防火牆：只開代理的 80、443 給內網；Guildhall 的 8080 與 PostgreSQL 的 5432 不對外（compose 已經不開，防火牆再擋一次）。

### 3. Casdoor 要登記什麼

- [ ] 在 Casdoor 為 Guildhall 建一個應用程式，**回呼網址（Redirect URLs）**登記 `https://<public_url 的主機>/auth/callback`（例如 `https://guildhall.example.invalid/auth/callback`）。要和 `public_url` 同源、https，一個字都不能差。
- [ ] 應用程式的授權類型要有 `authorization_code` 與 `refresh_token`（沒有 refresh token，伺服器每次登入都會拒絕，因為它要靠 refresh token 定期重新確認群組與停權；Casdoor 3.128 沒勾 `refresh_token` 也照發，登入會成功，過了 `claims_max_age`（預設 10 分鐘）才被登出）。Token 格式用 JWT。
  refresh token 的有效時間不要短於 2 天：開放從 Discord 收錄之後，伺服器每天替每個帳號連結確認一次，兩次之間就過期的話，同事會常常被要求重新連結。
- [ ] 記下 client id 與 client secret：client id 寫進設定檔，client secret 放金鑰檔 `client_secret`。
- [ ] ID token 要帶 `groups`（群組 ID 的陣列，格式與設定檔 `admin_groups`、`groups` 的 ID 完全一致）與 `name`（帳號）。**`auth.name_claim` 不要設成 `displayName`**（使用者能自己改，會被拿來冒充）。
- [ ] 建好之後用一個測試帳號確認 ID token 的內容（群組、`name`）。

### 4. 備份硬碟要掛在哪

- [ ] 主機上**另一顆實體硬碟**（不是系統碟，也不是系統碟的另一個分割區）掛在固定的路徑，例如 `/mnt/backup`，並在 `/etc/fstab` 用 UUID 掛載，開機自動掛上；備份目錄是它底下的子目錄，例如 `/mnt/backup/guildhall`。
- [ ] 目錄的擁有者是跑備份的使用者（root 的 docker 用 root；rootless podman 用該使用者），權限 `0700`。
- [ ] 備份腳本會檢查備份目錄和資料庫資料不在同一個檔案系統上，在同一個就拒絕（見「備份」）。**這比對的是檔案系統，不是實體硬碟**：同一顆硬碟的兩個分割區會被當成不同檔案系統而放行，所以掛上之後用 `lsblk` 確認它真的是另一顆。
- [ ] **之後的項目：NAS。** 負責人決定 NAS 串好之後只要換目錄（把 NAS 掛在主機上，`--dir` 指到掛載點）；腳本與 timer 不用改。見「備份」一節的限制。

### 5. 金鑰檔、設定檔與變數

- [ ] 建一個只有部署者進得去的目錄（例如 `/etc/guildhall/secrets`，`0700`），放四個檔案，內容各一行（結尾的換行不算）：`db_password`（資料庫密碼，不要以空白開頭或結尾）、`session_key` 與 `login_state_key`（各自用 `openssl rand -base64 32` 產生，兩個值不能相同）、`client_secret`（Casdoor 給的）。
- [ ] 從 [config.example.yaml](config.example.yaml) 複製成設定檔（例如 `/etc/guildhall/config.yaml`），改 `public_url`、`admin_groups`、`groups`、`auth.issuer`、`auth.client_id`。**設定檔裡沒有任何秘密**（密碼與金鑰都在上面四個檔案），權限 `0644` 即可，也可以放進版控；公開網站把它們直接寫進設定檔，伺服器會拒絕啟動。單台不需要 `login_state_key` 時，把範本裡那一行與 compose 的那個 secret 一起拿掉。
- [ ] 從 [compose.env.example](compose.env.example) 複製成 `deploy/.env`（不進版控），填映像 tag、設定檔路徑、金鑰目錄。
- [ ] 這幾份檔案另外保管一份（密碼管理器或公司的秘密庫），和資料庫備份分開放（見「備份」）。

### 6. 第一次啟動

1. 建映像（在有 repo 的機器上，從打了 tag 的 commit）：`node tools/image.mjs`，得到 `guildhall:v0.2.0`；把映像放到這台主機（推到公司的映像庫再 pull，或 `podman save` 與 `podman load`）。
2. 啟動：
   ```bash
   cd /opt/guildhall   # repo 或只放 deploy/ 的目錄
   podman compose -f deploy/compose.yaml --env-file deploy/.env up -d      # 用 docker 就把 podman 換成 docker
   ```
3. 等兩個容器都 healthy：`podman ps`（STATUS 欄）；起不來看 `podman logs guildhall`（設定錯會在啟動時一次說清楚）與 `podman logs guildhall-db`。
4. 本機確認：`curl http://127.0.0.1:8080/healthz` 回 `{"status":"ok","version":"v0.2.0"}`（版本就是映像的 tag）。
5. 經代理確認：瀏覽器開 `https://<public_url 的主機>`，登入、上傳一份文件、搜尋、下載原檔；用另一個群組的帳號確認看不到。
6. 管理者確認：`admin_groups` 裡的帳號登入後，頁首看得到管理功能。
7. 設定每日備份（下一節），手動跑一次確認成功。
8. 做第一次還原演練（再下一節）。**演練通過之前不開放使用者。**

### 7. 第一次還原演練

在手動跑一次備份之後做（試用開始前，演練一次；之後每季一次）：

```bash
deploy/restore-drill.sh --image guildhall:v0.2.0 --expect-version v0.2.0 /mnt/backup/guildhall/guildhall-<日期>_<時間>.dump
```

通過會印「還原演練通過」與文件數、版本數；任何一項不符以非 0 結束。細節見「還原演練」。

## 映像：只從打了 tag 的 commit 建

```bash
git tag v0.2.0                 # 版本號照 CHANGELOG；tag 一旦推出去就不改
node tools/image.mjs           # 建 guildhall:v0.2.0
```

`node tools/image.mjs` 在 HEAD 不是恰好打了一個 `vX.Y.Z` tag、或工作樹不乾淨（含未追蹤的檔案）時拒絕建置。
映像標籤與 `/healthz` 回的 `version` 都是那個 tag；內容取自 tag 指向的 commit（`git archive`），工作目錄裡多出來的檔案進不了映像。
不打 `latest`，部署只認 tag。開發用的建置要明寫 `--dev`，版本是 `dev-<提交編號前 12 碼>`（有未提交的修改加 `-dirty`）。
`--name <名稱>` 換映像名稱（要推到映像庫時寫完整名稱）；指令不推送，要推由你們自己決定。

repo 同時放在 GitLab 時，推上 `vX.Y.Z` tag 會自動建映像，推到那個專案的映像庫，名稱是 `$CI_REGISTRY_IMAGE:<tag>`（[.gitlab-ci.yml](../.gitlab-ci.yml)）。
它只建映像，測試在 GitHub Actions 跑，所以先確認那一顆在 GitHub 綠了再打 tag。建置參數與 `node tools/image.mjs` 相同（`tools/checks/gitlab-ci.mjs` 逐項比對）；
映像庫明確回「沒有這個 tag」才建，已經有或查不到都停下來，不覆蓋已發布的映像；推完在工作紀錄印出 digest，部署宣告寫 digest。需要一顆有 rootless podman、tag 是 `image-build` 的 shell runner。

映像用多階段建置（[Containerfile](Containerfile)）：前端用 corepack 的 pnpm（版本與雜湊鎖在 `web/package.json`），伺服器 `CGO_ENABLED=0`，
版本用 ldflags 帶入。最終映像是 distroless static，只有執行檔與網頁（遷移檔已編在執行檔裡）、以非 root（65532）執行、約 16 MB；
基底映像都寫完整名稱並釘 digest。映像裡沒有任何秘密。

發版前跑一次冒煙測試（不在 `node tools/verify.mjs` 裡，因為要建映像、起好幾個容器）：

```bash
node tools/image-smoke.mjs
```

它用 podman 起建好的映像、PostgreSQL 容器與 devidp（假登入服務），驗：`/healthz` 的版本、前端資源在映像裡、以非 root 執行、容器的 HEALTHCHECK 通過、
登入上傳搜尋下載原檔走得通；**備份腳本與還原演練腳本本身**（備份、還原到一次性的資料庫、用這個映像連上去、文件數與版本數和匯出時記下的比對，備份檔被動過手腳時要失敗）；
以及用 `compose.yaml` 起整套（Guildhall 只綁 127.0.0.1、PostgreSQL 沒有對外的埠、資料在具名 volume、映像唯讀）。實測秒數看回報；映像快取熱的時候比第一次快。

## compose

[compose.yaml](compose.yaml) 起兩個服務：

- `db`：PostgreSQL 17（釘 digest），**沒有任何對外的埠**，只在 compose 的內部網路裡以 `db` 連得到；資料放具名 volume `guildhall-pgdata`（容器砍掉重建資料還在；**`down -v` 會連資料一起刪，不要加 `-v`**）；密碼用 `POSTGRES_PASSWORD_FILE` 讀掛進來的檔案。
- `guildhall`：只綁 `127.0.0.1:8080`，給同一台主機的反向代理；設定檔唯讀掛到 `/etc/guildhall/config.yaml`；工作階段金鑰與 client secret 用檔案掛到 `/run/secrets/`；根檔案系統唯讀、丟掉所有 capability。

兩個容器都 `restart: unless-stopped`：主機重開、容器當掉都會自己起來（podman 要讓重開後起得來，rootful 用 `systemctl enable podman-restart`；rootless 另外對該使用者 `loginctl enable-linger`）。
容器名稱預設 `guildhall` 與 `guildhall-db`，可用 `GUILDHALL_CONTAINER`、`GUILDHALL_DB_CONTAINER` 改；備份腳本的 `--container` 要和資料庫容器的名稱一致。

### 金鑰檔

容器裡跑的是非 root 使用者（65532），掛進去的金鑰檔它要讀得到，而其他使用者不該讀得到：

- **rootless podman**：容器內的 65532 對主機上的檔案來說是「其他人」。把金鑰目錄設成 `0700`（擁有者是跑 compose 的使用者），裡面的檔案設成 `0444`：目錄擋住主機上的其他人，個別掛進去的檔案容器讀得到。
- **root 的 docker 或 podman**：`chown root:65532 secrets/*` 並 `chmod 0440 secrets/*`，目錄 `0700`。

四個金鑰檔（`db_password`、`session_key`、`login_state_key`、`client_secret`）內容各一行，結尾的換行不算；`db_password` 由資料庫容器與 Guildhall 讀同一個檔案，所以兩邊一定一致。
設定檔本身沒有秘密，不必比照辦理：權限 `0644`，容器讀得到即可。

## 必填設定

設定檔從 [config.example.yaml](config.example.yaml) 改，掛到 `/etc/guildhall/config.yaml`（唯讀）。這份範本有測試守著：用伺服器自己的載入器驗它，伺服器拒絕的值寫不進去。

| 設定 | 要求 |
|---|---|
| `public_url` | 使用者在瀏覽器看到的網址，`https://主機`，不帶路徑。所有改狀態的請求都要帶相同的 `Origin`，否則 403。 |
| `auth.redirect_url` | 不寫（由 `public_url` 推出 `…/auth/callback`）最省事。寫的話必須是 https 且和 `public_url` 同源。要登記在身分提供者的應用程式裡。 |
| `auth.issuer`、`client_id` | 必須和身分提供者完全一致；公開網站的 issuer 必須 https。 |
| `auth.client_secret_file`（或 `_env`） | 身分提供者的 client secret。公開網站不准寫在設定檔裡；也不准用 repo 裡公開的開發用值。compose 把它掛在 `/run/secrets/client_secret`。可以不給：登入一律帶 PKCE，不給就是公開用戶端（身分提供者規定 secret 不離開它的主機時這樣用）。 |
| `auth.session_key_file`（或 `_env`） | 工作階段金鑰：登入的工作階段存在資料庫，refresh token 用它加密後才存。至少 32 位元組，`openssl rand -base64 32` 產生；不能和 `login_state_key` 相同；公開網站不准寫在設定檔裡。 |
| `auth.login_state_key_file`（或 `auth.login_state_key_env`） | 加密「等待完成的登入」。單台可以不設（啟動時隨機產生，重啟時進行中的登入作廢）；**開多台就必須設成每台一致的值**（至少 32 位元組、和 `session_key` 不同），否則登入從一台開始、回呼落在另一台時失敗。來源與 `session_key` 一樣三選一，公開網站不准直接寫在設定檔裡。 |
| `admin_groups` | 屬於其中任一群組的人是管理者。管理群組專屬於管理，不要和內容群組共用。 |
| `auth.groups_claim`、`groups` | 身分提供者放群組的 claim；`groups` 是群組的顯示名稱對照。 |
| `auth.name_claim` | **要用使用者在身分提供者那邊自己改不了的欄位**，不寫就是 `name`。畫面上「由誰收錄」與頁首的人名取自這個欄位。Casdoor 的 `name` 是帳號、使用者改不了（實測 2.404.0，2026-12-21）；`displayName` 使用者能自改，有人會改成「某某（管理者）」冒充，不要用。換別家身分提供者前先確認同一件事。 |
| `auth.claims_max_age` | 群組或停權的變動最遲多久生效，不超過 1 小時，沒寫是 10 分鐘。 |
| `storage`、`database.url` | 公開網站只准 `postgres`。`database.url` 不帶密碼（`postgres://guildhall@db:5432/guildhall?sslmode=disable`）；公開網站的 URL 裡帶了密碼會被拒絕。 |
| `database.password_file`（或 `database.password_env`） | 資料庫密碼：讀到後組進連線網址（特殊字元會正確跳脫）。三種來源只能設一個：`database.password`（直接寫，只給本機開發）、`password_env`（環境變數名稱）、`password_file`（檔案路徑，結尾的換行不算）；公開網站只准後兩種。`database.url` 要是 `postgres://使用者@主機/資料庫` 的形式。 |
| `web_dir` | 映像裡前端的位置，寫 `/app/web`。 |
| `slides`（選用） | 簡報（.pptx）在網頁上看到畫面。整段不寫就只列出每一張的文字；開法看「簡報的畫面」。 |
| `discord`（選用） | 開放從 Discord 收錄。整段不寫就不連 Discord；開法看「從 Discord 收錄」。 |

設定檔裡已經沒有秘密：資料庫密碼、工作階段金鑰、`login_state_key` 與 client secret 都在金鑰檔，公開網站把任何一個直接寫進設定檔（含寫在 `database.url` 裡），伺服器都會拒絕啟動。
身分提供者暫時連不上時，使用者收到「請稍後再試」（503）而不是被登出；停權、撤銷與帳號被刪除才登出。多台部署與強制登出的指令見 [dev/README.md](dev/README.md) 的「多台部署與強制登出」。

## 從連結收錄 Google 文件

收錄頁可以貼 Google 文件的連結，伺服器自己去抓內容，不用設定。伺服器要能往外連 `docs.google.com`、`drive.usercontent.google.com` 與 `*.googleusercontent.com`（都是 443）；連不到時同事會看到「Google 暫時沒有回應」，其他功能照常。伺服器不登入 Google，只抓得到「知道連結的人就能看」的文件；規則在 `internal/gdocs/doc.go`。

## 簡報的畫面（選用）

開啟後，打開 `.pptx` 就看得到一張一張的投影片。轉檔由另一個容器做（[Gotenberg](https://gotenberg.dev/)，裡面是 LibreOffice）：伺服器把原檔送過去，拿回 PDF，在使用者的瀏覽器裡畫出來。沒開、或轉不出來，都還看得到每一張的文字，也能下載原檔。

- 開啟：照 [config.example.yaml](config.example.yaml) 填 `slides`，並在 compose 後面多接一個檔：`-f deploy/compose.yaml -f deploy/compose.slides.yaml`（之後每次 `up`、`down` 都要兩個一起寫）。不用 compose 的話，照 [compose.slides.yaml](compose.slides.yaml) 的限制自己起。
- 需要的資源：映像約 1 GB，記憶體上限給 1 GB（平常 200～300 MB，轉一份 8 MB 的簡報實測用到約 450 MB）。第一次打開一份簡報通常等 1～5 秒，之後那份 PDF 會先留在 Guildhall 的記憶體（全部加起來最多 64 MB，重啟就清空），不寫進資料庫。
- **轉檔容器只能讓 Guildhall 連得到，而且不能連出去。** 它打開的是同事上傳的檔案，沒有登入、也不分權限；誰能看由 Guildhall 判斷，和下載原檔的規則完全相同。compose 用 `internal` 網路擋；Kubernetes 用 NetworkPolicy：進來只准 Guildhall，出去全部不准。
- 樣子和原本的不會完全一樣：容器裡沒有的字型會換成別的，換行位置可能不同；動畫與影片看不到。漢字預設用台灣的寫法，要改的話看 [converter/fonts.conf](converter/fonts.conf)。
- 出問題時：畫面說「畫面還沒準備好」是轉檔容器沒起來或太忙，紀錄會有 `the converter is not available`；說「轉不出畫面」是那份檔案 LibreOffice 打不開（紀錄是「簡報轉不出畫面」），再試也一樣。兩種都不影響其他功能。

## 從 Discord 收錄（選用）

開啟後，同事對訊息按右鍵 →「應用程式」→「收錄」，訊息裡的檔案就以他本人的身分收進 Guildhall。伺服器自己往外連 `gateway.discord.gg` 與 `discord.com`，並從 `cdn.discordapp.com`、`media.discordapp.net` 下載附件（都是 443）；Discord 不需要連得進來。連線的規則在 `internal/discord/gateway`，收錄的規則在 `internal/discord`。

### 開機器人

在 <https://discord.com/developers/applications> 做，一個 Guildhall 用一個專用的應用程式（伺服器啟動時會把它的指令整份換成「收錄」）：

1. 按 New Application，取個同事認得的名字，按 Create。
2. 左邊 Installation：Installation Contexts 只留 Guild Install，Install Link 選 None，存檔。
3. 左邊 Bot：關掉 Public Bot（只有你能把它加進伺服器），三個 Privileged Gateway Intents 都不要開，存檔。
4. 左邊 General Information：Interactions Endpoint URL 留空（填了就不會走這條連線），複製 Application ID。
5. 左邊 Bot：按 Reset Token，權杖只顯示這一次。直接存進金鑰檔 `discord_token`，不要貼進聊天或設定檔。
6. 用瀏覽器開 `https://discord.com/oauth2/authorize?client_id=<Application ID>&scope=applications.commands&integration_type=0`，選伺服器、授權（你在那個伺服器要有「管理伺服器」權限）。只要這一個範圍，機器人讀不到任何頻道。
7. 在 Discord 的使用者設定開啟開發者模式，對要開放的頻道按右鍵複製頻道 ID。

### 設定

- 照 [config.example.yaml](config.example.yaml) 最後那一段填 `discord`：`token_file`、`time_zone`、`channels`（每個頻道對一個群組）。`group` 決定誰看得到收進來的東西，要和身分提供者給的群組 ID 完全一致。
- 金鑰檔多放一個 `discord_token`；用 compose 的話，把 `compose.yaml` 裡兩處 `discord_token` 的註解拿掉。
- 重啟後紀錄要看到「已連上 Discord」與「右鍵選單已登記」。選單沒出現時，重開 Discord 用戶端再看。
- 討論串照上層頻道的設定收。Discord 不附上層頻道的名稱，所以 `channels` 沒寫 `name` 時，記下的會是討論串自己的名稱。

### 出問題時

- Discord 連不上：網頁照常，伺服器一直重試，不必重啟。
- 紀錄出現「不認得機器人的權杖」：權杖貼錯或被重設過。更新 `discord_token` 後重啟。
- 權杖外洩：到上面第 5 步 Reset Token，舊的立刻失效，再更新金鑰檔重啟。
- 開多台、或更新時新舊兩台重疊：每次點按只有一台會處理，不會收兩份。

## Team Tracker（選用）

團隊的 Bug 單與工作單，和 Guildhall 同一支程式、同一個資料庫、同一次登入。不開就沒有它的路由與選單。

- 開啟：照 [config.example.yaml](config.example.yaml) 填 `tracker`。`tracker.groups` 要和身分提供者給的群組 ID 完全一致，列出的群組成員與網站管理者能用，其他人看到的和沒開一樣。
- 角色：第一次打開時自動建檔。網站管理者是管理者，其他人是成員，之後在「人員」頁改。沒登入過的人不在名單上，不能被指派。
- 有人離開團隊：從身分提供者的群組移除後，那個人就進不來，但工單這邊不會自動停用，輪到他的單會一直等著。管理者要到「人員」頁按停用，那些單才會改輪給管理職；最近使用時間也在那一頁。
- 流程：不寫 `flow_file` 就用內建的。要改狀態名稱、按鈕、誰能按，複製 `internal/tracker/default_flow.json` 改好，掛進容器，把路徑寫進 `flow_file`。寫錯時伺服器拒絕啟動並說明原因，所以先在本機用同一份設定啟動過再上線。還有工單在用的狀態不能刪，只能標 `"retired": true`，也不能從沒結束改成結束。強制登出（`-revoke-subject`）不看流程檔，流程檔寫錯時照樣能用。
- 關閉：拿掉整段再重啟。Guildhall 其他功能照常，工單資料留在 `tracker_` 開頭的資料表，再開就回來了。

## 反向代理

TLS 在代理這一層結束，Guildhall 只講 http。nginx 的範例是 [nginx.example.conf](nginx.example.conf)；其他代理照同樣的要求設。代理要做到：

- **轉送所有路徑**到 `127.0.0.1:8080`：`/`（前端）、`/api/`、`/auth/`、`/branding/`；`/healthz` 不必對外開，留給容器自己的檢查。
- **原樣轉送這些標頭，不要改寫或移除**：`Origin`、`Sec-Fetch-Site`（與其他 `Sec-Fetch-*`）、`Cookie`、`Content-Type`（上傳是 multipart）。伺服器靠 `Origin` 擋跨站的寫入、靠 `Sec-Fetch-Site` 擋同站台其他子網域的讀取；
  代理若把它們拿掉，所有寫入會被擋成 403。回應的 `Set-Cookie`、`Location` 也不要改。伺服器不使用 `X-Forwarded-*`，加或不加都不影響行為。
- **`Strict-Transport-Security` 由 Guildhall 送**（公開 https 網站時 `max-age=31536000`，不含 `includeSubDomains` 與 `preload`）。代理不要再加，重複或不同的值會互相蓋掉；
  `Content-Security-Policy`、`Cross-Origin-Resource-Policy`、`X-Content-Type-Options` 等安全標頭也一樣，不要覆寫。
- **上傳大小**：單一文件上限 8 MiB，加上表單開銷。代理的請求本文上限至少設 10 MiB（nginx 預設 1 MB 會把上傳擋成 413）。
- **逾時**：伺服器的讀取逾時 30 秒、寫入逾時 60 秒；代理的逾時不要比這短。
- **不要快取** `/api/` 與 `/auth/`；伺服器已送 `Cache-Control`，照它。

## 備份

每天用 `pg_dump` 匯出一份，存到主機上**另一顆實體硬碟**，留 14 天。腳本是 [backup.sh](backup.sh)：

```bash
deploy/backup.sh --dir /mnt/backup/guildhall            # 預設保留 14 天，--keep-days 改
```

- **產出**：`guildhall-<日期>_<時間>.dump`（`pg_dump` 的自訂格式）與同名加 `.json` 的記錄（匯出當下的文件數、版本數、分享數、原始檔總位元組數、遷移編號與 sha256）；還原演練靠記錄比對。
- **失敗以非 0 結束，不留半份**：先寫成暫存檔，匯出完整、`pg_restore` 讀得回來、記錄寫好才換成正式檔名；任何一步失敗，暫存檔都會收掉。
  **失敗時不刪任何舊檔**：舊檔只在這一次完整成功之後才依保留天數刪（只刪 `guildhall-*.dump` 與它的記錄，不動目錄裡別的檔案）。
- **備份目錄和資料庫資料在同一個檔案系統上就拒絕**：同一顆硬碟壞了，資料和備份會一起沒。腳本比對備份目錄與資料 volume 所在路徑的檔案系統（`stat` 的裝置編號）；確定要放在同一個檔案系統才加 `--allow-same-disk`。
  找不到資料所在路徑、讀不到它時也拒絕（docker 的 volume 通常要 root 才讀得到；可用 `--data-path` 指定）。
- `--require-mount`：備份目錄不是掛載點就拒絕，免得備份硬碟沒掛上時寫進系統碟。
- 一份匯出涵蓋全部資料：文件的每個版本、原始檔（存在 `versions.raw`）、分享紀錄、撤下狀態，連登入的工作階段與帳號連結也在裡面（refresh token 是加密的）。
- **不在匯出裡的**：設定檔、金鑰檔、`branding.logo_file` 指的標誌圖檔。這些另外保管（密碼管理器或公司的秘密庫），和資料庫備份分開放。
- **金鑰掉了**：`session_key` 掉了，所有人要重新登入、重新連結 Discord 帳號，資料不受影響。`login_state_key` 掉了只有進行中的登入作廢。client secret 掉了到身分提供者重新產生。資料庫密碼掉了從資料庫那邊重設。

### 排程：systemd timer

[systemd/guildhall-backup.service](systemd/guildhall-backup.service) 與 [systemd/guildhall-backup.timer](systemd/guildhall-backup.timer) 是範例：每天凌晨 3 點跑一次（`Persistent=true`：關機錯過的，開機後補跑），
備份硬碟沒掛上就不跑（`RequiresMountsFor=`）。照檔案開頭的說明複製到 `/etc/systemd/system/`、改路徑、`systemctl enable --now guildhall-backup.timer`。
備份失敗時 service 會失敗：`systemctl status guildhall-backup`、`journalctl -u guildhall-backup` 看得到；要被通知，用 `OnFailure=` 指向公司的通知單元。
`systemctl list-timers guildhall-backup.timer` 看下次什麼時候跑；每月看一次備份目錄裡最新的檔案是不是昨天的。

### 這份備份擋得住什麼、擋不住什麼

備份存在**同一台主機的另一顆硬碟**：

- **擋得住**：誤刪資料、資料庫損壞、升級失敗需要退回、主機系統碟壞掉（備份硬碟還在，裝新系統後還原）。
- **擋不住**：整台主機故障或遺失、機房的火災與淹水、被入侵時備份硬碟一起被加密或刪除。

所以 NAS 串好之後，把備份硬碟換成 NAS 的掛載點（`--dir` 與 timer 的路徑換掉，腳本不用改），**或**另外定期把備份目錄複製到主機外（例如每天備份完成後 `rsync` 到 NAS）。兩者之一要在試用結束、資料變得重要之前做好。

## 還原演練

備份沒演練過就不算備份。試用開始前演練一次，之後每季一次。腳本是 [restore-drill.sh](restore-drill.sh)：

```bash
deploy/restore-drill.sh --image guildhall:v0.2.0 --expect-version v0.2.0 /mnt/backup/guildhall/guildhall-2026-12-21_030000.dump
```

它做的事（全程只碰一次性的容器與網路，不碰正式的資料庫與容器，結束或失敗時全部移除）：

1. 備份檔的 sha256 和匯出時記下的相同（不同就是檔案在搬運或存放時壞了）。
2. 起一個**全新的** PostgreSQL，用 `pg_restore` 還原；文件數、版本數、分享數、原始檔總位元組數、遷移編號都和匯出時記下的一樣。
3. 用你指定的新版映像連上還原的資料庫：遷移通過、`/healthz` 回 `ok`（與 `--expect-version` 相同）、起來之後筆數仍然相同、紀錄裡沒有錯誤。

通過會印「還原演練通過」；任何一項不符以非 0 結束。演練用的是一次性的假金鑰，所以不驗登入（舊的登入在新金鑰下本來就讀不回來）。

真的要還原時：停掉 Guildhall，把備份匯入乾淨的資料庫（步驟同演練的第 2 項，`pg_restore -d <資料庫> --no-owner --exit-on-error`），用原本的金鑰起 Guildhall（登入的工作階段也跟著回來）。備份之後寫入的資料（最多一天）會沒有。

## 升級與退版

升級：

1. **先備份**（`deploy/backup.sh`），確認成功。
2. 讀 `CHANGELOG.md` 與新版新增的遷移檔頭：`grep -H '^-- breaking' migrations/*.sql`。新增的遷移若有 `breaking: yes`，退版會受限（見下），升級前先想好。
3. 換映像 tag（不用 `latest`）：把 `deploy/.env` 的 `GUILDHALL_IMAGE` 改成新 tag，`podman compose -f deploy/compose.yaml --env-file deploy/.env up -d`（用 docker 就換成 docker）。遷移在啟動時自動跑，同時起多台會排隊，不會互相卡死。
4. 驗：`/healthz` 的 `version` 是新 tag；`podman logs guildhall` 沒有錯誤；登入、搜尋走一遍。

遷移只加不破：每個遷移的檔頭都宣告 `breaking`，`no` 表示舊版執行檔在這個遷移之後仍能讀寫（規範見 [migrations/README.md](../migrations/README.md)）。
**退回舊版**要同時滿足：

- 要退回的版本認得 `breaking` 宣告（從有這個欄位的版本開始）；更早的版本遇到任何不認得的遷移都拒絕啟動。
- 升級中新增的遷移全是 `breaking: no`。舊版遇到不認得的 `breaking: no` 遷移，只在紀錄寫一行警告就照常啟動；遇到 `breaking: yes` 會拒絕啟動，訊息指出是哪一個。
  可以先查：`podman exec guildhall-db psql -U guildhall -d guildhall -c "select version, name, breaking from schema_migrations order by version"`。
- 新版寫進去的、舊版不認得的資料，舊版只是看不見、不會寫壞（各遷移的註解寫明退回時會掉什麼）。

不滿足就不能直接退：改用升級前的備份還原到舊版（升級後寫入的資料會沒有），或升到已修好的新 tag。
