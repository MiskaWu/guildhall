package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"guildhall/internal/knowledge"
)

type recorderResp struct {
	Results []struct {
		Matches []struct {
			Sharing struct {
				SharedBy   string
				RecordedBy struct{ Subject, Name string }
			}
		}
	}
}

// 收錄者由登入身分決定，不能由請求決定：bob 把分享者填成「Alice」，recordedBy 仍是 bob；
// alice 看到的那一筆也是。sharedBy 是 bob 自己說的「原本是誰分享的」，照存照顯示。
func TestRecordedByIsTheLoggedInUserNotTheRequest(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims)
	fields := append(validFields("everyone"), formField{"sharedBy", "Alice"}, formField{"recordedBy", "u-alice"}, formField{"recorder", "u-alice"})
	resp, body := f.upload(t, bob, fields, "a.md", "共用的設計稿")
	if resp.StatusCode != 201 {
		t.Fatalf("upload %d %s", resp.StatusCode, body)
	}
	for who, c := range map[string]*http.Client{"bob": bob, "alice": alice} {
		_, body := f.get(t, c, "GET", "/api/search?q="+url.QueryEscape("設計稿"))
		var got recorderResp
		decode(t, body, &got)
		if len(got.Results) != 1 || len(got.Results[0].Matches) != 1 {
			t.Fatalf("%s 應搜到一筆: %s", who, body)
		}
		s := got.Results[0].Matches[0].Sharing
		if s.RecordedBy.Subject != "u-bob" || s.RecordedBy.Name != "Bob" {
			t.Errorf("%s 看到的 recordedBy 應是 bob，實際 %+v", who, s.RecordedBy)
		}
		if s.SharedBy != "Alice" {
			t.Errorf("%s 看到的 sharedBy 應照填的「Alice」，實際 %q", who, s.SharedBy)
		}
	}
	// 打開文件頁的每筆分享也帶 recordedBy。
	_, body = f.get(t, alice, "GET", "/api/search?q="+url.QueryEscape("設計稿"))
	var doc struct{ Results []struct{ Doc string } }
	decode(t, body, &doc)
	_, body = f.get(t, alice, "GET", "/api/docs/"+doc.Results[0].Doc)
	var page struct {
		Sharings []struct {
			RecordedBy struct{ Subject, Name string }
		}
	}
	decode(t, body, &page)
	if len(page.Sharings) != 1 || page.Sharings[0].RecordedBy.Subject != "u-bob" || page.Sharings[0].RecordedBy.Name != "Bob" {
		t.Errorf("文件頁的 recordedBy 應是 bob: %s", body)
	}
	// 事後查得到：伺服器紀錄寫下收錄者的 subject（不是顯示名稱，也不是請求填的值）。
	log := f.logbuf.String()
	if !strings.Contains(log, "收錄") || !strings.Contains(log, "recorder=u-bob") {
		t.Errorf("上傳成功的紀錄應寫下收錄者 subject：\n%s", log)
	}
	if strings.Contains(log, "recorder=u-alice") {
		t.Errorf("紀錄不該出現請求偽造的收錄者：\n%s", log)
	}
}

type sharingResp struct {
	ID, SharedBy string
	RecordedBy   struct{ Subject, Name string }
}

func (f *fixture) sharings(t *testing.T, c *http.Client, doc string) []sharingResp {
	t.Helper()
	resp, body := f.get(t, c, "GET", "/api/docs/"+doc)
	if resp.StatusCode != 200 {
		t.Fatalf("開啟 %s：%d %s", doc, resp.StatusCode, body)
	}
	var page struct{ Sharings []sharingResp }
	decode(t, body, &page)
	return page.Sharings
}

