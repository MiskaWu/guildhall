package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/discord"
)

const (
	aliceDiscord = "500000000000000001"
	planningRoom = "200000000000000001"
)

// oneFile 代替 Discord 的檔案主機：不管哪個網址都給同一個檔。
type oneFile string

func (f oneFile) Fetch(context.Context, string, int64) ([]byte, error) { return []byte(f), nil }

func (f *fixture) bot(t *testing.T) *discord.Bot {
	t.Helper()
	rules, err := discord.Config{TimeZone: "Asia/Taipei", Channels: []discord.Channel{{ID: planningRoom, Group: "planning"}}}.Rules()
	if err != nil {
		t.Fatal(err)
	}
	return f.srv.DiscordBot(discord.NewCapturer(rules, f.lib, oneFile("升星需要 8 枚碎片"), slog.New(slog.DiscardHandler)))
}

// rightClick 是 account 對第 n 則訊息按收錄。
func rightClick(account, n string) discord.Click {
	return discord.Click{Account: account, Handle: "alice_dc", Message: discord.Message{
		ID: "30000000000000000" + n, Place: discord.Place{Guild: "100000000000000001", ID: planningRoom, Name: "玩法設計"},
		Author: "小明", Sent: time.Date(2026, 11, 18, 3, 0, 0, 0, time.UTC),
		Attachments: []discord.Attachment{{Filename: "hero.md", Size: 20, URL: "https://cdn.discordapp.com/x"}},
	}}
}

// ticketOf 從機器人給的按鈕網址取出票。
func (f *fixture) ticketOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || !strings.HasPrefix(link, f.url+"/connect/discord?") {
		t.Fatalf("按鈕應開本站的連結頁，實際 %q", link)
	}
	if len(link) > 512 {
		t.Fatalf("Discord 按鈕的網址最長 512 字元，實際 %d", len(link))
	}
	return u.Query().Get("ticket")
}

