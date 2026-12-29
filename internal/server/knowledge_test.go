package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/gdocs"
	"guildhall/internal/knowledge"
	"guildhall/internal/preview"
	"guildhall/internal/store"
)

// ---- 測試用的小工具 ----

type formField struct{ name, value string }

// multipartBody 組一份 multipart 表單：fields 依序寫入，file 為空字串表示不放檔案。
func multipartBody(t *testing.T, fields []formField, filename, content string) (body *bytes.Buffer, contentType string) {
	t.Helper()
	body = &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	if filename != "" {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
		h.Set("Content-Type", "application/octet-stream")
		part, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, content)
	}
	for _, f := range fields {
		if err := mw.WriteField(f.name, f.value); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return body, mw.FormDataContentType()
}

func validFields(group string) []formField {
	return []formField{{"group", group}, {"source", "other"}, {"sharedOn", "2026-12-18"}}
}

func (f *fixture) upload(t *testing.T, c *http.Client, fields []formField, filename, content string) (*http.Response, string) {
	t.Helper()
	body, ct := multipartBody(t, fields, filename, content)
	return f.send(t, c, "POST", "/api/captures", ct, body)
}

func (f *fixture) send(t *testing.T, c *http.Client, method, path, contentType string, body io.Reader) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, f.url+path, body)
	req.Header.Set("Origin", f.url)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func decode(t *testing.T, body string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), v); err != nil {
		t.Fatalf("不是預期的 JSON: %v\n%s", err, body)
	}
}

type searchResp struct {
	Results []struct {
		Doc     string `json:"doc"`
		Latest  int    `json:"latest"`
		Matches []struct {
			Sharing struct {
				Group            groupJSON
				SharedBy, Source string
				Version          int
			}
			Title, Snippet, Sheet, Cell string
			Page                        int
		}
	}
	Truncated bool
}

func (f *fixture) search(t *testing.T, c *http.Client, query string) searchResp {
	t.Helper()
	resp, body := f.get(t, c, "GET", "/api/search?"+query)
	if resp.StatusCode != 200 {
		t.Fatalf("search %s → %d %s", query, resp.StatusCode, body)
	}
	var out searchResp
	decode(t, body, &out)
	return out
}

var (
	aliceClaims = map[string]any{"sub": "u-alice", "name": "Alice", "groups": []string{"planning", "everyone"}}
	bobClaims   = map[string]any{"sub": "u-bob", "name": "Bob", "groups": []string{"art", "everyone"}}
	daveClaims  = map[string]any{"sub": "u-dave", "name": "Dave", "groups": []string{"everyone", "admins"}}
)

// ---- 完整故事：誰看得到什麼 ----

