package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"guildhall/internal/gdocs/gdocstest"
)

const fakePDF = "%PDF-1.7 fake"

// withConverter 讓網站接上一個假的轉檔服務。
func withConverter(t *testing.T, h http.HandlerFunc) func(*Config) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return func(c *Config) { c.Slides = &Slides{ConverterURL: srv.URL} }
}

func convertAll(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, fakePDF) }

// deck 收一份簡報，回它第 1 版的路徑。
func (f *fixture) deck(t *testing.T, c *http.Client) string {
	t.Helper()
	pptx := gdocstest.Zip(t, time.Now(),
		"ppt/slides/slide1.xml", `<sld><p><t>春季改版</t></p></sld>`,
		"ppt/slides/slide2.xml", `<sld show="0"><p><t>備用</t></p></sld>`)
	resp, body := f.upload(t, c, validFields("planning"), "企劃.pptx", string(pptx))
	var rec struct{ Doc string }
	decode(t, body, &rec)
	if resp.StatusCode != 201 {
		t.Fatalf("收錄簡報：%d %s", resp.StatusCode, body)
	}
	return "/api/docs/" + rec.Doc + "/versions/1"
}

// 簡報的文字與畫面都來自留下的原檔；誰看得到、什麼時候看不到，和下載原檔完全一樣。
func TestSlides(t *testing.T) {
	during := func() {}
	f := newFixtureWith(t, withConverter(t, func(w http.ResponseWriter, r *http.Request) { during(); convertAll(w, r) }))
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	deck := f.deck(t, alice)

	resp, body := f.get(t, alice, "GET", deck+"/slides")
	if resp.StatusCode != 200 || strings.TrimSpace(body) != `{"slides":[{"text":"春季改版","hidden":false},{"text":"備用","hidden":true}],"preview":true}` {
		t.Fatalf("看簡報 %d %s", resp.StatusCode, body)
	}
	if r := f.search(t, alice, "q=備用"); len(r.Results) != 1 || r.Results[0].Matches[0].Page != 2 {
		t.Errorf("搜尋沒說在第幾張：%+v", r)
	}

	_, missing := f.get(t, alice, "GET", "/api/docs/doc-nonexistent")
	hidden := func(who string, c *http.Client, path string) {
		t.Helper()
		if resp, body := f.get(t, c, "GET", path); resp.StatusCode != 404 || body != missing || resp.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s 看 %s → %d %q", who, path, resp.StatusCode, body)
		}
	}
	// 轉檔的時候被撤下：轉好了也不給。重新開放之後，同一份看得到。
	access := func(allowed string) {
		f.send(t, dave, "PUT", strings.TrimSuffix(deck, "/versions/1")+"/access", "application/json", strings.NewReader(`{"allowed":`+allowed+`}`))
	}
	during = func() { access("false") }
	hidden("alice", alice, deck+"/slides/preview")
	during = func() { t.Error("同一版轉了第二次") }
	hidden("alice", alice, deck+"/slides")
	access("true")

	resp, body = f.get(t, alice, "GET", deck+"/slides/preview")
	if resp.StatusCode != 200 || body != fakePDF {
		t.Fatalf("看畫面 %d %q", resp.StatusCode, body)
	}
	for name, want := range map[string]string{"Content-Type": "application/pdf", "Content-Disposition": "attachment; filename*=UTF-8''slides.pdf",
		"X-Content-Type-Options": "nosniff", "Cache-Control": "private, no-store", "Content-Security-Policy": "sandbox"} {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s: %q，應為 %q", name, got, want)
		}
	}
	// 不是簡報的，連送都不送去轉。
	_, body = f.upload(t, alice, validFields("planning"), "筆記.md", "春季改版")
	var note struct{ Doc string }
	decode(t, body, &note)
	during = func() { t.Error("不是簡報也送去轉了") }
	hidden("alice", alice, "/api/docs/"+note.Doc+"/versions/1/slides")
	hidden("alice", alice, "/api/docs/"+note.Doc+"/versions/1/slides/preview")

	for _, path := range []string{deck + "/slides", deck + "/slides/preview"} {
		hidden("bob", bob, path)
		hidden("alice", alice, strings.Replace(path, "/versions/1", "/versions/2", 1))
	}
}

// 畫面出不來的時候：轉不出來和「不存在」一樣，但留下紀錄；沒空是請稍後再試；文字都還在。
func TestSlidesWithoutPicture(t *testing.T) {
	answer := 0
	f := newFixtureWith(t, withConverter(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(answer) }))
	alice := f.loggedIn(t, aliceClaims)
	deck := f.deck(t, alice)
	_, missing := f.get(t, alice, "GET", "/api/docs/doc-nonexistent")

	answer = 503
	if resp, body := f.get(t, alice, "GET", deck+"/slides/preview"); resp.StatusCode != 503 || resp.Header.Get("Retry-After") == "" || strings.Contains(body, "127.0.0.1") {
		t.Errorf("沒空：%d %s", resp.StatusCode, body)
	}
	if strings.Contains(f.logbuf.String(), "簡報轉不出畫面") {
		t.Error("沒空不是轉不出來")
	}
	answer = 500
	if resp, body := f.get(t, alice, "GET", deck+"/slides/preview"); resp.StatusCode != 404 || body != missing {
		t.Errorf("轉不出來：%d %s", resp.StatusCode, body)
	}
	if !strings.Contains(f.logbuf.String(), "簡報轉不出畫面") {
		t.Error("轉不出來沒有留下紀錄")
	}

	// 沒有轉檔服務的網站。
	g := newFixture(t)
	alice = g.loggedIn(t, aliceClaims)
	deck = g.deck(t, alice)
	if resp, body := g.get(t, alice, "GET", deck+"/slides"); resp.StatusCode != 200 || !strings.Contains(body, `"春季改版"`) || !strings.Contains(body, `"preview":false`) {
		t.Errorf("沒有轉檔服務，文字應該還在：%d %s", resp.StatusCode, body)
	}
	if resp, body := g.get(t, alice, "GET", deck+"/slides/preview"); resp.StatusCode != 404 || body != missing {
		t.Errorf("沒有轉檔服務：%d %s", resp.StatusCode, body)
	}
}

func TestSlidesConfig(t *testing.T) {
	base := `{"listen": ":0", "public_url": "http://localhost:1", "storage": "memory", "auth": {"issuer": "http://localhost:8000", "client_id": "a", "client_secret": "b"}`
	for url, ok := range map[string]bool{
		"http://converter:3000": true, "https://converter.example.org/": true,
		"": false, "converter:3000": false, "ftp://converter": false, "http://": false, "http://:3000": false,
		"http://user:hunter2@converter": false, "http://converter/?a=hunter2": false, "http://converter/#x": false,
	} {
		value, _ := json.Marshal(url)
		c, err := ParseConfig([]byte(base + `, "slides": {"converter_url": ` + string(value) + `}}`))
		if (err == nil) != ok || ok && c.Slides.ConverterURL != url {
			t.Errorf("%q：%v", url, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "slides.converter_url") || strings.Contains(err.Error(), "hunter2")) {
			t.Errorf("%q 的說明：%v", url, err)
		}
	}
	if c, err := ParseConfig([]byte(base + "}")); err != nil || c.Slides != nil {
		t.Errorf("沒寫就是沒開：%+v %v", c.Slides, err)
	}
}
