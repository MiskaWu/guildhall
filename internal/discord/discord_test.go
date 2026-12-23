package discord

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"guildhall/internal/knowledge"
)

const (
	guild   = "100000000000000001"
	design  = "200000000000000001" // 收進 planning
	secret  = "200000000000000002" // 沒列在設定裡
	artRoom = "200000000000000003" // 收進 art
	msgID   = "300000000000000001"
	signed  = "?ex=1&is=2&hm=signature-must-not-be-logged"
)

var (
	alice = knowledge.Viewer{Subject: "u-alice", Name: "alice", Groups: []string{"planning"}}
	bob   = knowledge.Viewer{Subject: "u-bob", Name: "bob", Groups: []string{"planning"}}
	artie = knowledge.Viewer{Subject: "u-artie", Name: "artie", Groups: []string{"art"}}
	room  = Place{Guild: guild, ID: design, Name: "玩法設計"}
)

// fakeCDN 代替 Discord 的檔案主機：真的走 TLS 與 HTTP，只把連線導到本機。
type fakeCDN struct {
	files map[string][]byte
	hits  int
	Fetcher
}

func newCDN(t *testing.T) *fakeCDN {
	t.Helper()
	cdn := &fakeCDN{files: map[string][]byte{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdn.hits++
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://cdn.discordapp.com/ok", http.StatusFound)
			return
		}
		b, ok := cdn.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com" // httptest 憑證上的名字
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	cdn.Fetcher = NewFetcher(tr)
	return cdn
}

func (c *fakeCDN) put(name, content string) Attachment {
	path := fmt.Sprintf("/attachments/%d", len(c.files))
	c.files[path] = []byte(content)
	return Attachment{Filename: name, Size: int64(len(content)), URL: "https://cdn.discordapp.com" + path + signed}
}

type fixture struct {
	*Capturer
	lib knowledge.Library
	cdn *fakeCDN
	log *bytes.Buffer
}

func setup(t *testing.T) fixture {
	t.Helper()
	rules, err := Config{TimeZone: "Asia/Taipei", Channels: []Channel{{ID: design, Group: "planning", Name: "玩法設計"}, {ID: artRoom, Group: "art"}}}.Rules()
	if err != nil {
		t.Fatal(err)
	}
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	cdn, log := newCDN(t), &bytes.Buffer{}
	return fixture{NewCapturer(rules, lib, cdn, slog.New(slog.NewTextHandler(log, nil))), lib, cdn, log}
}

func message(atts ...Attachment) Message {
	return Message{ID: msgID, Place: room, Author: "小明", Sent: time.Date(2026, 11, 18, 3, 0, 0, 0, time.UTC), Attachments: atts}
}

func (f fixture) docs(t *testing.T, v knowledge.Viewer) []knowledge.Result {
	t.Helper()
	r, err := f.lib.Search(t.Context(), v, knowledge.Query{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Docs
}

func TestCaptureRecordsWhoSharedAndWhoRecorded(t *testing.T) {
	f := setup(t)
	a := f.cdn.put("_.md", "升星需要 8 枚碎片")
	a.Title = "角色升星設計"
	res, err := f.Capture(t.Context(), alice, message(a))
	if err != nil || len(res.Items) != 1 || res.Items[0].Err != nil {
		t.Fatalf("%+v, %v", res, err)
	}
	page, err := f.lib.Open(t.Context(), bob, res.Items[0].Doc, res.Items[0].Version)
	if err != nil {
		t.Fatal(err)
	}
	got := page.Sharings[0]
	got.Recorded = time.Time{}
	want := knowledge.Sharing{Group: "planning", Source: "discord", Channel: "玩法設計", SharedBy: "小明", SharedOn: "2026-11-18",
		URL: "https://discord.com/channels/" + guild + "/" + design + "/" + msgID, Version: 1, RecordedBy: knowledge.Recorder{Subject: "u-alice", Name: "alice"}}
	if got != want {
		t.Errorf("分享\n got %+v\nwant %+v", got, want)
	}
	if page.Version.Title != "角色升星設計.md" || page.Version.Name != "角色升星設計.md" || page.Version.Text != "升星需要 8 枚碎片" {
		t.Errorf("版本 %+v", page.Version)
	}
	if n := len(f.docs(t, artie)); n != 0 {
		t.Errorf("別的群組看得到 %d 份", n)
	}
}

// 台北早上八點前，UTC 還是前一天。
func TestSharedOnUsesTheConfiguredZone(t *testing.T) {
	f := setup(t)
	m := message(f.cdn.put("a.md", "x"))
	m.Sent = time.Date(2026, 11, 17, 16, 30, 0, 0, time.UTC)
	if _, err := f.Capture(t.Context(), alice, m); err != nil {
		t.Fatal(err)
	}
	if on := f.docs(t, alice)[0].Matches[0].Sharing.SharedOn; on != "2026-11-18" {
		t.Errorf("SharedOn = %s", on)
	}
}

func TestOnlyListedPlaces(t *testing.T) {
	thread := func(kind int, parent string) Place {
		return Place{Guild: guild, ID: "400000000000000001", Name: "升星討論", Type: kind, ParentID: parent}
	}
	for name, c := range map[string]struct {
		place Place
		ok    bool
	}{
		"列出的頻道":             {room, true},
		"沒列的頻道":             {Place{Guild: guild, ID: secret, Name: "玩法設計"}, false},
		"公開討論串":             {thread(publicThread, design), true},
		"公告討論串":             {thread(announcementThread, design), true},
		"沒列頻道的公開討論串":        {thread(publicThread, secret), false},
		"列出頻道的私人討論串":        {thread(privateThread, design), false},
		"私人討論串自己的 ID 有列":    {Place{Guild: guild, ID: design, Type: privateThread, ParentID: design}, false},
		"討論串自己的 ID 有列、上層沒列": {Place{Guild: guild, ID: design, Type: publicThread, ParentID: secret}, false},
		"私訊": {Place{ID: design, Type: 1}, false},
		"空的": {Place{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			m := message(f.cdn.put("a.md", "x"))
			m.Place = c.place
			_, err := f.Capture(t.Context(), alice, m)
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
				if ch := f.docs(t, alice)[0].Matches[0].Sharing.Channel; ch != "玩法設計" {
					t.Errorf("頻道記成 %q", ch)
				}
				return
			}
			if !errors.Is(err, ErrPlace) || f.cdn.hits != 0 || len(f.docs(t, alice)) != 0 {
				t.Errorf("err=%v 下載 %d 次、存了 %d 份", err, f.cdn.hits, len(f.docs(t, alice)))
			}
		})
	}
}

// 頻道名稱：設定有寫就照設定，沒寫就照 Discord 當下的。
func TestRecordedChannelName(t *testing.T) {
	for name, c := range map[string]struct {
		place Place
		want  string
	}{
		"設定有寫，頻道後來改名":    {Place{Guild: guild, ID: design, Name: "新名字"}, "玩法設計"},
		"設定沒寫":           {Place{Guild: guild, ID: artRoom, Name: "美術"}, "美術"},
		"設定沒寫、在討論串裡":     {Place{Guild: guild, ID: "400000000000000001", Name: "配色討論", Type: publicThread, ParentID: artRoom}, "配色討論"},
		"Discord 給的名稱太長": {Place{Guild: guild, ID: artRoom, Name: strings.Repeat("長", 300)}, strings.Repeat("長", 200)},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			m := message(f.cdn.put("a.md", "x"))
			m.Place = c.place
			admin := knowledge.Viewer{Subject: "root", Name: "root", Admin: true}
			if res, err := f.Capture(t.Context(), admin, m); err != nil || res.Items[0].Err != nil {
				t.Fatalf("%+v %v", res, err)
			}
			if ch := f.docs(t, admin)[0].Matches[0].Sharing.Channel; ch != c.want {
				t.Errorf("頻道記成 %q，應為 %q", ch, c.want)
			}
		})
	}
}

