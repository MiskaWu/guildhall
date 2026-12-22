package discord

import (
	"errors"
	"path/filepath"
	"regexp"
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
	// 討論串才有：上層頻道。
	ParentID, ParentName string
}

// channel 是記在分享裡的頻道名稱：討論串記上層頻道，大家記得的是「在 #玩法設計」。
func (p Place) channel() string {
	if p.ParentName != "" {
		return clip(p.ParentName)
	}
	return clip(p.Name)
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

// GoogleLink 是訊息裡的一個 Google 文件。
type GoogleLink struct {
	Kind string // document、spreadsheets、presentation，或 file（雲端硬碟裡的檔案）
	ID   string
}

var (
	googleDoc  = regexp.MustCompile(`https://docs\.google\.com/(document|spreadsheets|presentation)/(?:u/\d+/)?d/([A-Za-z0-9_-]{20,})`)
	googleFile = regexp.MustCompile(`https://drive\.google\.com/(?:file/(?:u/\d+/)?d/|open\?id=)([A-Za-z0-9_-]{20,})`)
)

// googleLinks 依種類列出訊息裡的 Google 文件，同一份只列一次。資料夾與「發佈到網路」的網址不算文件。
func googleLinks(content string) []GoogleLink {
	var out []GoogleLink
	seen := map[string]bool{}
	add := func(kind, id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, GoogleLink{kind, id})
		}
	}
	for _, m := range googleDoc.FindAllStringSubmatch(content, -1) {
		add(m[1], m[2])
	}
	for _, m := range googleFile.FindAllStringSubmatch(content, -1) {
		add("file", m[1])
	}
	return out
}
