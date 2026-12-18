// 指令 serverdb 在既有的 PostgreSQL 伺服器上建立或刪除一個檢查用的資料庫，
// 給 tools/checks/server.mjs 用：伺服器檢查有自己的資料庫，不和儲存層的測試共用，
// 而 CI 只提供一個資料庫伺服器的連線字串。
//
//	serverdb create <名稱>   建立並印出指向新資料庫的連線字串
//	serverdb drop   <名稱>   刪除
//
// 伺服器的連線字串從環境變數 SERVERDB_DSN 讀（含密碼，不放在命令列讓別的行程看到）。
package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var safeName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

func main() {
	dsn := os.Getenv("SERVERDB_DSN")
	if len(os.Args) != 3 || dsn == "" {
		fmt.Fprintln(os.Stderr, "用法：SERVERDB_DSN=<dsn> serverdb create|drop <名稱>")
		os.Exit(2)
	}
	if err := run(os.Args[1], dsn, os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "serverdb:", err)
		os.Exit(1)
	}
}

func run(action, dsn, name string) error {
	if !safeName.MatchString(name) {
		return fmt.Errorf("資料庫名稱不合規則: %q", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("連不上資料庫伺服器: %w", err)
	}
	defer conn.Close(ctx)
	quoted := pgx.Identifier{name}.Sanitize()
	switch action {
	case "create":
		// 殘留的同名資料庫（上次檢查被中斷）先刪掉，才是乾淨的起點。
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
			return err
		}
		u, err := url.Parse(dsn)
		if err != nil {
			return err
		}
		u.Path = "/" + name
		fmt.Println(u.String())
	case "drop":
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
			return err
		}
	default:
		return fmt.Errorf("不認得的動作 %q", action)
	}
	return nil
}
