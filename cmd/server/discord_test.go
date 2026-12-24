package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"guildhall/internal/auth/authtest"
	"guildhall/internal/discord/discordtest"
	"guildhall/internal/discord/gateway"
	"guildhall/internal/server"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buf.String() }

// cdn 代替 Discord 放附件的主機。設了 hold 的話，下載會先經過它。
type cdn struct {
	t    *testing.T
	hold atomic.Pointer[func()]
}

func (c *cdn) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "cdn.discordapp.com" || r.Header.Get("Authorization") != "" {
		c.t.Errorf("下載附件的請求 %s %v", r.URL, r.Header)
	}
	if f := c.hold.Load(); f != nil {
		(*f)()
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("HERO_07 升星需要 8 枚碎片")), Header: http.Header{}, Request: r}, nil
}

// site 是照設定檔跑起來的一台伺服器。
type site struct {
	url  string
	idp  *authtest.IDP
	logs *syncBuffer
	stop func() error
}

// launch 寫一份設定檔、用正式的載入器讀，再跑起來。discordYAML 是空的就代表設定裡沒有 discord 這一段。
func launch(t *testing.T, discordYAML string, out outside) *site {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	s := &site{url: "http://" + addr, idp: authtest.New(t, "cid", "csecret"), logs: &syncBuffer{}}
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "listen: " + addr + "\npublic_url: " + s.url + "\nstorage: memory\ngroups: [{id: planning, name: 企劃組}]\n" +
		"auth: {issuer: '" + s.idp.URL + "', client_id: cid, client_secret: csecret}\n" + discordYAML
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := server.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	out.listen = l // 一路握著這個埠：先放掉再讓伺服器開，中間會被別的程式搶走
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, slog.New(slog.NewTextHandler(s.logs, nil)), out) }()
	s.stop = sync.OnceValue(func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(20 * time.Second):
			t.Error("停不下來")
			return nil
		}
	})
	t.Cleanup(func() { _ = s.stop() })
	client := &http.Client{Timeout: time.Second}
	eventually(t, "網頁起來", func() bool {
		select {
		case err := <-done:
			done <- err
			t.Fatalf("伺服器起不來：%v\n%s", err, s.logs)
		default:
		}
		resp, err := client.Get(s.url + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	return s
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

func (s *site) send(t *testing.T, c *http.Client, method, path, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, s.url+path, strings.NewReader(body))
	req.Header.Set("Origin", s.url)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func (s *site) login(t *testing.T, claims map[string]any) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ := s.send(t, c, "GET", "/auth/login", "")
	s.send(t, c, "GET", "/auth/callback?"+s.idp.Approve(t, resp.Header.Get("Location"), claims).Encode(), "")
	return c
}

// 照設定檔開啟之後，從按右鍵到網頁上查得到，整條走一次：假的 Discord、假的登入服務，其他都是正式的程式。
func TestDiscordCaptureEndToEnd(t *testing.T) {
	const token = "bot-token-from-the-environment"
	t.Setenv("GUILDHALL_TEST_DISCORD_TOKEN", token)
	fake, files := discordtest.New(t, token), &cdn{t: t}
	s := launch(t, "discord:\n  token_env: GUILDHALL_TEST_DISCORD_TOKEN\n  time_zone: Asia/Taipei\n  channels:\n    - {id: '"+discordtest.Channel+"', name: 玩法設計, group: planning}\n",
		outside{discord: []gateway.Option{gateway.WithEndpoints(fake.GatewayURL(), fake.APIURL())}, files: files})
	eventually(t, "連上 Discord", func() bool { return fake.Connected() == 1 })

	fake.Send(discordtest.Click{})
	first := fake.Next()
	if !strings.Contains(first.Content, "什麼都還沒收") {
		t.Fatalf("還沒連結帳號：%s", first.Content)
	}
	var sent struct {
		Components []struct{ Components []struct{ URL string } }
	}
	if err := json.Unmarshal([]byte(first.Raw), &sent); err != nil || len(sent.Components) != 1 {
		t.Fatalf("回覆要帶按鈕：%s", first.Raw)
	}
	link, err := url.Parse(sent.Components[0].Components[0].URL)
	if err != nil || !strings.HasPrefix(link.String(), s.url+"/connect/discord?ticket=") {
		t.Fatalf("按鈕開 %s", link)
	}

	alice := map[string]any{"sub": "u-alice", "name": "Alice", "groups": []string{"planning"}}
	c := s.login(t, alice)
	if _, me := s.send(t, c, "GET", "/api/me", ""); !strings.Contains(me, `"discord":true`) {
		t.Fatalf("網頁要知道這個功能開著：%s", me)
	}
	resp, body := s.send(t, c, "POST", "/api/discord/links", `{"ticket":"`+link.Query().Get("ticket")+`"}`)
	var next struct{ Location string }
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &next) != nil {
		t.Fatalf("連結帳號 %d %s", resp.StatusCode, body)
	}
	s.send(t, c, "GET", "/auth/callback?"+s.idp.Approve(t, next.Location, alice).Encode(), "")

	fake.Send(discordtest.Click{})
	if got := fake.Next(); !strings.Contains(got.Content, "收好了：升星規格.md") || !strings.Contains(got.Content, "「企劃組」的人看得到，收錄者是 Alice") {
		t.Fatalf("連好之後：%s", got.Content)
	}
	_, found := s.send(t, c, "GET", "/api/search?q="+url.QueryEscape("HERO_07"), "")
	for _, want := range []string{`"title":"升星規格.md"`, `"channel":"玩法設計"`, `"sharedBy":"小明"`, `"sharedOn":"2026-11-18"`, `"name":"Alice"`,
		`https://discord.com/channels/` + discordtest.Guild + `/` + discordtest.Channel + `/300000000000000001`} {
		if !strings.Contains(found, want) {
			t.Errorf("網頁上缺 %s：%s", want, found)
		}
	}
	fake.Send(discordtest.Click{})
	if got := fake.Next(); !strings.Contains(got.Content, "之前收過了") {
		t.Errorf("再按一次：%s", got.Content)
	}

	// 下載到一半就關機：等它收完、回覆了，伺服器才結束（之後資料庫就關了）。
	began, release := make(chan struct{}), make(chan struct{})
	hold := func() { close(began); <-release }
	files.hold.Store(&hold)
	fake.Send(discordtest.Click{Message: `"id":"300000000000000002"`})
	<-began
	stopped := make(chan error, 1)
	go func() { stopped <- s.stop() }()
	select {
	case err := <-stopped:
		t.Error("還有收錄沒做完就結束了")
		stopped <- err
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if got := fake.Next(); !strings.Contains(got.Content, "收好了") {
		t.Errorf("關機前按的：%s", got.Content)
	}
	if err := <-stopped; err != nil {
		t.Errorf("正常關機：%v", err)
	}
	eventually(t, "關機之後和 Discord 斷線", func() bool { return fake.Connected() == 0 })
	for _, secret := range []string{token, "_SECRET", "hm=3"} {
		if strings.Contains(s.logs.String(), secret) {
			t.Errorf("紀錄裡有 %q：\n%s", secret, s.logs)
		}
	}
}

// Discord 的權杖錯了或整個連不上，網頁照常。
func TestDiscordTroubleLeavesTheSiteAlone(t *testing.T) {
	channels := "  time_zone: UTC\n  channels: [{id: '" + discordtest.Channel + "', group: planning}]\n"
	for name, tc := range map[string]struct {
		prepare func(*discordtest.Server)
		log     string
	}{
		"權杖錯誤": {func(s *discordtest.Server) { s.Token = "別的權杖" }, "從 Discord 收錄已經停用"},
		"連不上":  {func(s *discordtest.Server) { s.Down = true }, "failed to reconnect gateway"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := discordtest.New(t, "token")
			tc.prepare(fake)
			s := launch(t, "discord:\n  token: token\n"+channels, outside{discord: []gateway.Option{gateway.WithEndpoints(fake.GatewayURL(), fake.APIURL())}})
			eventually(t, "紀錄寫明", func() bool { return strings.Contains(s.logs.String(), tc.log) })
			if resp, _ := s.send(t, s.login(t, map[string]any{"sub": "u", "name": "U"}), "GET", "/api/search", ""); resp.StatusCode != 200 {
				t.Errorf("網頁 %d", resp.StatusCode)
			}
			if err := s.stop(); err != nil {
				t.Errorf("關機：%v", err)
			}
		})
	}
}

// 設定裡沒有 discord 這一段：不連、網頁上也沒有這個功能。
func TestDiscordIsOffUnlessConfigured(t *testing.T) {
	fake := discordtest.New(t, "token")
	s := launch(t, "", outside{discord: []gateway.Option{gateway.WithEndpoints(fake.GatewayURL(), fake.APIURL())}})
	c := s.login(t, map[string]any{"sub": "u", "name": "U"})
	if _, me := s.send(t, c, "GET", "/api/me", ""); !strings.Contains(me, `"discord":false`) {
		t.Errorf("/api/me：%s", me)
	}
	if resp, _ := s.send(t, c, "GET", "/api/discord/links", ""); resp.StatusCode != 404 {
		t.Errorf("連結的路由 %d", resp.StatusCode)
	}
	fake.Set(func(s *discordtest.Server) {
		if len(s.Identifies) != 0 {
			t.Error("沒開這個功能卻連了 Discord")
		}
	})
	if strings.Contains(s.logs.String(), "Discord") {
		t.Errorf("紀錄：%s", s.logs)
	}
}
