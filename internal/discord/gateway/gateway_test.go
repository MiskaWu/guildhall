package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"guildhall/internal/discord"
	"guildhall/internal/discord/discordtest"
)

const botToken = "MTk4NjIyNDgzNDcxOTI1MjQ4.Cl2FMQ.ZnCjm1XVW7vRze4b7Cq4se7kKWs"

// botFunc 代替真的機器人。
type botFunc func(context.Context, discord.Click) discord.Answer

func (f botFunc) Click(ctx context.Context, c discord.Click) discord.Answer { return f(ctx, c) }

func echo(_ context.Context, c discord.Click) discord.Answer {
	return discord.Answer{Text: "收好了 " + c.Message.ID}
}

type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.Write(p) }
func (l *logs) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }

// running 是跑起來的連線。
type running struct {
	*Client
	stop context.CancelFunc
	done chan error // Run 的結果
	logs *logs
}

// start 用很短的等待連上假的 Discord。紀錄開到 Debug，權杖漏出來才看得到；每個測試結束都檢查一次。
func start(t *testing.T, s *discordtest.Server, token string, bot Clicker) *running {
	t.Helper()
	l := &logs{}
	c := New(token, bot, slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{Level: slog.LevelDebug})), WithEndpoints(s.GatewayURL(), s.APIURL()))
	c.drain, c.restart, c.retry = 200*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{Client: c, stop: cancel, done: make(chan error, 1), logs: l}
	exited := make(chan struct{})
	go func() { r.done <- c.Run(ctx); close(exited) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Error("停不下來")
		}
		for name, secret := range map[string]string{"機器人權杖": token, "點按的權杖": "_SECRET", "訊息內容": "機密內文", "檔案網址的簽章": "hm=3"} {
			if strings.Contains(l.String(), secret) {
				t.Errorf("紀錄裡有%s:\n%s", name, l)
			}
		}
		if t.Failed() {
			t.Log(l)
		}
	})
	return r
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

func online(t *testing.T, s *discordtest.Server) {
	t.Helper()
	until(t, "連上", func() bool { return s.Connected() > 0 })
}

// 從頭到尾一次：登入不要求任何 intent、登記選單、先回「處理中」、把點按換成收錄要的資料、只給按的人看的結果。
func TestAClickBecomesAPrivateReply(t *testing.T) {
	s := discordtest.New(t, botToken)
	got := make(chan discord.Click, 1)
	start(t, s, botToken, botFunc(func(_ context.Context, c discord.Click) discord.Answer {
		got <- c
		return discord.Answer{Text: "什麼都還沒收 @everyone", LinkURL: "https://guildhall.example.com/connect/discord?ticket=abc"}
	}))
	online(t, s)
	until(t, "登記選單", func() (ok bool) { s.Set(func(s *discordtest.Server) { ok = len(s.Commands) == 1 }); return })
	s.Set(func(s *discordtest.Server) {
		if len(s.Identifies) != 1 || s.Identifies[0].Intents != 0 {
			t.Errorf("登入 %d 次，intent %+v；應該一次、不要求任何 intent", len(s.Identifies), s.Identifies)
		}
		var commands []map[string]any
		if err := json.Unmarshal([]byte(s.Commands[0]), &commands); err != nil || len(commands) != 1 {
			t.Fatalf("選單 %s %v", s.Commands[0], err)
		}
		want := `{"contexts":[0],"integration_types":[0],"name":"收錄","type":3}`
		if raw, _ := json.Marshal(commands[0]); string(raw) != want {
			t.Errorf("選單是 %s\n應為 %s", raw, want)
		}
	})

	id := s.Send(discordtest.Click{Message: `"content":"機密內文"`})
	reply := s.Next()
	if ack := s.Ack(id); !strings.Contains(ack, `"type":5`) || !strings.Contains(ack, `"flags":64`) {
		t.Errorf("要先回只給本人看的「處理中」，實際 %s", ack)
	}
	if reply.Interaction != id || reply.Content != "什麼都還沒收 @everyone" {
		t.Errorf("結果 %+v", reply)
	}
	for _, want := range []string{`"allowed_mentions":{"parse":[]`, `"url":"https://guildhall.example.com/connect/discord?ticket=abc"`, `"label":"連結帳號"`, `"style":5`} {
		if !strings.Contains(reply.Raw, want) {
			t.Errorf("結果少了 %s：%s", want, reply.Raw)
		}
	}
	c := <-got
	if c.Account != "500000000000000001" || c.Handle != "alice_dc" {
		t.Errorf("按的人 %q %q；要用帳號名稱，不是可以隨便改的暱稱", c.Account, c.Handle)
	}
	m := c.Message
	if m.Place != (discord.Place{Guild: discordtest.Guild, ID: discordtest.Channel, Name: "玩法設計"}) || m.ID != "300000000000000001" ||
		m.Author != "小明" || !m.Sent.Equal(time.Date(2026, 11, 18, 3, 0, 0, 744e6, time.UTC)) || m.Content != "機密內文" || m.Forwarded {
		t.Errorf("訊息 %+v", m)
	}
	if len(m.Attachments) != 1 || m.Attachments[0] != (discord.Attachment{Filename: "hero.md", Title: "升星規格", Size: 30,
		URL: "https://cdn.discordapp.com/attachments/1/2/hero.md?ex=1&is=2&hm=3"}) {
		t.Errorf("附件 %+v", m.Attachments)
	}

	// 沒有連結時按鈕要拿掉，不能是 null（那樣 Discord 不會改）。
	if raw := func() string {
		start(t, s, botToken, botFunc(echo)) // 第二台：同一次點按只有一台會被收下
		until(t, "兩台都連上", func() bool { return s.Connected() == 2 })
		s.Send(discordtest.Click{})
		return s.Next().Raw
	}(); !strings.Contains(raw, `"components":[`) {
		t.Errorf("components 應是陣列：%s", raw)
	}
}

