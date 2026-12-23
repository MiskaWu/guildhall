package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/gdocs/gdocstest"
	"guildhall/internal/knowledge"
)

const gdoc = "1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123456789"

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("測試不連外")
}

// withGoogle 讓 f 連到一個假的 Google，上面有一份 gdoc 這個 ID 的文件。
func withGoogle(t *testing.T, f *fixture) *gdocstest.Google {
	t.Helper()
	g := gdocstest.New(t)
	g.Put("md", gdoc, "升星規格.md", []byte("升星需要 8 枚碎片"))
	f.srv.FetchGoogle(g.Transport)
	return g
}

// linkBody 是收錄 gdoc 的請求本文；extra 接在最後，可以覆寫前面的欄位。
func linkBody(extra string) string {
	return `{"url":"https://docs.google.com/document/d/` + gdoc + `/edit?tab=t.0","group":"planning","source":"drive","sharedOn":"2026-12-23"` + extra + `}`
}

func (f *fixture) link(t *testing.T, c *http.Client, body string) (int, string) {
	t.Helper()
	resp, out := f.send(t, c, "POST", "/api/captures/link", "application/json", strings.NewReader(body))
	return resp.StatusCode, out
}

// captureLinkRoute 走過契約裡收錄連結的每一個狀態碼（由 TestContractConformance 呼叫）。
func captureLinkRoute(t *testing.T, f *fixture, alice, bob *http.Client, negative func(func())) {
	g := withGoogle(t, f)
	if code, body := f.link(t, alice, linkBody(`,"channel":"規格","sharedBy":"小明"`)); code != 201 {
		t.Fatalf("收錄連結 %d %s", code, body)
	}
	negative(func() {
		f.link(t, bob, linkBody(""))  // 403 不在群組裡
		f.link(t, alice, `{"url":1}`) // 422
		g.Reply("md", gdoc, gdocstest.Login)
		f.link(t, alice, linkBody("")) // 422 帶 reason
		g.Reply("md", gdoc, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
		f.link(t, alice, linkBody("")) // 503 帶 reason
		g.Put("md", gdoc, "a.md", []byte("x"))
		f.lib.failWith(knowledge.ErrNotFound) // 404 找到之後、存進去之前被撤下
		f.link(t, alice, linkBody(""))
		f.lib.failWith(nil)
	})
}

func TestCaptureLink(t *testing.T) {
	f := newFixture(t)
	withGoogle(t, f)
	alice := f.loggedIn(t, aliceClaims)
	code, body := f.link(t, alice, linkBody(""))
	var got struct {
		Doc, Title        string
		Version           int
		Created, TextOnly bool
	}
	decode(t, body, &got)
	if code != 201 || got.Version != 1 || !got.Created || got.Title != "升星規格" || got.TextOnly {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := f.link(t, alice, linkBody("")); code != 201 || !strings.Contains(body, got.Doc) || !strings.Contains(body, `"created":false`) {
		t.Errorf("再貼一次：%d %s", code, body)
	}
	_, body = f.get(t, alice, "GET", "/api/docs/"+got.Doc)
	var page struct {
		Sharings []struct {
			URL, SharedBy, Source string
			RecordedBy            struct{ Subject string }
		}
	}
	decode(t, body, &page)
	if len(page.Sharings) != 1 || page.Sharings[0].URL != "https://docs.google.com/document/d/"+gdoc+"/edit" ||
		page.Sharings[0].SharedBy != "Alice" || page.Sharings[0].Source != "drive" || page.Sharings[0].RecordedBy.Subject != "u-alice" {
		t.Errorf("分享：%+v", page.Sharings)
	}
	if log := f.logbuf.String(); !strings.Contains(log, "收錄 recorder=u-alice doc="+got.Doc) || strings.Contains(log, gdoc) {
		t.Errorf("紀錄要有誰收了什麼，不能有連結：%s", log)
	}
}

// 畫面靠 reason 決定要說什麼：連結的問題一定有，欄位的問題一定沒有。
func TestCaptureLinkSaysWhy(t *testing.T) {
	f := newFixture(t)
	g := withGoogle(t, f)
	alice := f.loggedIn(t, aliceClaims)
	at := func(address string) string {
		return `{"url":"` + address + `","group":"planning","source":"drive","sharedOn":"2026-12-23"}`
	}
	file := at("https://drive.google.com/file/d/" + gdoc + "/view")
	g.Put("xlsx", gdoc, "大.xlsx", make([]byte, knowledge.MaxBytes+1))
	seen := map[string]bool{}
	for _, c := range []struct {
		name, body string
		before     func()
		code       int
		reason     string
	}{
		{"別的網站", at("https://example.com/a"), nil, 422, "unsupported_link"},
		{"要登入", linkBody(""), func() { g.Reply("md", gdoc, gdocstest.Login) }, 422, "not_public"},
		{"太大", at("https://docs.google.com/spreadsheets/d/" + gdoc + "/edit"), nil, 422, "too_large"},
		{"不收的格式", file, func() { g.Put("file", gdoc, "a.docx", []byte("x")) }, 422, "unsupported_format"},
		{"讀不出文字", file, func() { g.Put("file", gdoc, "a.md", []byte(" ")) }, 422, "unreadable"},
		{"Google 沒回應", linkBody(""), func() { f.srv.FetchGoogle(offline{}) }, 503, "source_unavailable"},
		{"沒有群組", `{"url":"https://drive.google.com/file/d/` + gdoc + `/view","source":"drive","sharedOn":"2026-12-23"}`,
			func() { g.Put("file", gdoc, "a.md", []byte("x")); f.srv.FetchGoogle(g.Transport) }, 422, ""},
		{"日期不對", strings.Replace(file, "2026-12-23", "昨天", 1), nil, 422, ""},
		{"來源不對", strings.Replace(file, `"drive"`, `"ftp"`, 1), nil, 422, ""},
		{"不認得的欄位", strings.Replace(file, `"group"`, `"recordedBy":"u-bob","group"`, 1), nil, 422, ""},
		{"分享者太長", strings.Replace(file, `"group"`, `"sharedBy":"`+strings.Repeat("字", 201)+`","group"`, 1), nil, 422, ""},
		{"頻道太長", strings.Replace(file, `"group"`, `"channel":"`+strings.Repeat("字", 201)+`","group"`, 1), nil, 422, ""},
		{"連結太長", at("https://drive.google.com/file/d/" + gdoc + "/view?" + strings.Repeat("a", 2000)), nil, 422, ""},
		{"剛好最長", strings.Replace(file, `"group"`, `"channel":"`+strings.Repeat("😀", 200)+`","sharedBy":"`+strings.Repeat("字", 200)+`","group"`, 1), nil, 201, ""},
	} {
		if c.before != nil {
			c.before()
		}
		code, body := f.link(t, alice, c.body)
		var p struct{ Reason string }
		_ = json.Unmarshal([]byte(body), &p)
		if code != c.code || p.Reason != c.reason {
			t.Errorf("%s：%d %q，應為 %d %q（%s）", c.name, code, p.Reason, c.code, c.reason, body)
		}
		seen[p.Reason] = true
	}
	for _, v := range loadContract(t).doc.Components.Schemas["LinkReason"].Value.Enum {
		if !seen[v.(string)] {
			t.Errorf("契約的原因 %v 沒有測到", v)
		}
	}
	_, body := f.get(t, alice, "GET", "/api/search")
	if n := strings.Count(body, `"doc":`); n != 1 {
		t.Errorf("失敗的也存了東西：%d 份", n)
	}
	if !slices.Contains(g.Asked(), "file "+gdoc) {
		t.Error("假的 Google 沒被問到")
	}
}
