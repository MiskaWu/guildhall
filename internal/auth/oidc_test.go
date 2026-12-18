package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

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
	clock *fakeClock
}

// fakeClock 讓測試把時間往前撥，不必真的等十分鐘。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newEnv 起一個假提供者，和一個只掛登入路由與 /whoami 的應用程式。
func newEnv(t *testing.T, mutate func(*auth.Config)) *env {
	t.Helper()
	idp := authtest.New(t, clientID, clientSecret)
	e := &env{idp: idp, store: auth.NewMemoryStore(), clock: &fakeClock{t: time.Now()}}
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
	svc, err := auth.New(cfg, e.store, auth.WithClock(e.clock.Now))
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
	q := e.idp.Approve(t, e.startLogin(t, c, "?next=/search%3Fq%3Dx"), user)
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
		t.Fatalf("callback 應導回 next，實際 %d %q", resp.StatusCode, resp.Header.Get("Location"))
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

func TestSecureModeUsesHostPrefixedCookies(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.Secure = true })
	c := e.browser(t)
	// 登入用的 cookie 與工作階段 cookie 都要有 Secure、__Host- 前綴、Path=/、沒有 Domain。
	check := func(what string, cookies []*http.Cookie, name string) {
		t.Helper()
		for _, ck := range cookies {
			if ck.Name != name {
				continue
			}
			if !ck.Secure || !ck.HttpOnly || ck.Path != "/" || ck.Domain != "" {
				t.Errorf("%s cookie 不符 __Host- 的要求: %+v", what, ck)
			}
			return
		}
		t.Errorf("%s：找不到 %s", what, name)
	}
	resp := do(t, c, "GET", e.app.URL+"/auth/login")
	check("登入用", resp.Cookies(), "__Host-guildhall_session_login")
	q := e.idp.Approve(t, resp.Header.Get("Location"), alice())
	resp = do(t, c, "GET", e.app.URL+"/auth/callback?"+q.Encode())
	check("工作階段", resp.Cookies(), "__Host-guildhall_session")
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" {
			t.Error("Secure 模式不該再發沒有前綴的 cookie")
		}
	}
	// 登出清的也是同一個名字。
	resp = do(t, c, "POST", e.app.URL+"/auth/logout")
	cleared := false
	for _, ck := range resp.Cookies() {
		cleared = cleared || (ck.Name == "__Host-guildhall_session" && ck.MaxAge < 0)
	}
	if !cleared {
		t.Error("登出沒有清掉 __Host-guildhall_session")
	}
}

