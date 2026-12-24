package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 照設定檔啟動：有 tracker 這一段，群組裡的人才看得到；沒有這一段就沒有這個功能。
func TestTrackerIsOnlyThereWhenConfigured(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		on   bool
	}{"有寫": {"tracker: {groups: [planning]}\n", true}, "沒寫": {"", false}} {
		t.Run(name, func(t *testing.T) {
			s := launch(t, tc.yaml, outside{})
			c := s.login(t, map[string]any{"sub": "u", "name": "U", "groups": []string{"planning"}})
			if _, me := s.send(t, c, "GET", "/api/me", ""); strings.Contains(me, `"tracker":true`) != tc.on {
				t.Errorf("/api/me：%s", me)
			}
			if resp, _ := s.send(t, c, "GET", "/api/tracker/me", ""); (resp.StatusCode != 404) != tc.on {
				t.Errorf("/api/tracker/me 回 %d", resp.StatusCode)
			}
		})
	}
}

// 流程檔寫錯時伺服器起不來，這時候更需要能把一個人強制登出（例如帳號外流）：-revoke-subject 不看流程檔。
// 這裡沒有資料庫，所以流程檔是好是壞，錯誤都要是同一個「連不上資料庫」。
func TestRevokeWorksWhateverTheFlowFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	broken := write("flow.json", `{"kinds": {"task": {"initial": "nope"}}}`)
	for name, tracker := range map[string]string{
		"內建流程":   "tracker: {groups: [planning]}\n",
		"流程檔寫錯":  "tracker: {groups: [planning], flow_file: " + broken + "}\n",
		"流程檔不見了": "tracker: {groups: [planning], flow_file: " + filepath.Join(dir, "gone.json") + "}\n",
	} {
		config := write("config.yaml", "listen: 127.0.0.1:0\npublic_url: http://localhost:8080\nstorage: postgres\n"+
			"database: {url: 'postgres://nobody@127.0.0.1:1/none?sslmode=disable', connect_timeout: 1s}\n"+
			"auth: {client_secret: dev-only, session_key: 0123456789abcdef0123456789abcdef0123456789ab}\n"+
			"groups: [{id: planning, name: 企劃組}]\n"+tracker)
		if err := revoke(config, "alice", slog.New(slog.DiscardHandler), io.Discard); err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") {
			t.Errorf("%s：%v", name, err)
		}
	}
}
