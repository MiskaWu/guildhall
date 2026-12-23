package gdocs

import (
	"regexp"
	"strings"
)

// Kind 是連結指到的東西，寫法和 Google 網址裡的相同。
type Kind string

const (
	Document     Kind = "document"
	Spreadsheet  Kind = "spreadsheets"
	Presentation Kind = "presentation"
	File         Kind = "file" // 雲端硬碟裡的一個檔案
)

// Link 是一個 Google 文件。
type Link struct {
	Kind Kind
	ID   string
}

var (
	docLink  = regexp.MustCompile(`https?://docs\.google\.com/(?:a/[^/\s]+/)?(document|spreadsheets|presentation)/(?:u/\d+/)?d/([A-Za-z0-9_-]{20,})`)
	fileLink = regexp.MustCompile(`https?://drive\.google\.com/(?:file/(?:u/\d+/)?d/|open\?(?:[^\s#]*&)?id=)([A-Za-z0-9_-]{20,})`)
)

// Parse 讀一個連結；不是 Google 文件就回 false。
func Parse(s string) (Link, bool) {
	s = strings.TrimSpace(s)
	if m := docLink.FindStringSubmatchIndex(s); m != nil && m[0] == 0 {
		return Link{Kind(s[m[2]:m[3]]), s[m[4]:m[5]]}, true
	}
	if m := fileLink.FindStringSubmatchIndex(s); m != nil && m[0] == 0 {
		return Link{File, s[m[2]:m[3]]}, true
	}
	return Link{}, false
}

// Find 依種類列出一段文字裡的 Google 文件，同一份只列一次。
func Find(text string) []Link {
	var out []Link
	seen := map[string]bool{}
	add := func(kind Kind, id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, Link{kind, id})
		}
	}
	for _, m := range docLink.FindAllStringSubmatch(text, -1) {
		add(Kind(m[1]), m[2])
	}
	for _, m := range fileLink.FindAllStringSubmatch(text, -1) {
		add(File, m[1])
	}
	return out
}

// URL 是記在分享裡的原連結，同一份文件永遠相同。
func (l Link) URL() string {
	if l.Kind == File {
		return "https://drive.google.com/file/d/" + l.ID + "/view"
	}
	return "https://docs.google.com/" + string(l.Kind) + "/d/" + l.ID + "/edit"
}

// download 是抓內容的網址，text 是只要純文字的；沒有純文字可抓時 text 是空的。
func (l Link) download() (full, text string) {
	base := "https://docs.google.com/" + string(l.Kind) + "/d/" + l.ID + "/export"
	switch l.Kind {
	case Document:
		return base + "?format=md", base + "?format=txt"
	case Spreadsheet:
		return base + "?format=xlsx", ""
	case Presentation:
		return base + "/pptx", base + "/txt"
	}
	return "https://drive.usercontent.google.com/download?export=download&id=" + l.ID, ""
}
