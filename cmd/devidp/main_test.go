package main

import (
	"io"
	"log/slog"
	"testing"
)

// devidp 不驗密碼，所以只能聽本機位址；聽到外面等於讓區網上任何人能以任何人的身分登入。
func TestRefusesNonLoopbackListen(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, addr := range []string{"0.0.0.0:0", ":0", "192.168.1.5:0", "example.com:0", "[::]:0"} {
		if err := run(addr, "", "c", "s", logger); err == nil {
			t.Errorf("listen=%q 應拒絕", addr)
		}
	}
}
