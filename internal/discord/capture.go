package discord

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"guildhall/internal/knowledge"
)

// Library 是收錄用到的部分：上傳，以及查這則訊息是不是收過了。撤下與來源事件不在裡面。
type Library interface {
	Upload(ctx context.Context, v knowledge.Viewer, u knowledge.Upload) (knowledge.Receipt, error)
	Search(ctx context.Context, v knowledge.Viewer, q knowledge.Query) (knowledge.Results, error)
	Open(ctx context.Context, v knowledge.Viewer, doc string, version int) (knowledge.Page, error)
}

// Capturer 執行收錄。
type Capturer struct {
	rules  *Rules
	lib    Library
	fetch  Fetcher
	logger *slog.Logger
	now    func() time.Time
}

func NewCapturer(rules *Rules, lib Library, fetch Fetcher, logger *slog.Logger) *Capturer {
	return &Capturer{rules: rules, lib: lib, fetch: fetch, logger: logger, now: time.Now}
}

// Result 是一則訊息收錄的結果。
type Result struct {
	Group string // 收進去的東西給哪個群組看
	By    string // 記成誰收錄的（名稱）
	Items []Item // 每個附件一個，順序和訊息裡相同
	Links []GoogleLink

	channel     string // 記在分享裡的頻道名稱
	attachments int
}

// pending 為真表示有附件等著收。
func (r Result) pending() bool { return r.attachments > 0 }

// Item 是一個附件的結果：Err 是 nil 時 Doc 與 Version 有值。
type Item struct {
	Name    string
	Doc     string
	Version int
	Already bool // 這則訊息的這個檔案之前收過，沒有再存一份
	Err     error
}

// Check 只看訊息本身：這裡能不能收、收進哪個群組、有沒有附件。不需要知道是誰按的，也不存任何東西。
func (c *Capturer) Check(m Message) (Result, error) {
	ch, err := c.rules.channel(m.Place)
	if err != nil {
		return Result{}, err
	}
	if m.Forwarded {
		return Result{}, ErrForwarded
	}
	return Result{Group: ch.Group, channel: clip(ch.Name), Links: googleLinks(m.Content), attachments: len(m.Attachments)}, nil
}

// Capture 以 v 的身分收錄 m 的附件。
func (c *Capturer) Capture(ctx context.Context, v knowledge.Viewer, m Message) (Result, error) {
	res, err := c.Check(m)
	if err != nil || !res.pending() {
		return res, err
	}
	res.By = v.Name
	sharing := knowledge.Sharing{
		Group: res.Group, Source: "discord", Channel: res.channel, SharedBy: clip(m.Author),
		SharedOn: m.Sent.In(c.rules.zone).Format(time.DateOnly), URL: m.link(),
	}
	had, err := c.captured(ctx, v, sharing)
	if err != nil {
		return Result{}, err
	}
	for _, a := range m.Attachments {
		item := c.one(ctx, v, sharing, a, had)
		if errors.Is(item.Err, knowledge.ErrForbidden) {
			return Result{}, knowledge.ErrForbidden // 群組是整則訊息共用的，其他附件也一樣不行
		}
		if item.Err != nil {
			c.logger.Warn("Discord 附件沒有收成", "recorder", v.Subject, "message", m.ID, "err", item.Err)
		} else {
			c.logger.Info("收錄", "recorder", v.Subject, "doc", item.Doc, "version", item.Version, "created", !item.Already,
				"group", res.Group, "source", sharing.Source)
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func (c *Capturer) one(ctx context.Context, v knowledge.Viewer, sharing knowledge.Sharing, a Attachment, had map[string]knowledge.Receipt) Item {
	item := Item{Name: a.name()}
	if a.Size > knowledge.MaxBytes {
		item.Err = ErrTooLarge
		return item
	}
	raw, err := c.fetch.Fetch(ctx, a.URL, knowledge.MaxBytes)
	if err != nil {
		item.Err = err
		return item
	}
	sum := sha256.Sum256(raw)
	if r, ok := had[hex.EncodeToString(sum[:])]; ok {
		item.Doc, item.Version, item.Already = r.Doc, r.Version, true
		return item
	}
	ext, err := knowledge.Extract(item.Name, raw)
	if err != nil {
		item.Err = &unreadable{err}
		return item
	}
	r, err := c.lib.Upload(ctx, v, knowledge.Upload{
		At: c.now().UTC(), Title: item.Name, Name: ext.Name, Raw: ext.Raw, Text: ext.Text, Sharing: sharing,
	})
	item.Doc, item.Version, item.Err = r.Doc, r.Version, err
	return item
}

// unreadable 是檔案本身的問題：再試一次也一樣。
type unreadable struct{ err error }

func (u *unreadable) Error() string { return "discord: cannot read the attachment: " + u.err.Error() }
func (u *unreadable) Unwrap() error { return u.err }

// captured 找出這則訊息已經收過的檔案（內容的 SHA-256 → 收在哪裡），只看 v 看得到的。
// 不用頻道名稱與分享者去查：兩者都可能在兩次之間改名。
func (c *Capturer) captured(ctx context.Context, v knowledge.Viewer, s knowledge.Sharing) (map[string]knowledge.Receipt, error) {
	found, err := c.lib.Search(ctx, v, knowledge.Query{Source: s.Source, From: s.SharedOn, To: s.SharedOn})
	if err != nil {
		return nil, err
	}
	had := map[string]knowledge.Receipt{}
	for _, doc := range found.Docs {
		for _, m := range doc.Matches {
			if m.Sharing.URL != s.URL || m.Sharing.Group != s.Group {
				continue
			}
			page, err := c.lib.Open(ctx, v, doc.Doc, m.Sharing.Version)
			if errors.Is(err, knowledge.ErrNotFound) {
				continue // 查到之後、打開之前被撤下
			}
			if err != nil {
				return nil, err
			}
			had[page.Version.Digest] = knowledge.Receipt{Doc: doc.Doc, Version: page.Version.N}
		}
	}
	return had, nil
}
