package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"guildhall/internal/auth"
	"guildhall/internal/auth/authtest"
)

const (
	clientID     = "guildhall-test"
	clientSecret = "test-only-secret"
)

type env struct {
	idp   *authtest.IDP
	svc   *auth.Service
	store *auth.MemoryStore
	app   *httptest.Server
}

// newEnv 起一個假提供者，和一個只掛登入路由與 /whoami 的應用程式。
func newEnv(t *testing.T, mutate func(*auth.Config)) *env {
	t.Helper()
	idp := authtest.New(t, clientID, clientSecret)
	e := &env{idp: idp, store: auth.NewMemoryStore()}
	mux := http.NewServeMux()
	e.app = httptest.NewServer(mux)
	t.Cleanup(e.app.Close)
	cfg := auth.Config{
		Issuer: idp.URL, ClientID: clientID, ClientSecret: clientSecret,
		RedirectURL: e.app.URL + "/auth/callback",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	svc, err := auth.New(cfg, e.store)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	mux.HandleFunc("GET /auth/login", svc.Login)
	mux.HandleFunc("GET /auth/callback", svc.Callback)
	mux.HandleFunc("POST /auth/logout", svc.Logout)
	mux.Handle("GET /whoami", svc.Identify(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, ok := auth.ViewerFrom(r.Context())
		if !ok {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	})))
	return e
}

// browser 是不自動跟隨轉址、但會保存 cookie 的客戶端。
func (e *env) browser(t *testing.T) *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func do(t *testing.T, c *http.Client, method, u string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// startLogin 走到提供者的登入頁，回傳導向的網址。
func (e *env) startLogin(t *testing.T, c *http.Client, query string) string {
	t.Helper()
	resp := do(t, c, "GET", e.app.URL+"/auth/login"+query)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("/auth/login 狀態 %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// login 走完整個登入，回傳 callback 的回應。
func (e *env) login(t *testing.T, c *http.Client, user map[string]any) *http.Response {
	t.Helper()
	q := e.idp.Approve(t, e.startLogin(t, c, "?return_to=/search%3Fq%3Dx"), user)
	return do(t, c, "GET", e.app.URL+"/auth/callback?"+q.Encode())
}

func (e *env) whoami(t *testing.T, c *http.Client) (auth.Viewer, int) {
	t.Helper()
	req, _ := http.NewRequest("GET", e.app.URL+"/whoami", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v auth.Viewer
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	return v, resp.StatusCode
}

func alice() map[string]any {
	return map[string]any{"sub": "u-alice", "name": "Alice", "groups": []string{"企劃組", "全體"}}
}

func TestLoginSuccessCarriesViewerAndGroups(t *testing.T) {
	e := newEnv(t, nil)
	c := e.browser(t)
	resp := e.login(t, c, alice())
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/search?q=x" {
		t.Fatalf("callback 應導回 return_to，實際 %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var session *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" {
			session = ck
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
		t.Fatalf("工作階段 cookie 屬性不對: %+v", session)
	}
	v, status := e.whoami(t, c)
	want := auth.Viewer{Subject: "u-alice", Name: "Alice", Groups: []string{"企劃組", "全體"}}
	if status != 200 || !reflect.DeepEqual(v, want) {
		t.Fatalf("觀看者 %+v (%d)，應為 %+v", v, status, want)
	}
}

func TestSecureCookieIsConfigurable(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.CookieSecure = true })
	c := e.browser(t)
	resp := e.login(t, c, alice())
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" && !ck.Secure {
			t.Fatal("cookie_secure 開啟時工作階段 cookie 必須帶 Secure")
		}
	}
}

func TestGroupsClaimNameIsConfigurable(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.GroupsClaim = "roles"; c.NameClaim = "preferred_username" })
	c := e.browser(t)
	e.login(t, c, map[string]any{"sub": "u-bob", "preferred_username": "bob", "groups": []string{"不該出現"}, "roles": "美術組"})
	v, _ := e.whoami(t, c)
	if v.Name != "bob" || !reflect.DeepEqual(v.Groups, []string{"美術組"}) {
		t.Fatalf("自訂 claim 名稱沒生效: %+v", v)
	}
}

