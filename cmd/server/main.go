// 指令 server 啟動 Guildhall 的 HTTP 服務。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/server"
)

// version 由建置時的 -ldflags "-X main.version=v1.2.3" 注入；沒注入時改讀建置資訊。
var version = ""

func main() {
	configPath := flag.String("config", "", "YAML 設定檔路徑（必填）")
	revokeSubject := flag.String("revoke-subject", "", "不啟動伺服器：強制登出這個 subject（刪掉他所有的工作階段與帳號連結），印出各刪了幾個後結束（只能用在 storage: postgres）")
	check := flag.Bool("healthcheck", false, "不啟動伺服器：向設定檔 listen 的位址要 /healthz，健康就印 ok 並以 0 結束，否則以非 0 結束（給容器的健康檢查用）")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	var err error
	if *check {
		err = healthcheck(*configPath, os.Stdout)
	} else if *revokeSubject != "" || flagSet("revoke-subject") {
		err = revoke(*configPath, *revokeSubject, logger, os.Stdout)
	} else {
		err = run(*configPath, logger)
	}
	if err != nil {
		logger.Error("server 結束", "err", err)
		os.Exit(1)
	}
}

// flagSet 回報命令列有沒有明寫這個旗標（包括寫了卻是空值：-revoke-subject "" 要報錯，不能當成沒寫而啟動伺服器）。
func flagSet(name string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

// revoke 強制某個人登出：刪掉他在資料庫裡所有的工作階段與帳號連結（連結讓機器人能代表他做事），印出各刪了幾個。
// 工作階段只有 storage: postgres 時才在資料庫裡，多台伺服器共用的就是這一份，所以刪完之後每一台下一個請求都是 401。
// 記憶體儲存的工作階段在執行中的伺服器行程裡，這個命令是另一個行程，碰不到，所以直接拒絕，不假裝做了。
func revoke(configPath, subject string, logger *slog.Logger, out io.Writer) error {
	if configPath == "" {
		return errors.New("必須用 -config 指定設定檔")
	}
	if strings.TrimSpace(subject) == "" {
		return errors.New("-revoke-subject 需要一個 subject（身分提供者發的使用者 ID，登入後的 /api/me 看得到）")
	}
	cfg, err := server.LoadConfig(configPath)
	if err != nil {
		return err
	}
	if cfg.Storage != server.StoragePostgres {
		return errors.New("-revoke-subject 只能用在 storage: postgres：記憶體儲存的工作階段在執行中的伺服器行程裡，這個命令碰不到；" +
			"要讓人立刻登出，只能重啟伺服器（所有人都會登出）")
	}
	cfg.Tracker = nil // 用不到工單；它的流程檔有問題時也要登出得了
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	storage, err := server.OpenStorage(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer storage.Close()
	svc, err := auth.New(cfg.Auth, storage.Sessions, auth.WithLogger(logger), auth.WithLinks(storage.Links))
	if err != nil {
		return err
	}
	sessions, links, err := svc.RevokeSubject(ctx, subject)
	if err != nil {
		return fmt.Errorf("強制登出沒有全部完成（刪了 %d 個工作階段、%d 個帳號連結），請再執行一次: %w", sessions, links, err)
	}
	fmt.Fprintf(out, "已刪除 %d 個工作階段、%d 個帳號連結（subject %s）\n", sessions, links, subject)
	return nil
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
	return serve(ctx, cfg, logger, outside{})
}

// serve 跑到 ctx 結束為止。
func serve(ctx context.Context, cfg server.Config, logger *slog.Logger, out outside) error {
	storage, err := server.OpenStorage(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer storage.Close()
	opts := []auth.Option{auth.WithLogger(logger)}
	if cfg.Discord != nil {
		opts = append(opts, auth.WithLinks(storage.Links))
	}
	authSvc, err := auth.New(cfg.Auth, storage.Sessions, opts...)
	if err != nil {
		return err
	}
	v := buildVersion()
	app := server.New(cfg, authSvc, storage.Library, v, logger)
	app.FetchGoogle(out.google)
	if storage.Tracker != nil {
		app.UseTracker(storage.Tracker)
		app.UseOverview(storage.Overview)
		app.UseDaily(storage.Daily)
	}
	if cfg.Discord != nil {
		// 比資料庫先停：進行中的收錄還要寫資料庫。
		defer startDiscord(ctx, cfg.Discord, app, authSvc, storage.Library, logger, out)()
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ln := out.listen
	if ln == nil {
		if ln, err = net.Listen("tcp", cfg.Listen); err != nil {
			return err
		}
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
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
