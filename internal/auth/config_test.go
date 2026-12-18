package auth

import (
	"strings"
	"testing"
)

func TestLoginStateKeyMinimumLength(t *testing.T) {
	base := Config{Issuer: "http://localhost:1", ClientID: "c", ClientSecret: "s", RedirectURL: "http://localhost/cb"}
	for key, ok := range map[string]bool{
		"":                                      true, // 沒設：啟動時隨機產生
		strings.Repeat("k", MinLoginStateKey-1): false,
		strings.Repeat("k", MinLoginStateKey):   true,
		"a":                                     false,
	} {
		c := base
		c.LoginStateKey = key
		if err := c.WithDefaults().Validate(); (err == nil) != ok {
			t.Errorf("login_state_key 長度 %d：ok=%v，錯誤 %v", len(key), ok, err)
		}
		if _, err := New(c, NewMemoryStore()); !ok && err == nil {
			t.Errorf("auth.New 收到長度 %d 的金鑰應拒絕", len(key))
		}
	}
}
