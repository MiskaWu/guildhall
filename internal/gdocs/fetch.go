package gdocs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	// ErrLink: 不是能收的連結。
	ErrLink = errors.New("gdocs: not a link to a Google document")
	// ErrClosed: 不登入就拿不到內容。
	ErrClosed = errors.New("gdocs: the document is not open to anyone with the link")
	// ErrTooLarge: 內容超過大小上限。
	ErrTooLarge = errors.New("gdocs: the document is too large")
	// ErrFormat: 雲端硬碟裡的檔案不是收得了的格式。
	ErrFormat = errors.New("gdocs: unsupported file format")
	// ErrUnreadable: 拿到了內容，但讀不出文字。
	ErrUnreadable = errors.New("gdocs: no readable text in the document")
	// ErrUnavailable: Google 沒有給內容，晚點再試可能就好。
	ErrUnavailable = errors.New("gdocs: Google did not answer")
)

// timeout 是抓一份文件的時間上限，改抓純文字也算在內。
const timeout = 50 * time.Second

// Content 是抓回來的一份文件。
type Content struct {
	Title    string // Google 上的標題，或雲端硬碟裡的檔名（不含副檔名）
	Name     string // 檔名，副檔名就是格式
	Raw      []byte
	TextOnly bool // 完整的太大，只有純文字
}

// Fetcher 抓一份文件當下的內容，最多 max 位元組。
type Fetcher interface {
	Fetch(ctx context.Context, l Link, max int64) (Content, error)
}

type httpFetcher struct{ client *http.Client }

// NewFetcher 直接向 Google 抓。transport 是 nil 時用預設的。
func NewFetcher(transport http.RoundTripper) Fetcher {
	return httpFetcher{&http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		switch host := req.URL.Host; {
		case host == "accounts.google.com": // 被帶去登入
			return ErrClosed
		case len(via) > 5, req.URL.Scheme != "https", !contentHost(host):
			return errors.New("redirected to " + host)
		}
		return nil
	}}}
}

// contentHost 是 Google 放文件內容的主機。
func contentHost(host string) bool {
	switch host {
	case "docs.google.com", "drive.google.com", "drive.usercontent.google.com":
		return true
	}
	return strings.HasSuffix(host, ".googleusercontent.com")
}

func (f httpFetcher) Fetch(ctx context.Context, l Link, max int64) (Content, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full, text := l.download()
	c, err := f.get(ctx, l.Kind, full, max)
	if errors.Is(err, ErrTooLarge) && text != "" {
		c, err = f.get(ctx, l.Kind, text, max)
		c.TextOnly = true
	}
	return c, err
}

func (f httpFetcher) get(ctx context.Context, kind Kind, address string, max int64) (Content, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Content{}, err
	}
	resp, err := f.client.Do(req)
	if errors.Is(err, ErrClosed) {
		return Content{}, ErrClosed
	}
	if err != nil {
		return Content{}, unavailable(err)
	}
	defer resp.Body.Close()
	switch s := resp.StatusCode; {
	case s == http.StatusTooManyRequests, s == http.StatusRequestTimeout, s >= 500:
		return Content{}, fmt.Errorf("%w: HTTP %d", ErrUnavailable, s)
	case s != http.StatusOK:
		return Content{}, fmt.Errorf("%w: HTTP %d", ErrClosed, s)
	}
	// 內容一定是帶檔名的附件；沒有檔名的是 Google 的說明頁。
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	name := cleanName(params["filename"])
	if name == "" {
		if kind == File { // 大到 Google 不替它掃毒的檔案，會先給一頁確認
			return Content{}, ErrTooLarge
		}
		return Content{}, ErrClosed
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return Content{}, unavailable(err)
	}
	if int64(len(raw)) > max {
		return Content{}, ErrTooLarge
	}
	return Content{Title: clip(strings.TrimSuffix(name, path.Ext(name))), Name: name, Raw: raw}, nil
}

// unavailable 拿掉 net/http 錯誤裡的網址：知道連結就看得到內容，連結不能進紀錄。
func unavailable(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// cleanName 讓檔名能原樣存下來：斜線會被當成資料夾，換成全形的。
func cleanName(s string) string {
	return strings.TrimSpace(strings.NewReplacer("/", "／", `\`, "＼", "\x00", "").Replace(strings.ToValidUTF8(s, "")))
}

// maxTitle 和收錄接口的標題上限相同（api/openapi.yaml）。
const maxTitle = 200

func clip(s string) string {
	if utf8.RuneCountInString(s) > maxTitle {
		return string([]rune(s)[:maxTitle-1]) + "…"
	}
	return s
}
