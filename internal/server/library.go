package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/knowledge"
	"guildhall/internal/store"
	"guildhall/internal/tracker"
)

// Storage 是依設定打開的儲存：知識庫、登入的工作階段與帳號連結。postgres 時共用同一個連線池，一次關閉；
// memory 時各自在記憶體裡。
type Storage struct {
	Library  knowledge.Library
	Sessions auth.SessionStore
	Links    auth.LinkStore
	// Tracker 是工單的服務；設定沒有 tracker 這一段時是 nil。
	Tracker tracker.Service
	// Overview 是團隊總覽；和 Tracker 一起開。
	Overview tracker.Overview
	// Daily 是日報的服務，和 Tracker 一起有、一起沒有。
	Daily tracker.DailyService
	// Close 釋放儲存（關閉連線池）。
	Close func()
}

// OpenStorage 依設定的 storage 選儲存。知識庫的規則全在 knowledge.NewLibrary 裡，這裡只決定放哪裡：
// postgres 用 database.url（啟動時跑 migration），工作階段也存進同一個資料庫、refresh token 用 auth.session_key 加密；
// memory 用記憶體，並可用 seed 灌開發資料，工作階段也在記憶體裡（重啟後所有人要重新登入）。
// 設定的組合是否合法由 ParseConfig 把關，這裡對沒經過它的 Config 再擋一次。
func OpenStorage(ctx context.Context, cfg Config, logger *slog.Logger) (Storage, error) {
	// 流程檔在連線與遷移之前檢查：寫錯了就什麼都還沒動。
	flow, err := cfg.Tracker.flow()
	if err != nil {
		return Storage{}, err
	}
	switch cfg.Storage {
	case StoragePostgres:
		if cfg.Database.URL == "" || cfg.Seed != "" {
			return Storage{}, errors.New("storage: postgres 必須設 database.url，而且不能設 seed")
		}
		// 金鑰在連線之前檢查：設錯了不必等連線逾時才知道。
		if len(cfg.Auth.SessionKey) < auth.MinSessionKey {
			return Storage{}, fmt.Errorf("storage: postgres 必須設 auth.session_key，至少 %d 個位元組", auth.MinSessionKey)
		}
		timeout := cmp.Or(cfg.Database.ConnectTimeout, DefaultConnectTimeout)
		// 連線之前先寫一行：之後卡住時，紀錄至少說得出卡在連哪一台。只印主機與埠，不印使用者與密碼。
		logger.Info("連線資料庫並遷移", "host", dbHost(cfg.Database.URL), "timeout", timeout.String())
		openCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		repo, err := store.Open(openCtx, cfg.Database.URL)
		if err != nil {
			// 錯誤訊息不含連線字串，免得密碼進紀錄。
			if errors.Is(openCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return Storage{}, fmt.Errorf("資料庫連不上：%s 內沒有完成連線與遷移（主機 %s）；檢查位址、網路與防火牆，或調整 database.connect_timeout: %w",
					timeout, dbHost(cfg.Database.URL), err)
			}
			return Storage{}, fmt.Errorf("開啟資料庫失敗: %w", err)
		}
		sessions, err := repo.Sessions([]byte(cfg.Auth.SessionKey), store.WithSessionLogger(logger))
		if err != nil {
			repo.Close()
			return Storage{}, fmt.Errorf("工作階段儲存: %w", err)
		}
		links, err := repo.Links([]byte(cfg.Auth.SessionKey), store.WithSessionLogger(logger))
		if err != nil {
			repo.Close()
			return Storage{}, fmt.Errorf("帳號連結儲存: %w", err)
		}
		tickets, daily, overview, err := openTracker(ctx, flow, repo.Tracker())
		if err != nil {
			repo.Close()
			return Storage{}, err
		}
		logger.Info("儲存：PostgreSQL（知識庫與工作階段共用同一個連線池）")
		return Storage{Library: knowledge.NewLibrary(repo), Sessions: sessions, Links: links, Tracker: tickets, Overview: overview, Daily: daily, Close: repo.Close}, nil
	case StorageMemory:
		if cfg.Database.URL != "" {
			return Storage{}, errors.New("storage: memory 不能設 database.url")
		}
		if cfg.Auth.SessionKey != "" {
			return Storage{}, errors.New("storage: memory 不能設工作階段金鑰")
		}
	default:
		return Storage{}, fmt.Errorf("storage 必須是 %s 或 %s，實際為 %q", StorageMemory, StoragePostgres, cfg.Storage)
	}
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	logger.Warn("儲存：記憶體（重啟後資料與登入全部消失，只供開發與測試）")
	if cfg.Seed != "" {
		n, err := ApplySeed(ctx, lib, cfg.Seed)
		if err != nil {
			return Storage{}, fmt.Errorf("套用 seed %s 失敗: %w", cfg.Seed, err)
		}
		logger.Warn("已套用開發用 seed", "file", cfg.Seed, "events", n)
	}
	tickets, daily, overview, err := openTracker(ctx, flow, tracker.NewMemory())
	if err != nil {
		return Storage{}, err
	}
	return Storage{Library: lib, Sessions: auth.NewMemoryStore(), Links: auth.NewMemoryLinks(), Tracker: tickets, Overview: overview, Daily: daily, Close: func() {}}, nil
}

