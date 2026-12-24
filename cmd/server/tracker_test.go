package main

import (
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
