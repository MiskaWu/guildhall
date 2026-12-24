package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"guildhall/internal/tracker"
)

// Tracker 是 Team Tracker（工單）的設定。
type Tracker struct {
	// Groups 的成員才能用；網站管理者不在裡面也能用。
	Groups []string `yaml:"groups"`
	// FlowFile 是流程檔的路徑；沒寫就用內建的（internal/tracker/default_flow.json）。
	FlowFile string `yaml:"flow_file"`

	// Flow 是讀進來、檢查過的流程，由 ParseConfig 填。
	Flow *tracker.Flow `yaml:"-"`
}

// resolve 檢查群組並讀流程檔。
func (t *Tracker) resolve() error {
	if len(t.Groups) == 0 {
		return errors.New("有 tracker 這一段就要寫 tracker.groups：列出的群組成員才能用 Team Tracker；不開放就整段拿掉")
	}
	for i, g := range t.Groups {
		if strings.TrimSpace(g) != g || g == "" {
			return fmt.Errorf("tracker.groups[%d] 是空的或前後有空白：%q", i, g)
		}
		if slices.Contains(t.Groups[:i], g) {
			return fmt.Errorf("tracker.groups：%q 重複", g)
		}
	}
	if t.FlowFile == "" {
		t.Flow = tracker.DefaultFlow()
		return nil
	}
	raw, err := os.ReadFile(t.FlowFile)
	if err != nil {
		return fmt.Errorf("讀不到 tracker.flow_file: %w", err)
	}
	if t.Flow, err = tracker.ParseFlow(raw); err != nil {
		return fmt.Errorf("tracker.flow_file %s: %w", t.FlowFile, err)
	}
	return nil
}

// openTracker 在 repo 上開工單的服務；設定沒有 tracker 這一段就回 nil，連資料庫都不看。
func openTracker(ctx context.Context, cfg Config, repo tracker.Repository) (tracker.Service, error) {
	if cfg.Tracker == nil {
		return nil, nil
	}
	svc, err := tracker.NewService(ctx, repo, cfg.Tracker.Flow)
	if err != nil {
		return nil, fmt.Errorf("開啟 Team Tracker 失敗: %w", err)
	}
	return svc, nil
}
