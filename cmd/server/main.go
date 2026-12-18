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
	authSvc, err := auth.New(cfg.Auth, auth.NewMemoryStore(), auth.WithLogger(logger))
	if err != nil {
		return err
	}
	v := buildVersion()
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           server.New(cfg, authSvc, v, logger).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("server 啟動", "listen", cfg.Listen, "version", v)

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
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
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