func TestMissingGroupsClaimMeansNoGroups(t *testing.T) {
	e := newEnv(t, nil)
	c := e.browser(t)
	e.login(t, c, map[string]any{"sub": "u-nogroup"})
	v, _ := e.whoami(t, c)
	if v.Groups == nil || len(v.Groups) != 0 || v.Name != "u-nogroup" {
		t.Fatalf("沒有群組 claim 時應是空陣列、名稱退回 subject: %+v", v)
	}
}

func TestLoginRequestUsesPKCEAndPrompt(t *testing.T) {
	e := newEnv(t, nil)
	loc := e.startLogin(t, e.browser(t), "?prompt=login")
	u, _ := url.Parse(loc)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" || q.Get("prompt") != "login" {
		t.Fatalf("授權請求缺 PKCE、nonce 或 prompt: %v", q)
	}
	loc = e.startLogin(t, e.browser(t), "?prompt=none")
	u, _ = url.Parse(loc)
	if u.Query().Has("prompt") {
		t.Fatal("只放行 login 與 select_account，其他 prompt 不該被轉送")
	}
}

func TestCallbackRejections(t *testing.T) {
	type tc struct {
		name   string
		status int
		setup  func(e *env)
		attack func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response
	}
	cb := func(e *env, q url.Values) string { return e.app.URL + "/auth/callback?" + q.Encode() }
	cases := []tc{
		{name: "state 被竄改", status: 400, attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
			q.Set("state", "forged")
			return do(t, c, "GET", cb(e, q))
		}},
		{name: "沒有登入 cookie（別的瀏覽器收到連結）", status: 400, attack: func(t *testing.T, e *env, _ *http.Client, q url.Values) *http.Response {
			return do(t, e.browser(t), "GET", cb(e, q))
		}},
		{name: "提供者回報錯誤", status: 400, attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
			q.Del("code")
			q.Set("error", "access_denied")
			return do(t, c, "GET", cb(e, q))
		}},
		{name: "nonce 不符", status: 401,
			setup: func(e *env) { e.idp.Tweak = func(c map[string]any) { c["nonce"] = "someone-elses-nonce" } },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "ID token 已過期", status: 401,
			setup: func(e *env) { e.idp.Tweak = func(c map[string]any) { c["exp"] = 1000 } },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "簽章金鑰不對", status: 401,
			setup: func(e *env) { e.idp.WrongKey = true },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "對象（aud）不是本服務", status: 401,
			setup: func(e *env) { e.idp.Tweak = func(c map[string]any) { c["aud"] = "another-app" } },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "簽發者（iss）不對", status: 401,
			setup: func(e *env) { e.idp.Tweak = func(c map[string]any) { c["iss"] = "https://evil.example" } },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "token 端點故障", status: 502,
			setup: func(e *env) { e.idp.TokenStatus = 500 },
			attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
				return do(t, c, "GET", cb(e, q))
			}},
		{name: "同一個回呼重放", status: 400, attack: func(t *testing.T, e *env, c *http.Client, q url.Values) *http.Response {
			if first := do(t, c, "GET", cb(e, q)); first.StatusCode != http.StatusFound {
				t.Fatalf("第一次回呼應該成功，實際 %d", first.StatusCode)
			}
			return do(t, c, "GET", cb(e, q))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, nil)
			if c.setup != nil {
				c.setup(e)
			}
			b := e.browser(t)
			q := e.idp.Approve(t, e.startLogin(t, b, ""), alice())
			resp := c.attack(t, e, b, q)
			if resp.StatusCode != c.status {
				t.Fatalf("狀態 %d，應為 %d", resp.StatusCode, c.status)
			}
			if strings.Contains(c.name, "重放") {
				// 重放被拒之外，第一次登入的工作階段不受影響，這裡只確認失敗不會留下新 cookie。
				for _, ck := range resp.Cookies() {
					if ck.Name == "guildhall_session" && ck.MaxAge >= 0 {
						t.Fatal("被拒絕的回呼不該發工作階段")
					}
				}
				return
			}
			if _, status := e.whoami(t, b); status != http.StatusUnauthorized {
				t.Fatalf("登入被拒絕後不該有工作階段，whoami=%d", status)
			}
		})
	}
}

