package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// withHeader 送一個帶額外標頭的請求（改狀態的請求照常帶本站的 Origin，確認擋的是別的東西）。
func (f *fixture) withHeader(t *testing.T, c *http.Client, method, path string, h map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, f.url+path, nil)
	if method != "GET" && method != "HEAD" {
		req.Header.Set("Origin", f.url)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// 沒有資源可指的讀取路由（搜尋）不適用「看不到＝不存在」；新增讀取路由若不含 {id}，就必須在這裡登記並說明為什麼不適用。
var readRoutesWithoutResource = map[string]string{"GET /api/search": "搜尋沒有指定哪一份文件，看不到的文件本來就不會出現在結果裡"}

// 每一條讀取路由，從路由表產生：「看不到」和「不存在」的狀態碼、標頭、本文必須完全相同（Date 這類每次不同的除外）。
// 以後新增的讀取路由自動涵蓋；不含 {id} 又沒登記例外的，測試直接紅。
func TestReadRoutesCannotTellHiddenFromMissing(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	resp, body := f.upload(t, alice, validFields("planning"), "a.md", "只有企劃組看得到")
	if resp.StatusCode != 201 {
		t.Fatalf("上傳 %d %s", resp.StatusCode, body)
	}
	var rec struct{ Doc string }
	decode(t, body, &rec)
	// 第二個文件之後被管理者撤下：撤下後連 alice 自己也看不到。
	_, body = f.upload(t, alice, validFields("planning"), "b.md", "會被撤下")
	var revoked struct{ Doc string }
	decode(t, body, &revoked)
	if r, _ := f.send(t, dave, "PUT", "/api/docs/"+revoked.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`)); r.StatusCode != 204 {
		t.Fatalf("撤下 %d", r.StatusCode)
	}

	type snapshot struct {
		status int
		header http.Header
		body   string
	}
	take := func(c *http.Client, pattern, doc string, n string) snapshot {
		_, path := probe(pattern)
		path = strings.NewReplacer("doc-1", doc, "/1", "/"+n).Replace(path)
		r, b := f.get(t, c, "GET", path)
		h := r.Header.Clone()
		for _, k := range []string{"Date"} {
			h.Del(k)
		}
		return snapshot{r.StatusCode, h, b}
	}

	checked := 0
	for _, route := range f.srv.Routes() {
		method, _ := probe(route.Pattern)
		if route.Op == "" || method != "GET" {
			continue
		}
		if !strings.Contains(route.Pattern, "{id}") {
			if _, ok := readRoutesWithoutResource[route.Pattern]; !ok {
				t.Errorf("讀取路由 %s 沒有 {id}，也沒登記在 readRoutesWithoutResource：新增的讀取路由要說明「看不到＝不存在」怎麼成立", route.Pattern)
			}
			continue
		}
		for _, n := range []string{"1", "2", "99"} {
			if !strings.Contains(route.Pattern, "{n}") && n != "1" {
				continue
			}
			missing := take(bob, route.Pattern, "doc-does-not-exist", n)
			for who, hidden := range map[string]snapshot{
				"bob 看不到企劃組的文件": take(bob, route.Pattern, rec.Doc, n),
				"撤下後 alice 看不到": take(alice, route.Pattern, revoked.Doc, n),
				"管理者也看不到被撤下的文件": take(dave, route.Pattern, revoked.Doc, n),
			} {
				if hidden.status != 404 || missing.status != 404 {
					t.Errorf("%s（%s，版本 %s）：看不到 %d、不存在 %d，都應是 404", route.Pattern, who, n, hidden.status, missing.status)
					continue
				}
				if hidden.body != missing.body {
					t.Errorf("%s（%s，版本 %s）：本文不同\n看不到: %s\n不存在: %s", route.Pattern, who, n, hidden.body, missing.body)
				}
				if fmt.Sprint(hidden.header) != fmt.Sprint(missing.header) {
					t.Errorf("%s（%s，版本 %s）：標頭不同\n看不到: %v\n不存在: %v", route.Pattern, who, n, hidden.header, missing.header)
				}
			}
		}
		checked++
	}
	if checked < 3 {
		t.Fatalf("只涵蓋了 %d 條有 {id} 的讀取路由，路由表可能變了", checked)
	}
}

// 別的網站發出的 /api 請求（Sec-Fetch-Site: cross-site）：讀取一律回和「不存在」相同的 404、寫入回 403，
// 連登入與否都問不出來；所以惡意網站用 window.open 開原檔網址，看不出受害者看不看得到某一版。
func TestCrossSiteApiRequests(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	resp, body := f.upload(t, alice, validFields("planning"), "a.md", "企劃內容")
	if resp.StatusCode != 201 {
		t.Fatalf("上傳 %d %s", resp.StatusCode, body)
	}
	var rec struct{ Doc string }
	decode(t, body, &rec)
	_, notFoundBody := f.get(t, alice, "GET", "/api/nope")
	cross := map[string]string{"Sec-Fetch-Site": "cross-site"}
	sameSite := map[string]string{"Sec-Fetch-Site": "same-site"} // 兄弟子網域上的網站發出的：帶得上 SameSite=Lax 的 cookie

	reads := []string{"/api/me", "/api/branding", "/api/search?q=企劃", "/api/docs/" + rec.Doc, "/api/docs/" + rec.Doc + "/versions/1", "/api/docs/" + rec.Doc + "/versions/1/raw", "/api/docs/" + rec.Doc + "/versions/1/sheets", "/api/docs/" + rec.Doc + "/versions/1/pictures/1", "/api/docs/" + rec.Doc + "/versions/1/slides", "/api/docs/" + rec.Doc + "/versions/1/slides/preview", "/api/docs/doc-does-not-exist/versions/1/raw", "/api/nope"}
	for _, p := range reads {
		for site, h := range map[string]map[string]string{"cross-site": cross, "same-site": sameSite} {
			for who, c := range map[string]*http.Client{"登入的 alice": alice, "沒登入": anon()} {
				r, b := f.withHeader(t, c, "GET", p, h)
				if r.StatusCode != 404 || b != notFoundBody {
					t.Errorf("%s GET %s（%s）：應是和不存在相同的 404，實際 %d %s", site, p, who, r.StatusCode, b)
				}
				if strings.Contains(b, "企劃內容") || r.Header.Get("Content-Disposition") != "" {
					t.Errorf("%s GET %s 洩漏了內容", site, p)
				}
			}
		}
	}
	for _, p := range []string{"/api/docs/" + rec.Doc + "/access", "/api/captures", "/api/nope"} {
		method := "PUT"
		if p == "/api/captures" {
			method = "POST"
		}
		if r, _ := f.withHeader(t, alice, method, p, cross); r.StatusCode != 403 {
			t.Errorf("跨站 %s %s 應 403（即使 Origin 正確），實際 %d", method, p, r.StatusCode)
		}
	}
	// 同站台的寫入不在這裡擋，交給 Origin 檢查：Origin 不符是 403，Origin 正確的照常往下走（空的上傳是 422，不是 403）。
	if r, _ := f.withHeader(t, alice, "POST", "/api/captures", sameSite); r.StatusCode != 422 {
		t.Errorf("same-site 且 Origin 正確的寫入應照常處理（空上傳 422），實際 %d", r.StatusCode)
	}
	if r, _ := f.withHeader(t, alice, "POST", "/api/captures", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://other.example"}); r.StatusCode != 403 {
		t.Errorf("same-site 但 Origin 不符的寫入應 403，實際 %d", r.StatusCode)
	}
	// 其餘值照舊：same-origin、none（使用者直接輸入網址）與沒帶標頭（非瀏覽器）。
	for _, v := range []string{"same-origin", "none", ""} {
		h := map[string]string{}
		if v != "" {
			h["Sec-Fetch-Site"] = v
		}
		if r, _ := f.withHeader(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw", h); r.StatusCode != 200 {
			t.Errorf("Sec-Fetch-Site=%q 應照舊 200，實際 %d", v, r.StatusCode)
		}
	}
	// 只管 /api：別的身分提供者導回 /auth/callback 本來就是跨站，不能擋；健康檢查與前端頁面也不管。
	for _, p := range []string{"/healthz", "/", "/some/page"} {
		if r, _ := f.withHeader(t, anon(), "GET", p, cross); r.StatusCode == 404 && p == "/healthz" {
			t.Errorf("跨站 GET %s 不該被擋", p)
		}
	}
	if r, _ := f.withHeader(t, anon(), "GET", "/auth/login", cross); r.StatusCode != 302 {
		t.Errorf("跨站的 /auth/login 應照常導向登入服務，實際 %d", r.StatusCode)
	}
	// 身分提供者在兄弟子網域時，登入的回呼與頁面導覽都是 same-site：不能被擋，否則登入整個壞掉。
	for _, p := range []string{"/", "/some/page", "/auth/login", "/auth/callback?code=x&state=y", "/healthz"} {
		if r, b := f.withHeader(t, anon(), "GET", p, sameSite); r.StatusCode == 404 {
			t.Errorf("same-site 的 GET %s 不該被當成不存在：%d %s", p, r.StatusCode, b)
		}
	}
	if r, _ := f.withHeader(t, anon(), "GET", "/auth/callback?code=x&state=y", sameSite); r.StatusCode != 400 {
		t.Errorf("same-site 的 /auth/callback 應照常處理（壞的 state 是 400），實際 %d", r.StatusCode)
	}
	// 帶 `/api/../` 繞路也一樣被擋。
	if r, b := f.withHeader(t, alice, "GET", "/api/../api/me", cross); r.StatusCode != 404 || b != notFoundBody {
		t.Errorf("跨站的不乾淨路徑應回 404，實際 %d %s", r.StatusCode, b)
	}
}

// 全站的安全標頭：COOP 讓別的網站 window.open 我們的網址時拿不到視窗；frame-ancestors 不准被嵌；前端頁面有完整的 CSP。
func TestSecurityHeadersEverywhere(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	_, body := f.upload(t, alice, validFields("planning"), "a.md", "x")
	var rec struct{ Doc string }
	decode(t, body, &rec)
	for _, tc := range []struct {
		path string
		c    *http.Client
	}{
		{"/healthz", anon()}, {"/api/branding", anon()}, {"/api/me", anon()}, {"/api/me", alice}, {"/api/nope", alice},
		{"/auth/login", anon()}, {"/auth/nope", anon()}, {"/", anon()}, {"/some/client/route", anon()}, {"/assets/missing.js", anon()},
		{"/api/docs/" + rec.Doc + "/versions/1/raw", alice},
	} {
		r, _ := f.get(t, tc.c, "GET", tc.path)
		if got := r.Header.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
			t.Errorf("%s：Cross-Origin-Opener-Policy=%q，應為 same-origin", tc.path, got)
		}
		if got := r.Header.Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
			t.Errorf("%s：Cross-Origin-Resource-Policy=%q，應為 same-origin", tc.path, got)
		}
		if got := r.Header.Get("Strict-Transport-Security"); got != "" {
			t.Errorf("%s：本機 http 網站不該送 Strict-Transport-Security，實際 %q", tc.path, got)
		}
		if csp := r.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") && csp != "sandbox" {
			t.Errorf("%s：Content-Security-Policy=%q，應含 frame-ancestors 'none'（原檔下載是 sandbox）", tc.path, csp)
		}
		if r.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s：缺 nosniff", tc.path)
		}
	}
	// 前端頁面：完整的 CSP，腳本只准本站（不准行內、不准 eval）、不准外掛、不准被嵌。
	r, _ := f.get(t, anon(), "GET", "/")
	csp := r.Header.Get("Content-Security-Policy")
	if csp != pageCSP {
		t.Fatalf("前端頁面的 CSP=%q", csp)
	}
	for _, want := range []string{"default-src 'self'", "script-src 'self';", "object-src 'none'", "base-uri 'self'", "form-action 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("前端頁面的 CSP 缺 %s", want)
		}
	}
	for _, d := range strings.Split(csp, ";") {
		d = strings.TrimSpace(d)
		if strings.HasPrefix(d, "script-src") && (strings.Contains(d, "unsafe-inline") || strings.Contains(d, "unsafe-eval")) {
			t.Errorf("腳本不准行內或 eval: %s", d)
		}
	}
	// 原檔下載維持 sandbox（上傳的內容不可信）。
	r, _ = f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")
	if got := r.Header.Get("Content-Security-Policy"); got != "sandbox" {
		t.Errorf("原檔下載的 CSP=%q，應為 sandbox", got)
	}
}

// 資料庫逾時是暫時的：503 加 Retry-After 並記成錯誤；用戶端自己斷線不是伺服器的錯，不記成錯誤。
func TestDatabaseTimeoutAndClientDisconnect(t *testing.T) {
	f := newFixture(t)
	wrapped := fmt.Errorf("store: open: %w", store.ErrTimeout)
	logged := func() string { return f.logbuf.String() }

	rec := httptest.NewRecorder()
	f.srv.fail(rec, httptest.NewRequest("GET", "/api/search", nil), opSearch, wrapped)
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" || !strings.Contains(logged(), "level=ERROR") {
		t.Fatalf("逾時應 503 加 Retry-After 並記成錯誤: %d %v\n%s", rec.Code, rec.Header(), logged())
	}

	f.logbuf.Reset()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for name, err := range map[string]error{
		"取消":          context.Canceled,
		"包過的取消":       fmt.Errorf("store: open: %w", context.Canceled),
		"資料庫把取消歸成逾時":  wrapped, // 請求的 context 已取消；光看錯誤種類分不出是斷線還是真的逾時
		"領域錯誤時用戶端已斷線": knowledge.ErrNotFound,
	} {
		rec := httptest.NewRecorder()
		f.srv.fail(rec, httptest.NewRequest("GET", "/api/search", nil).WithContext(gone), opSearch, err)
		if rec.Code != statusClientClosed || rec.Body.Len() != 0 {
			t.Errorf("%s：應只記下用戶端已中斷（%d），實際 %d %q", name, statusClientClosed, rec.Code, rec.Body.String())
		}
	}
	if strings.Contains(logged(), "level=ERROR") || strings.Contains(logged(), "level=WARN") {
		t.Errorf("用戶端斷線不該記成錯誤：\n%s", logged())
	}
	// 對照：請求還活著、只是一般的 context 錯誤（例如逾時）→ 照常當錯誤。
	f.logbuf.Reset()
	rec = httptest.NewRecorder()
	f.srv.fail(rec, httptest.NewRequest("GET", "/api/search", nil), opSearch, context.DeadlineExceeded)
	if rec.Code != 500 || !strings.Contains(logged(), "level=ERROR") {
		t.Errorf("DeadlineExceeded 應照常 500 並記錯誤: %d\n%s", rec.Code, logged())
	}
}

// 公開的 https 網站送 HSTS（一年，不加 includeSubDomains 與 preload）；http 與本機（含 https://localhost）都不送，
// 免得瀏覽器把 localhost 記成一年內只能用 https。
func TestStrictTransportSecurityOnlyOnPublicHttps(t *testing.T) {
	for url, want := range map[string]string{
		"https://wiki.example":      "max-age=31536000",
		"https://wiki.example:8443": "max-age=31536000",
		"http://localhost:8080":     "",
		"https://localhost:8443":    "",
		"https://127.0.0.1:8443":    "",
	} {
		f := newFixtureWith(t, func(c *Config) { c.PublicURL = url })
		for _, p := range []string{"/healthz", "/", "/api/me", "/auth/login", "/api/nope"} {
			r, _ := f.get(t, anon(), "GET", p)
			if got := r.Header.Get("Strict-Transport-Security"); got != want {
				t.Errorf("%s 的 %s：Strict-Transport-Security=%q，應為 %q", url, p, got, want)
			}
		}
	}
}
