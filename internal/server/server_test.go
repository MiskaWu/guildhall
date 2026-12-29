package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/auth/authtest"
	"guildhall/internal/knowledge"
)

// publicRoutes 是唯一允許不用登入的路由清單。新增 Public 路由必須來這裡改，
// 改動會在審查時看得到；其餘一律要求登入。
var publicRoutes = map[string]bool{
	"GET /healthz":       true,
	"GET /api/branding":  true,
	"GET /auth/login":    true,
	"GET /auth/callback": true,
	"POST /auth/logout":  true,
	"/auth/":             true, // /auth/* 其餘路徑：回 404
	"/":                  true, // 靜態檔與前端單頁路由
}

type fixture struct {
	srv    *Server
	idp    *authtest.IDP
	store  *auth.MemoryStore
	links  *failingLinks
	web    string
	logbuf *bytes.Buffer
	url    string
	lib    *injectLib // 包著真正的 Library，可以讓下一次呼叫失敗

	ahead atomic.Int64 // 登入服務的時鐘比真實時間快多少（奈秒）
}

func (f *fixture) now() time.Time { return time.Now().Add(time.Duration(f.ahead.Load())) }

// advance 把登入服務的時鐘往前撥，不必真的等。
func (f *fixture) advance(d time.Duration) { f.ahead.Add(int64(d)) }

// failingLinks 是真的連結儲存，測試可以讓它列出與刪除時失敗。
type failingLinks struct {
	auth.LinkStore
	err error
}

func (l *failingLinks) Linked(ctx context.Context, subject string) ([]auth.Link, error) {
	if l.err != nil {
		return nil, l.err
	}
	return l.LinkStore.Linked(ctx, subject)
}
func (l *failingLinks) DeleteBySubject(ctx context.Context, subject string) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	return l.LinkStore.DeleteBySubject(ctx, subject)
}

// injectLib 把真的 Library 包起來，測試可以讓它對任何呼叫回指定的錯誤（例如寫入重試用盡）。
type injectLib struct {
	knowledge.Library
	mu  sync.Mutex
	err error
}

func (l *injectLib) failWith(err error) { l.mu.Lock(); l.err = err; l.mu.Unlock() }
func (l *injectLib) injected() error    { l.mu.Lock(); defer l.mu.Unlock(); return l.err }

func (l *injectLib) Upload(ctx context.Context, v knowledge.Viewer, u knowledge.Upload) (knowledge.Receipt, error) {
	if err := l.injected(); err != nil {
		return knowledge.Receipt{}, err
	}
	return l.Library.Upload(ctx, v, u)
}
func (l *injectLib) SetAccess(ctx context.Context, v knowledge.Viewer, doc string, allowed bool) error {
	if err := l.injected(); err != nil {
		return err
	}
	return l.Library.SetAccess(ctx, v, doc, allowed)
}
func (l *injectLib) SetSharedBy(ctx context.Context, v knowledge.Viewer, doc, sharing, name string) error {
	if err := l.injected(); err != nil {
		return err
	}
	return l.Library.SetSharedBy(ctx, v, doc, sharing, name)
}
func (l *injectLib) Search(ctx context.Context, v knowledge.Viewer, q knowledge.Query) (knowledge.Results, error) {
	if err := l.injected(); err != nil {
		return knowledge.Results{}, err
	}
	return l.Library.Search(ctx, v, q)
}
func (l *injectLib) Open(ctx context.Context, v knowledge.Viewer, doc string, n int) (knowledge.Page, error) {
	if err := l.injected(); err != nil {
		return knowledge.Page{}, err
	}
	return l.Library.Open(ctx, v, doc, n)
}
func (l *injectLib) Raw(ctx context.Context, v knowledge.Viewer, doc string, n int) (knowledge.Version, []byte, error) {
	if err := l.injected(); err != nil {
		return knowledge.Version{}, nil, err
	}
	return l.Library.Raw(ctx, v, doc, n)
}

func newFixture(t *testing.T) *fixture { return newFixtureWith(t, nil) }

// newFixtureWith 讓測試在啟動前改設定（例如放一個標誌）。
func newFixtureWith(t *testing.T, mutate func(*Config)) *fixture {
	t.Helper()
	return newFixtureLinks(t, &failingLinks{LinkStore: auth.NewMemoryLinks()}, mutate)
}

