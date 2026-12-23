package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

func TestVersionFrom(t *testing.T) {
	build := func(mainVersion string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: mainVersion}, Settings: settings}
	}
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "0746f8209668a0f66c7d4a1e5b27c5e6f4e1d2c3"}
	for name, tc := range map[string]struct {
		ldflags string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		"ldflags 優先於一切":             {"v9.9.9", build("v1.2.3"), true, "v9.9.9"},
		"git tag（乾淨）":               {"", build("v1.2.3"), true, "v1.2.3"},
		"git tag（有未提交修改）":           {"", build("v1.2.3+dirty"), true, "v1.2.3+dirty"},
		"沒有 tag：偽版本取提交編號":           {"", build("v0.0.0-20261218120018-0746f8209668"), true, "dev-0746f8209668"},
		"沒有 tag：有修改":                {"", build("v0.0.0-20261218120018-0746f8209668+dirty"), true, "dev-0746f8209668-dirty"},
		"tag 之後的提交":                 {"", build("v1.2.4-0.20261218120018-0746f8209668"), true, "dev-0746f8209668"},
		"(devel) 改讀 vcs 設定":         {"", build("(devel)", rev, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), true, "dev-0746f8209668-dirty"},
		"(devel) 沒有 vcs 資訊（go run）": {"", build("(devel)"), true, "dev"},
		"沒有建置資訊":                    {"", nil, false, "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := versionFrom(tc.ldflags, tc.info, tc.ok); got != tc.want {
				t.Fatalf("得到 %q，應為 %q", got, tc.want)
			}
		})
	}
}

// 假登入服務不驗密碼，只能出現在開發與測試。正式的伺服器執行檔的依賴樹裡不得有它，也不得有測試用的包裝。
func TestServerBinaryDoesNotLinkTestOnlyProviders(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", ".").Output()
	if err != nil {
		t.Fatalf("go list 失敗: %v", err)
	}
	deps := strings.Fields(string(out))
	if !slices.Contains(deps, "guildhall/internal/server") || !slices.Contains(deps, "guildhall/internal/auth") {
		t.Fatalf("依賴清單不含 server 與 auth，檢查本身沒有作用: %d 項", len(deps))
	}
	for _, banned := range []string{"guildhall/internal/auth/devidp", "guildhall/internal/auth/authtest", "guildhall/internal/discord/discordtest", "net/http/httptest", "testing"} {
		if slices.Contains(deps, banned) {
			t.Errorf("cmd/server 連結了 %s", banned)
		}
	}
}

// -revoke-subject 的拒絕：沒給設定檔、沒給 subject、記憶體儲存（碰不到執行中行程的工作階段）都要以錯誤結束，而且說得出為什麼。
// 真的刪掉資料庫裡的工作階段，由 tools/checks/server.mjs 用真的行程驗。
func TestRevokeRefusals(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "memory.yaml")
	if err := os.WriteFile(cfg, []byte("listen: 127.0.0.1:0\npublic_url: http://localhost:8080\nstorage: memory\nauth: {client_secret: dev-only}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	for name, tc := range map[string]struct{ config, subject, want string }{
		"沒給設定檔":          {"", "alice", "-config"},
		"subject 是空的":    {cfg, "  ", "subject"},
		"記憶體儲存碰不到執行中的行程": {cfg, "alice", "碰不到"},
		"設定檔不存在":         {filepath.Join(dir, "none.yaml"), "alice", "no such file"},
	} {
		var out bytes.Buffer
		err := revoke(tc.config, tc.subject, logger, &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s：應以錯誤結束並提到 %q，實際 %v", name, tc.want, err)
		}
		if out.Len() != 0 {
			t.Errorf("%s：失敗時不該印出成功訊息：%q", name, out.String())
		}
	}
}

// 容器的健康檢查：向設定檔 listen 的位址要 /healthz。健康才印 ok；連不上、非 200、本文不對都要失敗，
// 否則容器的 HEALTHCHECK 永遠是綠的，等於沒有檢查。
func TestHealthcheck(t *testing.T) {
	serve := func(status int, body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
	}
	configFor := func(t *testing.T, listen string) string {
		path := filepath.Join(t.TempDir(), "c.yaml")
		if err := os.WriteFile(path, []byte("listen: "+listen+"\nstorage: postgres # 其餘的設定這裡用不到，故意不完整\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	run := func(t *testing.T, srv *httptest.Server) (string, error) {
		var out bytes.Buffer
		err := healthcheck(configFor(t, strings.TrimPrefix(srv.URL, "http://")), &out)
		return out.String(), err
	}
	t.Run("健康", func(t *testing.T) {
		srv := serve(200, `{"status":"ok","version":"v1"}`)
		defer srv.Close()
		if out, err := run(t, srv); err != nil || out != "ok\n" {
			t.Fatalf("應印 ok：%q %v", out, err)
		}
	})
	for name, srv := range map[string]*httptest.Server{
		"回 500":            serve(500, `{"status":"ok"}`),
		"回 200 但狀態不是 ok":   serve(200, `{"status":"starting"}`),
		"回 200 但本文不是 JSON": serve(200, `<html>proxy</html>`),
	} {
		t.Run(name, func(t *testing.T) {
			defer srv.Close()
			if out, err := run(t, srv); err == nil || out != "" {
				t.Fatalf("應失敗且不印 ok：%q %v", out, err)
			}
		})
	}
	t.Run("連不上", func(t *testing.T) {
		srv := serve(200, `{"status":"ok"}`)
		srv.Close()
		if _, err := run(t, srv); err == nil {
			t.Fatal("伺服器已關，應失敗")
		}
	})
	t.Run("沒有設定檔或沒有 listen", func(t *testing.T) {
		if err := healthcheck("", io.Discard); err == nil {
			t.Fatal("沒給 -config 應失敗")
		}
		if err := healthcheck(configFor(t, `""`), io.Discard); err == nil {
			t.Fatal("listen 是空的應失敗")
		}
	})
	t.Run("聽萬用位址時連本機", func(t *testing.T) {
		for listen, want := range map[string]string{
			"0.0.0.0:8080": "http://127.0.0.1:8080/healthz", "[::]:8080": "http://127.0.0.1:8080/healthz",
			":8080": "http://127.0.0.1:8080/healthz", "127.0.0.1:9": "http://127.0.0.1:9/healthz", "[::1]:9": "http://[::1]:9/healthz",
		} {
			if got, err := healthURL(listen); err != nil || got != want {
				t.Errorf("%s → %q %v，應為 %q", listen, got, err, want)
			}
		}
	})
}