// 位置、作者、轉傳的各種寫法都要認得出來：認錯會收進不該收的地方，或記錯人。
func TestMessagesAreReadAsDiscordSendsThem(t *testing.T) {
	s := discordtest.New(t, botToken)
	got := make(chan discord.Click, 1)
	start(t, s, botToken, botFunc(func(_ context.Context, c discord.Click) discord.Answer { got <- c; return discord.Answer{Text: "x"} }))
	online(t, s)
	thread := func(kind string) string {
		return `{"id":"400000000000000001","type":` + kind + `,"name":"升星討論","guild_id":"` + discordtest.Guild + `","parent_id":"` + discordtest.Channel + `","owner_id":"1","message_count":3,"member_count":2,"total_message_sent":3,
			"thread_metadata":{"archived":false,"archive_timestamp":"2026-11-18T03:00:00+00:00","auto_archive_duration":4320,"locked":false,"create_timestamp":"2026-11-18T03:00:00+00:00"},"permissions":"2251799813685247","flags":0,"rate_limit_per_user":0,"last_message_id":null}`
	}
	for name, tc := range map[string]struct {
		click discordtest.Click
		check func(discord.Click) bool
	}{
		"公開討論串帶上層頻道": {discordtest.Click{Channel: thread("11")}, func(c discord.Click) bool {
			return c.Message.Place == discord.Place{Guild: discordtest.Guild, ID: "400000000000000001", Name: "升星討論", Type: 11, ParentID: discordtest.Channel}
		}},
		"私人討論串看得出是私人的": {discordtest.Click{Channel: thread("12")}, func(c discord.Click) bool { return c.Message.Place.Type == 12 }},
		"私訊沒有伺服器": {discordtest.Click{DM: true, Channel: `{"id":"400000000000000002","type":1,"last_message_id":null,"flags":0,"recipients":[{"id":"1","username":"x","discriminator":"0","avatar":null,"global_name":null}]}`},
			func(c discord.Click) bool { return c.Message.Place.Guild == "" && c.Account == "500000000000000001" }},
		"轉傳的訊息": {discordtest.Click{Message: `"message_reference":{"type":1,"channel_id":"1","message_id":"2","guild_id":"3"},"message_snapshots":[{"message":{"type":0,"content":"x","embeds":[],"attachments":[],"timestamp":"2026-11-18T03:00:00+00:00","edited_timestamp":null,"flags":0,"mentions":[],"mention_roles":[],"components":[]}}]`},
			func(c discord.Click) bool { return c.Message.Forwarded }},
		"回覆別人的訊息不是轉傳": {discordtest.Click{Message: `"type":19,"message_reference":{"type":0,"channel_id":"1","message_id":"2","guild_id":"3"}`},
			func(c discord.Click) bool { return !c.Message.Forwarded }},
		"作者沒有顯示名稱就用帳號": {discordtest.Click{Message: `"author":{"id":"600000000000000002","username":"fang_dc","global_name":null,"avatar":null,"discriminator":"0"}`},
			func(c discord.Click) bool { return c.Message.Author == "fang_dc" }},
		"沒有附件": {discordtest.Click{Message: `"attachments":[]`}, func(c discord.Click) bool { return len(c.Message.Attachments) == 0 }},
		"檔名是英文時沒有 title": {discordtest.Click{Message: `"attachments":[{"id":"1","filename":"a.txt","size":1,"url":"https://cdn.discordapp.com/a","proxy_url":"https://x"}]`},
			func(c discord.Click) bool { return c.Message.Attachments[0].Title == "" }},
		"帶著還不認得的元件": {discordtest.Click{Message: `"components":[{"type":999,"id":1,"new_field":{}}],"embeds":[{"type":"brand_new","title":"x"}]`},
			func(c discord.Click) bool { return len(c.Message.Attachments) == 1 }},
	} {
		t.Run(name, func(t *testing.T) {
			s.Send(tc.click)
			s.Next()
			if c := <-got; !tc.check(c) {
				t.Errorf("讀成 %+v", c)
			}
		})
	}
}