// newFixtureLinks 的 links 是 nil 時，網站沒開 Discord 收錄。
func newFixtureLinks(t *testing.T, links *failingLinks, mutate func(*Config)) *fixture {
	t.Helper()
	web := t.TempDir()
	write(t, filepath.Join(web, "index.html"), "<html>spa</html>")
	write(t, filepath.Join(web, "assets", "app.js"), "console.log(1)")
	idp := authtest.New(t, "cid", "csecret")
	store := auth.NewMemoryStore()
	f := &fixture{idp: idp, store: store, links: links, web: web, logbuf: &bytes.Buffer{},
		lib: &injectLib{Library: knowledge.NewLibrary(knowledge.NewMemoryRepository())}}
	logger := slog.New(slog.NewTextHandler(f.logbuf, nil))
	ts := httptest.NewUnstartedServer(nil)
	cfg := Config{
		Listen: ":0", WebDir: web,
		PublicURL: "http://" + ts.Listener.Addr().String(), AdminGroups: []string{"admins"},
		Groups:   []GroupName{{"planning", "企劃組"}, {"art", "美術組"}, {"everyone", "全體"}}, // admins 故意不命名，測名稱退回 ID
		Branding: Branding{Name: "測試名稱", Colors: BrandColors{Accent: "#336699"}, HomeText: "歡迎"},
	}
	cfg.Auth = auth.Config{Issuer: idp.URL, ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://" + ts.Listener.Addr().String() + "/auth/callback"}
	if mutate != nil {
		mutate(&cfg)
	}
	opts := []auth.Option{auth.WithLogger(logger), auth.WithClock(f.now)}
	if links != nil {
		opts = append(opts, auth.WithLinks(links))
	}
	a, err := auth.New(cfg.Auth, store, opts...)
	if err != nil {
		t.Fatal(err)
	}
	f.srv = New(cfg, a, f.lib, "v-test", logger)
	f.srv.FetchGoogle(offline{}) // 測試不連外；要抓文件的測試用 withGoogle
	ts.Config.Handler = f.srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	f.url = ts.URL
	return f
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) get(t *testing.T, c *http.Client, method, path string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, f.url+path, nil)
	if method != "GET" && method != "HEAD" {
		req.Header.Set("Origin", f.url) // 瀏覽器的改狀態請求都會帶；要測缺少或不符時用 rawSend
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func anon() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (f *fixture) loggedIn(t *testing.T, claims map[string]any) *http.Client {
	return f.loginClient(t, claims, nil)
}

// loginClient 走完整個登入流程。rt 不為 nil 時，連登入的請求都經過它（契約測試用）。
func (f *fixture) loginClient(t *testing.T, claims map[string]any, rt http.RoundTripper) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ := f.get(t, c, "GET", "/auth/login")
	q := f.idp.Approve(t, resp.Header.Get("Location"), claims)
	resp, _ = f.get(t, c, "GET", "/auth/callback?"+q.Encode())
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("登入失敗 %d", resp.StatusCode)
	}
	return c
}

// probe 把路由樣式轉成一個會落在該路由上的請求。
func probe(pattern string) (method, path string) {
	method, path = "GET", pattern
	if m, p, ok := strings.Cut(pattern, " "); ok {
		method, path = m, p
	}
	path = strings.NewReplacer("{id}", "doc-1", "{n}", "1", "{i}", "1", "{sharing}", "s-1").Replace(path)
	if strings.HasSuffix(path, "/") && path != "/" {
		path += "probe"
	}
	return method, path
}

func TestEveryRouteDeclaresAccessAndIsEnforced(t *testing.T) {
	f := newFixture(t)
	routes := f.srv.Routes()
	if len(routes) == 0 {
		t.Fatal("沒有任何已註冊的路由")
	}
	session := f.loggedIn(t, map[string]any{"sub": "u1", "name": "A"})
	seen := map[string]bool{}
	for _, r := range routes {
		seen[r.Pattern] = true
		method, path := probe(r.Pattern)
		if r.Access == Public {
			if !publicRoutes[r.Pattern] {
				t.Errorf("%s 宣告成 Public，但不在白名單；要開放請明確改測試的白名單", r.Pattern)
			}
			continue
		}
		if publicRoutes[r.Pattern] {
			t.Errorf("%s 在白名單卻宣告成需要登入", r.Pattern)
		}
		resp, body := f.get(t, anon(), method, path)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s 沒登入應回 401，實際 %d", r.Pattern, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" || !strings.Contains(body, `"status":401`) {
			t.Errorf("%s 的 401 應是 problem+json，實際 %q %q", r.Pattern, ct, body)
		}
		resp, _ = f.get(t, session, method, path)
		if resp.StatusCode == http.StatusUnauthorized {
			t.Errorf("%s 登入後不該是 401", r.Pattern)
		}
	}
	for p := range publicRoutes {
		if !seen[p] {
			t.Errorf("白名單裡的 %s 沒有註冊，白名單與路由表脫節", p)
		}
	}
}

