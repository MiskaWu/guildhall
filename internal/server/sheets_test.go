package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"guildhall/internal/gdocs/gdocstest"
)

// 表格來自留下的原檔；誰看得到、什麼時候看不到，和下載原檔完全一樣。
func TestSheets(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	capture := func(name, content string) string {
		t.Helper()
		resp, body := f.upload(t, alice, validFields("planning"), name, content)
		var rec struct{ Doc string }
		decode(t, body, &rec)
		if resp.StatusCode != 201 {
			t.Fatalf("收錄 %s：%d %s", name, resp.StatusCode, body)
		}
		return rec.Doc
	}
	sheets := func(doc string) string { return "/api/docs/" + doc + "/versions/1/sheets" }
	book := func(cells string) string {
		return string(gdocstest.Zip(t, time.Now(), "xl/worksheets/sheet1.xml", "<worksheet><sheetData>"+cells+"</sheetData></worksheet>"))
	}

	doc := capture("排程.xlsx", book(`<row r="1"><c r="A1" t="inlineStr"><is><t>配音錄製</t></is></c></row>`))
	resp, body := f.get(t, alice, "GET", sheets(doc))
	var got struct {
		Sheets []struct {
			Rows []struct {
				N     int
				Cells []struct{ T string }
			}
		}
	}
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &got) != nil || len(got.Sheets) != 1 || got.Sheets[0].Rows[0].Cells[0].T != "配音錄製" {
		t.Fatalf("看表格 %d %s", resp.StatusCode, body)
	}
	if h := resp.Header.Get("Cache-Control"); h != "no-store" {
		t.Errorf("Cache-Control=%q", h)
	}
	if r := f.search(t, alice, "q=配音"); len(r.Results) != 1 || r.Results[0].Matches[0].Cell != "A1" || r.Results[0].Matches[0].Sheet == "" {
		t.Errorf("搜尋沒說在哪一格：%+v", r)
	}

	_, missing := f.get(t, alice, "GET", "/api/docs/doc-nonexistent")
	hidden := func(who string, c *http.Client, doc string) {
		t.Helper()
		if resp, body := f.get(t, c, "GET", sheets(doc)); resp.StatusCode != 404 || body != missing {
			t.Errorf("%s 看 %s 的表格 → %d %q", who, doc, resp.StatusCode, body)
		}
	}
	hidden("bob", bob, doc)
	hidden("alice", alice, "doc-nonexistent")
	hidden("alice", alice, capture("筆記.md", "配音"))
	if strings.Contains(f.logbuf.String(), "讀不出表格") {
		t.Error("本來就不是試算表，不用記")
	}
	odd := capture("怪檔.xlsx", book(`<row r="2"><c r="A2"><v>1</v></c></row><row r="1"><c r="A1"><v>1</v></c></row>`))
	hidden("alice", alice, odd)
	if !strings.Contains(f.logbuf.String(), "讀不出表格") || !strings.Contains(f.logbuf.String(), odd) {
		t.Error("讀不出表格沒有留下紀錄")
	}
	if resp, body := f.get(t, alice, "GET", "/api/docs/"+odd); resp.StatusCode != 200 || !strings.Contains(body, "A2] 1") {
		t.Errorf("讀不出表格的檔案，文字應該還在：%d %s", resp.StatusCode, body)
	}
	f.send(t, dave, "PUT", "/api/docs/"+doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`))
	hidden("alice", alice, doc)
}

// 圖片來自留下的原檔：誰看得到、什麼時候看不到，和下載原檔完全一樣；標頭也一樣嚴，只是不當附件。
func TestPictures(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	const svg = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	book := string(gdocstest.Zip(t, time.Now(), "xl/worksheets/sheet1.xml", `<worksheet><row><c t="inlineStr"><is><t>圖</t></is></c></row></worksheet>`,
		"xl/media/a.png", svg, "xl/media/b.png", dotGIF, "xl/media/c.html", "<script>alert(1)</script>"))
	capture := func(name, content string) string {
		t.Helper()
		resp, body := f.upload(t, alice, validFields("planning"), name, content)
		var rec struct{ Doc string }
		decode(t, body, &rec)
		if resp.StatusCode != 201 {
			t.Fatalf("收錄 %s：%d %s", name, resp.StatusCode, body)
		}
		return rec.Doc
	}
	doc, same := capture("圖.xlsx", book), capture("圖.txt", "不是試算表")
	picture := func(doc, i string) string { return "/api/docs/" + doc + "/versions/1/pictures/" + i }

	resp, body := f.get(t, alice, "GET", picture(doc, "2"))
	if resp.StatusCode != 200 || body != dotGIF {
		t.Fatalf("看圖片 %d %q", resp.StatusCode, body)
	}
	for k, want := range map[string]string{
		"Content-Type": "image/gif", "X-Content-Type-Options": "nosniff", "Cache-Control": "private, no-store",
		"Content-Security-Policy": "sandbox", "Content-Disposition": "", "Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q，要 %q", k, got, want)
		}
	}

	_, missing := f.get(t, alice, "GET", "/api/docs/doc-nonexistent")
	hidden := func(who string, c *http.Client, path string) {
		t.Helper()
		if resp, body := f.get(t, c, "GET", path); resp.StatusCode != 404 || body != missing || resp.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s 看 %s → %d %q", who, path, resp.StatusCode, body)
		}
	}
	hidden("bob", bob, picture(doc, "2"))
	hidden("alice", alice, picture("doc-nonexistent", "2"))
	hidden("alice", alice, picture(same, "2"))
	for _, i := range []string{"1", "3", "4", "0", "-1", "02", "+2", "2.0", "%202", "２", "99999999999999999999"} { // SVG、網頁、沒有的、不合寫法的
		hidden("alice", alice, picture(doc, i))
	}
	f.send(t, dave, "PUT", "/api/docs/"+doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`))
	hidden("alice", alice, picture(doc, "2"))
	hidden("dave", dave, picture(doc, "2"))
}
