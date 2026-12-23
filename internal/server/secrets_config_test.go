package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"guildhall/internal/auth"
)

// 資料庫密碼與 login_state_key 的設定規則：比照工作階段金鑰，三種來源（寫在設定檔、_env、_file）只能設一個，
// 公開網站不准寫在設定檔裡。每個反例都從合法的對照組只改一處，所以紅的原因一定是那一處。
type secretFixture struct {
	t                          *testing.T
	dir                        string
	clientEnv, shortEnv, unset string
}

func newSecretFixture(t *testing.T) *secretFixture {
	t.Helper()
	f := &secretFixture{t: t, dir: t.TempDir(), clientEnv: "GUILDHALL_TEST_SECRETS_CLIENT", shortEnv: "GUILDHALL_TEST_SECRETS_SHORT", unset: "GUILDHALL_TEST_SECRETS_UNSET"}
	t.Setenv(f.clientEnv, "a-long-random-secret-from-the-environment")
	useSessionKeyEnv(t)
	t.Setenv(f.shortEnv, strings.Repeat("k", auth.MinLoginStateKey-1))
	return f
}

func (f *secretFixture) file(name, body string) string {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// yaml 組一份設定：publicURL 決定是不是公開網站，storage、db（database 區塊內容）與 authExtra（auth 區塊多出的鍵）由案例決定。
func (f *secretFixture) yaml(publicURL, storage, db, authExtra string) string {
	y := "listen: 127.0.0.1:8080\npublic_url: " + publicURL + "\nstorage: " + storage + "\n"
	if db != "" {
		y += "database: {" + db + "}\n"
	}
	a := "issuer: 'https://login.example', client_secret_env: " + f.clientEnv
	if storage == "postgres" {
		a += ", session_key_env: " + sessionKeyEnv
	}
	if authExtra != "" {
		a += ", " + authExtra
	}
	return y + "auth: {" + a + "}\n"
}

const secretsPublicURL = "https://wiki.example"

func TestDatabasePasswordConfigRules(t *testing.T) {
	f := newSecretFixture(t)
	const pw = "p@ss:w/rd?#%x" // 含網址裡的特殊字元：組進連線網址時要正確跳脫
	t.Setenv("GUILDHALL_TEST_DB_PASSWORD", pw)
	pwFile := f.file("db_password", pw+"\n") // 檔案結尾的換行不算密碼的一部分
	emptyFile := f.file("empty", " \n")
	bare := "url: 'postgres://guild@db:5432/guildhall?sslmode=disable'"
	pub := func(db string) string { return f.yaml(secretsPublicURL, "postgres", db, "") }
	loc := func(db string) string { return f.yaml("http://localhost:8080", "postgres", db, "") }

	// 對照組：每種合法寫法都要過，而且組出來的連線網址解析後密碼就是原值。
	for name, y := range map[string]string{
		"公開網站，環境變數": pub(bare + ", password_env: GUILDHALL_TEST_DB_PASSWORD"),
		"公開網站，檔案":   pub(bare + ", password_file: '" + pwFile + "'"),
		"本機開發，直接寫":  loc(bare + ", password: '" + pw + "'"),
		"本機開發，寫在網址": loc("url: 'postgres://guild:s3cret@localhost:5432/guildhall'"),
	} {
		c, err := ParseConfig([]byte(y))
		if err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
		pc, err := pgconn.ParseConfig(c.Database.URL)
		if err != nil {
			t.Fatalf("「%s」組出來的連線網址連驅動都解析不了：%v", name, err)
		}
		want := pw
		if strings.Contains(name, "網址") {
			want = "s3cret"
		}
		if pc.Password != want || pc.User != "guild" {
			t.Errorf("「%s」：驅動解析出的使用者 %q 密碼 %q，應為 guild 與 %q", name, pc.User, pc.Password, want)
		}
		if strings.Contains(name, "公開") && !strings.HasSuffix(pc.Host, "db") {
			t.Errorf("「%s」：主機 %q 不對", name, pc.Host)
		}
	}
	// 沒有任何密碼（例如信任連線）合法，網址原樣不動。
	if c, err := ParseConfig([]byte(pub(bare))); err != nil || c.Database.URL != "postgres://guild@db:5432/guildhall?sslmode=disable" {
		t.Errorf("沒設密碼：%q %v", c.Database.URL, err)
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		"公開網站把密碼寫在設定檔":     {pub(bare + ", password: 'x'"), "database.password_env"},
		"公開網站把密碼寫在連線網址裡":   {pub("url: 'postgres://guild:s3cret@db/guildhall'"), "database.url 裡不能帶密碼"},
		"公開網站把密碼寫在網址的參數裡":  {pub("url: 'postgres://guild@db/guildhall?password=s3cret'"), "database.url 裡不能帶密碼"},
		"公開網站用鍵值式連線字串帶密碼":  {pub("url: 'host=db user=guild password=s3cret dbname=guildhall'"), "database.url 裡不能帶密碼"},
		"兩種來源並用（環境變數與檔案）":  {pub(bare + ", password_env: GUILDHALL_TEST_DB_PASSWORD, password_file: '" + pwFile + "'"), "只能設一個"},
		"兩種來源並用（直接寫與環境變數）": {loc(bare + ", password: x, password_env: GUILDHALL_TEST_DB_PASSWORD"), "只能設一個"},
		"網址已帶密碼又設了檔案":      {loc("url: 'postgres://guild:s3cret@db/guildhall', password_file: '" + pwFile + "'"), "只能擇一"},
		"環境變數沒設":           {pub(bare + ", password_env: " + f.unset), "沒有設"},
		"檔案讀不到":            {pub(bare + ", password_file: '/nonexistent/db_password'"), "password_file"},
		"檔案是空的":            {pub(bare + ", password_file: '" + emptyFile + "'"), "是空的"},
		"網址沒有使用者名稱":        {pub("url: 'postgres://db/guildhall', password_file: '" + pwFile + "'"), "使用者名稱"},
		"網址不是 postgres://": {pub("url: 'host=db user=guild dbname=guildhall', password_file: '" + pwFile + "'"), "postgres://"},
		"memory 卻設了密碼":     {f.yaml("http://localhost:8080", "memory", "", "") + "database: {password: x}\n", "memory"},
		"memory 卻設了密碼檔":    {f.yaml("http://localhost:8080", "memory", "", "") + "database: {password_file: '" + pwFile + "'}\n", "memory"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("應拒絕啟動：\n%s", tc.yaml)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("拒絕了，但原因不是預期的：%v（應提到 %q）", err, tc.wantErr)
			}
			for _, leak := range []string{"s3cret", pw} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("錯誤訊息洩漏了密碼 %q：%v", leak, err)
				}
			}
		})
	}
}