func TestUnknownApiPathsRequireLoginToo(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"/api", "/api/", "/api/knowledge/search", "/api/shares/1/revoke", "/api/../api/x", "/api/./x", "/api//x", "/./api/x"} {
		for _, m := range []string{"GET", "POST", "DELETE"} {
			// 一律是 401：不是 404（洩漏路徑存在與否）、不是 307（轉址的目的地可以拿來探路）。
			resp, _ := f.get(t, anon(), m, p)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s %s 沒登入應回 401，實際 %d（Location=%q）", m, p, resp.StatusCode, resp.Header.Get("Location"))
			}
		}
	}
	c := f.loggedIn(t, map[string]any{"sub": "u1"})
	resp, body := f.get(t, c, "GET", "/api/nope")
	if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(body, `"title":"Not Found"`) {
		t.Fatalf("登入後的未知 API 路徑應回 JSON 404，實際 %d %q", resp.StatusCode, body)
	}
}

func TestOnlyHandleRegistersRoutes(t *testing.T) {
	// 路由表靠 handle() 記錄；若有人直接呼叫 mux.Handle 就繞過了登入宣告。
	files, _ := filepath.Glob("*.go")
	count := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(name)
		count += strings.Count(string(b), "mux.Handle")
	}
	if count != 1 {
		t.Fatalf("非測試程式碼中 mux.Handle 出現 %d 次，只該有 handle() 內那一次", count)
	}
}

func TestLoginFlowEndToEnd(t *testing.T) {
	f := newFixture(t)
	c := f.loggedIn(t, map[string]any{"sub": "u-alice", "name": "Alice", "groups": []string{"planning", "everyone", "unlisted"}})
	resp, body := f.get(t, c, "GET", "/api/me")
	var v map[string]any
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &v) != nil {
		t.Fatalf("/api/me %d %q", resp.StatusCode, body)
	}
	want := map[string]any{"subject": "u-alice", "name": "Alice", "groups": []any{
		map[string]any{"id": "planning", "name": "企劃組"}, map[string]any{"id": "everyone", "name": "全體"},
		map[string]any{"id": "unlisted", "name": "unlisted"}, // 設定沒命名的群組，名稱就是 ID
	}, "admin": false, "discord": true, "tracker": false}
	if !reflect.DeepEqual(v, want) {
		t.Fatalf("/api/me %v，應為 %v", v, want)
	}
	if resp, _ := f.get(t, c, "POST", "/auth/logout"); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("登出 %d", resp.StatusCode)
	}
	if resp, _ := f.get(t, c, "GET", "/api/me"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("登出後 /api/me 應 401，實際 %d", resp.StatusCode)
	}
}

func TestHealthzAndBranding(t *testing.T) {
	f := newFixture(t)
	_, body := f.get(t, anon(), "GET", "/healthz")
	if !strings.Contains(body, `"version":"v-test"`) {
		t.Fatalf("healthz 沒帶版本: %q", body)
	}
	resp, body := f.get(t, anon(), "GET", "/api/branding")
	var b map[string]any
	if err := json.Unmarshal([]byte(body), &b); err != nil || resp.StatusCode != 200 {
		t.Fatalf("branding %d %q", resp.StatusCode, body)
	}
	want := map[string]any{"name": "測試名稱", "logoUrl": nil, "colors": map[string]any{"accent": "#336699"}, "homeText": "歡迎"}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("branding %v，應為 %v", b, want)
	}
	f.srv.cfg.Branding = Branding{Name: "X"}
	_, body = f.get(t, anon(), "GET", "/api/branding")
	if !strings.Contains(body, `"logoUrl":null`) || !strings.Contains(body, `"colors":{}`) {
		t.Fatalf("沒設標誌時 logoUrl 應為 null、colors 應為空物件: %q", body)
	}
}