func TestPlainModeCookiesAreNotSecure(t *testing.T) {
	e := newEnv(t, nil)
	resp := do(t, e.browser(t), "GET", e.app.URL+"/auth/login")
	for _, ck := range resp.Cookies() {
		if ck.Secure || strings.HasPrefix(ck.Name, "__Host-") {
			t.Errorf("http 的本機開發不該發 Secure 或 __Host- cookie: %+v", ck)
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
	e := newEnv(t, func(c *auth.Config) { c.SessionTTL = time.Minute; c.ClaimsMaxAge = time.Minute })
	c := e.browser(t)
	e.login(t, c, alice())
	if _, status := e.whoami(t, c); status != http.StatusOK {
		t.Fatalf("剛登入應有效，實際 %d", status)
	}
	e.clock.Advance(61 * time.Second)
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatalf("工作階段過期後應 401，實際 %d", status)
	}
	if e.idp.RefreshCalls() != 0 {
		t.Fatal("過了絕對上限就不該再向提供者 refresh")
	}
}

func TestClaimsMaxAgeCannotExceedSessionTTL(t *testing.T) {
	_, err := auth.New(auth.Config{Issuer: "http://x", ClientID: "a", ClientSecret: "b", RedirectURL: "http://x/cb",
		SessionTTL: time.Hour, ClaimsMaxAge: 2 * time.Hour}, auth.NewMemoryStore())
	if err == nil {
		t.Fatal("claims_max_age 大於 session_ttl 應報錯")
	}
}

func TestNextOnlyAllowsLocalPaths(t *testing.T) {
	// 輸入是「next 參數解碼一次之後」的值；測試會把它 query-escape 再送出。
	allowed := []string{"/a/b?c=d", "/docs/spec.v2?v=1", "/search?q=%E4%B8%AD%E6%96%87", "/文件/一", "/", "/#frag"}
	rejected := []string{
		"", "relative", "https://evil.test/", "http:/evil.test", "//evil.test/", "///evil.test",
		"/\\evil.test", "/\\\\host", // 反斜線：瀏覽器把 \ 當成 /
		"/\t/evil.example", "/\n/evil.example", "/\r/evil.example", "/\x00/x", "/\x1f/x", "/\x7f/x", // 控制字元會被瀏覽器刪掉，剩下 //
		"/ \t/evil.example", "/?q=\t",
		"/%09/evil.example", "/%0a/evil.example", "/%0D/evil.example", "/%00", "/%7f/x", // 解碼後是控制字元
		"/%5chost", "/%5Chost", "/%2f/evil.example", "/%2F%2Fevil.example", // 解碼後是反斜線或 //
		"/" + strings.Repeat("a", 2000), // 太長：登入用 cookie 放不下
	}
	e := newEnv(t, nil)
	check := func(in, want string) {
		b := e.browser(t)
		q := e.idp.Approve(t, e.startLogin(t, b, "?next="+url.QueryEscape(in)), alice())
		// 不經過 http.Client：它會先解析 Location，遇到控制字元就報錯，看不到伺服器實際送了什麼。
		u := e.app.URL + "/auth/callback?" + q.Encode()
		req, _ := http.NewRequest("GET", u, nil)
		pu, _ := url.Parse(u)
		for _, c := range b.Jar.Cookies(pu) {
			req.AddCookie(c)
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Errorf("next=%q 讓伺服器送出連傳輸層都解析不了的回應: %v", in, err)
			return
		}
		resp.Body.Close()
		got := resp.Header.Get("Location")
		if got != want {
			t.Errorf("next=%q 導向 %q，應為 %q", in, got, want)
		}
		// 不管輸入是什麼，輸出一定是同源的單一斜線開頭路徑。
		if u, err := url.Parse(got); err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(got, "/") || strings.HasPrefix(got, "//") || strings.ContainsAny(got, "\\\t\n\r") {
			t.Errorf("next=%q 產生了不安全的 Location %q", in, got)
		}
	}
	for _, in := range allowed {
		want := in
		if in == "/文件/一" {
			want = "/%e6%96%87%e4%bb%b6/%e4%b8%80" // http.Redirect 會把非 ASCII 轉成百分比編碼
		}
		check(in, want)
	}
	for _, in := range rejected {
		check(in, "/")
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

// 沒登入的人能打 /auth/login 多少次都行，伺服器不能因此記住越來越多東西。
func TestLoginFloodDoesNotGrowServerMemory(t *testing.T) {
	e := newEnv(t, nil)
	flood := func(n int) {
		for i := 0; i < n; i++ {
			rec := httptest.NewRecorder()
			e.svc.Login(rec, httptest.NewRequest("GET", "/auth/login?next=/x", nil))
			if rec.Code != http.StatusFound {
				t.Fatalf("登入應導向提供者，實際 %d", rec.Code)
			}
		}
	}
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	flood(200) // 暖機：第一次會做 discovery、配置各種快取
	before := heap()
	const n = 30000
	flood(n)
	after := heap()
	// 每筆等待中的登入若在伺服器端留 300 位元組，三萬筆就是 9 MB；容許 3 MB 的雜訊。
	if after > before && after-before > 3<<20 {
		t.Fatalf("%d 次未登入的 /auth/login 之後，堆積增加了 %.1f MB：伺服器端記住了等待中的登入", n, float64(after-before)/(1<<20))
	}
}

// ---- 等待完成的登入：整份加密放在瀏覽器的 cookie ----

func TestLoginCookieHoldsNoServerSideState(t *testing.T) {
	e := newEnv(t, nil)
	resp := do(t, e.browser(t), "GET", e.app.URL+"/auth/login?next=/x")
	var login *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session_login" {
			login = ck
		}
	}
	if login == nil || !login.HttpOnly || login.MaxAge != 600 {
		t.Fatalf("登入用 cookie 應是 HttpOnly、10 分鐘: %+v", login)
	}
	loc, _ := url.Parse(resp.Header.Get("Location"))
	// 加密：cookie 裡看不到 state、nonce 或 PKCE verifier 的明文。
	for _, secret := range []string{loc.Query().Get("state"), loc.Query().Get("nonce"), "/x"} {
		if strings.Contains(login.Value, secret) {
			t.Errorf("登入用 cookie 明文含有 %q", secret)
		}
	}
}

func TestLoginCookieRejections(t *testing.T) {
	for name, tamper := range map[string]func(e *env, c *http.Client, loginURL string) *http.Client{
		"cookie 被改一個字元": func(e *env, c *http.Client, loginURL string) *http.Client {
			return withCookieValue(t, e, c, "guildhall_session_login", func(v string) string {
				b := []byte(v)
				b[len(b)/2] ^= 1
				return string(b)
			})
		},
		"cookie 被截短": func(e *env, c *http.Client, loginURL string) *http.Client {
			return withCookieValue(t, e, c, "guildhall_session_login", func(v string) string { return v[:len(v)/2] })
		},
		"cookie 是亂碼": func(e *env, c *http.Client, loginURL string) *http.Client {
			return withCookieValue(t, e, c, "guildhall_session_login", func(string) string { return "AAAA" })
		},
		"超過十分鐘才回來": func(e *env, c *http.Client, loginURL string) *http.Client {
			e.clock.Advance(10*time.Minute + time.Second)
			return c
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			c := e.browser(t)
			loc := e.startLogin(t, c, "")
			q := e.idp.Approve(t, loc, alice())
			c = tamper(e, c, loc)
			resp := do(t, c, "GET", e.app.URL+"/auth/callback?"+q.Encode())
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("狀態 %d，應為 400", resp.StatusCode)
			}
			if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
				t.Fatal("被拒絕的登入不該產生工作階段")
			}
		})
	}
}

