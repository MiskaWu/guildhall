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
