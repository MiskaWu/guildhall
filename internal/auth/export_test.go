package auth

import (
	"io"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
)

// 讓外部測試檢查拒絕與暫時失敗的分界。
var IsTransient = isTransient

func IsRejection(err error) bool { return isRejection(err) }

// ClassifyRefreshError 造一個 oauth2 在 token 端點回了 status 與 body 時會回的錯誤。
func ClassifyRefreshError(status int, body string) error {
	ct := "application/json"
	if !strings.HasPrefix(body, "{") {
		ct = "text/html"
	}
	return &oauth2.RetrieveError{
		Response:  &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body))},
		Body:      []byte(body),
		ErrorCode: errorCodeOf(body),
	}
}

func errorCodeOf(body string) string {
	const key = `"error":"`
	i := strings.Index(body, key)
	if i < 0 {
		return ""
	}
	rest := body[i+len(key):]
	return rest[:strings.Index(rest, `"`)]
}
