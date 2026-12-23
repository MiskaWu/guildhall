// Package gateway 讓伺服器連上 Discord：掛出「收錄」這個右鍵選單，把每次點按交給 discord.Bot，再把回覆送回去。
// 收不收、用誰的身分，規則都在 discord 套件；這裡只管連線與傳話。
//
// 預期行為（改動時先改這一段）：
//
//   - 連線由伺服器往外連（Gateway，websocket），Discord 不需要連得進來。不要求任何特權 intent，收不到頻道裡的一般訊息，
//     只收得到有人按「收錄」時附上的那一則。
//   - 網頁不等 Discord：連不上時網頁照常，這裡一直重試（1 秒起、每次加倍，最多隔 60 秒）。斷線、沒有心跳回應、
//     Discord 要求重連都自己接回去。
//   - 只有 Discord 明說不必再連的（權杖錯誤等，關閉代碼 4004、4010～4014）會停下來，Run 回錯誤；要改設定、重啟才會再連。
//   - 選單是整份覆寫：這個 Discord 應用程式是 Guildhall 專用的，別的指令會被清掉。每次啟動登記一次，失敗就一直重試。
//   - 每次點按先回「處理中」（只有按的人看得到），Discord 收下之後才開始收錄。Discord 只等 3 秒，來不及或沒收下就什麼都不收，
//     按的人會看到「應用程式沒有回應」。開多台伺服器、或更新時新舊兩台重疊，兩台都會收到同一次點按：
//     只有先回的那一台會被收下，另一台到此為止，所以不會收兩份。
//   - 一次點按出錯或當掉，只影響那一次，按的人會收到「沒有完成」。同時最多處理 maxClicks 次，其餘排隊。
//   - 回覆送不出去會再試兩次；還是不行就記在紀錄裡。東西已經收好了，再按一次會看到「之前收過了」。
//   - 關機時不再接新的點按，等進行中的做完；超過 drainTime 就取消，按的人會收到請再試一次。
//   - 機器人權杖、每次點按的權杖（拿到的人 15 分鐘內能代替機器人回覆）、訊息內容都不進紀錄。
package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	dg "github.com/disgoorg/disgo/discord"
	gw "github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/gorilla/websocket"

	"guildhall/internal/discord"
)

// CommandName 是右鍵選單上的字（對訊息按右鍵 → 應用程式 → 收錄）。
const CommandName = "收錄"

const (
	ackTimeout   = 2500 * time.Millisecond // Discord 從送出點按起等 3 秒
	clickTimeout = 10 * time.Minute        // 點按的權杖 15 分鐘後失效，要留時間送回覆
	sendTimeout  = 10 * time.Second
	maxClicks    = 4 // 一次點按最多同時占用一個附件的記憶體

	drainTime = 8 * time.Second // 關機時等進行中的點按多久
	lastWords = 4 * time.Second // 取消之後，留給它們送回覆的時間
)

// Clicker 處理一次點按，就是 *discord.Bot。
type Clicker interface {
	Click(context.Context, discord.Click) discord.Answer
}

// Client 是和 Discord 的連線。
type Client struct {
	token   string
	bot     Clicker
	logger  *slog.Logger
	gateway string // 空的就是 Discord 的正式網址
	api     string

	rest  rest.Client
	slots chan struct{}

	// 測試會縮短的等待。
	drain, restart, retry time.Duration

	mu         sync.Mutex
	closing    bool
	registered bool
	running    sync.WaitGroup
}

type Option func(*Client)

// WithEndpoints 改連別的網址，給測試用的假 Discord。
func WithEndpoints(gateway, api string) Option {
	return func(c *Client) { c.gateway, c.api = gateway, api }
}

func New(token string, bot Clicker, logger *slog.Logger, opts ...Option) *Client {
	c := &Client{
		token: token, bot: bot, logger: slog.New(newScrubber(logger.Handler(), token)).With("component", "discord"),
		slots: make(chan struct{}, maxClicks), drain: drainTime, restart: time.Minute, retry: 5 * time.Second,
	}
	for _, o := range opts {
		o(c)
	}
	ropts := []rest.ClientConfigOpt{
		rest.WithLogger(c.logger), rest.WithHTTPClient(&http.Client{Timeout: sendTimeout}),
		// Discord 規定的格式是 DiscordBot ($url, $version)。
		rest.WithUserAgent("DiscordBot (https://github.com/disgoorg/disgo, v0.21.0)"),
	}
	if c.api != "" {
		ropts = append(ropts, rest.WithURL(c.api))
	}
	c.rest = rest.NewClient(token, ropts...)
	return c
}