// 兩台伺服器（或更新時新舊重疊）都會收到同一次點按，只能有一台動手。
func TestTwoServersHandleAClickOnce(t *testing.T) {
	s := discordtest.New(t, botToken)
	var worked atomic.Int32
	bot := botFunc(func(context.Context, discord.Click) discord.Answer { worked.Add(1); return discord.Answer{Text: "x"} })
	a, b := start(t, s, botToken, bot), start(t, s, botToken, bot)
	until(t, "兩台都連上", func() bool { return s.Connected() == 2 })
	const clicks = 20
	for range clicks {
		s.Send(discordtest.Click{})
		s.Next()
	}
	until(t, "兩台都處理完", func() bool {
		return strings.Count(a.logs.String()+b.logs.String(), "由另一台伺服器處理") == clicks
	})
	if n := worked.Load(); n != clicks {
		t.Errorf("按了 %d 次，動手 %d 次", clicks, n)
	}
}

// 沒被 Discord 收下的點按什麼都不做：按的人看到的是「沒有回應」，不能偷偷收了。
func TestNothingHappensUntilDiscordTakesTheAck(t *testing.T) {
	s := discordtest.New(t, botToken)
	var worked atomic.Int32
	r := start(t, s, botToken, botFunc(func(context.Context, discord.Click) discord.Answer { worked.Add(1); return discord.Answer{Text: "x"} }))
	online(t, s)
	s.Set(func(s *discordtest.Server) { s.AckDelay = 4 * time.Second })
	s.Send(discordtest.Click{})
	until(t, "放棄", func() bool { return strings.Contains(r.logs.String(), "來不及回應") })
	if n := worked.Load(); n != 0 {
		t.Errorf("Discord 沒收下，卻動手了 %d 次", n)
	}
	s.Set(func(s *discordtest.Server) { s.AckDelay = 0 })
	s.Send(discordtest.Click{Command: "別的指令"})
	s.Send(discordtest.Click{})
	s.Next()
	if n := worked.Load(); n != 1 {
		t.Errorf("別的指令不該動手；共 %d 次", n)
	}
}