func TestLoginCookieFromAnotherInstanceIsRejected(t *testing.T) {
	// 沒設 login_state_key 時每次啟動各自隨機產生；別的實例（或重啟前）發的 cookie 不能用。
	// cookie jar 以主機為界、不分埠，所以送給 b 的請求會自動帶上 a 發的 cookie。
	a, b := newEnv(t, nil), newEnv(t, nil)
	c := a.browser(t)
	q := a.idp.Approve(t, a.startLogin(t, c, ""), alice())
	if resp := do(t, c, "GET", b.app.URL+"/auth/callback?"+q.Encode()); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("別的實例的登入 cookie 應被拒絕，實際 %d", resp.StatusCode)
	}
}

func TestSharedLoginStateKeyLetsAnotherInstanceFinishTheLogin(t *testing.T) {
	// 設了 login_state_key 的多個實例：登入從一台開始、回呼落在另一台也能完成。
	e := newEnv(t, func(c *auth.Config) { c.LoginStateKey = "shared-test-key-0123456789-abcdefghij" })
	cfg := auth.Config{
		Issuer: e.idp.URL, ClientID: clientID, ClientSecret: clientSecret,
		RedirectURL: e.app.URL + "/auth/callback", LoginStateKey: "shared-test-key-0123456789-abcdefghij",
	}
	store2 := auth.NewMemoryStore()
	svc2, err := auth.New(cfg, store2)
	if err != nil {
		t.Fatal(err)
	}
	app2 := httptest.NewServer(http.HandlerFunc(svc2.Callback))
	t.Cleanup(app2.Close)

	c := e.browser(t)
	q := e.idp.Approve(t, e.startLogin(t, c, "?next=/from-a"), alice())
	resp := do(t, c, "GET", app2.URL+"/auth/callback?"+q.Encode())
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/from-a" {
		t.Fatalf("第二個實例應能完成登入，實際 %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func withCookieValue(t *testing.T, e *env, c *http.Client, name string, f func(string) string) *http.Client {
	t.Helper()
	u, _ := url.Parse(e.app.URL)
	var out []*http.Cookie
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == name {
			ck.Value = f(ck.Value)
		}
		out = append(out, ck)
	}
	nb := e.browser(t)
	nb.Jar.SetCookies(u, out)
	return nb
}

// ---- 身分資料重新確認（群組變動、停權）與強制登出 ----

func (e *env) loginAs(t *testing.T, claims map[string]any) (*http.Client, *http.Cookie) {
	t.Helper()
	c := e.browser(t)
	resp := e.login(t, c, claims)
	for _, ck := range resp.Cookies() {
		if ck.Name == "guildhall_session" {
			return c, ck
		}
	}
	t.Fatal("登入後沒有工作階段 cookie")
	return nil, nil
}

