// Package auth 負責 OIDC 登入、伺服器端工作階段與觀看者身分。
package auth

import "context"

// Viewer 是登入者在這次請求中的身分。群組來自 ID token 的 claim。
type Viewer struct {
	Subject string   `json:"subject"`
	Name    string   `json:"name"`
	Groups  []string `json:"groups"`
}

type viewerKey struct{}

// WithViewer 把觀看者放進 context。
func WithViewer(ctx context.Context, v Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

// ViewerFrom 取出觀看者；沒登入時 ok 為 false。
func ViewerFrom(ctx context.Context) (Viewer, bool) {
	v, ok := ctx.Value(viewerKey{}).(Viewer)
	return v, ok
}

type unavailableKey struct{}

func withUnavailable(ctx context.Context) context.Context {
	return context.WithValue(ctx, unavailableKey{}, true)
}

// Unavailable 回報這個請求帶著工作階段，但這次沒辦法確認它是誰（身分提供者連不上、逾時或暫時故障，或工作階段的儲存暫時讀不到）。
// 這和沒登入不同：工作階段還在，沒有被作廢，過一會兒再試就會恢復。ViewerFrom 在這種情況下仍回 ok=false，
// 呼叫端要回「請稍後再試」（503），不能回 401 把人導去重新登入。
func Unavailable(ctx context.Context) bool {
	v, _ := ctx.Value(unavailableKey{}).(bool)
	return v
}