func TestKnowledgeStory(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)

	// alice 把一份企劃文件分享給 planning；title、sharedBy 沒填，由伺服器補預設值。
	resp, body := f.upload(t, alice, validFields("planning"), "升星規格.md", "# 升星\n玩家用素材提升角色星級")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload %d %s", resp.StatusCode, body)
	}
	var rec struct {
		Doc     string
		Version int
		Created bool
	}
	decode(t, body, &rec)
	if !strings.HasPrefix(rec.Doc, "doc-") || rec.Version != 1 || !rec.Created {
		t.Fatalf("收據不對: %+v", rec)
	}

	got := f.search(t, alice, "q=升星")
	if len(got.Results) != 1 || got.Results[0].Doc != rec.Doc || got.Results[0].Latest != 1 {
		t.Fatalf("alice 應搜得到: %+v", got)
	}
	m := got.Results[0].Matches[0]
	if m.Title != "升星規格.md" || m.Sharing.SharedBy != "Alice" || m.Sharing.Group != (groupJSON{"planning", "企劃組"}) || m.Sharing.Source != "other" {
		t.Fatalf("預設值不對（title 預設檔名、sharedBy 預設上傳者）: %+v", m)
	}

	// bob（art）搜不到，開文件、開版本、下載原檔都是 404，而且內容和「根本不存在」一模一樣。
	if r := f.search(t, bob, "q=升星"); len(r.Results) != 0 {
		t.Fatalf("bob 不該搜得到: %+v", r)
	}
	_, missing := f.get(t, bob, "GET", "/api/docs/doc-nonexistent")
	for _, p := range []string{"/api/docs/" + rec.Doc, "/api/docs/" + rec.Doc + "/versions/1", "/api/docs/" + rec.Doc + "/versions/1/raw", "/api/docs/" + rec.Doc + "/versions/1/sheets", "/api/docs/" + rec.Doc + "/versions/1/pictures/1", "/api/docs/" + rec.Doc + "/versions/1/slides", "/api/docs/" + rec.Doc + "/versions/1/slides/preview"} {
		resp, body := f.get(t, bob, "GET", p)
		if resp.StatusCode != 404 || body != missing {
			t.Errorf("bob 開 %s → %d %q；應為 404 且與不存在的文件完全相同 %q", p, resp.StatusCode, body, missing)
		}
	}

	// bob 想對看不到的文件上傳：404，什麼都沒改。
	resp, body = f.upload(t, bob, append(validFields("art"), formField{"doc", rec.Doc}), "偷塞.md", "不該進來")
	if resp.StatusCode != 404 || body != missing {
		t.Fatalf("bob 對看不到的文件上傳應 404（同一份內容），實際 %d %q", resp.StatusCode, body)
	}
	if r := f.search(t, dave, "q=不該進來"); len(r.Results) != 0 {
		t.Fatal("bob 被拒絕的上傳不該留下內容")
	}
	resp, body = f.get(t, alice, "GET", "/api/docs/"+rec.Doc)
	var page struct {
		Versions []int
		Sharings []struct{ Group groupJSON }
	}
	decode(t, body, &page)
	if resp.StatusCode != 200 || len(page.Versions) != 1 || len(page.Sharings) != 1 {
		t.Fatalf("文件不該被改動: %d %s", resp.StatusCode, body)
	}

	// 上傳給自己不在的群組：403，不論文件存不存在。
	if resp, _ := f.upload(t, bob, validFields("planning"), "x.md", "x"); resp.StatusCode != 403 {
		t.Fatalf("上傳給不屬於的群組應 403，實際 %d", resp.StatusCode)
	}

	// 只有管理者能撤下。
	if resp, _ := f.send(t, alice, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`)); resp.StatusCode != 403 {
		t.Fatalf("非管理者撤下應 403，實際 %d", resp.StatusCode)
	}
	if resp, _ := f.get(t, alice, "GET", "/api/docs/"+rec.Doc); resp.StatusCode != 200 {
		t.Fatal("被拒絕的撤下不該生效")
	}
	// dave（管理者）撤下之後，連 alice 自己也看不到。
	if resp, body := f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`)); resp.StatusCode != 204 {
		t.Fatalf("管理者撤下 %d %s", resp.StatusCode, body)
	}
	if r := f.search(t, alice, "q=升星"); len(r.Results) != 0 {
		t.Fatal("撤下後 alice 不該搜得到")
	}
	for _, p := range []string{"/api/docs/" + rec.Doc, "/api/docs/" + rec.Doc + "/versions/1/raw"} {
		if resp, body := f.get(t, alice, "GET", p); resp.StatusCode != 404 || body != missing {
			t.Errorf("撤下後 alice 開 %s → %d", p, resp.StatusCode)
		}
	}
	// 撤下後也不能再上傳。
	if resp, _ := f.upload(t, alice, append(validFields("planning"), formField{"doc", rec.Doc}), "v2.md", "新版"); resp.StatusCode != 404 {
		t.Fatalf("撤下後上傳應 404，實際 %d", resp.StatusCode)
	}
	// 重複撤下沒有副作用；再放行後 alice 又看得到。
	f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`))
	f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":true}`))
	if r := f.search(t, alice, "q=升星"); len(r.Results) != 1 {
		t.Fatal("放行後 alice 應再搜得到")
	}
	// 管理者對不存在的文件：404。
	if resp, _ := f.send(t, dave, "PUT", "/api/docs/doc-nonexistent/access", "application/json", strings.NewReader(`{"allowed":true}`)); resp.StatusCode != 404 {
		t.Fatalf("對不存在的文件放行應 404，實際 %d", resp.StatusCode)
	}
}