func TestGroupChangesTakeEffectWithinClaimsMaxAge(t *testing.T) {
	e := newEnv(t, nil) // 預設 10 分鐘
	c, _ := e.loginAs(t, alice())
	e.idp.UpdateUser("u-alice", func(cl map[string]any) { cl["groups"] = []string{"全體"} }) // 被移出企劃組

	e.clock.Advance(9 * time.Minute)
	if v, _ := e.whoami(t, c); !reflect.DeepEqual(v.Groups, []string{"企劃組", "全體"}) || e.idp.RefreshCalls() != 0 {
		t.Fatalf("第 9 分鐘還在快取內，不該去問提供者: %+v（refresh %d 次）", v.Groups, e.idp.RefreshCalls())
	}
	e.clock.Advance(2 * time.Minute) // 第 11 分鐘
	v, status := e.whoami(t, c)
	if status != 200 || !reflect.DeepEqual(v.Groups, []string{"全體"}) {
		t.Fatalf("第 11 分鐘應看到新群組 [全體]，實際 %+v（%d）", v.Groups, status)
	}
	if e.idp.RefreshCalls() != 1 {
		t.Fatalf("應只 refresh 一次，實際 %d", e.idp.RefreshCalls())
	}
	e.clock.Advance(time.Minute) // 第 12 分鐘：剛確認過，不再問
	e.whoami(t, c)
	if e.idp.RefreshCalls() != 1 {
		t.Fatalf("剛確認過不該再 refresh，實際 %d 次", e.idp.RefreshCalls())
	}
	// 提供者每次換發新的 refresh token、舊的作廢；連續撐過第二輪代表新的有被存下來。
	e.idp.UpdateUser("u-alice", func(cl map[string]any) { cl["groups"] = []string{"全體", "美術組"}; cl["name"] = "Alice 改名" })
	e.clock.Advance(11 * time.Minute)
	v, status = e.whoami(t, c)
	if status != 200 || !reflect.DeepEqual(v.Groups, []string{"全體", "美術組"}) || v.Name != "Alice 改名" || e.idp.RefreshCalls() != 2 {
		t.Fatalf("第二輪 refresh：%+v（%d），refresh %d 次", v, status, e.idp.RefreshCalls())
	}
}

func TestClaimsMaxAgeIsConfigurable(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.ClaimsMaxAge = time.Minute })
	c, _ := e.loginAs(t, alice())
	e.idp.UpdateUser("u-alice", func(cl map[string]any) { cl["groups"] = []string{} })
	e.clock.Advance(61 * time.Second)
	if v, _ := e.whoami(t, c); len(v.Groups) != 0 {
		t.Fatalf("claims_max_age=1m 時一分鐘後就該更新: %+v", v)
	}
}

func TestDisabledUserLosesSessionAtNextRefresh(t *testing.T) {
	e := newEnv(t, nil)
	c, cookie := e.loginAs(t, alice())
	e.idp.Disable("u-alice")
	e.clock.Advance(9 * time.Minute)
	if _, status := e.whoami(t, c); status != 200 {
		t.Fatal("10 分鐘內還沒到重新確認的時候")
	}
	e.clock.Advance(2 * time.Minute)
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatalf("被停權的人在第 11 分鐘應 401，實際 %d", status)
	}
	// 工作階段已被刪除：之後不再向提供者追問，其他持有同一個 cookie 的人也一樣。
	calls := e.idp.RefreshCalls()
	req, _ := http.NewRequest("GET", e.app.URL+"/whoami", nil)
	req.AddCookie(cookie)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 401 || e.idp.RefreshCalls() != calls {
		t.Fatalf("失效後的工作階段應直接 401、不再 refresh（%d，refresh %d→%d）", r.StatusCode, calls, e.idp.RefreshCalls())
	}
	if n, _ := e.svc.RevokeSubject(context.Background(), "u-alice"); n != 0 {
		t.Fatalf("工作階段應已被刪除，RevokeSubject 還刪到 %d 個", n)
	}
}

func TestRefreshProblemsInvalidateSession(t *testing.T) {
	for name, setup := range map[string]func(e *env){
		"回應沒有 id_token": func(e *env) { e.idp.RefreshOmitsIDToken = true },
		"回來的是另一個人":      func(e *env) { e.idp.Tweak = func(cl map[string]any) { cl["sub"] = "u-mallory" } },
		"id_token 簽章不對": func(e *env) { e.idp.WrongKey = true },
		"id_token 已過期":  func(e *env) { e.idp.Tweak = func(cl map[string]any) { cl["exp"] = 1000 } },
		"提供者連不上":        func(e *env) { e.idp.TokenStatus = 0; e.idp.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			c, _ := e.loginAs(t, alice())
			setup(e)
			e.clock.Advance(11 * time.Minute)
			if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
				t.Fatalf("重新確認有問題時應 401，實際 %d", status)
			}
			if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
				t.Fatal("失敗後工作階段應已作廢")
			}
		})
	}
}

