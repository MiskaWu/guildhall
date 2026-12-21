package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/store"
)

// 工作階段金鑰的設定規則。每個反例都從合法的對照組只改一處，所以紅的原因一定是那一處；
// 對照組本身也要過，免得整張表因為別的原因全紅而看不出來。
func TestSessionKeyConfigRules(t *testing.T) {
	const (
		clientEnv = "GUILDHALL_TEST_SESSIONKEY_CLIENT_SECRET"
		shortEnv  = "GUILDHALL_TEST_SESSIONKEY_SHORT"
		unsetEnv  = "GUILDHALL_TEST_SESSIONKEY_UNSET"
	)
	t.Setenv(clientEnv, "a-long-random-secret-from-the-environment")
	useSessionKeyEnv(t)
	key := os.Getenv(sessionKeyEnv)
	t.Setenv(shortEnv, strings.Repeat("k", auth.MinSessionKey-1))
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	keyFile := write("key", key+"\n") // 檔案結尾的換行不算金鑰的一部分
	emptyFile := write("empty", " \n")
	exact := strings.Repeat("k", auth.MinSessionKey)
	otherLoginKey := strings.Repeat("l", auth.MinLoginStateKey)
	const loginEnv, sameEnv = "GUILDHALL_TEST_SESSIONKEY_LOGIN", "GUILDHALL_TEST_SESSIONKEY_SAME_AS_SESSION"
	t.Setenv(loginEnv, otherLoginKey)
	t.Setenv(sameEnv, key) // 和工作階段金鑰相同的 login_state_key（公開網站只能用環境變數或檔案提供）

	public := func(authBody string) string {
		return publicYAML("https://wiki.example") + "auth: {issuer: 'https://login.example', client_secret_env: " + clientEnv + ", " + authBody + "}\n"
	}
	local := func(storage, authBody string) string {
		db := ""
		if storage == "postgres" {
			db = "database: {url: 'postgres://u@h/db'}\n"
		}
		return "listen: 127.0.0.1:8080\npublic_url: http://localhost:8080\nstorage: " + storage + "\n" + db + "auth: {" + authBody + "}\n"
	}

	for name, y := range map[string]string{
		"公開網站，環境變數":            public("session_key_env: " + sessionKeyEnv),
		"公開網站，檔案":              public("session_key_file: '" + keyFile + "'"),
		"本機開發的 postgres，寫在設定檔": local("postgres", "session_key: '"+exact+"'"),
		"剛好最短長度":               local("postgres", "session_key: '"+exact+"'"),
		"和 login_state_key 不同": public("session_key_env: " + sessionKeyEnv + ", login_state_key_env: " + loginEnv),
		"memory 不寫金鑰":          local("memory", "client_secret: dev-only"),
	} {
		if _, err := ParseConfig([]byte(y)); err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		"postgres 沒寫金鑰":               {public("login_state_key_env: " + loginEnv), "必須設工作階段金鑰"},
		"金鑰差一個位元組":                    {local("postgres", "session_key: '"+strings.Repeat("k", auth.MinSessionKey-1)+"'"), "太短"},
		"環境變數裡的金鑰太短":                  {public("session_key_env: " + shortEnv), "太短"},
		"公開網站把金鑰寫在設定檔":                {public("session_key: '" + exact + "'"), "session_key_env"},
		"和 login_state_key 相同":        {local("postgres", "session_key: '"+exact+"', login_state_key: '"+exact+"'"), "不能和 auth.login_state_key 相同"},
		"經由環境變數與 login_state_key 相同":  {public("session_key_env: " + sessionKeyEnv + ", login_state_key_env: " + sameEnv), "不能和 auth.login_state_key 相同"},
		"兩種來源並用":                      {public("session_key_env: " + sessionKeyEnv + ", session_key_file: '" + keyFile + "'"), "只能設一個"},
		"環境變數沒設":                      {public("session_key_env: " + unsetEnv), "沒有設"},
		"檔案讀不到":                       {public("session_key_file: '/nonexistent/key'"), "session_key_file"},
		"檔案是空的":                       {public("session_key_file: '" + emptyFile + "'"), "是空的"},
		"memory 卻寫了 session_key":      {local("memory", "session_key: '"+exact+"'"), "memory"},
		"memory 卻寫了 session_key_env":  {local("memory", "session_key_env: "+sessionKeyEnv), "memory"},
		"memory 卻寫了 session_key_file": {local("memory", "session_key_file: '"+keyFile+"'"), "memory"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("應拒絕啟動：\n%s", tc.yaml)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("拒絕了，但原因不是預期的：%v（應提到 %q）", err, tc.wantErr)
			}
		})
	}

	// 從三種來源讀到的值，去掉頭尾空白後進到 Auth.SessionKey。
	for name, y := range map[string]string{
		"環境變數": public("session_key_env: " + sessionKeyEnv),
		"檔案":   public("session_key_file: '" + keyFile + "'"),
	} {
		c, err := ParseConfig([]byte(y))
		if err != nil || c.Auth.SessionKey != key {
			t.Errorf("從%s讀金鑰：%q %v，應為 %q", name, c.Auth.SessionKey, err, key)
		}
	}
}

// 兩條常數必須一致：設定檔檢查放行的長度，儲存層也要收。差一邊，就會變成「設定通過、啟動才失敗」。
func TestSessionKeyMinimumsAgree(t *testing.T) {
	if auth.MinSessionKey != store.MinSessionKeyLen {
		t.Fatalf("auth.MinSessionKey=%d，store.MinSessionKeyLen=%d", auth.MinSessionKey, store.MinSessionKeyLen)
	}
}

// OpenStorage 自己也擋，而且在連資料庫之前：金鑰設錯不必等連線逾時才知道。
func TestOpenStorageChecksTheSessionKeyBeforeConnecting(t *testing.T) {
	addr := silentListener(t) // 連得上、卻永遠不回應：真的去連就會卡到上限
	for name, key := range map[string]string{"沒有金鑰": "", "太短": strings.Repeat("k", auth.MinSessionKey-1)} {
		cfg := Config{Storage: StoragePostgres, Auth: auth.Config{SessionKey: key}, Database: Database{
			URL: "postgres://u:p@" + addr + "/db?sslmode=disable", ConnectTimeout: 5 * time.Second}}
		start := time.Now()
		_, err := OpenStorage(context.Background(), cfg, quietLogger())
		if err == nil || !strings.Contains(err.Error(), "session_key") {
			t.Errorf("%s：應說金鑰不合格，實際 %v", name, err)
		}
		if time.Since(start) > time.Second {
			t.Errorf("%s：花了 %v，表示它先去連資料庫了", name, time.Since(start))
		}
	}
	// memory 不收金鑰；對照：沒有金鑰就能開。
	if _, err := OpenStorage(context.Background(), Config{Storage: StorageMemory, Auth: auth.Config{SessionKey: strings.Repeat("k", 40)}}, quietLogger()); err == nil {
		t.Error("memory 卻有金鑰：應報錯")
	}
	st, err := OpenStorage(context.Background(), Config{Storage: StorageMemory}, quietLogger())
	if err != nil {
		t.Fatalf("對照組：memory 不帶金鑰應能開: %v", err)
	}
	defer st.Close()
	if _, ok := st.Sessions.(*auth.MemoryStore); !ok {
		t.Errorf("memory 的工作階段應是記憶體版，實際 %T", st.Sessions)
	}
}