func TestSecondUploadAddsVersionOnlyWhenContentChanges(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	_, body := f.upload(t, alice, validFields("planning"), "a.md", "第一版")
	var rec struct{ Doc string }
	decode(t, body, &rec)
	fields := append(validFields("planning"), formField{"doc", rec.Doc})
	for _, tc := range []struct {
		content string
		version int
		created bool
	}{{"第一版", 1, false}, {"第二版", 2, true}, {"第二版", 2, false}, {"第一版", 3, true}} {
		resp, body := f.upload(t, alice, fields, "a.md", tc.content)
		var r struct {
			Version int
			Created bool
		}
		decode(t, body, &r)
		if resp.StatusCode != 201 || r.Version != tc.version || r.Created != tc.created {
			t.Errorf("上傳 %q → %d %+v，應為版本 %d、新版本 %v", tc.content, resp.StatusCode, r, tc.version, tc.created)
		}
	}
}

func TestVersionPathParameter(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	_, body := f.upload(t, alice, validFields("planning"), "a.md", "內容")
	var rec struct{ Doc string }
	decode(t, body, &rec)
	// 0 在領域裡是「最新版」，不能讓它從網址滲進去；其餘不合規的版本號也一律 404。
	for _, n := range []string{"0", "-1", "abc", "1.5", "99999999999999999999", "2", "%20"} {
		for _, suffix := range []string{"", "/raw", "/sheets", "/pictures/1", "/slides", "/slides/preview"} {
			if resp, _ := f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/"+n+suffix); resp.StatusCode != 404 {
				t.Errorf("versions/%s%s 應 404，實際 %d", n, suffix, resp.StatusCode)
			}
		}
	}
	if resp, _ := f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1"); resp.StatusCode != 200 {
		t.Fatal("版本 1 應可開")
	}
	for _, id := range []string{"..%2f..", "a%00b", ".hidden", strings.Repeat("a", 201)} {
		if resp, _ := f.get(t, alice, "GET", "/api/docs/"+id); resp.StatusCode != 404 {
			t.Errorf("不合規的文件編號 %q 應 404，實際 %d", id, resp.StatusCode)
		}
	}
}

func TestRawDownloadHeaders(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	content := "<script>alert(1)</script>"
	_, body := f.upload(t, alice, validFields("planning"), "新 檔案%.txt", content)
	var rec struct{ Doc string }
	decode(t, body, &rec)
	resp, got := f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")
	if resp.StatusCode != 200 || got != content {
		t.Fatalf("raw %d %q", resp.StatusCode, got)
	}
	h := resp.Header
	etag := h.Get("ETag")
	for name, want := range map[string]string{
		"Content-Disposition":     "attachment; filename*=UTF-8''%E6%96%B0%20%E6%AA%94%E6%A1%88%25.txt",
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "private, no-store",
		"Content-Security-Policy": "sandbox",
		"Content-Type":            "application/octet-stream",
	} {
		if h.Get(name) != want {
			t.Errorf("%s = %q，應為 %q", name, h.Get(name), want)
		}
	}
	if len(etag) != 66 || etag[0] != '"' || etag[65] != '"' {
		t.Errorf("ETag 應是版本摘要加引號（64 個十六進位字元）: %q", etag)
	}
	// 不做條件請求：原檔本來就是 no-store，契約也沒有 304。帶了 If-None-Match 也照常回 200 與完整內容。
	for _, who := range []struct {
		name string
		c    *http.Client
		want int
	}{{"alice", alice, 200}, {"bob", f.loggedIn(t, bobClaims), 404}} {
		req, _ := http.NewRequest("GET", f.url+"/api/docs/"+rec.Doc+"/versions/1/raw", nil) // 每次新的請求：cookie jar 會把前一人的 cookie 寫進舊請求
		req.Header.Set("If-None-Match", etag)
		r, err := who.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		if r.StatusCode != who.want {
			t.Errorf("%s 帶 If-None-Match 應 %d，實際 %d", who.name, who.want, r.StatusCode)
		}
	}
}

