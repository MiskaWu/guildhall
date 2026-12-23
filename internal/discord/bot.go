package discord

import (
	"context"
	"errors"
	"log/slog"

	"guildhall/internal/knowledge"
)

var (
	// ErrNotLinked：按的人還沒把 Discord 帳號連到登入帳號（或連結已經失效）。
	ErrNotLinked = errors.New("discord: account is not linked")
	// ErrUnconfirmed：有連結，但現在確認不了那個人的身分。
	ErrUnconfirmed = errors.New("discord: identity cannot be confirmed right now")
)

// People 回答「這個 Discord 帳號現在代表誰」。
type People interface {
	// Viewer 回的身分與群組必須是剛向身分提供者確認過的。沒連結是 ErrNotLinked，其他失敗一律當成確認不了。
	Viewer(ctx context.Context, account string) (knowledge.Viewer, error)
	// LinkURL 是讓這個 Discord 帳號的主人去連結的網址，只能給他本人看。
	LinkURL(account, handle string) (string, error)
}

// Click 是「某人對某則訊息按了收錄」。
type Click struct {
	Account string // 按的人的 Discord 使用者 ID，由 Discord 保證，不是使用者自己填的
	Handle  string // 他的 Discord 帳號名稱（唯一的那個，不是可以隨便改的暱稱）
	Message Message
}

// Answer 是只給按的人看的回覆。LinkURL 有值時，回覆要附一顆開這個網址的按鈕。
// 送出時要關掉提及（allowed_mentions 給空的 parse），檔名裡的 @everyone 才不會變成通知。
type Answer struct {
	Text    string
	LinkURL string
}

// Bot 把一次點按變成回覆。連 Discord 的那一層只負責收下點按、送出回覆。
type Bot struct {
	capture   *Capturer
	people    People
	site      string // Guildhall 的公開網址
	brand     string
	groupName func(string) string
	logger    *slog.Logger
}

func NewBot(c *Capturer, people People, site, brand string, groupName func(string) string, logger *slog.Logger) *Bot {
	return &Bot{capture: c, people: people, site: site, brand: brand, groupName: groupName, logger: logger}
}

// Click 的順序不能換：先看這則訊息能不能收（不用知道是誰，沒開放的頻道也就不會請人連帳號），
// 再確認按的人是誰，最後才以他的身分收錄。
func (b *Bot) Click(ctx context.Context, c Click) Answer {
	if res, err := b.capture.Check(c.Message); err != nil || !res.pending() {
		return Answer{Text: Reply(b.site, b.groupName, res, err)}
	}
	v, err := b.people.Viewer(ctx, c.Account)
	switch {
	case errors.Is(err, ErrNotLinked):
		url, err := b.people.LinkURL(c.Account, c.Handle)
		if err != nil {
			b.logger.Error("產生不了連結帳號的網址", "err", err)
			return Answer{Text: replyLater}
		}
		return Answer{Text: "什麼都還沒收。要先把你的 Discord 帳號連到你的「" + escape(b.brand) + "」帳號，之後才能用你的身分收錄。" +
			"按下面的按鈕登入一次（10 分鐘內有效），連好再回來按一次收錄。", LinkURL: url}
	case err != nil:
		if !errors.Is(err, ErrUnconfirmed) {
			b.logger.Error("無法確認 Discord 帳號代表誰", "err", err)
		}
		return Answer{Text: "現在確認不了你的身分，什麼都沒收。請過一會兒再試一次。"}
	}
	res, err := b.capture.Capture(ctx, v, c.Message)
	if err != nil && !errors.Is(err, knowledge.ErrForbidden) {
		b.logger.Error("Discord 收錄失敗", "recorder", v.Subject, "message", c.Message.ID, "err", err)
	}
	return Answer{Text: Reply(b.site, b.groupName, res, err)}
}
