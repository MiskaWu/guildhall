package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"guildhall/internal/auth"
)

// 設定的上限與回呼網址。每個反例都從合法的對照組只改一處。
func TestClaimsMaxAgeAndRedirectURLRules(t *testing.T) {
	const clientEnv = "GUILDHALL_TEST_LIMITS_CLIENT_SECRET"
	t.Setenv(clientEnv, "a-long-random-secret-from-the-environment")
	useSessionKeyEnv(t)
	public := func(authBody string) string {
		return publicYAML("https://wiki.example") + "auth: {issuer: 'https://login.example', client_secret_env: " + clientEnv +
			", session_key_env: " + sessionKeyEnv + ", " + authBody + "}\n"
	}
	local := func(authBody string) string {
		return localYAML("http://localhost:8080") + "auth: {client_secret: dev-only, " + authBody + "}\n"
	}

	for name, y := range map[string]string{
		"claims_max_age 剛好一小時":      public("claims_max_age: 1h, session_ttl: 8h"),
		"claims_max_age 沒寫":         public("session_ttl: 8h"),
		"redirect_url 是同源的 https":   public("redirect_url: 'https://wiki.example/auth/callback'"),
		"redirect_url 主機大小寫不同":      public("redirect_url: 'https://Wiki.Example/auth/callback'"),
		"redirect_url 沒寫":           public("session_ttl: 8h"),
		"本機開發的 redirect_url 不限制":    local("redirect_url: 'http://127.0.0.1:5173/auth/callback'"),
		"本機開發 claims_max_age 一小時":   local("claims_max_age: 1h"),
		"公開網站 claims_max_age 一分鐘":   public("claims_max_age: 1m"),
		"公開網站非預設埠的 redirect_url 同源": strings.Replace(public("redirect_url: 'https://wiki.example:8443/auth/callback'"), "https://wiki.example\n", "https://wiki.example:8443\n", 1),
	} {
		if _, err := ParseConfig([]byte(y)); err != nil {
			t.Fatalf("對照組「%s」應通過: %v", name, err)
		}
	}

	for name, tc := range map[string]struct{ yaml, wantErr string }{
		"claims_max_age 多一分鐘":       {public("claims_max_age: 61m, session_ttl: 8h"), "claims_max_age"},
		"claims_max_age 一年":         {public("claims_max_age: 8760h, session_ttl: 8760h"), "claims_max_age"},
		"本機開發的 claims_max_age 也有上限": {local("claims_max_age: 2h, session_ttl: 8h"), "claims_max_age"},
		"redirect_url 是 http":       {public("redirect_url: 'http://wiki.example/auth/callback'"), "明文"},
		"redirect_url 是別的主機":        {public("redirect_url: 'https://other.example/auth/callback'"), "同源"},
		"redirect_url 是別的埠":         {public("redirect_url: 'https://wiki.example:8443/auth/callback'"), "同源"},
		"redirect_url 是子網域":         {public("redirect_url: 'https://login.wiki.example/auth/callback'"), "同源"},
		"redirect_url 不是網址":         {public("redirect_url: 'not a url'"), "https"},
		"redirect_url 沒有 scheme":    {public("redirect_url: '//wiki.example/auth/callback'"), "https"},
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
	if auth.MaxClaimsMaxAge != time.Hour {
		t.Errorf("上限是一小時（文件對外說 10 分鐘內生效，上限放寬到這裡為止），實際 %v", auth.MaxClaimsMaxAge)
	}
}

// 帶著工作階段、身分資料到期、提供者暫時連不上：每一條要登入的路由回 503 並帶 Retry-After（不是 401），
// 工作階段還在；不需要登入的路由照常。提供者恢復後同一個 cookie 直接可用。
func TestIdentityProviderOutageIsBusyNotSignedOut(t *testing.T) {
	g := newFixtureWith(t, func(c *Config) { c.Auth.ClaimsMaxAge = 50 * time.Millisecond })
	alice := g.loggedIn(t, aliceClaims)
	if r, _ := g.get(t, alice, "GET", "/api/me"); r.StatusCode != http.StatusOK {
		t.Fatalf("對照：剛登入應 200，實際 %d", r.StatusCode)
	}
	g.idp.FailRefreshes(1000, http.StatusServiceUnavailable)
	time.Sleep(80 * time.Millisecond)
	for _, route := range g.srv.Routes() {
		if route.Access != Authenticated {
			continue
		}
		method, path := probe(route.Pattern)
		r, body := g.get(t, alice, method, path)
		if r.StatusCode != http.StatusServiceUnavailable || r.Header.Get("Retry-After") == "" || r.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s：提供者暫時故障時應是帶 Retry-After 的 503 problem+json，實際 %d %q %s", route.Pattern, r.StatusCode, r.Header.Get("Retry-After"), body)
		}
	}
	if r, _ := g.get(t, alice, "GET", "/api/branding"); r.StatusCode != http.StatusOK {
		t.Errorf("不需要登入的路由不受影響，實際 %d", r.StatusCode)
	}
	if r, _ := g.get(t, anon(), "GET", "/api/me"); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("沒有工作階段的人仍是 401（503 只給「有工作階段、確認不了」的），實際 %d", r.StatusCode)
	}
	g.idp.FailRefreshes(0, 0)
	if r, _ := g.get(t, alice, "GET", "/api/me"); r.StatusCode != http.StatusOK {
		t.Fatalf("提供者恢復後同一個 cookie 應直接可用（工作階段沒被刪），實際 %d", r.StatusCode)
	}
}
