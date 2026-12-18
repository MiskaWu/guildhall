package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