// SeedRecorder 是 seed 檔所有收錄的收錄者：種子資料不是哪個人收錄的，事後查得到它是種子。
var SeedRecorder = knowledge.Recorder{Subject: "seed", Name: "種子資料"}

// dbHost 是連線字串裡的「主機:埠」，給紀錄與錯誤訊息用；解析不了就寫「（無法解析）」，不把整串字串帶出去。
func dbHost(dsn string) string {
	cfg, err := store.PoolConfig(dsn)
	if err != nil {
		return "（無法解析）"
	}
	return net.JoinHostPort(cfg.ConnConfig.Host, strconv.Itoa(int(cfg.ConnConfig.Port)))
}

// seedEvent 是 seed 檔的一行，格式同 testdata/demo.json。File 相對於 seed 檔所在的目錄。
type seedEvent struct {
	ID, Action                                                       string
	Epoch                                                            uint64
	Title, Author, Group, Source, SharedBy, Channel, Date, URL, File string
}

// ApplySeed 逐筆用 Apply 套用 seed 檔，回傳筆數。任何一筆被拒絕就整個失敗（啟動中止）。
// 檔案路徑限制在 seed 檔所在目錄之下。
func ApplySeed(ctx context.Context, lib knowledge.Library, path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var events []seedEvent
	if err := dec.Decode(&events); err != nil {
		return 0, err
	}
	if len(events) == 0 || dec.Decode(new(any)) != io.EOF {
		return 0, errors.New("expected one nonempty array")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	defer root.Close()
	for i, e := range events {
		c := knowledge.Change{Doc: e.ID, Action: knowledge.Action(e.Action), Epoch: e.Epoch, At: time.Now().UTC(), Recorder: SeedRecorder}
		if c.Action == knowledge.Capture {
			v, err := readSeedFile(root, e.File)
			if err != nil {
				return 0, fmt.Errorf("event %d: %w", i+1, err)
			}
			c.Title, c.Author, c.Name, c.Raw, c.Text = e.Title, e.Author, v.Name, v.Raw, v.Text
			c.Sharing = knowledge.Sharing{Group: e.Group, Source: e.Source, Channel: e.Channel,
				SharedBy: e.SharedBy, SharedOn: e.Date, URL: e.URL}
		}
		if err := lib.Apply(ctx, c); err != nil {
			return 0, fmt.Errorf("event %d: %w", i+1, err)
		}
	}
	return len(events), nil
}

func readSeedFile(root *os.Root, name string) (knowledge.Version, error) {
	f, err := root.Open(name)
	if err != nil {
		return knowledge.Version{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return knowledge.Version{}, errors.New("expected a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, knowledge.MaxBytes+1))
	if err != nil {
		return knowledge.Version{}, err
	}
	return knowledge.Extract(name, raw)
}