func TestConcurrentRequestsRefreshOnce(t *testing.T) {
	// 提供者輪替 refresh token：同時兩個請求各用一次，第二個會被拒、使用者被登出。必須合併成一次。
	e := newEnv(t, nil)
	c, _ := e.loginAs(t, alice())
	e.clock.Advance(11 * time.Minute)
	var wg sync.WaitGroup
	statuses := make([]int, 24)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, statuses[i] = e.whoami(t, c)
		}()
	}
	wg.Wait()
	for i, st := range statuses {
		if st != 200 {
			t.Errorf("第 %d 個並行請求回 %d", i, st)
		}
	}
	if e.idp.RefreshCalls() != 1 {
		t.Fatalf("並行請求應合併成 1 次 refresh，實際 %d", e.idp.RefreshCalls())
	}
}

func TestSessionAbsoluteLimitIsNotExtendedByRefresh(t *testing.T) {
	e := newEnv(t, nil) // session_ttl 預設 8 小時
	c, _ := e.loginAs(t, alice())
	for elapsed := time.Duration(0); elapsed < 7*time.Hour+50*time.Minute; elapsed += 9 * time.Minute {
		e.clock.Advance(9 * time.Minute)
		if _, status := e.whoami(t, c); status != 200 {
			t.Fatalf("經過 %s 還在 8 小時內卻被登出（%d）", elapsed+9*time.Minute, status)
		}
	}
	if e.idp.RefreshCalls() < 20 {
		t.Fatalf("這段期間應反覆 refresh，實際只有 %d 次", e.idp.RefreshCalls())
	}
	e.clock.Advance(20 * time.Minute) // 超過 8 小時
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatalf("超過 8 小時的絕對上限應 401，實際 %d", status)
	}
}

func TestLoginWithoutRefreshTokenIsRefused(t *testing.T) {
	e := newEnv(t, nil)
	e.idp.NoRefreshToken = true
	c := e.browser(t)
	resp := e.login(t, c, alice())
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("提供者沒發 refresh token 時應拒絕登入（502），實際 %d", resp.StatusCode)
	}
	if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
		t.Fatal("不該留下工作階段")
	}
}

func TestRevokeSubjectSignsOutEverySession(t *testing.T) {
	e := newEnv(t, nil)
	a1, _ := e.loginAs(t, alice())
	a2, _ := e.loginAs(t, alice()) // 同一個人的第二個瀏覽器
	b, _ := e.loginAs(t, map[string]any{"sub": "u-bob", "name": "Bob", "groups": []string{"美術組"}})
	n, err := e.svc.RevokeSubject(context.Background(), "u-alice")
	if err != nil || n != 2 {
		t.Fatalf("應刪掉 alice 的 2 個工作階段，實際 %d（%v）", n, err)
	}
	for i, c := range []*http.Client{a1, a2} {
		if _, status := e.whoami(t, c); status != http.StatusUnauthorized {
			t.Errorf("alice 的第 %d 個瀏覽器強制登出後應 401，實際 %d", i+1, status)
		}
	}
	if v, status := e.whoami(t, b); status != 200 || v.Subject != "u-bob" {
		t.Fatalf("bob 不該被牽連: %+v %d", v, status)
	}
	if n, _ := e.svc.RevokeSubject(context.Background(), "nobody"); n != 0 {
		t.Fatalf("不存在的人應回 0，實際 %d", n)
	}
}

func TestMemoryStoreUpdateDoesNotResurrect(t *testing.T) {
	s := auth.NewMemoryStore()
	ctx := context.Background()
	sess := auth.Session{ID: "s1", Viewer: auth.Viewer{Subject: "u"}, ExpiresAt: time.Now().Add(time.Hour)}
	_ = s.Create(ctx, sess)
	_ = s.Delete(ctx, "s1")
	if ok, _ := s.Update(ctx, sess); ok {
		t.Fatal("已刪除的工作階段不能被 Update 復活（否則處理中的 refresh 會推翻登出）")
	}
	if _, ok, _ := s.Get(ctx, "s1"); ok {
		t.Fatal("復活了")
	}
}