func TestViewerRulesAreTheLibrarys(t *testing.T) {
	f := setup(t)
	m := message(f.cdn.put("a.md", "x"), f.cdn.put("b.md", "y"))
	if _, err := f.Capture(t.Context(), artie, m); !errors.Is(err, knowledge.ErrForbidden) {
		t.Errorf("不在群組：%v", err)
	}
	res, err := f.Capture(t.Context(), knowledge.Viewer{Groups: []string{"planning"}}, m)
	if err == nil && (res.Items[0].Err == nil || res.Items[1].Err == nil) {
		t.Errorf("沒有身分的人收成了：%+v", res)
	}
	if n := len(f.docs(t, knowledge.Viewer{Subject: "root", Admin: true})); n != 0 {
		t.Errorf("存了 %d 份", n)
	}
}

func TestSameMessageTwice(t *testing.T) {
	f := setup(t)
	m := message(f.cdn.put("a.md", "x"), f.cdn.put("b.md", "y"))
	first, err := f.Capture(t.Context(), alice, m)
	if err != nil {
		t.Fatal(err)
	}
	m.Author, m.Place.Name = "改了暱稱", "改了頻道名"
	again, err := f.Capture(t.Context(), bob, m)
	if err != nil {
		t.Fatal(err)
	}
	for i := range first.Items {
		a, b := first.Items[i], again.Items[i]
		if a.Already || !b.Already || a.Doc != b.Doc || a.Version != b.Version {
			t.Errorf("第 %d 個：先 %+v 後 %+v", i, a, b)
		}
	}
	// 事後更正過分享者的，再按一次也認得，不會用訊息作者的名字再記一筆。
	doc := first.Items[0].Doc
	page, err := f.lib.Open(t.Context(), alice, doc, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.lib.SetSharedBy(t.Context(), alice, doc, page.Sharings[0].ID(), "小芳"); err != nil {
		t.Fatal(err)
	}
	if res, err := f.Capture(t.Context(), alice, m); err != nil || !res.Items[0].Already {
		t.Errorf("更正過分享者之後再按一次：%+v %v", res, err)
	}
	if page, _ = f.lib.Open(t.Context(), alice, doc, 0); len(page.Sharings) != 1 || page.Sharings[0].SharedBy != "小芳" {
		t.Errorf("更正過的名字要留著，只有一筆：%+v", page.Sharings)
	}
	other := m
	other.ID = "300000000000000002"
	if res, err := f.Capture(t.Context(), alice, other); err != nil || res.Items[0].Already {
		t.Errorf("另一則訊息的相同檔案是另一次分享：%+v %v", res, err)
	}
	if n := len(f.docs(t, alice)); n != 4 {
		t.Errorf("共 %d 份，應為 4", n)
	}
}

func TestOneBadAttachmentDoesNotStopTheOthers(t *testing.T) {
	f := setup(t)
	big := f.cdn.put("big.md", "x")
	big.Size = knowledge.MaxBytes + 1
	lies := f.cdn.put("lies.md", strings.Repeat("x", knowledge.MaxBytes+1))
	lies.Size = 1 // 宣稱的大小不可信
	gone := Attachment{Filename: "gone.md", URL: "https://cdn.discordapp.com/none" + signed}
	res, err := f.Capture(t.Context(), alice, message(big, lies, gone, f.cdn.put("規格.pdf", "%PDF"), f.cdn.put("bad.xlsx", "not a zip"), f.cdn.put("ok.md", "好的")))
	if err != nil {
		t.Fatal(err)
	}
	var bad *unreadable
	for i, ok := range []bool{errors.Is(res.Items[0].Err, ErrTooLarge), errors.Is(res.Items[1].Err, ErrTooLarge),
		res.Items[2].Err != nil && !errors.As(res.Items[2].Err, &bad), errors.Is(res.Items[3].Err, knowledge.ErrUnsupported), errors.As(res.Items[4].Err, &bad), res.Items[5].Err == nil} {
		if !ok {
			t.Errorf("第 %d 個：%+v", i, res.Items[i])
		}
	}
	if n := len(f.docs(t, alice)); n != 1 {
		t.Errorf("存了 %d 份", n)
	}
	if strings.Contains(f.log.String(), "signature-must-not-be-logged") || !strings.Contains(f.log.String(), "HTTP 404") {
		t.Errorf("紀錄：%s", f.log)
	}
}

func TestForwardedIsRefused(t *testing.T) {
	f := setup(t)
	m := message(f.cdn.put("a.md", "x"))
	m.Forwarded = true
	if _, err := f.Capture(t.Context(), alice, m); !errors.Is(err, ErrForwarded) || len(f.docs(t, alice)) != 0 {
		t.Errorf("%v", err)
	}
}

func TestFetchOnlyFromDiscordHosts(t *testing.T) {
	cdn := newCDN(t)
	cdn.files["/ok"] = []byte("ok")
	if b, err := cdn.Fetch(t.Context(), "https://cdn.discordapp.com/ok", 2); err != nil || string(b) != "ok" {
		t.Fatalf("剛好等於上限要收：%q %v", b, err)
	}
	hits := cdn.hits
	for _, u := range []string{"http://cdn.discordapp.com/ok", "https://169.254.169.254/ok", "https://cdn.discordapp.com.evil.example/ok",
		"https://cdn.discordapp.com@evil.example/ok", "https://x@cdn.discordapp.com/ok", "https://cdn.discordapp.com:8443/ok", "file:///etc/passwd", "", "%"} {
		if _, err := cdn.Fetch(t.Context(), u, 10); !errors.Is(err, errHost) || cdn.hits != hits {
			t.Errorf("%q：err=%v，連了 %d 次", u, err, cdn.hits-hits)
		}
	}
	if _, err := cdn.Fetch(t.Context(), "https://cdn.discordapp.com/redirect", 10); err == nil || cdn.hits != hits+1 {
		t.Errorf("轉址：err=%v，連了 %d 次", err, cdn.hits-hits)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cdn.Fetch(ctx, "https://cdn.discordapp.com/ok"+signed, 10); err == nil || strings.Contains(err.Error(), "signature") {
		t.Errorf("連線失敗的錯誤帶著網址：%v", err)
	}
}

func TestGoogleLinks(t *testing.T) {
	id := "1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123456789"
	got := googleLinks("規格 https://docs.google.com/spreadsheets/d/" + id + "/edit#gid=0 還有 <https://docs.google.com/document/u/1/d/" + id + "2/edit>\n" +
		"[檔](https://drive.google.com/file/d/" + id + "3/view?usp=sharing) https://drive.google.com/open?id=" + id + "4 重複 https://docs.google.com/spreadsheets/d/" + id + "/view\n" +
		"不算：https://drive.google.com/drive/folders/" + id + "5 https://docs.google.com/document/d/e/2PACX-" + id + "/pub https://example.com/d/" + id)
	want := []GoogleLink{{"spreadsheets", id}, {"document", id + "2"}, {"file", id + "3"}, {"file", id + "4"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
	f := setup(t)
	m := message()
	m.Content = "https://docs.google.com/document/d/" + id
	if res, err := f.Capture(t.Context(), alice, m); err != nil || len(res.Links) != 1 || len(res.Items) != 0 {
		t.Errorf("只有連結的訊息：%+v %v", res, err)
	}
}

func TestAttachmentName(t *testing.T) {
	long := strings.Repeat("長", 300)
	for _, c := range []struct{ file, title, want string }{
		{"a.md", "", "a.md"},
		{"_.xlsx", "平衡數值表", "平衡數值表.xlsx"},
		{"_.xlsx", "平衡數值表.XLSX", "平衡數值表.xlsx"},
		{"v1.2.md", "規格 v1.2", "規格 v1.2.md"},
		{"_.md", "../../etc/規格", ".._.._etc_規格.md"},
		{`..\..\a.md`, "", "a.md"},
		{"_.md", long, long[:len("長")*197] + ".md"},
		{"_.md", "  ", "_.md"},
	} {
		if got := (Attachment{Filename: c.file, Title: c.title}).name(); got != c.want {
			t.Errorf("%q／%q → %q，應為 %q", c.file, c.title, got, c.want)
		}
	}
}

func TestConfigIsStrict(t *testing.T) {
	ok := Channel{ID: design, Group: "planning"}
	for name, c := range map[string]Config{
		"沒寫時區":   {Channels: []Channel{ok}},
		"時區打錯":   {Channels: []Channel{ok}, TimeZone: "Asia/Taipeh"},
		"頻道名稱":   {Channels: []Channel{{ID: "玩法設計", Group: "planning"}}, TimeZone: "UTC"},
		"沒有群組":   {Channels: []Channel{{ID: design, Group: " "}}, TimeZone: "UTC"},
		"同頻道兩群組": {Channels: []Channel{ok, {ID: design, Group: "art"}}, TimeZone: "UTC"},
	} {
		if _, err := c.Rules(); err == nil {
			t.Errorf("%s：應該拒絕", name)
		}
	}
	if _, err := (Config{TimeZone: "UTC"}).Rules(); err != nil {
		t.Errorf("一個頻道都沒列是合法的（哪裡都不能收）：%v", err)
	}
}

func TestReply(t *testing.T) {
	name := func(id string) string { return map[string]string{"planning": "企劃組"}[id] }
	saved := Item{Name: "a_b.md", Doc: "doc-1", Version: 2}
	for _, c := range []struct {
		res  Result
		err  error
		want string
	}{
		{Result{Group: "planning", By: "a_lice", Items: []Item{saved}}, nil, "「企劃組」的人看得到，收錄者是 a\\_lice：\n- 收好了：a\\_b.md <https://g.example/docs/doc-1?v=2>"},
		{Result{Group: "planning", By: "bob", Items: []Item{{Name: "a", Doc: "d", Version: 1, Already: true}}}, nil, "「企劃組」的人看得到，收錄者是 bob：\n- 之前收過了：a <https://g.example/docs/d?v=1>"},
		{Result{Items: []Item{{Name: "a.md", Err: ErrTooLarge}}}, nil, "- 沒收：a.md 超過 8 MB"},
		{Result{Items: []Item{{Name: "a.pdf", Err: &unreadable{knowledge.ErrUnsupported}}}}, nil, "- 沒收：a.pdf 的格式還不支援（目前能收 txt、md、csv、xlsx、pptx）"},
		{Result{Items: []Item{{Name: "a.md", Err: &unreadable{io.EOF}}}}, nil, "- 沒收：a.md 讀不出文字，檔案可能是空的或壞了"},
		{Result{Items: []Item{{Name: "a.md", Err: errors.New("db password=x")}}}, nil, "- 沒收：a.md，請稍後再試一次"},
		{Result{Links: []GoogleLink{{}, {}}}, nil, "訊息裡有 2 個 Google 文件連結，目前還收不了。請下載成檔案後到網頁上傳。"},
		{Result{}, nil, "這則訊息沒有檔案可以收。"},
		{Result{}, errors.New("db password=x"), "現在收不了，請稍後再試一次。"},
	} {
		if got := Reply("https://g.example/", name, c.res, c.err); got != c.want {
			t.Errorf("\n got %s\nwant %s", got, c.want)
		}
	}
	for _, err := range []error{ErrPlace, ErrForwarded, knowledge.ErrForbidden} {
		if got := Reply("", name, Result{}, fmt.Errorf("外層：%w", err)); strings.Contains(got, "稍後") {
			t.Errorf("%v：再試也沒用，不能叫人稍後再試：%s", err, got)
		}
	}
	var many []Item
	for range 10 {
		many = append(many, Item{Name: strings.Repeat("_", 200), Doc: "doc-" + strings.Repeat("a", 26), Version: 1})
	}
	got := Reply("https://guildhall.internal.example.com", name, Result{Group: "planning", Items: many}, nil)
	if n := utf8.RuneCountInString(got); n > 2000 || !strings.Contains(got, "放不下") {
		t.Errorf("%d 個字元：…%s", n, got[len(got)-60:])
	}
}

// 回覆裡列的格式就是 Extract 真的收的格式。
func TestReplyListsTheRealFormats(t *testing.T) {
	for _, ext := range formats {
		if _, err := knowledge.Extract("a."+ext, []byte("x")); errors.Is(err, knowledge.ErrUnsupported) {
			t.Errorf("回覆說能收 %s，其實不能", ext)
		}
	}
	for _, ext := range []string{"pdf", "docx", "xls", "ppt", "doc", "png", "json", "html", "zip", "xlsm", "tsv"} {
		if _, err := knowledge.Extract("a."+ext, []byte("x")); !errors.Is(err, knowledge.ErrUnsupported) {
			t.Errorf("Extract 收了 %s，回覆的清單要補", ext)
		}
	}
}