func TestEncodeFilename(t *testing.T) {
	for in, want := range map[string]string{
		"":              "download",
		"a.txt":         "a.txt",
		"a b.txt":       "a%20b.txt",
		"報告.md":         "%E5%A0%B1%E5%91%8A.md",
		"a\r\nb.txt":    "a%0D%0Ab.txt", // 不能讓換行進到標頭
		`a"b;c\d'e.txt`: "a%22b%3Bc%5Cd%27e.txt",
		"x*.md":         "x%2A.md",
	} {
		if got := encodeFilename(in); got != want {
			t.Errorf("encodeFilename(%q) = %q，應為 %q", in, got, want)
		}
	}
}

func TestSearchParameters(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	f.upload(t, alice, append(validFields("planning"), formField{"channel", "玩法設計"}, formField{"sharedBy", "小明"}), "a.md", "角色升星")
	if r := f.search(t, alice, "sharedBy="+url.QueryEscape("小明")+"&channel="+url.QueryEscape("玩法設計")+"&source=other&from=2026-12-01&to=2026-12-31"); len(r.Results) != 1 {
		t.Fatalf("條件合併篩選應命中: %+v", r)
	}
	// 來源只收固定清單：搜尋時不在清單裡是 400（請求本身有錯），不是「沒結果」。
	// （搜尋的來源不分大小寫，領域層規定；所以 Discord 是合法的，上傳的來源則要完全相符。）
	for _, bad := range []string{"chat", "upload", "other%20", "%25"} {
		if resp, body := f.get(t, alice, "GET", "/api/search?source="+bad); resp.StatusCode != 400 {
			t.Errorf("source=%s 應回 400，實際 %d %s", bad, resp.StatusCode, body)
		}
	}
	for _, good := range append(knowledge.Sources(), "Discord", "NAS") {
		if resp, body := f.get(t, alice, "GET", "/api/search?source="+good); resp.StatusCode != 200 {
			t.Errorf("source=%s 應可搜尋，實際 %d %s", good, resp.StatusCode, body)
		}
	}
	if r := f.search(t, alice, "to=2026-12-01"); len(r.Results) != 0 {
		t.Fatalf("日期區間外不該命中: %+v", r)
	}
	// 沒結果時 results 是空陣列，不是 null。
	_, body := f.get(t, alice, "GET", "/api/search?q=不存在")
	if !strings.Contains(body, `"results":[]`) || !strings.Contains(body, `"truncated":false`) {
		t.Fatalf("空結果的格式: %s", body)
	}
	for _, q := range []string{"from=2026-13-01", "from=abc", "from=2026-12-31&to=2026-01-01", "q=" + strings.Repeat("字", 201), "q=%00"} {
		resp, body := f.get(t, alice, "GET", "/api/search?"+q)
		if resp.StatusCode != 400 || !strings.Contains(body, `"status":400`) {
			t.Errorf("search?%s 應 400，實際 %d %s", q[:min(len(q), 30)], resp.StatusCode, body)
		}
	}
	if resp, _ := f.get(t, alice, "GET", "/api/search?q="+strings.Repeat("字", 200)); resp.StatusCode != 200 {
		t.Errorf("剛好 200 個字元應可以，實際 %d", resp.StatusCode)
	}
}

func TestSearchTruncatedAtOneHundred(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	for i := 0; i < knowledge.MaxResults+1; i++ {
		if resp, body := f.upload(t, alice, validFields("planning"), "a.md", "同一個詞 "+strings.Repeat("x", i)); resp.StatusCode != 201 {
			t.Fatalf("第 %d 次上傳 %d %s", i, resp.StatusCode, body)
		}
	}
	r := f.search(t, alice, "q=同一個詞")
	if len(r.Results) != knowledge.MaxResults || !r.Truncated {
		t.Fatalf("應回 %d 筆且 truncated，實際 %d 筆 truncated=%v", knowledge.MaxResults, len(r.Results), r.Truncated)
	}
}

// ---- 收錄的大小、格式與逾時 ----