// Run 連上 Discord 並處理點按，直到 ctx 結束（回 nil）或 Discord 明說不必再連（回錯誤）。只能呼叫一次。
func (c *Client) Run(ctx context.Context) error {
	// 登記選單可以隨時放棄，收尾時不等它。
	register, cancelRegister := context.WithCancel(ctx)
	defer cancelRegister()
	// 進行中的點按不跟著 ctx 一起取消：關機時先等它們做完。
	work, cancelWork := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelWork()
	send, cancelSend := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelSend()

	var err error
	for {
		err = c.session(ctx, register, work, send)
		if ctx.Err() != nil {
			err = nil
			break
		}
		if refused(err) {
			break
		}
		c.logger.Error("和 Discord 的連線停了，稍後重新開始", "err", err, "delay", c.restart)
		if !sleep(ctx, c.restart) {
			err = nil
			break
		}
	}
	cancelRegister()
	c.finish(cancelWork, cancelSend)
	c.rest.HTTPClient().CloseIdleConnections()
	return explain(err)
}

// session 開一條連線並守著它。斷線由套件自己接回去，所以這裡回來就代表它放棄了，或 ctx 結束。
func (c *Client) session(ctx, register, work, send context.Context) error {
	gone := make(chan error, 1)
	opts := []gw.ConfigOpt{
		gw.WithLogger(c.logger), gw.WithIntents(gw.IntentsNone),
		gw.WithCompression(gw.CompressionNone), // 只收點按，量很小
		gw.WithBrowser("guildhall"), gw.WithDevice("guildhall"),
	}
	if c.gateway != "" {
		opts = append(opts, gw.WithURL(c.gateway))
	}
	g := gw.New(c.token, func(_ gw.Gateway, _ gw.EventType, _ int, e gw.EventData) {
		// 這裡跑在讀取連線的那條 goroutine 上，不能停下來做事。
		switch e := e.(type) {
		case gw.EventReady:
			c.logger.Info("已連上 Discord")
			c.registerOnce(register, e.Application.ID)
		case gw.EventInteractionCreate:
			i, ok := e.Interaction.(dg.ApplicationCommandInteraction)
			if !ok {
				return
			}
			if data, ok := i.Data.(dg.MessageCommandInteractionData); ok && data.CommandName() == CommandName {
				c.spawn(func() { c.click(work, send, i, data) })
			}
		}
	}, func(_ gw.Gateway, err error) {
		select {
		case gone <- err:
		default:
		}
	}, opts...)
	defer func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		g.Close(closing)
	}()
	if err := g.Open(ctx); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-gone:
		return err
	}
}

// spawn 在背景做一件關機時要等的事；已經在關機就不做。
func (c *Client) spawn(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closing {
		c.running.Go(f)
	}
}

// finish 等進行中的點按做完；等太久就取消，再留一點時間讓它們告訴按的人。
func (c *Client) finish(cancelWork, cancelSend context.CancelFunc) {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	done := make(chan struct{})
	go func() { c.running.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(c.drain):
		c.logger.Warn("還有收錄沒做完，取消它們")
	}
	cancelWork()
	select {
	case <-done:
		return
	case <-time.After(lastWords):
	}
	cancelSend()
	<-done
}

// registerOnce 登記右鍵選單，一個行程成功一次就夠；重新連上不用再登記。
func (c *Client) registerOnce(ctx context.Context, app snowflake.ID) {
	c.mu.Lock()
	first := !c.registered
	c.registered = true
	c.mu.Unlock()
	if !first {
		return
	}
	commands := []dg.ApplicationCommandCreate{dg.MessageCommandCreate{
		Name: CommandName,
		// 只在伺服器裡：私訊沒有對應的群組，收不了。
		Contexts:         []dg.InteractionContextType{dg.InteractionContextTypeGuild},
		IntegrationTypes: []dg.ApplicationIntegrationType{dg.ApplicationIntegrationTypeGuildInstall},
	}}
	c.spawn(func() {
		for delay := c.retry; ; delay = min(2*delay, 5*time.Minute) {
			err := c.rest.Do(rest.SetGlobalCommands.Compile(nil, app), commands, nil, rest.WithCtx(ctx))
			if err == nil {
				c.logger.Info("右鍵選單已登記", "command", CommandName)
				return
			}
			if ctx.Err() != nil {
				return
			}
			c.logger.Error("右鍵選單登記失敗，稍後再試", "err", err, "delay", delay)
			if !sleep(ctx, delay) {
				return
			}
		}
	})
}

