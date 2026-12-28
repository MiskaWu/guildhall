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
	"guildhall/internal/store"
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
	code, body := f.link(t, alice, linkBody(`,"channel":"規格","sharedBy":"小明"`))
	if code != 201 {
		t.Fatalf("收錄連結 %d %s", code, body)
	}
	var rec struct{ Doc string }
	decode(t, body, &rec)
	if code, body := f.refetch(t, alice, rec.Doc, today); code != 200 {
		t.Fatalf("重新抓取 %d %s", code, body)
	}
	negative(func() {
		f.refetch(t, bob, rec.Doc, today)  // 404 看不到
		f.refetch(t, alice, rec.Doc, `{}`) // 422
		f.lib.failWith(store.ErrTimeout)
		f.refetch(t, alice, rec.Doc, today) // 503
		f.lib.failWith(nil)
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

const today = `{"sharedOn":"2026-12-28"}`

func (f *fixture) refetch(t *testing.T, c *http.Client, doc, body string) (int, string) {
	t.Helper()
	resp, out := f.send(t, c, "POST", "/api/docs/"+doc+"/refetch", "application/json", strings.NewReader(body))
	return resp.StatusCode, out
}

func TestRefetch(t *testing.T) {
	f := newFixture(t)
	g := withGoogle(t, f)
	alice, bob := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims)
	_, body := f.link(t, alice, linkBody(""))
	var doc struct{ Doc string }
	decode(t, body, &doc)
	refetchable := func(doc string) bool {
		t.Helper()
		var p struct{ Refetchable *bool }
		_, body := f.get(t, alice, "GET", "/api/docs/"+doc)
		decode(t, body, &p)
		return *p.Refetchable
	}
	if !refetchable(doc.Doc) {
		t.Error("從 Google 連結收的，頁面要說可以重新抓取")
	}
	_, body = f.upload(t, alice, append(validFields("planning"), formField{"url", "https://example.invalid/x"}), "a.md", "x")
	var plain struct{ Doc string }
	decode(t, body, &plain)
	if refetchable(plain.Doc) {
		t.Error("沒有 Google 連結，頁面不能說可以重新抓取")
	}

	for _, c := range []struct {
		name, doc, body string
		who             *http.Client
		before          func()
		code            int
		want            string
	}{
		{"沒改", doc.Doc, today, alice, nil, 200, `{"version":1,"created":false,"textOnly":false}`},
		{"改了", doc.Doc, today, alice, func() { g.Put("md", gdoc, "升星規格.md", []byte("升星需要 12 枚碎片")) }, 200, `{"version":2,"created":true,"textOnly":false}`},
		{"太大只收文字", doc.Doc, today, alice, func() {
			g.Put("md", gdoc, "升星規格.md", make([]byte, knowledge.MaxBytes+1))
			g.Put("txt", gdoc, "升星規格.txt", []byte("升星需要 16 枚碎片"))
		}, 200, `{"version":3,"created":true,"textOnly":true}`},
		{"要登入", doc.Doc, today, alice, func() { g.Reply("md", gdoc, gdocstest.Login) }, 422, `"reason":"not_public"`},
		{"Google 沒回應", doc.Doc, today, alice, func() { f.srv.FetchGoogle(offline{}) }, 503, `"reason":"source_unavailable"`},
		{"沒有 Google 連結", plain.Doc, today, alice, nil, 422, `"reason":"unsupported_link"`},
		{"看不到", doc.Doc, today, bob, nil, 404, `"status":404`},
		{"不存在", "doc-none", today, alice, nil, 404, `"status":404`},
		{"沒有日期", doc.Doc, `{}`, alice, nil, 422, `"status":422`},
		{"日期不對", doc.Doc, `{"sharedOn":"今天"}`, alice, nil, 422, `"status":422`},
		{"不認得的欄位", doc.Doc, `{"sharedOn":"2026-12-28","group":"art"}`, alice, nil, 422, `"status":422`},
	} {
		if c.before != nil {
			c.before()
		}
		if code, body := f.refetch(t, c.who, c.doc, c.body); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s：%d %s，應為 %d %s", c.name, code, body, c.code, c.want)
		}
	}
	if n := len(f.sharings(t, alice, doc.Doc)); n != 3 {
		t.Errorf("一次收錄加兩次有改的，應有 3 筆分享，實際 %d", n)
	}
	if log := f.logbuf.String(); !strings.Contains(log, "重新抓取 by=u-alice doc="+doc.Doc+" version=2 created=true") || strings.Contains(log, gdoc) {
		t.Errorf("紀錄要有誰抓了什麼，不能有連結：%s", log)
	}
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