func TestCaptureRejections(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	valid := validFields("planning")
	with := func(extra ...formField) []formField { return append(append([]formField{}, valid...), extra...) }
	without := func(name string) []formField {
		var out []formField
		for _, f := range valid {
			if f.name != name {
				out = append(out, f)
			}
		}
		return out
	}
	for name, tc := range map[string]struct {
		fields        []formField
		filename, txt string
		status        int
	}{
		"缺 group":               {without("group"), "a.md", "x", 422},
		"缺 source":              {without("source"), "a.md", "x", 422},
		"缺 sharedOn":            {without("sharedOn"), "a.md", "x", 422},
		"日期不合法":                 {with(formField{"sharedOn", "2026-02-30"}), "a.md", "x", 422},
		"title 太長":              {with(formField{"title", strings.Repeat("字", 201)}), "a.md", "x", 422},
		"author 太長":             {with(formField{"author", strings.Repeat("a", 201)}), "a.md", "x", 422},
		"source 不在清單（chat）":     {append(without("source"), formField{"source", "chat"}), "a.md", "x", 422},
		"source 大小寫不同":          {append(without("source"), formField{"source", "Discord"}), "a.md", "x", 422},
		"source 是空字串":           {append(without("source"), formField{"source", ""}), "a.md", "x", 422},
		"url 不是 http(s)":        {with(formField{"url", "javascript:alert(1)"}), "a.md", "x", 422},
		"url 不是絕對網址":            {with(formField{"url", "/relative"}), "a.md", "x", 422},
		"欄位重複":                  {with(formField{"title", "a"}, formField{"title", "b"}), "a.md", "x", 422},
		"欄位超長（16 KiB 以上）":       {with(formField{"channel", strings.Repeat("a", 17<<10)}), "a.md", "x", 422},
		"沒有檔案":                  {valid, "", "", 422},
		"空檔案":                   {valid, "a.md", "", 422},
		"不支援的檔案類型":              {valid, "a.exe", "MZ", 422},
		"文件編號不合法":               {with(formField{"doc", "../x"}), "a.md", "x", 422},
		"超過 8 MiB 一個位元組":        {valid, "a.md", strings.Repeat("a", knowledge.MaxBytes+1), 413},
		"超過整個請求上限":              {with(formField{"title", "t"}), "a.md", strings.Repeat("a", knowledge.MaxBytes+formOverhead+1), 413},
		"UTF-8 不合法的文字檔":         {valid, "a.txt", "\xff\xfe", 422},
		"欄位含 NUL":               {with(formField{"channel", "a\x00b"}), "a.md", "x", 422},
		"剛好 8 MiB（合法）":          {valid, "a.md", strings.Repeat("a", knowledge.MaxBytes), 201},
		"url 是 https（合法）":       {with(formField{"url", "https://example.invalid/a?b=c"}), "a.md", "x", 201},
		"title、author 剛好 200 字": {with(formField{"title", strings.Repeat("字", 200)}, formField{"author", strings.Repeat("a", 200)}), "a.md", "x", 201},
	} {
		t.Run(name, func(t *testing.T) {
			resp, body := f.upload(t, alice, tc.fields, tc.filename, tc.txt)
			if resp.StatusCode != tc.status {
				t.Fatalf("狀態 %d，應為 %d：%.200s", resp.StatusCode, tc.status, body)
			}
			if tc.status >= 400 && resp.Header.Get("Content-Type") != "application/problem+json" {
				t.Errorf("錯誤應是 problem+json: %q", resp.Header.Get("Content-Type"))
			}
		})
	}
	// 不是 multipart。
	for _, ct := range []string{"application/json", "", "multipart/form-data", "text/plain"} {
		if resp, _ := f.send(t, alice, "POST", "/api/captures", ct, strings.NewReader("x")); resp.StatusCode != 422 {
			t.Errorf("Content-Type %q 應 422，實際 %d", ct, resp.StatusCode)
		}
	}
}