// click 處理一次點按：先回「處理中」，Discord 收下了才做事，最後把「處理中」換成結果。
func (c *Client) click(work, send context.Context, i dg.ApplicationCommandInteraction, data dg.MessageCommandInteractionData) {
	ack, cancel := context.WithTimeout(send, ackTimeout)
	defer cancel()
	err := c.rest.Do(rest.CreateInteractionResponse.Compile(nil, i.ID(), i.Token()),
		dg.InteractionResponse{Type: dg.InteractionResponseTypeDeferredCreateMessage, Data: dg.MessageCreate{Flags: dg.MessageFlagEphemeral}},
		nil, rest.WithCtx(ack))
	var refusal *rest.Error
	switch {
	case errors.As(err, &refusal) && refusal.Code == rest.JSONErrorCodeInteractionAlreadyAcknowledged:
		c.logger.Info("這次點按由另一台伺服器處理")
		return
	case err != nil:
		c.logger.Error("來不及回應一次收錄，什麼都沒收", "err", err)
		return
	}
	c.reply(send, i, c.answer(work, i, data))
}

// answer 交給機器人處理；當掉也要給按的人一句話，不能讓他一直看著「處理中」。
func (c *Client) answer(ctx context.Context, i dg.ApplicationCommandInteraction, data dg.MessageCommandInteractionData) (a discord.Answer) {
	defer func() {
		if p := recover(); p != nil {
			c.logger.Error("處理收錄時當掉", "panic", p, "stack", string(debug.Stack()))
			a = discord.Answer{Text: "收錄沒有完成，可能只收了一部分。請再按一次，已經收好的不會重複。"}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, clickTimeout)
	defer cancel()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return discord.Answer{Text: "現在收不了，什麼都沒收。請稍後再試一次。"}
	}
	user := i.User()
	return c.bot.Click(ctx, discord.Click{Account: user.ID.String(), Handle: user.Username, Message: message(i, data.TargetMessage())})
}

func (c *Client) reply(ctx context.Context, i dg.ApplicationCommandInteraction, a discord.Answer) {
	buttons := []dg.LayoutComponent{}
	if a.LinkURL != "" {
		buttons = append(buttons, dg.NewActionRow(dg.NewLinkButton("連結帳號", a.LinkURL)))
	}
	body := dg.MessageUpdate{Content: &a.Text, Components: &buttons,
		// 誰都不通知：檔名裡的 @everyone 只是字。
		AllowedMentions: &dg.AllowedMentions{Parse: []dg.AllowedMentionType{}}}
	var err error
	for try := range 3 {
		if try > 0 && !sleep(ctx, time.Duration(try)*time.Second) {
			break
		}
		if err = c.rest.Do(rest.UpdateInteractionResponse.Compile(nil, i.ApplicationID(), i.Token()), body, nil, rest.WithCtx(ctx)); err == nil {
			return
		}
	}
	c.logger.Error("收錄的結果送不回 Discord", "err", err)
}

// message 換成 discord 套件認得的樣子。
func message(i dg.ApplicationCommandInteraction, m dg.Message) discord.Message {
	author := m.Author.EffectiveName()
	if m.Member != nil && m.Member.Nick != nil {
		author = *m.Member.Nick
	}
	out := discord.Message{
		ID: m.ID.String(), Place: place(i), Author: author, Sent: m.CreatedAt, Content: m.Content,
		Forwarded: len(m.MessageSnapshots) > 0 || m.MessageReference != nil && m.MessageReference.Type == dg.MessageReferenceTypeForward,
	}
	for _, a := range m.Attachments {
		file := discord.Attachment{Filename: a.Filename, Size: int64(a.Size), URL: a.URL}
		if a.Title != nil {
			file.Title = *a.Title
		}
		out.Attachments = append(out.Attachments, file)
	}
	return out
}

func place(i dg.ApplicationCommandInteraction) (p discord.Place) {
	if g := i.GuildID(); g != nil {
		p.Guild = g.String()
	}
	ch := i.Channel().MessageChannel
	if ch == nil {
		return p
	}
	p.ID, p.Name, p.Type = ch.ID().String(), ch.Name(), int(ch.Type())
	if t, ok := ch.(dg.GuildThread); ok && t.ParentID() != nil {
		p.ParentID = t.ParentID().String()
	}
	return p
}

// refused 為真表示 Discord 明說不必再連，再試也一樣。
func refused(err error) bool {
	var closed *websocket.CloseError
	return errors.As(err, &closed) && !gw.CloseEventCodeByCode(closed.Code).Reconnect
}

func explain(err error) error {
	var closed *websocket.CloseError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &closed) && closed.Code == gw.CloseEventCodeAuthenticationFailed.Code:
		return errors.New("Discord 不認得機器人的權杖（可能貼錯，或在 Discord 那邊重設過）：更新 discord.token_file 或 token_env 的內容再重啟")
	default:
		return fmt.Errorf("Discord 拒絕連線: %w", err)
	}
}

// sleep 等 d；ctx 先結束就回 false。
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