// 幫別人上傳之後才補上是誰提供的：收錄的人和管理者可以改，改的只有分享者，收錄者不動；是誰改的進紀錄。
func TestCorrectingWhoShared(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	_, body := f.upload(t, alice, validFields("everyone"), "a.md", "幫別人傳的規格")
	var rec struct{ Doc string }
	decode(t, body, &rec)
	name := func(c *http.Client, sharing, body string) (int, string) {
		t.Helper()
		resp, got := f.send(t, c, "PUT", "/api/docs/"+rec.Doc+"/sharings/"+sharing+"/shared-by", "application/json", strings.NewReader(body))
		return resp.StatusCode, got
	}
	s := f.sharings(t, alice, rec.Doc)[0]
	if s.SharedBy != "Alice" {
		t.Fatalf("沒填就是上傳者：%+v", s)
	}
	long := strings.Repeat("字", 200)
	for what, c := range map[string]struct {
		who     *http.Client
		sharing string
		body    string
		want    int
	}{
		"看得到但不是他收錄的": {bob, s.ID, `{"sharedBy":"小芳"}`, 403},
		"沒有這筆":       {alice, "nope", `{"sharedBy":"小芳"}`, 404},
		"空白":         {alice, s.ID, `{"sharedBy":"  "}`, 422},
		"沒給":         {alice, s.ID, `{}`, 422},
		"多一個字":       {alice, s.ID, `{"sharedBy":"` + long + `字"}`, 422},
		"想改收錄者":      {alice, s.ID, `{"sharedBy":"小芳","recordedBy":"u-bob"}`, 422},
		"不是 JSON":    {alice, s.ID, `小芳`, 422},
	} {
		if got, body := name(c.who, c.sharing, c.body); got != c.want {
			t.Errorf("%s：應 %d，實際 %d %s", what, c.want, got, body)
		}
	}
	if got := f.sharings(t, alice, rec.Doc); len(got) != 1 || got[0] != s {
		t.Fatalf("被拒絕的更正不該改到東西：%+v", got)
	}
	// 200 個字剛好在上限內，JSON 本文有六百多位元組。
	if got, body := name(alice, s.ID, `{"sharedBy":"`+long+`"}`); got != 204 {
		t.Fatalf("剛好 200 個字：%d %s", got, body)
	}
	s = f.sharings(t, alice, rec.Doc)[0]
	if got, _ := name(alice, s.ID, `{"sharedBy":"小芳"}`); got != 204 {
		t.Fatalf("收錄的人：%d", got)
	}
	if got, _ := name(dave, s.ID, `{"sharedBy":"小明"}`); got != 404 {
		t.Errorf("別人先改過、照舊頁面送出的更正：應 404，實際 %d", got)
	}
	if got, _ := name(dave, f.sharings(t, dave, rec.Doc)[0].ID, `{"sharedBy":"小明"}`); got != 204 {
		t.Fatalf("管理者：%d", got)
	}
	after := f.sharings(t, bob, rec.Doc)
	if len(after) != 1 || after[0].SharedBy != "小明" || after[0].RecordedBy.Subject != "u-alice" {
		t.Errorf("分享者改了、收錄者不動：%+v", after)
	}
	log := f.logbuf.String()
	for _, want := range []string{"改分享者 by=u-alice", "改分享者 by=u-dave"} {
		if !strings.Contains(log, want) {
			t.Errorf("紀錄缺 %q：\n%s", want, log)
		}
	}
	if strings.Contains(log, "小芳") || strings.Contains(log, "小明") {
		t.Errorf("紀錄不寫人名：\n%s", log)
	}
}

// 來源只有一份定義（knowledge.Sources()）：上傳不在清單裡是 422、搜尋是 400，並且要有確切原因，
// 不是別的欄位害的。清單裡每一項都收。
func TestSourcesComeFromTheDomain(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	with := func(source string) []formField {
		return []formField{{"group", "planning"}, {"source", source}, {"sharedOn", "2026-12-18"}}
	}
	for i, ok := range knowledge.Sources() {
		if resp, body := f.upload(t, alice, with(ok), "a.md", "內容"+strconv.Itoa(i)); resp.StatusCode != 201 {
			t.Errorf("來源 %s 應收，實際 %d %s", ok, resp.StatusCode, body)
		}
	}
	for _, bad := range []string{"upload", "Discord", "DISCORD", " nas", "chat", ""} {
		resp, body := f.upload(t, alice, with(bad), "a.md", "壞來源"+bad)
		if resp.StatusCode != 422 || !strings.Contains(body, "source") {
			t.Errorf("上傳來源 %q 應 422 並指出 source，實際 %d %s", bad, resp.StatusCode, body)
		}
	}
	// 缺 source 欄位也是 422（領域層判斷，伺服器沒有自己的一份）。
	if resp, _ := f.upload(t, alice, []formField{{"group", "planning"}, {"sharedOn", "2026-12-18"}}, "a.md", "沒來源"); resp.StatusCode != 422 {
		t.Errorf("缺 source 應 422，實際 %d", resp.StatusCode)
	}
	if r := f.search(t, alice, "q=壞來源"); len(r.Results) != 0 {
		t.Errorf("被拒絕的上傳不該留下任何東西: %+v", r)
	}
}