func TestReconnects(t *testing.T) {
	for name, breakIt := range map[string]func(*discordtest.Server){
		"連線直接斷掉":       func(s *discordtest.Server) { s.Drop() },
		"Discord 要求重連": func(s *discordtest.Server) { s.Hangup(4000) },
		"舊的工作階段已經不能接續": func(s *discordtest.Server) { s.Set(func(s *discordtest.Server) { s.Forget = true }); s.Hangup(4009) },
		"讀不懂 Discord 說的話": func(s *discordtest.Server) {
			s.Set(func(s *discordtest.Server) { s.Forget, s.Garbled = true, 1 })
			s.Hangup(4009)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := discordtest.New(t, botToken)
			start(t, s, botToken, botFunc(echo))
			online(t, s)
			s.Send(discordtest.Click{})
			s.Next()
			breakIt(s)
			until(t, "斷線", func() bool { return s.Connected() == 0 })
			online(t, s)
			s.Send(discordtest.Click{})
			if r := s.Next(); r.Content != "收好了 300000000000000001" {
				t.Errorf("接回去之後 %+v", r)
			}
			s.Set(func(s *discordtest.Server) {
				if len(s.Commands) != 1 {
					t.Errorf("選單登記了 %d 次，一次就夠", len(s.Commands))
				}
			})
		})
	}
	// 連線看起來還在、其實對方已經沒反應：沒有心跳回應就要重連。
	t.Run("沒有心跳回應", func(t *testing.T) {
		t.Parallel()
		s := discordtest.New(t, botToken)
		s.Heartbeat, s.Deaf = 30*time.Millisecond, true
		start(t, s, botToken, botFunc(echo))
		until(t, "重連", func() (ok bool) { s.Set(func(s *discordtest.Server) { ok = s.Resumes > 0 }); return })
	})
	// 啟動時 Discord 不在：一直試，它回來就連上。
	t.Run("啟動時連不上", func(t *testing.T) {
		t.Parallel()
		s := discordtest.New(t, botToken)
		s.Down = true
		r := start(t, s, botToken, botFunc(echo))
		until(t, "試過一次", func() bool { return strings.Contains(r.logs.String(), "failed to reconnect gateway") })
		s.Set(func(s *discordtest.Server) { s.Down = false })
		online(t, s)
	})
}

