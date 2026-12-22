package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ErrTooLarge：檔案超過 knowledge.MaxBytes。
var ErrTooLarge = errors.New("discord: attachment is too large")

// errHost：附件不在 Discord 的檔案主機上，連線之前就拒絕。
var errHost = errors.New("discord: attachment is not on a Discord file host")

// Fetcher 下載一個附件，超過 max 個位元組時回 ErrTooLarge。
type Fetcher interface {
	Fetch(ctx context.Context, address string, max int64) ([]byte, error)
}

// attachmentHosts 是 Discord 放附件的主機。只從這裡下載：網址來自外部，不能讓伺服器被指去連別的地方。
var attachmentHosts = map[string]bool{"cdn.discordapp.com": true, "media.discordapp.net": true}

// fetchTimeout 是下載一個附件的時間上限。
const fetchTimeout = 30 * time.Second

type httpFetcher struct{ client *http.Client }

// NewFetcher 從 Discord 的檔案主機下載。transport 是 nil 時用預設的。
func NewFetcher(transport http.RoundTripper) Fetcher {
	return httpFetcher{&http.Client{
		Transport:     transport,
		Timeout:       fetchTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (f httpFetcher) Fetch(ctx context.Context, address string, max int64) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || !attachmentHosts[u.Host] || u.User != nil {
		return nil, errHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("discord: malformed attachment address")
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("discord: download failed: %w", withoutURL(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("discord: download failed: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, fmt.Errorf("discord: download failed: %w", withoutURL(err))
	}
	if int64(len(raw)) > max {
		return nil, ErrTooLarge
	}
	return raw, nil
}

// withoutURL 拿掉 net/http 錯誤裡的網址：附件網址帶簽章，拿到的人在到期前都能下載，不能進紀錄。
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