func TestStaticFilesAndSinglePageFallback(t *testing.T) {
	f := newFixture(t)
	for path, want := range map[string]string{
		"/":              "spa",
		"/search/deep":   "spa",
		"/assets/app.js": "console.log(1)",
		"/assets":        "spa",
	} {
		resp, body := f.get(t, anon(), "GET", path)
		if resp.StatusCode != 200 || !strings.Contains(body, want) {
			t.Errorf("%s → %d %q，應含 %q", path, resp.StatusCode, body, want)
		}
	}
	write(t, filepath.Join(filepath.Dir(f.web), "outside-secret.txt"), "TOPSECRET")
	for _, p := range []string{"/../outside-secret.txt", "/%2e%2e/outside-secret.txt", "/assets/..%2f..%2foutside-secret.txt"} {
		if _, body := f.get(t, anon(), "GET", p); strings.Contains(body, "TOPSECRET") {
			t.Errorf("%s 讀到了靜態目錄以外的檔案", p)
		}
	}
	if resp, _ := f.get(t, anon(), "POST", "/"); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST / 應 405，實際 %d", resp.StatusCode)
	}
	// 只有 /assets/ 底下缺檔才是 404；其他路徑（包含看起來有副檔名的）都是前端的頁面路由。
	for _, p := range []string{"/assets/missing.js", "/assets/missing", "/assets/sub/missing.css"} {
		if resp, _ := f.get(t, anon(), "GET", p); resp.StatusCode != 404 {
			t.Errorf("%s 應 404，實際 %d", p, resp.StatusCode)
		}
	}
	for _, p := range []string{"/docs/spec.v2?v=1", "/docs/spec.v2", "/library/report.final", "/favicon.ico", "/a.b/c.d"} {
		if resp, body := f.get(t, anon(), "GET", p); resp.StatusCode != 200 || !strings.Contains(body, "spa") {
			t.Errorf("%s 應給 index.html（單頁路由），實際 %d %q", p, resp.StatusCode, body)
		}
	}
	if resp, _ := f.get(t, anon(), "GET", "/assets/app.js"); !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("assets 應長期快取: %q", resp.Header.Get("Cache-Control"))
	}
	if resp, _ := f.get(t, anon(), "GET", "/"); resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("index.html 不該被快取: %q", resp.Header.Get("Cache-Control"))
	}
}

func TestStaticWithoutBuildReturns404(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(filepath.Join(f.web, "index.html")); err != nil {
		t.Fatal(err)
	}
	if resp, _ := f.get(t, anon(), "GET", "/some/page"); resp.StatusCode != 404 {
		t.Fatalf("沒有建置前端時應 404，實際 %d", resp.StatusCode)
	}
}

