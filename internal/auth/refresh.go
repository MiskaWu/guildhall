package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"golang.org/x/oauth2"
)

// refreshOutcome 是向提供者 refresh 的結果分類：成功、提供者明確拒絕、或暫時問不到。
type refreshOutcome int

const (
	refreshOK       refreshOutcome = iota
	refreshRejected                // 提供者有回應，而且答案是「不行」：該登出
	refreshLater                   // 沒有得到答案（連不上、逾時、提供者故障）：不登出，請對方稍後再試
)

func (o refreshOutcome) String() string {
	return [...]string{"ok", "rejected", "later"}[o]
}

// requestRefresh 用 refresh token 向提供者換新的 token，並把失敗分成「明確拒絕」與「暫時問不到」。
//
// 分界看的是「提供者有沒有給出完整的 HTTP 回應」與它的狀態碼，不看本文解不解析得出 OAuth 錯誤碼：
// 真的提供者並不都照規格回。Casdoor 在帳號被刪除後回 HTTP 200 與 {"status":"error","msg":"The user … doesn't exist"}，
// 沒有 access_token，也沒有 error 欄位；有的提供者把 JSON 錯誤本文配上 text/plain。靠錯誤碼判斷，這些都會被當成
// 「暫時故障」，那個人會一直收到 503 直到工作階段過期。
//
//   - 沒有完整的回應（連不上、逾時、取消、本文讀到一半斷線）：暫時。
//   - 5xx、408、429：暫時。
//   - 解析得出 invalid_client、server_error、temporarily_unavailable：暫時（前者是我們自己的設定出了問題，
//     不能因此把所有人登出，登出後重新登入一樣會失敗）。
//   - 其他 2xx（不是有效的 token 回應）與其他 4xx：明確拒絕。
//   - 1xx、3xx 這類不該出現的狀態：當作暫時，不因為看不懂就登出別人。
func requestRefresh(ctx context.Context, oc *oauth2.Config, client *http.Client, refreshToken string) (*oauth2.Token, refreshOutcome, error) {
	rec := &exchangeRecord{}
	c := *client
	base := c.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	c.Transport = &recordingTransport{base: base, rec: rec}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &c)
	tok, err := oc.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
	if err == nil {
		return tok, refreshOK, nil
	}
	outcome, status := rec.judge(err)
	if status != 0 {
		err = fmt.Errorf("提供者回應 HTTP %d：%w", status, err)
	}
	return nil, outcome, err
}

// exchangeRecord 記下最後一個 HTTP 回應的狀態碼，以及本文有沒有完整讀完。
type exchangeRecord struct {
	mu      sync.Mutex
	status  int   // 0：沒有收到任何回應
	bodyErr error // 本文讀到一半出錯（例如連線被切斷）
}

func (r *exchangeRecord) judge(err error) (refreshOutcome, int) {
	r.mu.Lock()
	status, bodyErr := r.status, r.bodyErr
	r.mu.Unlock()
	switch {
	case bodyErr != nil: // 本文讀到一半斷線：提供者沒有給出完整的答案
		return refreshLater, status
	case status >= 500, status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		return refreshLater, status
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		switch re.ErrorCode {
		case "invalid_client", "server_error", "temporarily_unavailable":
			return refreshLater, status
		}
	}
	if status/100 == 2 || status/100 == 4 {
		return refreshRejected, status
	}
	// 其餘都是暫時：沒有收到任何回應（status 為 0：連不上、逾時、取消）、1xx、3xx。看不懂的不拿來登出別人。
	return refreshLater, status
}

type recordingTransport struct {
	base http.RoundTripper
	rec  *exchangeRecord
}

func (t *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	t.rec.mu.Lock()
	t.rec.status, t.rec.bodyErr = resp.StatusCode, nil // 跟著轉址時，以最後一個回應為準
	t.rec.mu.Unlock()
	resp.Body = &recordingBody{ReadCloser: resp.Body, rec: t.rec}
	return resp, nil
}

type recordingBody struct {
	io.ReadCloser
	rec *exchangeRecord
}

func (b *recordingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		b.rec.mu.Lock()
		b.rec.bodyErr = err
		b.rec.mu.Unlock()
	}
	return n, err
}
