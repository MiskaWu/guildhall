package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 「由誰收錄」與頁首的人名取自 name_claim（預設 name，在 Casdoor 是使用者自己改不了的帳號）。
// 使用者能自己改的欄位（Casdoor 的 displayName）被改成別人的名字時，兩處都不跟著變：審查第 3 項，
// alice 把顯示名稱改成「Dave（管理者）」，她上傳的文件就顯示成管理者收錄。
func TestRecorderNameIgnoresTheNameUsersCanEditThemselves(t *testing.T) {
	claims := map[string]any{"sub": "u-alice", "name": "alice", "displayName": "Alice（企劃）", "groups": []string{"planning", "everyone"}}
	recorder := func(f *fixture, c *http.Client, doc string) (name, me string) {
		t.Helper()
		_, body := f.get(t, c, "GET", "/api/docs/"+doc)
		var page struct {
			Sharings []struct {
				Version    int                            `json:"version"`
				RecordedBy struct{ Subject, Name string } `json:"recordedBy"`
			} `json:"sharings"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Sharings) == 0 {
			t.Fatalf("文件頁 %v %s", err, body)
		}
		_, mebody := f.get(t, c, "GET", "/api/me")
		var m struct{ Name string }
		if err := json.Unmarshal([]byte(mebody), &m); err != nil {
			t.Fatal(err)
		}
		// 清單是「依比對順序」，不保證最新的在最後：取版本最大的那筆（最近一次收錄）。
		newest := page.Sharings[0]
		for _, sh := range page.Sharings {
			if sh.Version > newest.Version {
				newest = sh
			}
		}
		return newest.RecordedBy.Name, m.Name
	}
	run := func(t *testing.T, mutate func(*Config)) (before, after, meBefore, meAfter string) {
		f := newFixtureWith(t, func(c *Config) {
			c.Auth.ClaimsMaxAge = 50 * time.Millisecond // 很快就重新向提供者確認，改名才傳得進來
			if mutate != nil {
				mutate(c)
			}
		})
		c := f.loggedIn(t, claims)
		resp, body := f.upload(t, c, validFields("planning"), "a.md", "第一版")
		if resp.StatusCode != 201 {
			t.Fatalf("上傳 %d %s", resp.StatusCode, body)
		}
		var rec struct{ Doc string }
		decode(t, body, &rec)
		before, meBefore = recorder(f, c, rec.Doc)
		// 使用者在身分提供者那邊把自己能改的顯示名稱改成管理者的名字，過了確認間隔，再上傳第二版。
		f.idp.UpdateUser("u-alice", func(cl map[string]any) { cl["displayName"] = "Dave（管理者）" })
		calls := f.idp.RefreshCalls()
		time.Sleep(80 * time.Millisecond)
		if resp, body := f.upload(t, c, append(validFields("planning"), formField{"doc", rec.Doc}), "a.md", "第二版"); resp.StatusCode != 201 {
			t.Fatalf("第二次上傳 %d %s", resp.StatusCode, body)
		}
		if f.idp.RefreshCalls() == calls {
			t.Fatal("測試前置：改名之後應該重新向提供者確認過，否則沒有測到任何事")
		}
		after, meAfter = recorder(f, c, rec.Doc)
		return
	}

	// 預設的 name_claim：兩處都是帳號名稱，改顯示名稱不影響。
	before, after, meBefore, meAfter := run(t, nil)
	if before != "alice" || after != "alice" || meBefore != "alice" || meAfter != "alice" {
		t.Fatalf("收錄者與 /api/me 的名稱都該是帳號 alice，不隨顯示名稱變：收錄者 %q→%q，me %q→%q", before, after, meBefore, meAfter)
	}
	// 對照：明寫 name_claim: displayName 才會跟著變，證明上面的測試測得到差別，而且這就是被拿來冒充的那條路。
	_, after, _, meAfter = run(t, func(c *Config) { c.Auth.NameClaim = "displayName" })
	if after != "Dave（管理者）" || meAfter != "Dave（管理者）" {
		t.Fatalf("對照組：name_claim 設成 displayName，名稱應跟著變成 Dave（管理者），實際收錄者 %q、me %q", after, meAfter)
	}
}

// 兩份開發設定不寫 name_claim（用預設的 name）：寫成 displayName 就等於接受使用者自己能改的名稱。
func TestDevConfigsDoNotUseAnEditableName(t *testing.T) {
	for _, name := range []string{"server.dev.yaml", "server.dev-vite.yaml"} {
		cfg, err := LoadConfig(filepath.Join("..", "..", "deploy", "dev", name))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.NameClaim != "" && cfg.Auth.NameClaim != "name" {
			t.Errorf("%s 的 name_claim 是 %q：Casdoor 的 displayName 使用者能自己改，會被拿來冒充別人；要用 name（帳號）", name, cfg.Auth.NameClaim)
		}
	}
	// 預設值本身就是 name。
	if got := (Config{}).Auth.WithDefaults().NameClaim; got != "name" {
		t.Errorf("name_claim 的預設值是 %q，應為 name", got)
	}
	// 文件要寫明理由與實測版本。
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "dev", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name_claim", "displayName", "2.404.0", "2026-12-21"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("deploy/dev/README.md 要寫明 name_claim 的規則與實測版本，缺少 %q", want)
		}
	}
}
