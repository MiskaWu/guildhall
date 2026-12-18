package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/auth/devidp"
	"guildhall/internal/knowledge"
)

// 開發設定與 Casdoor 初始資料是手寫的兩份檔案，彼此要對得上，改一邊忘了另一邊會讓登入在本機壞掉。
func TestDevConfigsMatchCasdoorInitData(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "dev")
	raw, err := os.ReadFile(filepath.Join(dir, "init_data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var init struct {
		Applications []struct {
			Name         string   `json:"name"`
			ClientID     string   `json:"clientId"`
			ClientSecret string   `json:"clientSecret"`
			RedirectURIs []string `json:"redirectUris"`
			GrantTypes   []string `json:"grantTypes"`
		} `json:"applications"`
		Users []struct {
			Name   string   `json:"name"`
			Groups []string `json:"groups"`
		} `json:"users"`
		Groups []struct {
			Name        string `json:"name"`
			Owner       string `json:"owner"`
			DisplayName string `json:"displayName"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(raw, &init); err != nil || len(init.Applications) != 1 {
		t.Fatalf("init_data.json 讀不懂: %v", err)
	}
	app := init.Applications[0]
	// 沒有 refresh_token，Casdoor 會拒絕 refresh，每個人登入 10 分鐘後就被登出（實測過）。
	for _, g := range []string{"authorization_code", "refresh_token"} {
		if !slices.Contains(app.GrantTypes, g) {
			t.Errorf("應用程式的 grantTypes %v 缺少 %s", app.GrantTypes, g)
		}
	}
	members := func(group string) []string {
		var out []string
		for _, u := range init.Users {
			if slices.Contains(u.Groups, group) {
				out = append(out, u.Name)
			}
		}
		return out
	}

	// 兩種開發用法各有一份設定：直接連後端（:8080），和前端 Vite dev server 代理（:5173）。
	for file, publicURL := range map[string]string{
		"server.dev.yaml":      "http://localhost:8080",
		"server.dev-vite.yaml": "http://localhost:5173",
	} {
		t.Run(file, func(t *testing.T) {
			cfg, err := LoadConfig(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.PublicURL != publicURL {
				t.Errorf("public_url=%q，應為 %q", cfg.PublicURL, publicURL)
			}
			if !slices.Contains(app.RedirectURIs, cfg.Auth.RedirectURL) {
				t.Errorf("redirect_url %q 沒登記在 Casdoor 應用程式的 redirectUris %v", cfg.Auth.RedirectURL, app.RedirectURIs)
			}
			if cfg.Auth.ClientID != app.ClientID || cfg.Auth.ClientSecret != app.ClientSecret {
				t.Errorf("client id／secret 與 init_data.json 不同")
			}
			// seed 的路徑相對於專案根目錄（server 從那裡啟動）；它的群組必須是 Casdoor 真的發得出來的群組，
			// 不然種子資料沒有人看得到，開發者只會以為「搜尋壞了」。
			if cfg.Seed == "" {
				t.Fatal("開發設定應指定 seed，前端開發才有資料")
			}
			lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
			if _, err := ApplySeed(context.Background(), lib, filepath.Join("..", "..", cfg.Seed)); err != nil {
				t.Fatalf("seed 套用失敗: %v", err)
			}
			groupsOf := func(user string) []string {
				for _, u := range init.Users {
					if u.Name == user {
						return u.Groups
					}
				}
				t.Fatalf("init_data.json 沒有使用者 %s", user)
				return nil
			}
			count := func(user, terms string) int {
				res, err := lib.Search(context.Background(), knowledge.Viewer{Subject: user, Groups: groupsOf(user)}, knowledge.Query{Terms: terms})
				if err != nil {
					t.Fatal(err)
				}
				return len(res.Docs)
			}
			if count("alice", "升星") != 1 || count("bob", "升星") != 0 {
				t.Errorf("升星文件屬於企劃組：alice 應看到 1 份、bob 0 份，實際 %d、%d", count("alice", "升星"), count("bob", "升星"))
			}
			if count("bob", "配色") != 1 || count("alice", "配色") != 0 {
				t.Errorf("配色文件屬於美術組：bob 應看到 1 份、alice 0 份")
			}
			if count("alice", "手冊") != 1 || count("bob", "手冊") != 1 {
				t.Errorf("手冊屬於全體：兩人都應看到")
			}
			// 群組的顯示名稱：設定的 groups 要涵蓋 Casdoor 的每一個群組，名稱與 init_data.json 的顯示名稱相同（管理群組也要命名）。
			named := map[string]string{}
			for _, g := range cfg.Groups {
				named[g.ID] = g.Name
			}
			if len(named) != len(init.Groups) {
				t.Errorf("設定命名了 %d 個群組，init_data.json 有 %d 個", len(named), len(init.Groups))
			}
			for _, g := range init.Groups {
				if id := g.Owner + "/" + g.Name; named[id] != g.DisplayName {
					t.Errorf("群組 %s 的顯示名稱：設定 %q，init_data.json %q", id, named[id], g.DisplayName)
				}
			}
			// seed 的來源必須在契約的固定清單裡；否則同一份資料經上傳會被擋，種子卻能進去，兩邊不一致。
			seedRaw, err := os.ReadFile(filepath.Join("..", "..", cfg.Seed))
			if err != nil {
				t.Fatal(err)
			}
			var events []struct{ Action, Source string }
			if err := json.Unmarshal(seedRaw, &events); err != nil {
				t.Fatal(err)
			}
			for i, e := range events {
				if e.Action == "capture" && !knowledge.ValidSource(e.Source) {
					t.Errorf("seed 第 %d 筆的來源 %q 不在 %v", i+1, e.Source, knowledge.Sources())
				}
			}
			if len(cfg.AdminGroups) == 0 {
				t.Fatal("開發設定應指定管理者群組")
			}
			for _, g := range cfg.AdminGroups {
				// 管理者群組專屬於管理，不和內容群組（企劃組、美術組、全體）共用，
				// 否則「某組的人」會連帶變成管理者。
				if got := members(g); !slices.Equal(got, []string{"dave"}) {
					t.Errorf("管理者群組 %q 的成員 %v，應只有 dave", g, got)
				}
				if strings.HasSuffix(g, "/planning") || strings.HasSuffix(g, "/art") || strings.HasSuffix(g, "/everyone") {
					t.Errorf("管理者群組不該是內容群組 %q", g)
				}
			}
		})
	}
}

// 假登入服務（cmd/devidp）要能無縫換掉 Casdoor：帳號、顯示名稱、群組與應用程式的 client 都要和 init_data.json、開發設定一致。
func TestDevIdpMatchesCasdoorInitDataAndDevConfig(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "dev")
	raw, err := os.ReadFile(filepath.Join(dir, "init_data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var init struct {
		Applications []struct{ ClientID, ClientSecret string } `json:"applications"`
		Users        []struct {
			Name        string   `json:"name"`
			DisplayName string   `json:"displayName"`
			Groups      []string `json:"groups"`
		} `json:"users"`
	}
	if err := json.Unmarshal(raw, &init); err != nil {
		t.Fatal(err)
	}
	if len(init.Users) != len(devidp.Accounts) {
		t.Fatalf("init_data.json 有 %d 個使用者，devidp 有 %d 個", len(init.Users), len(devidp.Accounts))
	}
	for _, u := range init.Users {
		a, ok := devidp.AccountByName(u.Name)
		if !ok {
			t.Errorf("devidp 沒有帳號 %s", u.Name)
			continue
		}
		if a.DisplayName != u.DisplayName || !slices.Equal(a.Groups, u.Groups) {
			t.Errorf("%s：devidp（%q %v）與 init_data.json（%q %v）不同", u.Name, a.DisplayName, a.Groups, u.DisplayName, u.Groups)
		}
	}
	if len(init.Applications) != 1 || init.Applications[0].ClientID != devidp.DevClientID || init.Applications[0].ClientSecret != devidp.DevClientSecret {
		t.Errorf("devidp 的預設 client 與 init_data.json 不同")
	}
	for _, file := range []string{"server.dev.yaml", "server.dev-vite.yaml"} {
		cfg, err := LoadConfig(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.ClientID != devidp.DevClientID || cfg.Auth.ClientSecret != devidp.DevClientSecret {
			t.Errorf("%s 的 client 與 devidp 預設不同", file)
		}
		if cfg.Auth.Issuer != "http://localhost:8000" || devidp.DevListen != "127.0.0.1:8000" {
			t.Errorf("%s 的 issuer %q 與 devidp 預設（%s）對不上", file, cfg.Auth.Issuer, devidp.DevListen)
		}
	}
}

// 開發文件（README、login.mjs、smoke.sh）裡寫的 E2E_* 環境變數，前端的 e2e 程式真的要讀得到：
// 文件曾經寫 E2E_STORAGE_STATE，測試卻只認 E2E_STATE_DIR，照做結束碼 1。前端 e2e 的做法只留 web/e2e/README.md 一份，
// 這裡的文件不重述，只指過去（不能再出現完整的 playwright 指令）。
func TestDevDocsOnlyNameEnvironmentVariablesTheE2ECodeReads(t *testing.T) {
	root := filepath.Join("..", "..")
	read := map[string]bool{} // 前端 e2e 程式實際讀的環境變數
	reads := regexp.MustCompile(`process\.env\.(E2E_[A-Z_]+)`)
	for _, pat := range []string{"web/playwright.config.ts", "web/e2e/real/*.ts", "web/e2e/real/*.mjs", "web/e2e/fake/*.ts"} {
		files, _ := filepath.Glob(filepath.Join(root, pat))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range reads.FindAllStringSubmatch(string(b), -1) {
				read[m[1]] = true
			}
		}
	}
	if !read["E2E_BASE_URL"] || !read["E2E_STATE_DIR"] {
		t.Fatalf("前端 e2e 讀的環境變數讀不到（%v）：路徑或寫法變了，這個測試要跟著改", read)
	}
	named := regexp.MustCompile(`E2E_[A-Z_]+`)
	for _, name := range []string{"README.md", "login.mjs", "smoke.sh"} {
		b, err := os.ReadFile(filepath.Join(root, "deploy", "dev", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range named.FindAllString(string(b), -1) {
			if !read[v] {
				t.Errorf("deploy/dev/%s 寫了 %s，前端 e2e 沒有讀它（照做會失敗）", name, v)
			}
		}
		if name == "README.md" {
			if strings.Contains(string(b), "playwright test") {
				t.Errorf("README 不該重述前端 e2e 的指令，只指向 web/e2e/README.md")
			}
			if !strings.Contains(string(b), "web/e2e/README.md") {
				t.Errorf("README 要指向 web/e2e/README.md")
			}
		}
	}
}
