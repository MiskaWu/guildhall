// Package authtest 把 internal/auth/devidp 的假 OIDC 提供者包成 Go 測試用的版本：
// 在 httptest 伺服器上提供 discovery、JWKS、token 端點，不連外。
// 只給測試用，正式程式不要引用。
package authtest

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"guildhall/internal/auth/devidp"
)

// IDP 是假的提供者。devidp.Provider 的欄位與方法（Tweak、WrongKey、UpdateUser、Disable、RefreshCalls…）直接可用。
type IDP struct {
	*devidp.Provider
	srv *httptest.Server
}

func New(t testing.TB, clientID, clientSecret string) *IDP {
	t.Helper()
	p, err := devidp.New(clientID, clientSecret)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p.Handler())
	p.URL = srv.URL
	t.Cleanup(srv.Close)
	return &IDP{Provider: p, srv: srv}
}

// Approve 假裝使用者在提供者的頁面登入成功，見 devidp.Provider.Approve。
func (i *IDP) Approve(t testing.TB, location string, user map[string]any) url.Values {
	t.Helper()
	v, err := i.Provider.Approve(location, user)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Close 關掉假提供者，模擬它連不上。
func (i *IDP) Close() { i.srv.Close() }