func TestLogoutInvalidatesSession(t *testing.T) {
	e := newEnv(t, nil)
	c := e.browser(t)
	resp := e.login(t, c, alice())
	var stolen *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" {
			stolen = ck
		}
	}
	if resp := do(t, c, "POST", e.app.URL+"/auth/logout"); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("登出狀態 %d", resp.StatusCode)
	}
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatalf("登出後 whoami=%d，應為 401", status)
	}
	// 就算有人保留了舊 cookie，伺服器端也已經刪掉。
	req, _ := http.NewRequest("GET", e.app.URL+"/whoami", nil)
	req.AddCookie(stolen)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("登出前的 cookie 重送後=%d，工作階段沒有真正失效", r.StatusCode)
	}
	if resp := do(t, e.browser(t), "POST", e.app.URL+"/auth/logout"); resp.StatusCode != http.StatusNoContent {
		t.Fatal("沒登入時登出也應回 204")
	}
}

func TestSwitchingIdentityInvalidatesOldSession(t *testing.T) {
	e := newEnv(t, nil)
	c := e.browser(t)
	resp := e.login(t, c, alice())
	var aliceCookie *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" {
			aliceCookie = ck
		}
	}
	e.login(t, c, map[string]any{"sub": "u-bob", "name": "Bob", "groups": []string{"美術組"}})
	if v, _ := e.whoami(t, c); v.Subject != "u-bob" {
		t.Fatalf("換身分後應是 bob，實際 %+v", v)
	}
	req, _ := http.NewRequest("GET", e.app.URL+"/whoami", nil)
	req.AddCookie(aliceCookie)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("換身分後 alice 的舊工作階段仍有效 (%d)", r.StatusCode)
	}
}

func TestExpiredSessionIsRejected(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.SessionTTL = 1 }) // 1 奈秒
	c := e.browser(t)
	e.login(t, c, alice())
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatalf("工作階段過期後應 401，實際 %d", status)
	}
}

func TestReturnToOnlyAllowsLocalPaths(t *testing.T) {
	for in, want := range map[string]string{
		"/a/b?c=d":           "/a/b?c=d",
		"":                   "/",
		"https://evil.test/": "/",
		"//evil.test/":       "/",
		"/\\evil.test":       "/",
		"relative":           "/",
	} {
		e := newEnv(t, nil)
		b := e.browser(t)
		q := e.idp.Approve(t, e.startLogin(t, b, "?return_to="+url.QueryEscape(in)), alice())
		resp := do(t, b, "GET", e.app.URL+"/auth/callback?"+q.Encode())
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("return_to=%q 導向 %q，應為 %q", in, got, want)
		}
	}
}

func TestProviderDownDoesNotBreakConstruction(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	svc, err := auth.New(auth.Config{Issuer: dead.URL, ClientID: "a", ClientSecret: "b", RedirectURL: "http://x/cb"}, auth.NewMemoryStore())
	if err != nil {
		t.Fatalf("提供者暫時連不上不該讓建立失敗: %v", err)
	}
	rec := httptest.NewRecorder()
	svc.Login(rec, httptest.NewRequest("GET", "/auth/login", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("提供者連不上時登入應回 502，實際 %d", rec.Code)
	}
}

func TestConfigValidation(t *testing.T) {
	if _, err := auth.New(auth.Config{Issuer: "http://x"}, auth.NewMemoryStore()); err == nil {
		t.Fatal("缺少 client_id 等必填欄位時應報錯")
	}
}