// 讀到的密碼要原樣進連線網址，不管特殊字元；組完的網址其他部分（主機、資料庫、參數）不變。
func TestDatabasePasswordIsEscapedIntoTheURL(t *testing.T) {
	f := newSecretFixture(t)
	for _, pw := range []string{"plain", "p@ss:w/rd?#%x", "空白 與+符號&=", "a%40b"} {
		file := f.file("pw", pw+"\n")
		c, err := ParseConfig([]byte(f.yaml(secretsPublicURL, "postgres", "url: 'postgres://guild@db:5432/guildhall?sslmode=require', password_file: '"+file+"'", "")))
		if err != nil {
			t.Fatalf("%q: %v", pw, err)
		}
		u, err := url.Parse(c.Database.URL)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := u.User.Password()
		if got != pw || u.User.Username() != "guild" || u.Host != "db:5432" || u.Path != "/guildhall" || u.Query().Get("sslmode") != "require" {
			t.Errorf("%q 組進網址後：使用者 %q 密碼 %q 主機 %q 路徑 %q 參數 %q", pw, u.User.Username(), got, u.Host, u.Path, u.RawQuery)
		}
	}
}

func TestLoginStateKeyConfigSources(t *testing.T) {
	f := newSecretFixture(t)
	key := strings.Repeat("l", auth.MinLoginStateKey)
	t.Setenv("GUILDHALL_TEST_LOGIN_KEY", key)
	keyFile := f.file("login_state_key", key+"\n")
	emptyFile := f.file("empty", "\n")
	exact := strings.Repeat("k", auth.MinLoginStateKey)
	sessionKey := os.Getenv(sessionKeyEnv)
	pub := func(extra string) string {
		return f.yaml(secretsPublicURL, "postgres", "url: 'postgres://u@h/db'", extra)
	}
	loc := func(extra string) string {
		return f.yaml("http://localhost:8080", "postgres", "url: 'postgres://u@h/db'", extra)
	}

	for name, y := range map[string]string{
		"公開網站，環境變數":  pub("login_state_key_env: GUILDHALL_TEST_LOGIN_KEY"),
		"公開網站，檔案":    pub("login_state_key_file: '" + keyFile + "'"),
		"公開網站，不設":    pub(""),
		"本機開發，直接寫":   loc("login_state_key: '" + exact + "'"),
		"剛好最短長度（檔案）": pub("login_state_key_file: '" + f.file("exact", exact) + "'"),
	} {
		if _, err := ParseConfig([]byte(y)); err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
	}
	// 三種來源讀到的值（去掉結尾換行）進到 Auth.LoginStateKey。
	for name, y := range map[string]string{
		"環境變數": pub("login_state_key_env: GUILDHALL_TEST_LOGIN_KEY"),
		"檔案":   pub("login_state_key_file: '" + keyFile + "'"),
		"直接寫":  loc("login_state_key: '" + key + "'"),
	} {
		if c, err := ParseConfig([]byte(y)); err != nil || c.Auth.LoginStateKey != key {
			t.Errorf("從%s讀：%q %v，應為 %q", name, c.Auth.LoginStateKey, err, key)
		}
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		"公開網站把它寫在設定檔":            {pub("login_state_key: '" + exact + "'"), "login_state_key_env"},
		"兩種來源並用":                 {pub("login_state_key_env: GUILDHALL_TEST_LOGIN_KEY, login_state_key_file: '" + keyFile + "'"), "只能設一個"},
		"直接寫與檔案並用":               {loc("login_state_key: '" + exact + "', login_state_key_file: '" + keyFile + "'"), "只能設一個"},
		"環境變數沒設":                 {pub("login_state_key_env: " + f.unset), "沒有設"},
		"檔案讀不到":                  {pub("login_state_key_file: '/nonexistent/key'"), "login_state_key_file"},
		"檔案是空的":                  {pub("login_state_key_file: '" + emptyFile + "'"), "是空的"},
		"環境變數裡的值太短":              {pub("login_state_key_env: " + f.shortEnv), "太短"},
		"檔案裡的值差一個位元組":            {pub("login_state_key_file: '" + f.file("short", strings.Repeat("k", auth.MinLoginStateKey-1)+"\n") + "'"), "太短"},
		"經由環境變數與 session_key 相同": {pub("login_state_key_env: " + sessionKeyEnv), "login_state_key"},
		"經由檔案與 session_key 相同":   {pub("login_state_key_file: '" + f.file("same", sessionKey+"\n") + "'"), "login_state_key"},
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
}

// 從 Discord 收錄的設定：機器人權杖比照其他秘密，頻道與時區要明寫。每個反例只改一處。
func TestDiscordConfigRules(t *testing.T) {
	f := newSecretFixture(t)
	const token = "MTk4.Cl2FMQ.a-bot-token"
	t.Setenv("GUILDHALL_TEST_DISCORD_TOKEN", token)
	t.Setenv("GUILDHALL_TEST_DISCORD_PREFIXED", "Bot "+token)
	tokenFile := f.file("discord_token", token+"\n")
	const channels = "channels: [{id: '200000000000000001', group: planning, name: 玩法設計}]"
	const rest = ", time_zone: Asia/Taipei, " + channels
	pub := func(d string) string {
		return f.yaml(secretsPublicURL, "postgres", "url: 'postgres://guild@db/guildhall'", "") + "discord: {" + d + "}\n"
	}
	loc := func(d string) string {
		return f.yaml("http://localhost:8080", "memory", "", "") + "discord: {" + d + "}\n"
	}

	for name, y := range map[string]string{
		"公開網站，檔案":   pub("token_file: '" + tokenFile + "'" + rest),
		"公開網站，環境變數": pub("token_env: GUILDHALL_TEST_DISCORD_TOKEN" + rest),
		"本機開發，直接寫":  loc("token: '" + token + "'" + rest),
	} {
		c, err := ParseConfig([]byte(y))
		if err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
		if c.Discord == nil || c.Discord.Token != token || c.Discord.Rules == nil || len(c.Discord.Channels) != 1 || c.Discord.Channels[0].Name != "玩法設計" {
			t.Errorf("「%s」讀成 %+v", name, c.Discord)
		}
	}
	if c, err := ParseConfig([]byte(f.yaml(secretsPublicURL, "postgres", "url: 'postgres://guild@db/guildhall'", ""))); err != nil || c.Discord != nil {
		t.Errorf("沒寫 discord 就是沒開：%+v %v", c.Discord, err)
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		"公開網站把權杖寫在設定檔": {pub("token: '" + token + "'" + rest), "discord.token_env"},
		"沒給權杖":         {pub("time_zone: Asia/Taipei, " + channels), "discord.token_file"},
		"兩種來源並用":       {pub("token_env: GUILDHALL_TEST_DISCORD_TOKEN, token_file: '" + tokenFile + "'" + rest), "只能設一個"},
		"環境變數沒設":       {pub("token_env: " + f.unset + rest), "沒有設"},
		"檔案讀不到":        {pub("token_file: '/nonexistent/discord_token'" + rest), "token_file"},
		"連 Bot 前綴一起貼":  {pub("token_env: GUILDHALL_TEST_DISCORD_PREFIXED" + rest), "空白"},
		"沒列頻道":         {pub("token_file: '" + tokenFile + "', time_zone: UTC"), "discord.channels"},
		"沒寫時區":         {pub("token_file: '" + tokenFile + "', " + channels), "discord.time_zone"},
		"頻道填成名稱":       {pub("token_file: '" + tokenFile + "', time_zone: UTC, channels: [{id: 玩法設計, group: planning}]"), "頻道 ID"},
		"頻道沒有群組":       {pub("token_file: '" + tokenFile + "', time_zone: UTC, channels: [{id: '200000000000000001'}]"), "group"},
		"鍵打錯字":         {pub("token_file: '" + tokenFile + "', timezone: UTC, " + channels), "timezone"},
		"頻道裡的鍵打錯字":     {pub("token_file: '" + tokenFile + "', time_zone: UTC, channels: [{id: '200000000000000001', groups: planning}]"), "groups"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("應拒絕啟動：\n%s", tc.yaml)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("拒絕了，但原因不是預期的：%v（應提到 %q）", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), "a-bot-token") {
				t.Errorf("錯誤訊息洩漏了權杖：%v", err)
			}
		})
	}
}