// 契約的 maxLength 依 JSON Schema 算「字元」（Unicode 碼位），不是位元組、也不是 UTF-16 單位。
// 從契約讀出每個有 maxLength 的上傳欄位與搜尋參數，用 1、3、4 位元組的字元各測剛好上限與多一個。
func TestMaxLengthCountsCharactersNotBytes(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	c := loadContract(t)

	upload := c.doc.Paths.Find("/api/captures").Post.RequestBody.Value.Content.Get("multipart/form-data").Schema.Value
	fieldMax := map[string]int{}
	for name, p := range upload.Properties {
		if p.Value.MaxLength != nil {
			fieldMax[name] = int(*p.Value.MaxLength)
		}
	}
	if len(fieldMax) < 5 {
		t.Fatalf("契約的上傳欄位限制讀不到（%v）", fieldMax)
	}
	filler := map[string]string{"ascii": "a", "三位元組": "字", "四位元組": "😀"}
	n := 0
	for field, max := range fieldMax {
		for kind, ch := range filler {
			make := func(count int) string {
				v := strings.Repeat(ch, count)
				if field == "url" { // url 只收 http(s) 絕對網址；剩下的長度用路徑補滿
					return "https://x.example/" + strings.Repeat(ch, count-len("https://x.example/"))
				}
				return v
			}
			for _, tc := range []struct {
				count int
				want  int
			}{{max, 201}, {max + 1, 422}} {
				n++
				fields := append(validFields("planning"), formField{field, make(tc.count)})
				resp, body := f.upload(t, alice, fields, "a.md", "內容"+strconv.Itoa(n))
				if resp.StatusCode != tc.want {
					t.Errorf("上傳 %s（%s）%d 個字元：應 %d，實際 %d %.120s", field, kind, tc.count, tc.want, resp.StatusCode, body)
				}
			}
		}
	}
	// 搜尋參數 q 同樣依字元數。
	var qMax int
	for _, p := range c.doc.Paths.Find("/api/search").Get.Parameters {
		if p.Value.Name == "q" && p.Value.Schema.Value.MaxLength != nil {
			qMax = int(*p.Value.Schema.Value.MaxLength)
		}
	}
	if qMax == 0 {
		t.Fatal("契約的 q 沒有 maxLength")
	}
	for kind, ch := range filler {
		if resp, body := f.get(t, alice, "GET", "/api/search?q="+url.QueryEscape(strings.Repeat(ch, qMax))); resp.StatusCode != 200 {
			t.Errorf("q（%s）剛好 %d 個字元應 200，實際 %d %.120s", kind, qMax, resp.StatusCode, body)
		}
		if resp, _ := f.get(t, alice, "GET", "/api/search?q="+url.QueryEscape(strings.Repeat(ch, qMax+1))); resp.StatusCode != 400 {
			t.Errorf("q（%s）%d 個字元應 400，實際 %d", kind, qMax+1, resp.StatusCode)
		}
	}
}

// 種子資料的每一筆收錄都帶收錄者（subject seed）。
func TestSeedRecordsCarryTheSeedRecorder(t *testing.T) {
	st, err := OpenStorage(context.Background(), Config{Storage: StorageMemory, Seed: "../../testdata/demo.json"}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := st.Library.Search(context.Background(), adminViewer, knowledge.Query{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, d := range res.Docs {
		for _, m := range d.Matches {
			seen++
			if m.Sharing.RecordedBy != SeedRecorder || SeedRecorder.Subject != "seed" || SeedRecorder.Name != "種子資料" {
				t.Errorf("種子收錄的收錄者應是 seed／種子資料，實際 %+v", m.Sharing.RecordedBy)
			}
		}
	}
	if seen == 0 {
		t.Fatal("種子資料應有收錄")
	}
}

// 品牌色只收 primary 與 accent，格式 #RRGGBB；其他鍵或格式不對就拒絕啟動。
func TestBrandColorsAreStrict(t *testing.T) {
	base := localYAML("http://localhost:8080")
	for name, tc := range map[string]struct {
		yaml string
		ok   bool
		want string
	}{
		"主色與強調色":        {"branding: {colors: {primary: '#1A2b3C', accent: '#336699'}}\n", true, ""},
		"只設主色":          {"branding: {colors: {primary: '#336699'}}\n", true, ""},
		"沒設顏色":          {"branding: {name: X}\n", true, ""},
		"多餘的鍵（CSS 變數名）": {"branding: {colors: {surface: '#ffffff'}}\n", false, "surface"},
		"打錯鍵":           {"branding: {colors: {acent: '#ffffff'}}\n", false, "acent"},
		"三位數寫法":         {"branding: {colors: {accent: '#fff'}}\n", false, "#RRGGBB"},
		"少了井號":          {"branding: {colors: {accent: '336699'}}\n", false, "#RRGGBB"},
		"顏色名稱":          {"branding: {colors: {primary: red}}\n", false, "#RRGGBB"},
		"帶透明度":          {"branding: {colors: {primary: '#336699cc'}}\n", false, "#RRGGBB"},
		"結尾多一個換行":       {"branding: {colors: {primary: \"#336699\\n\"}}\n", false, "#RRGGBB"},
		"CSS 注入":        {"branding: {colors: {accent: '#336699; background: url(x)'}}\n", false, "#RRGGBB"},
		"非十六進位字元":       {"branding: {colors: {accent: '#33669g'}}\n", false, "#RRGGBB"},
	} {
		_, err := ParseConfig([]byte(base + tc.yaml))
		if tc.ok && err != nil {
			t.Errorf("%s：應通過，實際 %v", name, err)
		}
		if !tc.ok && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s：應拒絕並提到 %q，實際 %v", name, tc.want, err)
		}
	}
	// 線上格式：只送有設的鍵。
	got := BrandColors{Accent: "#336699"}.present()
	if len(got) != 1 || got["accent"] != "#336699" {
		t.Errorf("present() = %v", got)
	}
	if len(BrandColors{}.present()) != 0 {
		t.Error("沒設的顏色不該出現在線上格式")
	}
}