// confirm 是在連結頁按確認，再到提供者以 claims 登入；回傳導回的網址。
func (f *fixture) confirm(t *testing.T, c *http.Client, ticket string, claims map[string]any) string {
	t.Helper()
	resp, body := f.send(t, c, "POST", "/api/discord/links", "application/json", strings.NewReader(`{"ticket":"`+ticket+`"}`))
	if resp.StatusCode != 200 {
		t.Fatalf("按確認 %d %s", resp.StatusCode, body)
	}
	var out struct{ Location string }
	decode(t, body, &out)
	resp, _ = f.get(t, c, "GET", "/auth/callback?"+f.idp.Approve(t, out.Location, claims).Encode())
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("登入後應導回連結頁，實際 %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// 完整走一遍：第一次按被請去連結 → 網頁確認並登入 → 再按就收好，記在本人名下、照他當下的群組。
func TestRightClickCapturesAsThePersonWhoClicked(t *testing.T) {
	f := newFixture(t)
	bot, ctx := f.bot(t), t.Context()
	alice := f.loggedIn(t, aliceClaims)

	first := bot.Click(ctx, rightClick(aliceDiscord, "1"))
	if first.LinkURL == "" || !strings.Contains(first.Text, "什麼都還沒收") || !strings.Contains(first.Text, "測試名稱") {
		t.Fatalf("沒連結時應給連結按鈕: %+v", first)
	}
	if n := len(f.search(t, alice, "").Results); n != 0 {
		t.Fatalf("還沒連結就收了 %d 份", n)
	}
	ticket := f.ticketOf(t, first.LinkURL)
	if _, body := f.get(t, alice, "GET", "/api/discord/ticket?ticket="+url.QueryEscape(ticket)); !strings.Contains(body, `"handle":"alice_dc"`) {
		t.Fatalf("連結頁要看得到是哪個 Discord 帳號: %s", body)
	}
	if got := f.confirm(t, alice, ticket, aliceClaims); got != "/connect/discord?result=linked" {
		t.Fatalf("導回 %q", got)
	}
	if _, body := f.get(t, alice, "GET", "/api/discord/links"); !strings.Contains(body, `"handle":"alice_dc"`) {
		t.Fatalf("連好之後網頁要列得出來: %s", body)
	}

	saved := bot.Click(ctx, rightClick(aliceDiscord, "1"))
	if saved.LinkURL != "" || !strings.Contains(saved.Text, "收好了：hero.md") || !strings.Contains(saved.Text, "「企劃組」的人看得到，收錄者是 Alice") {
		t.Fatalf("連好之後應收得進去: %+v", saved)
	}
	if n := len(f.search(t, alice, "?source=discord").Results); n != 1 {
		t.Fatalf("應有一份，實際 %d", n)
	}
	_, body := f.get(t, alice, "GET", "/api/search?source=discord")
	for _, want := range []string{`"recordedBy":{"subject":"u-alice","name":"Alice"}`, `"sharedBy":"小明"`, `"sharedOn":"2026-11-18"`} {
		if !strings.Contains(body, want) {
			t.Errorf("收錄者應是按的人、分享者是訊息作者，缺 %s：%s", want, body)
		}
	}

	// 被移出群組：下一次按就收不了，不等網頁的 10 分鐘。
	f.idp.UpdateUser("u-alice", func(c map[string]any) { c["groups"] = []string{"everyone"} })
	f.advance(time.Minute)
	if got := bot.Click(ctx, rightClick(aliceDiscord, "2")); !strings.Contains(got.Text, "你不在這個頻道對應的群組裡") {
		t.Fatalf("移出群組後: %+v", got)
	}
	// 管理者可以收進任何群組，和網頁上傳相同；是不是管理者看的是同一份設定。
	f.idp.UpdateUser("u-alice", func(c map[string]any) { c["groups"] = []string{"admins"} })
	f.advance(time.Minute)
	if got := bot.Click(ctx, rightClick(aliceDiscord, "3")); !strings.Contains(got.Text, "收好了") {
		t.Fatalf("管理者: %+v", got)
	}
	// 提供者暫時不行：什麼都不收，連結留著。
	f.advance(time.Minute)
	f.idp.FailRefreshes(1, http.StatusServiceUnavailable)
	if got := bot.Click(ctx, rightClick(aliceDiscord, "4")); got.LinkURL != "" || !strings.Contains(got.Text, "確認不了你的身分，什麼都沒收") {
		t.Fatalf("提供者故障: %+v", got)
	}
	if got := bot.Click(ctx, rightClick(aliceDiscord, "4")); !strings.Contains(got.Text, "收好了") {
		t.Fatalf("提供者恢復: %+v", got)
	}
	// 停權：連結作廢，請他重新連結（停權的人登入不了，也就連不上）。
	f.advance(time.Minute)
	f.idp.Disable("u-alice")
	if got := bot.Click(ctx, rightClick(aliceDiscord, "5")); got.LinkURL == "" {
		t.Fatalf("停權之後: %+v", got)
	}
	if n := len(f.search(t, f.loggedIn(t, daveClaims), "?source=discord").Results); n != 3 {
		t.Fatalf("第 1、3、4 則收了，第 2、5 則沒有：應有 3 份，實際 %d", n)
	}
	if strings.Contains(f.logbuf.String(), ticket) {
		t.Fatal("票不能進紀錄")
	}
}

// 還沒登入的人按了機器人的按鈕：先登入，再回到同一張票的確認頁。帳號名稱取 Discord 允許的最長（32 字元）。
func TestTicketSurvivesTheFirstLogin(t *testing.T) {
	f := newFixture(t)
	click := rightClick("99999999999999999999", "1")
	click.Handle = strings.Repeat("w", 32)
	link := f.bot(t).Click(t.Context(), click).LinkURL
	f.ticketOf(t, link)
	page := strings.TrimPrefix(link, f.url)
	c := anon()
	c.Jar, _ = cookiejar.New(nil)
	resp, _ := f.get(t, c, "GET", "/auth/login?next="+url.QueryEscape(page))
	resp, _ = f.get(t, c, "GET", "/auth/callback?"+f.idp.Approve(t, resp.Header.Get("Location"), aliceClaims).Encode())
	if got := resp.Header.Get("Location"); got != page {
		t.Fatalf("登入後應回到 %q，實際 %q", page, got)
	}
}

func TestLinkingRefusesAnotherPersonAndCrossSite(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	ticket := f.ticketOf(t, f.bot(t).Click(t.Context(), rightClick(aliceDiscord, "1")).LinkURL)
	if got := f.confirm(t, alice, ticket, bobClaims); got != "/connect/discord?result=other-person" {
		t.Fatalf("提供者那邊登入的是別人: %q", got)
	}
	// 別的網站不能替使用者按確認。
	evil := "https://evil.example"
	for _, origin := range []*string{nil, &evil} {
		if resp := f.rawSend(t, alice, "POST", "/api/discord/links", origin); resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) != 0 {
			t.Fatalf("跨站按確認應 403 且不設 cookie，實際 %d %v", resp.StatusCode, resp.Cookies())
		}
	}
	if _, body := f.get(t, alice, "GET", "/api/discord/links"); body != "{\"links\":[]}\n" {
		t.Fatalf("都沒連成: %s", body)
	}
	// 取消連結之後，機器人就不再代表他。
	f.confirm(t, alice, ticket, aliceClaims)
	if resp, _ := f.get(t, alice, "DELETE", "/api/discord/links"); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("取消 %d", resp.StatusCode)
	}
	if got := f.bot(t).Click(t.Context(), rightClick(aliceDiscord, "1")); got.LinkURL == "" {
		t.Fatalf("取消之後應請他重新連結: %+v", got)
	}
}

