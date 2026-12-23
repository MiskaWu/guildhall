package discord

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	// ErrPlace：這個地方不在允許收錄的清單裡。
	ErrPlace = errors.New("discord: capturing is not allowed here")
	// ErrForwarded：這是轉傳的訊息，看不出原本是誰、哪一天分享的。
	ErrForwarded = errors.New("discord: forwarded message")
)

// Discord 的頻道種類裡，討論串的三種（https://docs.discord.com/developers/resources/channel 的 Channel Types）。
const (
	announcementThread = 10
	publicThread       = 11
	privateThread      = 12
)

// Place 是訊息所在的頻道或討論串。
type Place struct {
	Guild string // 伺服器 ID；私訊是空的
	ID    string
	Name  string
	Type  int // Discord 的 channel type
	// ParentID 是討論串的上層頻道；其他頻道（可能有分類）是空的。
	ParentID string
}

// Message 是被按右鍵的那則訊息。
type Message struct {
	ID          string
	Place       Place
	Author      string // 顯示名稱：伺服器暱稱，沒有就用帳號的顯示名稱
	Sent        time.Time
	Content     string
	Attachments []Attachment
	Forwarded   bool
}

// link 是「複製訊息連結」得到的網址。
func (m Message) link() string {
	return "https://discord.com/channels/" + m.Place.Guild + "/" + m.Place.ID + "/" + m.ID
}

// Attachment 是訊息的一個附件。
type Attachment struct {
	Filename string
	// Title 有值時是使用者原本的檔名、不含副檔名：Discord 會把檔名裡的非 ASCII 字元拿掉，原名放在這裡。
	Title string
	Size  int64
	URL   string
}

// name 是給人看、也拿來判斷格式的檔名。
func (a Attachment) name() string {
	file := filepath.Base(strings.ReplaceAll(a.Filename, `\`, "/"))
	title := strings.TrimSpace(strings.NewReplacer("/", "_", `\`, "_").Replace(a.Title))
	if title == "" {
		return clip(file)
	}
	ext := filepath.Ext(file)
	if strings.EqualFold(filepath.Ext(title), ext) {
		title = title[:len(title)-len(ext)]
	}
	runes := []rune(title)
	if room := maxField - utf8.RuneCountInString(ext); len(runes) > room && room > 0 {
		title = string(runes[:room])
	}
	return title + ext
}

// maxField 和 API 契約裡 title、channel、sharedBy 的上限（字元）相同。
const maxField = 200

func clip(s string) string {
	if r := []rune(s); len(r) > maxField {
		return string(r[:maxField])
	}
	return s
}