func TestPanicIsRecovered(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	h := recoverPanics(l, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || !strings.Contains(buf.String(), "boom") {
		t.Fatalf("panic 應回 500 並記下原因: %d %q", rec.Code, buf.String())
	}
}

func TestRequestLogOmitsQueryString(t *testing.T) {
	f := newFixture(t)
	f.get(t, anon(), "GET", "/auth/callback?code=SECRETCODE&state=SECRETSTATE")
	logs := f.logbuf.String()
	if !strings.Contains(logs, "/auth/callback") || strings.Contains(logs, "SECRET") {
		t.Fatalf("請求紀錄要有路徑、不能含查詢字串:\n%s", logs)
	}
}

func TestConfigParsing(t *testing.T) {
	c, err := ParseConfig([]byte(`
listen: ":8080"
public_url: http://LocalHost:8080
storage: memory
auth:
  issuer: http://localhost:9000
  session_ttl: 90m
branding:
  name: X
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Auth.RedirectURL != "http://localhost:8080/auth/callback" {
		t.Fatalf("回呼網址應由 public_url 推出: %q", c.Auth.RedirectURL)
	}
	if c.Listen != ":8080" || c.WebDir != "web/dist" || c.Auth.SessionTTL != 90*time.Minute || c.Branding.Name != "X" {
		t.Fatalf("預設值或解析不對: %+v", c)
	}
	d, _ := ParseConfig([]byte("listen: ':9'\npublic_url: http://localhost\nstorage: memory\n"))
	if d.Branding.Name != "Guildhall" {
		t.Fatalf("品牌名稱預設應是中性的 Guildhall，實際 %q", d.Branding.Name)
	}
	if _, err := ParseConfig([]byte("listn: ':9'\npublic_url: http://localhost\nstorage: memory\n")); err == nil {
		t.Fatal("打錯欄位名稱應報錯")
	}
	// https 的網站 cookie 一定要帶 Secure；明寫 false 就是設定錯誤，直接拒絕啟動。
	if _, err := ParseConfig([]byte(publicYAML("https://app.test") + "auth: {cookie_secure: false}\n")); err == nil {
		t.Fatal("public_url 是 https 卻寫 cookie_secure: false，應拒絕")
	}
	for _, bad := range []string{"", "app.test", "ftp://app.test", "http://"} {
		if _, err := ParseConfig([]byte("listen: :8080\nstorage: memory\npublic_url: " + strconv.Quote(bad) + "\n")); err == nil {
			t.Fatalf("public_url=%q 應報錯", bad)
		}
	}
}

func TestAdminFlagFollowsConfiguredGroups(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		groups []string
		want   string
	}{{[]string{"全體"}, `"admin":false`}, {[]string{"全體", "admins"}, `"admin":true`}} {
		c := f.loggedIn(t, map[string]any{"sub": "u", "name": "n", "groups": tc.groups})
		if _, body := f.get(t, c, "GET", "/api/me"); !strings.Contains(body, tc.want) {
			t.Errorf("群組 %v 的 /api/me 應含 %s，實際 %s", tc.groups, tc.want, body)
		}
	}
}

// rawSend 讓測試完全控制 Origin：origin 為 nil 表示不帶這個標頭。
func (f *fixture) rawSend(t *testing.T, c *http.Client, method, path string, origin *string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, f.url+path, nil)
	if origin != nil {
		req.Header.Set("Origin", *origin)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestStateChangingRequestsNeedMatchingOrigin(t *testing.T) {
	f := newFixture(t)
	session := f.loggedIn(t, map[string]any{"sub": "u1", "name": "A"})
	str := func(s string) *string { return &s }
	bad := map[string]*string{
		"缺少 Origin":       nil,
		"別的網站":            str("https://evil.example"),
		"同主機不同埠":          str(strings.Replace(f.url, "127.0.0.1:", "127.0.0.1:1", 1)),
		"null（沙箱 iframe）": str("null"),
		"空字串":             str(""),
	}
	// 對每一條已註冊路由，用它能接受的改狀態方法試；之後新增的路由自動被涵蓋。
	for _, r := range f.srv.Routes() {
		method, path := probe(r.Pattern)
		methods := []string{method}
		if !strings.Contains(r.Pattern, " ") {
			methods = []string{"POST", "PUT", "DELETE", "PATCH"}
		}
		for _, m := range methods {
			if m == "GET" {
				continue
			}
			for name, origin := range bad {
				if resp := f.rawSend(t, session, m, path, origin); resp.StatusCode != http.StatusForbidden {
					t.Errorf("%s %s（%s）應 403，實際 %d", m, path, name, resp.StatusCode)
				}
			}
			if resp := f.rawSend(t, session, m, path, str(f.url)); resp.StatusCode == http.StatusForbidden {
				t.Errorf("%s %s Origin 正確卻被拒絕", m, path)
			}
		}
	}
	// 上面 Origin 正確的那次登出是真的登出了；換一個新的工作階段做後面的檢查。
	session = f.loggedIn(t, map[string]any{"sub": "u2", "name": "B"})
	req, _ := http.NewRequest("POST", f.url+"/auth/logout", nil)
	resp, _ := session.Do(req)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 403 || resp.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(string(body), `"status":403`) {
		t.Errorf("403 應是 problem+json: %d %q", resp.StatusCode, body)
	}
	// 被擋下的登出不能讓工作階段失效，否則跨站可以強迫別人登出。
	if resp, _ := f.get(t, session, "GET", "/api/me"); resp.StatusCode != 200 {
		t.Errorf("跨站登出被擋下後工作階段應仍有效，/api/me=%d", resp.StatusCode)
	}
	for _, m := range []string{"GET", "HEAD"} {
		if resp := f.rawSend(t, session, m, "/api/me", nil); resp.StatusCode != 200 {
			t.Errorf("%s /api/me 不帶 Origin 應可讀，實際 %d", m, resp.StatusCode)
		}
	}
}

func TestUnauthenticatedWithoutOriginStillGets401(t *testing.T) {
	// 沒登入的 /api 一律 401，不因為缺 Origin 而改回 403。
	f := newFixture(t)
	if resp := f.rawSend(t, anon(), "POST", "/api/captures", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("實際 %d", resp.StatusCode)
	}
}

func TestViewerOfIsTheOnlyIdentityResolution(t *testing.T) {
	f := newFixture(t)
	req := func(v *auth.Viewer) *http.Request {
		r := httptest.NewRequest("GET", "/api/x", nil)
		if v != nil {
			r = r.WithContext(auth.WithViewer(r.Context(), *v))
		}
		return r
	}
	if _, ok := f.srv.viewerOf(req(nil)); ok {
		t.Fatal("沒登入應回 ok=false")
	}
	v, ok := f.srv.viewerOf(req(&auth.Viewer{Subject: "u1", Name: "顯示名稱", Groups: []string{"全體", "企劃組"}}))
	if want := (knowledge.Viewer{Subject: "u1", Name: "顯示名稱", Groups: []string{"全體", "企劃組"}}); !ok || !reflect.DeepEqual(v, want) {
		t.Fatalf("一般成員: %+v，應為 %+v", v, want)
	}
	v, _ = f.srv.viewerOf(req(&auth.Viewer{Subject: "u2", Groups: []string{"全體", "admins"}}))
	if !v.Admin {
		t.Fatal("屬於管理者群組應是 Admin")
	}
	// 管理者身分只看設定的管理者群組：叫 admin 的內容群組、或名稱相近的群組都不算。
	for _, g := range []string{"admin", "Admins", "admins ", "x/admins", "管理者"} {
		if v, _ := f.srv.viewerOf(req(&auth.Viewer{Subject: "u3", Groups: []string{g}})); v.Admin {
			t.Errorf("群組 %q 不該讓人變成管理者", g)
		}
	}
	// 回傳的是複本，改它不會動到工作階段裡的群組。
	src := &auth.Viewer{Subject: "u4", Groups: []string{"a", "b"}}
	v, _ = f.srv.viewerOf(req(src))
	v.Groups[0] = "改過"
	if src.Groups[0] != "a" {
		t.Fatal("viewerOf 回傳的群組應是複本")
	}
}

func TestCookieSecureFollowsPublicURL(t *testing.T) {
	useSessionKeyEnv(t)
	for _, tc := range []struct {
		yaml   string
		secure bool
	}{
		{localYAML("http://localhost:8080"), false},
		{publicYAML("https://wiki.example") + "auth: {session_key_env: " + sessionKeyEnv + "}\n", true},
		{publicYAML("https://wiki.example") + "auth: {cookie_secure: true, session_key_env: " + sessionKeyEnv + "}\n", true},
		{localYAML("http://localhost:8080") + "auth: {cookie_secure: true}\n", true},
		{localYAML("http://localhost:8080") + "auth: {cookie_secure: false}\n", false},
	} {
		c, err := ParseConfig([]byte(tc.yaml))
		if err != nil || c.Auth.Secure != tc.secure {
			t.Errorf("%q → Secure=%v（%v），應為 %v", tc.yaml, c.Auth.Secure, err, tc.secure)
		}
	}
}

func TestConfigGroupNames(t *testing.T) {
	c, err := ParseConfig([]byte(localYAML("http://localhost") + "groups:\n  - {id: dev/a, name: 甲組}\n  - {id: dev/b, name: 乙組}\n"))
	if err != nil || !reflect.DeepEqual(c.Groups, []GroupName{{"dev/a", "甲組"}, {"dev/b", "乙組"}}) {
		t.Fatalf("groups 解析: %+v %v", c.Groups, err)
	}
	for name, yaml := range map[string]string{
		"缺 name": "groups: [{id: a}]",
		"缺 id":   "groups: [{name: 甲}]",
		"id 重複":  "groups: [{id: a, name: 甲}, {id: a, name: 乙}]",
		"打錯欄位":   "groups: [{id: a, nmae: 甲}]",
	} {
		if _, err := ParseConfig([]byte(localYAML("http://localhost") + yaml + "\n")); err == nil {
			t.Errorf("%s：應報錯", name)
		}
	}
}

// 設定的最小可用寫法：本機開發（記憶體）與公開網站（資料庫）。其餘規則的反例都從這兩個開始改一處。
// sessionKeyEnv 是測試設定裡放工作階段金鑰的環境變數；用 useSessionKeyEnv 設值。
const sessionKeyEnv = "GUILDHALL_TEST_SESSION_KEY"

func useSessionKeyEnv(t *testing.T) {
	t.Helper()
	t.Setenv(sessionKeyEnv, testSessionKey+"-from-the-environment")
}

func localYAML(publicURL string) string {
	return "listen: 127.0.0.1:8080\npublic_url: " + publicURL + "\nstorage: memory\n"
}
func publicYAML(publicURL string) string {
	return "listen: 127.0.0.1:8080\npublic_url: " + publicURL + "\nstorage: postgres\ndatabase: {url: 'postgres://u@h/db'}\n"
}
