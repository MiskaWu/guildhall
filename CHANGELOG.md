# 變更紀錄

每個打了 tag 的版本記一段，寫使用者與部署的人會碰到的變化。

## 未發布

- 登入：開多台伺服器，或更新重啟的那一刻，等別台重新確認身分等到最後才接手的請求，可能沒等到身分提供者回應就放棄，那個人下一次操作會被登出。現在接手後有完整的時間去問。只開一台、平常使用時不受影響。

## 0.2.1（2026-12-21）

公司平台上的第一版：映像改由公司 GitLab 從版本 tag 建置，登入可以不給 client secret。除此之外伺服器行為與資料庫都和 0.2.0 相同，沒有新的遷移。

- 登入：client secret 改成選填。不給時是公開用戶端，只靠 PKCE（每次登入都帶）登入與換新權杖；身分提供者規定應用程式的 secret 不離開它的主機時（例如 Casdoor）這樣用。以前少了它伺服器會拒絕啟動。
- 建置：Go 版本只在 `go.mod` 宣告一次（1.26.5），本機驗收、GitHub Actions 與容器映像都用這一版；主機的 Go 不同時由 Go 自己下載。v0.2.0 的映像是用 Go 1.25 建的，伺服器行為不受影響（只有一個測試依賴版本差異，已改成走 https）。
- 建置：repo 也放在 GitLab 時，推上版本 tag 會自動建映像並推到該專案的映像庫（`.gitlab-ci.yml`）。建置參數與 `node tools/image.mjs` 相同、同一版本不覆蓋、推完印出 digest；測試仍在 GitHub Actions 跑。

## 0.2.0（2026-12-21）

公司試用版：要部署到公司的一台 Linux 主機，掛在公司既有的反向代理後面。Windows 微軟注音人工測過；macOS 中文輸入法在主機上線後測。

- 登入：`storage: postgres` 時工作階段存在資料庫，伺服器重啟不會登出所有人，也可以開多台。新增必填的工作階段金鑰 `auth.session_key`（或 `session_key_env`、`session_key_file`），不能和 `login_state_key` 相同；記憶體儲存時不能設。多台伺服器的兩把金鑰都要一致。
- 畫面：頁尾顯示品牌名與版本；文件頁的「最後確認」改成「最後收錄」。
- 權限（公司試用前的對抗審查）：搜尋花的時間不再透露看不到或已撤下的文件裡有沒有某個詞；兩台伺服器同時重新確認身分不再把人登出；身分提供者暫時連不上時回「請稍後再試」（503），不登出也不沿用舊群組，明確拒絕（停權、刪除帳號、撤銷）才登出；同站台其他子網域的讀取也擋，加上 Cross-Origin-Resource-Policy 與 HSTS（https 時）。
- 設定：`auth.claims_max_age` 不得超過 1 小時；公開網站的 `auth.redirect_url` 必須是 https 且和 `public_url` 同源；`name_claim` 要用使用者自己改不了的欄位（Casdoor 用預設的 `name`，不要用 `displayName`）。
- 管理：`-revoke-subject <subject>` 立刻登出某個人（PostgreSQL 儲存）。
- 資料庫：遷移 0007（工作階段的持有欄位）、0008（版本的三字組指紋，移除舊的 trigram 索引），都只新增、不破壞舊版。
- 部署：容器映像（`deploy/Containerfile`，以非 root、唯讀執行），只從打了 tag 的 commit 建置（`node tools/image.mjs`）；`deploy/compose.yaml` 起 Guildhall 與 PostgreSQL（Guildhall 只綁 127.0.0.1，給同一台的反向代理）；`deploy/backup.sh` 每日匯出（備份目錄和資料庫在同一個檔案系統就拒絕）、`deploy/restore-drill.sh` 還原演練並比對筆數；伺服器多了 `-healthcheck` 給容器健康檢查用。上線前清單在 `deploy/README.md`。設定檔裡沒有秘密：資料庫密碼（新欄位 `database.password_file`／`password_env`，`database.url` 改成不帶密碼）與 `auth.login_state_key`（`_file`／`_env`）比照工作階段金鑰用檔案或環境變數提供，公開網站直接寫在設定檔（含寫在連線網址裡）會拒絕啟動。

## 0.1.0（2026-12-19）

第一版：網頁加 OIDC 登入，只在本機測試環境跑過，還沒有正式部署。

- 收錄：登入的人上傳文件，每次收錄記下一筆分享（群組、來源、頻道、分享者、日期、原連結），並釘住那一版；同時記下實際收錄的人。
- 搜尋：用分享者、來源、頻道、日期範圍加關鍵字，比對的是那筆分享釘住的版本。
- 閱讀：固定連結永遠開同一版；可切到最新版、兩版並排、下載原檔。
- 權限：只有分享所屬群組的成員看得到；「不存在」與「看不到」的回應分不出；管理者可整份撤下。
- 品牌：名稱、標誌檔、主色與強調色、首頁文字由部署設定決定。
- 部署設定：`storage` 與 `listen` 必須明寫；標誌用 `branding.logo_file`；資料庫連不上時在 `database.connect_timeout`（預設 30 秒）內結束並說明；設定錯值或缺值一律拒絕啟動。
- 驗收：`node tools/verify.mjs`，並經過一次獨立驗收（沒有重大問題，其餘都已修正）。