// 權杖錯誤再試也沒用：停下來、說清楚要改什麼，不要一直去撞 Discord 的登入次數上限。
func TestStopsWhenDiscordRefuses(t *testing.T) {
	s := discordtest.New(t, botToken)
	r := start(t, s, "wrong-token-value", botFunc(echo))
	select {
	case err := <-r.done:
		if err == nil || !strings.Contains(err.Error(), "不認得機器人的權杖") {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("權杖錯誤應該停下來")
	}
	s.Set(func(s *discordtest.Server) {
		if len(s.Identifies) != 1 {
			t.Errorf("試了 %d 次", len(s.Identifies))
		}
	})

	// 連上之後權杖被重設：Discord 會用同一個代碼關掉連線。
	r = start(t, s, botToken, botFunc(echo))
	online(t, s)
	s.Hangup(4004)
	select {
	case err := <-r.done:
		if err == nil || !strings.Contains(err.Error(), "不認得機器人的權杖") {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("權杖失效應該停下來")
	}

	// 同時選單也一直登記不成：不能為了等它而不說停了。
	s.Set(func(s *discordtest.Server) { s.FailCommands = 1 << 30 })
	r = start(t, s, botToken, botFunc(echo))
	r.drain = time.Hour
	until(t, "登記失敗過", func() bool { return strings.Contains(r.logs.String(), "右鍵選單登記失敗") })
	s.Hangup(4004)
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("被登記選單的重試卡住")
	}
}

func TestFailuresAreRetriedAndContained(t *testing.T) {
	s := discordtest.New(t, botToken)
	s.FailCommands = 2
	var n atomic.Int32
	r := start(t, s, botToken, botFunc(func(ctx context.Context, c discord.Click) discord.Answer {
		if n.Add(1) == 1 {
			panic("壞掉的檔案")
		}
		return echo(ctx, c)
	}))
	online(t, s)
	until(t, "登記選單", func() (ok bool) { s.Set(func(s *discordtest.Server) { ok = len(s.Commands) == 1 }); return })

	s.Send(discordtest.Click{})
	if got := s.Next(); !strings.Contains(got.Content, "收錄沒有完成") {
		t.Errorf("當掉那一次，按的人看到 %q", got.Content)
	}
	s.Set(func(s *discordtest.Server) { s.FailReplies = 1 })
	s.Send(discordtest.Click{})
	if got := s.Next(); got.Content != "收好了 300000000000000001" {
		t.Errorf("第一次送不出去要再試：%q", got.Content)
	}
	if !strings.Contains(r.logs.String(), "壞掉的檔案") {
		t.Error("當掉的原因要留在紀錄裡")
	}
}

// 同時按很多次：最多同時做 maxClicks 次，但每一次都要在 3 秒內先回「處理中」。
func TestManyClicksAtOnce(t *testing.T) {
	s := discordtest.New(t, botToken)
	var now, most atomic.Int32
	release := make(chan struct{})
	start(t, s, botToken, botFunc(func(ctx context.Context, c discord.Click) discord.Answer {
		if v := now.Add(1); v > most.Load() {
			most.Store(v)
		}
		defer now.Add(-1)
		<-release
		return echo(ctx, c)
	}))
	online(t, s)
	const clicks = 3 * maxClicks
	for range clicks {
		s.Send(discordtest.Click{})
	}
	until(t, "全部先回應", func() bool { return len(s.Order()) == clicks })
	close(release)
	for range clicks {
		s.Next()
	}
	if m := most.Load(); m != maxClicks {
		t.Errorf("同時處理 %d 次，上限 %d", m, maxClicks)
	}
}

func TestShutdown(t *testing.T) {
	t.Run("收尾之後才到的不做", func(t *testing.T) {
		c := New(botToken, botFunc(echo), slog.New(slog.DiscardHandler))
		c.finish(func() {}, func() {})
		ran := make(chan struct{})
		c.spawn(func() { close(ran) })
		select {
		case <-ran:
			t.Error("資料庫可能已經關了，不能再動手")
		case <-time.After(50 * time.Millisecond):
		}
	})
	t.Run("等進行中的做完", func(t *testing.T) {
		s := discordtest.New(t, botToken)
		began, release := make(chan struct{}), make(chan struct{})
		r := start(t, s, botToken, botFunc(func(ctx context.Context, c discord.Click) discord.Answer {
			close(began)
			<-release
			if ctx.Err() != nil {
				return discord.Answer{Text: "被取消"}
			}
			return echo(ctx, c)
		}))
		r.drain = 5 * time.Second
		online(t, s)
		s.Send(discordtest.Click{})
		<-began
		r.stop()
		until(t, "不再接新的", func() bool { return s.Connected() == 0 })
		select {
		case <-r.done:
			t.Fatal("還有收錄在做就結束了")
		case <-time.After(50 * time.Millisecond):
		}
		close(release)
		if got := s.Next(); got.Content != "收好了 300000000000000001" {
			t.Errorf("關機前按的 %q", got.Content)
		}
		if err := <-r.done; err != nil {
			t.Errorf("正常關機 Run = %v", err)
		}
	})
	t.Run("等太久就取消，仍告訴按的人", func(t *testing.T) {
		s := discordtest.New(t, botToken)
		began := make(chan struct{})
		r := start(t, s, botToken, botFunc(func(ctx context.Context, _ discord.Click) discord.Answer {
			close(began)
			<-ctx.Done()
			return discord.Answer{Text: "請稍後再試一次"}
		}))
		online(t, s)
		s.Send(discordtest.Click{})
		<-began
		r.stop()
		if got := s.Next(); got.Content != "請稍後再試一次" {
			t.Errorf("取消的那一次 %q", got.Content)
		}
	})
}

// 紀錄出口本身：不管祕密藏在哪一種欄位，都不能寫出去。
func TestScrubber(t *testing.T) {
	var out bytes.Buffer
	l := slog.New(newScrubber(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}), botToken))
	url := "https://discord.com/api/v10/interactions/123/CLICK-TOKEN/callback"
	l.Debug("整則內容", "x", "除錯內容")
	l.With("bot", "Bot "+botToken).WithGroup("g").Error("失敗 "+url,
		"err", errors.New(`Post "`+url+`": timeout`), "endpoint", "/webhooks/1/CLICK-TOKEN/messages/@original",
		slog.Group("in", "token", botToken), "body", "回應內容", "count", 3)
	got := out.String()
	for _, secret := range []string{botToken, "CLICK-TOKEN", "回應內容", "除錯內容"} {
		if strings.Contains(got, secret) {
			t.Errorf("寫出了 %q：%s", secret, got)
		}
	}
	for _, want := range []string{"/interactions/123/***/callback", "timeout", "/webhooks/1/***/messages", "count=3", "bot=\"Bot ***\""} {
		if !strings.Contains(got, want) {
			t.Errorf("少了 %q，查問題會看不懂：%s", want, got)
		}
	}
	out.Reset()
	l.Info(strings.Repeat("長", 5000))
	if n := out.Len(); n > maxLogged+500 {
		t.Errorf("一筆紀錄 %d 位元組", n)
	}
}
