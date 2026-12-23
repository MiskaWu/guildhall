package auth

import (
	"context"
	"net/http"

	"golang.org/x/oauth2"
)

// 讓外部測試檢查拒絕與暫時失敗的分界。
var IsTransient = isTransient

// Refresh 對一個 token 端點做一次 refresh，回傳分類結果："ok"、"rejected"（明確拒絕）、"later"（暫時問不到）。
func Refresh(ctx context.Context, tokenURL string, client *http.Client) (outcome string, err error) {
	oc := &oauth2.Config{ClientID: "c", ClientSecret: "s", Endpoint: oauth2.Endpoint{TokenURL: tokenURL}}
	_, o, err := requestRefresh(ctx, oc, client, "refresh-token")
	return o.String(), err
}

// ConfirmIdleLinks 是 KeepLinks 每小時做的那一輪。
func (s *Service) ConfirmIdleLinks(ctx context.Context) { s.confirmIdleLinks(ctx) }
