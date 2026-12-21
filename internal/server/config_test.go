package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guildhall/internal/auth"
	"guildhall/internal/auth/devidp"
)

// 設定碰到錯值或缺值要拒絕啟動，不能只留一行警告。每條規則一個反例，每個反例都從「合法的對照組」只改一處，
// 所以紅的原因一定是那一處。對照組本身也要過，免得整張表因為別的原因全紅而看不出來。
func TestConfigRejectsUnsafeSettings(t *testing.T) {
	const goodSecretEnv = "GUILDHALL_TEST_CLIENT_SECRET"
	t.Setenv(goodSecretEnv, "a-long-random-secret-from-the-environment")
	useSessionKeyEnv(t)
	good := map[string]string{
		"本機開發":       localYAML("http://localhost:8080") + "auth: {client_id: guildhall, issuer: 'http://localhost:8000', client_secret: dev-only}\n",
		"公開網站":       publicYAML("https://wiki.example") + "auth: {client_id: guildhall, issuer: 'https://login.example', client_secret_env: " + goodSecretEnv + ", session_key_env: " + sessionKeyEnv + "}\n",
		"公開網站（非預設埠）": publicYAML("https://wiki.example:8443") + "auth: {client_id: guildhall, issuer: 'https://login.example', client_secret_env: " + goodSecretEnv + ", session_key_env: " + sessionKeyEnv + "}\n",
		"公開網站（公開用戶端，不給 client secret、只靠 PKCE）": publicYAML("https://wiki.example") + "auth: {client_id: guildhall, issuer: 'https://login.example', session_key_env: " + sessionKeyEnv + "}\n",
	}
	for name, y := range good {
		cfg, err := ParseConfig([]byte(y))
		if err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
		// 啟動時還要過登入元件自己的檢查（cmd/server 的 run）；兩層都過才算「合法、起得來」。
		// 曾經這裡放行不給 client secret、登入元件卻把它當必填，設定檔測試全綠、伺服器卻起不來。
		if err := cfg.Auth.WithDefaults().Validate(); err != nil {
			t.Fatalf("對照組「%s」過了設定檔檢查，登入元件卻拒絕（伺服器會起不來）: %v", name, err)
		}
	}
	t.Setenv("GUILDHALL_TEST_LOGIN_KEY_SHORT", "a")
	t.Setenv("GUILDHALL_TEST_LOGIN_KEY_ALMOST", strings.Repeat("k", auth.MinLoginStateKey-1))
	publicAuth := func(auth string) string { return publicYAML("https://wiki.example") + "auth: {" + auth + "}\n" }
	okAuth := "issuer: 'https://login.example', client_secret_env: " + goodSecretEnv + ", session_key_env: " + sessionKeyEnv
	secretFile := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secretFile, []byte("secret-from-a-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(emptyFile, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		// 儲存
		"沒寫 storage":                 {"listen: 127.0.0.1:8080\npublic_url: http://localhost:8080\n", "storage"},
		"公開網站用記憶體":                   {"listen: :8080\npublic_url: https://wiki.example\nstorage: memory\nauth: {" + okAuth + "}\n", "不能是 memory"},
		"storage 是 memory 卻設資料庫":     {localYAML("http://localhost:8080") + "database: {url: 'postgres://u@h/db'}\n", "database.url"},
		"storage 是 postgres 卻沒設資料庫":  {"listen: :8080\npublic_url: https://wiki.example\nstorage: postgres\nauth: {" + okAuth + "}\n", "database.url"},
		"storage 是 postgres 卻設 seed": {publicYAML("https://wiki.example") + "seed: x.json\nauth: {" + okAuth + "}\n", "seed"},
		// public_url
		"public_url 帶 :443":  {publicYAML("https://wiki.example:443") + "auth: {" + okAuth + "}\n", "預設埠"},
		"public_url 帶 :80":   {localYAML("http://localhost:80"), "預設埠"},
		"public_url 帶路徑":     {publicYAML("https://wiki.example/guildhall") + "auth: {" + okAuth + "}\n", "路徑"},
		"public_url 結尾多一個斜線": {publicYAML("https://wiki.example/") + "auth: {" + okAuth + "}\n", "路徑"},
		"public_url 帶查詢":     {publicYAML("https://wiki.example?x=1") + "auth: {" + okAuth + "}\n", "查詢"},
		"public_url 帶帳密":     {publicYAML("https://u:p@wiki.example") + "auth: {" + okAuth + "}\n", "帳密"},
		"公開網站用 http":         {publicYAML("http://wiki.example") + "auth: {" + okAuth + "}\n", "https"},
		// issuer
		"issuer 不是本機又不是 https": {publicAuth("issuer: 'http://login.example', client_secret_env: " + goodSecretEnv), "https"},
		"issuer 不是 http(s) 網址": {localYAML("http://localhost:8080") + "auth: {issuer: 'ftp://localhost'}\n", "issuer"},
		"本機網站接公開的 http issuer": {localYAML("http://localhost:8080") + "auth: {issuer: 'http://login.example'}\n", "https"},
		// login_state_key
		"login_state_key 太短":     {publicAuth(okAuth + ", login_state_key_env: GUILDHALL_TEST_LOGIN_KEY_SHORT"), "太短"},
		"login_state_key 差一個位元組": {publicAuth(okAuth + ", login_state_key_env: GUILDHALL_TEST_LOGIN_KEY_ALMOST"), "太短"},
		// client secret
		"公開網站把 secret 寫在設定檔":       {publicAuth("issuer: 'https://login.example', client_secret: 'some-real-looking-secret'"), "client_secret_env"},
		"公開網站用 repo 公開的開發用 secret": {publicAuth("issuer: 'https://login.example', client_secret_env: DEV_SECRET_ENV"), "公開的開發用"},
		"secret 兩種來源並用":            {localYAML("http://localhost:8080") + "auth: {client_secret: a, client_secret_env: " + goodSecretEnv + "}\n", "只能設一個"},
		"secret 的環境變數沒設":           {publicAuth("issuer: 'https://login.example', client_secret_env: GUILDHALL_TEST_UNSET_VARIABLE"), "沒有設"},
		"secret 的檔案讀不到":            {publicAuth("issuer: 'https://login.example', client_secret_file: '/nonexistent/secret'"), "client_secret_file"},
		"secret 的檔案是空的":            {publicAuth("issuer: 'https://login.example', client_secret_file: '" + emptyFile + "'"), "是空的"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DEV_SECRET_ENV", devidp.DevClientSecret)
			_, err := ParseConfig([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("應拒絕啟動：\n%s", tc.yaml)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("拒絕了，但原因不是預期的：%v（應提到 %q）", err, tc.wantErr)
			}
		})
	}

	// secret 從檔案讀：去掉頭尾空白，進到 Auth.ClientSecret。
	c, err := ParseConfig([]byte(publicAuth("issuer: 'https://login.example', session_key_env: " + sessionKeyEnv + ", client_secret_file: '" + secretFile + "'")))
	if err != nil || c.Auth.ClientSecret != "secret-from-a-file" {
		t.Errorf("從檔案讀 secret: %q %v", c.Auth.ClientSecret, err)
	}
	// 本機開發仍可把 secret 直接寫在設定檔（deploy/dev 就是這樣），包括公開的開發用值。
	if _, err := ParseConfig([]byte(localYAML("http://localhost:8080") + "auth: {client_secret: " + devidp.DevClientSecret + "}\n")); err != nil {
		t.Errorf("本機開發用開發用 secret 應可: %v", err)
	}
}

// 公開網站的開發用 secret 清單，要涵蓋 devidp 與 deploy/dev 實際公開的那個值。
func TestKnownDevSecretsCoverDevIdpDefault(t *testing.T) {
	found := false
	for _, s := range knownDevClientSecrets {
		found = found || s == devidp.DevClientSecret
	}
	if !found {
		t.Fatalf("knownDevClientSecrets 沒有涵蓋 devidp 的預設 secret %q", devidp.DevClientSecret)
	}
}

// 錯在 public_url 上時，只要是這幾種寫法，Origin 比對就永遠對不上：不是警告，是啟動就拒絕。
func TestPublicURLOriginShapes(t *testing.T) {
	for in, want := range map[string]string{
		"http://localhost:8080":     "http://localhost:8080",
		"https://Wiki.Example":      "https://wiki.example",
		"https://wiki.example:8443": "https://wiki.example:8443",
		"http://127.0.0.1:9":        "http://127.0.0.1:9",
		"http://[::1]:8080":         "http://[::1]:8080",
	} {
		got, err := OriginOf(in)
		if err != nil || got != want {
			t.Errorf("OriginOf(%q) = %q, %v，應為 %q", in, got, err, want)
		}
	}
}
