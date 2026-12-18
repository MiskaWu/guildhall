// 指令 server 啟動 Guildhall 的 HTTP 服務。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"syscall"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/server"
)

// version 由建置時的 -ldflags "-X main.version=v1.2.3" 注入；沒注入時改讀建置資訊。
var version = ""

func main() {
	configPath := flag.String("config", "", "YAML 設定檔路徑（必填）")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*configPath, logger); err != nil {
		logger.Error("server 結束", "err", err)
		os.Exit(1)
	}
}

func run(configPath string, logger *slog.Logger) error {
	if configPath == "" {
		return errors.New("必須用 -config 指定設定檔")
	}
	cfg, err := server.LoadConfig(configPath)
	if err != nil {
		return err
	}
	// 登入設定缺東西要馬上說，不必等資料庫連上（連不上時最久等 database.connect_timeout）。
	if err := cfg.Auth.WithDefaults().Validate(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	storage, err := server.OpenStorage(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer storage.Close()
	authSvc, err := auth.New(cfg.Auth, storage.Sessions, auth.WithLogger(logger))
	if err != nil {
		return err
	}
	v := buildVersion()
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           server.New(cfg, authSvc, storage.Library, v, logger).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("server 啟動", "listen", cfg.Listen, "version", v, "admin_groups", cfg.AdminGroups)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	logger.Info("收到停止訊號，關閉中")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("關閉失敗: %w", err)
	}
	return nil
}

func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	return versionFrom(version, info, ok)
}

// pseudo 是沒有 tag 時 Go 蓋進執行檔的版本（v0.0.0-時間-提交編號，可能帶 +dirty）。
var pseudo = regexp.MustCompile(`^v\d+\.\d+\.\d+-(?:0\.)?\d{14}-([0-9a-f]{12})(\+dirty)?$`)

// versionFrom 決定 /healthz 回報的版本：建置時 -ldflags 指定的最優先；
// 其次是 git tag（go build 會把它蓋成 v1.2.3）；沒有 tag 就是 dev-<提交編號前 12 碼>，有未提交的修改加 -dirty；
// 什麼都沒有（例如 go run、沒有 .git）是 dev。
func versionFrom(ldflags string, info *debug.BuildInfo, ok bool) string {
	if ldflags != "" {
		return ldflags
	}
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		if m := pseudo.FindStringSubmatch(v); m != nil {
			return "dev-" + m[1] + map[bool]string{true: "-dirty", false: ""}[m[2] != ""]
		}
		return v
	}
	rev, dirty := "", ""
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return "dev-" + rev + dirty
}
