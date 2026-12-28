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
	// 開工單服務的時候才讀，不在讀設定的時候：同一份設定也給用不到工單的指令（-revoke-subject），流程檔寫錯不能連它們一起擋掉。
	FlowFile string `yaml:"flow_file"`
}

// validate 檢查群組。
func (t *Tracker) validate() error {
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
	return nil
}

// flow 讀流程檔並檢查；設定沒有 tracker 這一段就是 nil。
func (t *Tracker) flow() (*tracker.Flow, error) {
	if t == nil {
		return nil, nil
	}
	if t.FlowFile == "" {
		return tracker.DefaultFlow(), nil
	}
	raw, err := os.ReadFile(t.FlowFile)
	if err != nil {
		return nil, fmt.Errorf("讀不到 tracker.flow_file: %w", err)
	}
	flow, err := tracker.ParseFlow(raw)
	if err != nil {
		return nil, fmt.Errorf("tracker.flow_file %s: %w", t.FlowFile, err)
	}
	return flow, nil
}

// openTracker 在 repo 上開工單、日報與總覽的服務；沒有流程（設定沒有 tracker 這一段）就回 nil，連資料庫都不看。
func openTracker(ctx context.Context, flow *tracker.Flow, repo trackerStore) (tracker.Service, tracker.DailyService, tracker.Overview, error) {
	if flow == nil {
		return nil, nil, nil, nil
	}
	svc, err := tracker.NewService(ctx, repo, flow)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("開啟 Team Tracker 失敗: %w", err)
	}
	return svc, tracker.NewDailyService(repo, flow), tracker.NewOverview(svc, repo, repo, flow, nil), nil
}

// trackerStore 是工單要用的儲存：存取，加上日報與總覽的彙總。
type trackerStore interface {
	tracker.Repository
	tracker.DailyRepository
	tracker.OverviewRepository
}