func TestCaptureDoesNotSpoolToDisk(t *testing.T) {
	// 用串流讀表單：不能像 ParseMultipartForm 那樣把大檔案寫進暫存目錄。
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	if resp, _ := f.upload(t, alice, validFields("planning"), "big.md", strings.Repeat("a", 6<<20)); resp.StatusCode != 201 {
		t.Fatal(resp.StatusCode)
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 0 {
		t.Fatalf("上傳不該在暫存目錄留下檔案: %v", entries)
	}
}

func TestUploadedFilePreservesOriginalBytes(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	content := "第一行\r\n第二行 \x01 控制字元但是合法 UTF-8"
	_, body := f.upload(t, alice, validFields("planning"), "dir/sub/keep.txt", content)
	var rec struct{ Doc string }
	decode(t, body, &rec)
	_, got := f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")
	if got != content {
		t.Fatalf("原始位元組被改動: %q", got)
	}
	resp, _ := f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasSuffix(cd, "keep.txt") {
		t.Errorf("檔名只留最後一段（不含目錄）: %q", cd)
	}
}

// ---- 錯誤對照表 ----

// fakeLib 讓每個方法都回同一個錯誤，用來逐一驗證「每條路由 × 每種錯誤」的狀態碼。
type fakeLib struct{ err error }

func (l fakeLib) Apply(context.Context, knowledge.Change) error { return l.err }
func (l fakeLib) Upload(context.Context, knowledge.Viewer, knowledge.Upload) (knowledge.Receipt, error) {
	return knowledge.Receipt{}, l.err
}
func (l fakeLib) SetAccess(context.Context, knowledge.Viewer, string, bool) error { return l.err }
func (l fakeLib) SetSharedBy(context.Context, knowledge.Viewer, string, string, string) error {
	return l.err
}
func (l fakeLib) Search(context.Context, knowledge.Viewer, knowledge.Query) (knowledge.Results, error) {
	return knowledge.Results{}, l.err
}
func (l fakeLib) Open(context.Context, knowledge.Viewer, string, int) (knowledge.Page, error) {
	return knowledge.Page{}, l.err
}
func (l fakeLib) Raw(context.Context, knowledge.Viewer, string, int) (knowledge.Version, []byte, error) {
	return knowledge.Version{}, nil, l.err
}

// expectedStatus 是人工寫下的標準答案，和正式程式的 errorTable 各寫各的，兩邊不一致測試就紅。
// 錯誤的種類取自 port.go 宣告的每一個 Err*，加上伺服器自己的 errTooLarge 與一個沒人認得的錯誤。
var expectedStatus = map[string]map[op]int{
	"ErrNotFound": {opSearch: 404, opOpen: 404, opRaw: 404, opSheets: 404, opSlides: 404, opPreview: 404, opAccess: 404, opCapture: 404, opCorrect: 404, opLink: 404},
	"ErrInvalid":  {opSearch: 400, opOpen: 400, opRaw: 400, opSheets: 400, opSlides: 400, opPreview: 400, opAccess: 422, opCapture: 422, opCorrect: 422, opLink: 422},
	// 讀取路由上「看不到」就是「不存在」：Forbidden 對外一律 404；讀取不會寫入，回 Conflict 是程式有誤，500。
	"ErrForbidden": {opSearch: 404, opOpen: 404, opRaw: 404, opSheets: 404, opSlides: 404, opPreview: 404, opAccess: 403, opCapture: 403, opCorrect: 403, opLink: 403},
	"ErrConflict":  {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 503, opCapture: 503, opCorrect: 503, opLink: 503},
	"ErrTimeout":   {opSearch: 503, opOpen: 503, opRaw: 503, opSheets: 503, opSlides: 503, opPreview: 503, opAccess: 503, opCapture: 503, opCorrect: 503, opLink: 503},
	"errTooLarge":  {opSearch: 413, opOpen: 413, opRaw: 413, opSheets: 413, opSlides: 413, opPreview: 413, opAccess: 413, opCapture: 413, opCorrect: 413, opLink: 413},
	// ErrDenied 只會從來源的 Apply 出現；真的出現在 HTTP 路由就是程式有誤，當作 500。
	"ErrDenied": {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 500},
	"unknown":   {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 500},
	// 連結的問題只會在收錄連結時出現，在別的路由出現就是程式有誤。
	"gdocs.ErrLink":        {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 422},
	"gdocs.ErrClosed":      {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 422},
	"gdocs.ErrTooLarge":    {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 422},
	"gdocs.ErrFormat":      {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 422},
	"gdocs.ErrUnreadable":  {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 422},
	"gdocs.ErrUnavailable": {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 500, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 503},
	// 轉檔服務沒空，只會在要簡報畫面時出現。
	"preview.ErrUnavailable": {opSearch: 500, opOpen: 500, opRaw: 500, opSheets: 500, opSlides: 500, opPreview: 503, opAccess: 500, opCapture: 500, opCorrect: 500, opLink: 500},
}

var errorsByName = map[string]error{
	"ErrNotFound": knowledge.ErrNotFound, "ErrInvalid": knowledge.ErrInvalid, "ErrForbidden": knowledge.ErrForbidden,
	"ErrConflict": knowledge.ErrConflict, "ErrTimeout": store.ErrTimeout, "errTooLarge": errTooLarge, "ErrDenied": knowledge.ErrDenied,
	"unknown":       errors.New("connection to db-secret-host:5432 refused"),
	"gdocs.ErrLink": gdocs.ErrLink, "gdocs.ErrClosed": gdocs.ErrClosed, "gdocs.ErrTooLarge": gdocs.ErrTooLarge,
	"gdocs.ErrFormat": gdocs.ErrFormat, "gdocs.ErrUnreadable": gdocs.ErrUnreadable, "gdocs.ErrUnavailable": gdocs.ErrUnavailable,
	"preview.ErrUnavailable": preview.ErrUnavailable,
}

// 每條知識路由的一個合法請求，讓請求順利走到 Library。
func requestFor(t *testing.T, f *fixture, r Route) (method, path, contentType string, body []byte) {
	t.Helper()
	method, path = probe(r.Pattern)
	switch r.Op {
	case opAccess:
		return method, path, "application/json", []byte(`{"allowed":true}`)
	case opCorrect:
		return method, path, "application/json", []byte(`{"sharedBy":"小芳"}`)
	case opLink:
		if strings.HasSuffix(r.Pattern, "/refetch") {
			return method, path, "application/json", []byte(today)
		}
		return method, path, "application/json", []byte(linkBody(""))
	case opCapture:
		b, ct := multipartBody(t, validFields("planning"), "a.md", "x")
		return method, path, ct, b.Bytes()
	}
	return method, path, "", nil
}

func TestErrorTableCoversEveryRouteAndErrorType(t *testing.T) {
	f := newFixture(t)
	var knowledgeRoutes []Route
	ops := map[op]bool{}
	for _, r := range f.srv.Routes() {
		if r.Op != "" {
			knowledgeRoutes = append(knowledgeRoutes, r)
			ops[r.Op] = true
		}
	}
	if len(knowledgeRoutes) != 13 {
		t.Fatalf("契約有 13 條知識路由，實際註冊了 %d 條", len(knowledgeRoutes))
	}
	// 表本身：每個操作都有表態、操作集合與路由一致、同一個錯誤不重複出現。
	seen := map[error]bool{}
	for _, rule := range errorTable {
		if seen[rule.err] {
			t.Errorf("錯誤 %v 在對照表出現兩次", rule.err)
		}
		seen[rule.err] = true
		for o := range ops {
			if rule.status[o] == 0 {
				t.Errorf("對照表的 %v 沒有定義操作 %s 的狀態碼", rule.err, o)
			}
		}
		for o := range rule.status {
			if !ops[o] {
				t.Errorf("對照表的 %v 提到了沒有路由的操作 %s", rule.err, o)
			}
		}
	}
	for _, e := range []error{knowledge.ErrNotFound, knowledge.ErrInvalid, knowledge.ErrForbidden, knowledge.ErrConflict, store.ErrTimeout, errTooLarge,
		gdocs.ErrLink, gdocs.ErrClosed, gdocs.ErrTooLarge, gdocs.ErrFormat, gdocs.ErrUnreadable, gdocs.ErrUnavailable, preview.ErrUnavailable} {
		if !seen[e] {
			t.Errorf("對照表漏了 %v", e)
		}
	}

	withGoogle(t, f)
	session := f.loggedIn(t, daveClaims)
	for _, route := range knowledgeRoutes {
		for name, err := range errorsByName {
			want := expectedStatus[name][route.Op]
			if want == 0 {
				t.Fatalf("標準答案缺 %s × %s", name, route.Op)
			}
			f.srv.lib = fakeLib{err: fmt.Errorf("wrapped: %w", err)} // 包過一層，errors.Is 要認得
			method, path, ct, body := requestFor(t, f, route)
			resp, respBody := f.send(t, session, method, path, ct, bytes.NewReader(body))
			if resp.StatusCode != want {
				t.Errorf("%s 遇到 %s：狀態 %d，應為 %d", route.Pattern, name, resp.StatusCode, want)
				continue
			}
			if resp.Header.Get("Content-Type") != "application/problem+json" {
				t.Errorf("%s × %s 不是 problem+json", route.Pattern, name)
			}
			var p struct {
				Title  string
				Status int
				Detail string
			}
			decode(t, respBody, &p)
			if p.Status != want {
				t.Errorf("%s × %s：本文的 status %d 與回應狀態不一致", route.Pattern, name, p.Status)
			}
			switch name {
			case "unknown":
				// 500：說明留白，原始錯誤（含主機名稱）不外洩，但要進紀錄。
				if p.Detail != "" || strings.Contains(respBody, "db-secret-host") {
					t.Errorf("%s 的 500 洩漏了內部資訊: %s", route.Pattern, respBody)
				}
			case "ErrNotFound":
				if p.Detail != "" {
					t.Errorf("%s 的 404 說明應留白（所有 404 長得一樣）: %q", route.Pattern, p.Detail)
				}
			case "ErrForbidden":
				if want == 404 && (p.Detail != "" || resp.Header.Get("Retry-After") != "") {
					t.Errorf("%s 讀取路由的 Forbidden 對外必須和不存在完全相同: %q", route.Pattern, p.Detail)
				}
			}
			if want == 503 && resp.Header.Get("Retry-After") == "" {
				t.Errorf("%s × %s 的 503 要有 Retry-After", route.Pattern, name)
			}
			if want != 503 && resp.Header.Get("Retry-After") != "" {
				t.Errorf("%s × %s 不是 503，卻帶了 Retry-After", route.Pattern, name)
			}
			// 領域層在讀取路由上根本不該回 Forbidden 或 Conflict：照表回應之後，還要記成程式錯誤，不能因為回 404 就悄悄吞掉。
			isReadBug := (name == "ErrForbidden" || name == "ErrConflict") && slices.Contains(readOps, route.Op)
			logged := strings.Contains(f.logbuf.String(), fmt.Sprintf(`op=%s method=%s path=%s status=%d bug=true`, route.Op, method, strings.SplitN(path, "?", 2)[0], want))
			if isReadBug && !logged {
				t.Errorf("%s × %s：讀取路由出現不該有的錯誤，沒有記成程式錯誤", route.Pattern, name)
			}
		}
	}
	if !strings.Contains(f.logbuf.String(), "db-secret-host") {
		t.Error("500 的原始錯誤應寫進紀錄")
	}
}

// 群組在線上格式是 {id, name}：名稱由設定決定，沒命名的群組名稱就是 ID；上傳與篩選仍然只認 ID。
func TestGroupNamesComeFromConfigAndFallBackToID(t *testing.T) {
	f := newFixture(t)
	alice, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, daveClaims)
	if resp, body := f.upload(t, alice, validFields("planning"), "a.md", "企劃內容"); resp.StatusCode != 201 {
		t.Fatalf("上傳 %d %s", resp.StatusCode, body)
	}
	// 管理者可以把文件放進任何群組；這個群組設定沒命名。
	if resp, body := f.upload(t, dave, validFields("unnamed-group"), "b.md", "企劃內容"); resp.StatusCode != 201 {
		t.Fatalf("管理者上傳 %d %s", resp.StatusCode, body)
	}
	got := map[groupJSON]bool{}
	for _, r := range f.search(t, dave, "q="+url.QueryEscape("企劃內容")).Results {
		for _, m := range r.Matches {
			got[m.Sharing.Group] = true
		}
	}
	for _, want := range []groupJSON{{"planning", "企劃組"}, {"unnamed-group", "unnamed-group"}} {
		if !got[want] {
			t.Errorf("搜尋結果缺少群組 %+v，實際 %v", want, got)
		}
	}
	// 顯示名稱不是 ID：拿名稱當群組上傳，等於「不屬於這個群組」。
	if resp, _ := f.upload(t, alice, validFields("企劃組"), "c.md", "x"); resp.StatusCode != 403 {
		t.Errorf("用顯示名稱上傳應被擋（403），實際 %d", resp.StatusCode)
	}
}
