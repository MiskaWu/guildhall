package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/auth/authtest"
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
	web    string
	logbuf *bytes.Buffer
	url    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	web := t.TempDir()
	write(t, filepath.Join(web, "index.html"), "<html>spa</html>")
	write(t, filepath.Join(web, "assets", "app.js"), "console.log(1)")
	idp := authtest.New(t, "cid", "csecret")
	store := auth.NewMemoryStore()
	f := &fixture{idp: idp, store: store, web: web, logbuf: &bytes.Buffer{}}
	logger := slog.New(slog.NewTextHandler(f.logbuf, nil))
	cfg := Config{
		Listen: ":0", WebDir: web,
		Branding: Branding{Name: "測試名稱", LogoURL: "/logo.svg", Color: "#336699", HomeText: "歡迎"},
	}
	// 回呼網址等 httptest 伺服器起來才知道，先用占位，之後在 login 裡不會用到 cfg。
	ts := httptest.NewUnstartedServer(nil)
	cfg.Auth = auth.Config{Issuer: idp.URL, ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://" + ts.Listener.Addr().String() + "/auth/callback"}
	a, err := auth.New(cfg.Auth, store, auth.WithLogger(logger))
	if err != nil {
		t.Fatal(err)
	}
	f.srv = New(cfg, a, "v-test", logger)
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
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
		if !strings.Contains(body, "unauthenticated") {
			t.Errorf("%s 的 401 內容不對: %q", r.Pattern, body)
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
	for _, p := range []string{"/api", "/api/", "/api/knowledge/search", "/api/shares/1/revoke", "/api/../api/x"} {
		for _, m := range []string{"GET", "POST", "DELETE"} {
			resp, _ := f.get(t, anon(), m, p)
			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
				t.Errorf("%s %s 沒登入卻回 %d（不該洩漏路徑是否存在）", m, p, resp.StatusCode)
			}
		}
	}
	c := f.loggedIn(t, map[string]any{"sub": "u1"})
	resp, body := f.get(t, c, "GET", "/api/nope")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "not found") {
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
	c := f.loggedIn(t, map[string]any{"sub": "u-alice", "name": "Alice", "groups": []string{"企劃組", "全體"}})
	resp, body := f.get(t, c, "GET", "/api/me")
	var v auth.Viewer
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &v) != nil {
		t.Fatalf("/api/me %d %q", resp.StatusCode, body)
	}
	if !reflect.DeepEqual(v, auth.Viewer{Subject: "u-alice", Name: "Alice", Groups: []string{"企劃組", "全體"}}) {
		t.Fatalf("觀看者不對: %+v", v)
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
	var b map[string]string
	if err := json.Unmarshal([]byte(body), &b); err != nil || resp.StatusCode != 200 {
		t.Fatalf("branding %d %q", resp.StatusCode, body)
	}
	want := map[string]string{"name": "測試名稱", "logoUrl": "/logo.svg", "color": "#336699", "homeText": "歡迎"}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("branding %v，應為 %v", b, want)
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
	if resp, _ := f.get(t, anon(), "GET", "/assets/missing.js"); resp.StatusCode != 404 {
		t.Errorf("缺少的 .js 應 404，實際 %d", resp.StatusCode)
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
auth:
  issuer: http://idp
  session_ttl: 90m
branding:
  name: X
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.WebDir != "web/dist" || c.Auth.SessionTTL != 90*time.Minute || c.Branding.Name != "X" {
		t.Fatalf("預設值或解析不對: %+v", c)
	}
	d, _ := ParseConfig([]byte("listen: ':9'\n"))
	if d.Branding.Name != "Guildhall" {
		t.Fatalf("品牌名稱預設應是中性的 Guildhall，實際 %q", d.Branding.Name)
	}
	if _, err := ParseConfig([]byte("listn: ':9'\n")); err == nil {
		t.Fatal("打錯欄位名稱應報錯")
	}
}