// discordLinkRoutes 走過契約裡連結路由的每一個狀態碼（由 TestContractConformance 呼叫）。
func discordLinkRoutes(t *testing.T, f *fixture, ct http.RoundTripper, alice *http.Client, negative func(func())) {
	t.Helper()
	const links, ticketPath = "/api/discord/links", "/api/discord/ticket?ticket="
	ticket := f.ticketOf(t, f.bot(t).Click(t.Context(), rightClick(aliceDiscord, "1")).LinkURL)
	post := func(f *fixture, c *http.Client, body string) *http.Response {
		resp, _ := f.send(t, c, "POST", links, "application/json", strings.NewReader(body))
		return resp
	}
	want := func(what string, resp *http.Response, status int) {
		t.Helper()
		if resp.StatusCode != status {
			t.Errorf("%s：應為 %d，實際 %d", what, status, resp.StatusCode)
		}
	}
	get := func(f *fixture, c *http.Client, method, path string) *http.Response {
		resp, _ := f.get(t, c, method, path)
		return resp
	}

	want("讀票", get(f, alice, "GET", ticketPath+url.QueryEscape(ticket)), 200)
	f.confirm(t, alice, ticket, aliceClaims)
	want("列出", get(f, alice, "GET", links), 200)
	negative(func() {
		want("票不對", get(f, alice, "GET", ticketPath+"x"), 404)
		for _, body := range []string{`{"ticket":"x"}`, `{}`, `{"ticket":""}`, `{"ticket":"` + ticket + `","account":"1"}`, `[]`, strings.Repeat(" ", 1<<20)} {
			want("確認的內容不對", post(f, alice, body), 422)
		}
		for _, m := range []string{"POST", "DELETE"} {
			req, _ := http.NewRequest(m, f.url+links, nil)
			resp, err := alice.Do(req) // 沒有 Origin
			if err != nil {
				t.Fatal(err)
			}
			want(m+" 沒有 Origin", resp, 403)
		}
		f.links.err = errors.New("connection to db-secret-host refused")
		for _, m := range []string{"GET", "DELETE"} {
			resp, body := f.get(t, alice, m, links)
			want(m+" 資料庫不行", resp, 503)
			if strings.Contains(body, "db-secret-host") {
				t.Errorf("內部錯誤外洩: %s", body)
			}
		}
		f.links.err = nil
	})
	want("取消", get(f, alice, "DELETE", links), 204)
	negative(func() {
		// 身分到期、提供者又連不上：每條都是 503，不是 401。
		g := newFixtureWith(t, func(c *Config) { c.Auth.ClaimsMaxAge = time.Minute })
		c := g.loginClient(t, aliceClaims, ct)
		g.advance(time.Hour)
		g.idp.Close()
		want("讀票，確認不了身分", get(g, c, "GET", ticketPath+"x"), 503)
		want("確認，確認不了身分", post(g, c, `{"ticket":"x"}`), 503)
		// 網站沒開 Discord 收錄。
		off := newFixtureLinks(t, nil, nil)
		c = off.loginClient(t, aliceClaims, ct)
		for _, m := range []string{"GET", "DELETE"} {
			want(m+"，沒開", get(off, c, m, links), 404)
		}
		want("POST，沒開", post(off, c, `{"ticket":"x"}`), 404)
		want("讀票，沒開", get(off, c, "GET", ticketPath+"x"), 404)
		if _, body := off.get(t, c, "GET", "/api/me"); !strings.Contains(body, `"discord":false`) {
			t.Errorf("沒開時 /api/me 要說: %s", body)
		}
	})
}

// 契約的結果清單就是登入服務會給的那些。
func TestLinkResultsMatchTheContract(t *testing.T) {
	var spec []string
	for _, v := range loadContract(t).doc.Components.Schemas["LinkResult"].Value.Enum {
		spec = append(spec, v.(string))
	}
	if got := []string{string(auth.LinkDone), string(auth.LinkOther), string(auth.LinkTaken), string(auth.LinkFailed)}; !slices.Equal(spec, got) {
		t.Fatalf("契約 %v，程式 %v", spec, got)
	}
}
