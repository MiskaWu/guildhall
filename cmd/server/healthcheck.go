package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"go.yaml.in/yaml/v3"
)

// healthcheck 是容器的健康檢查：向「同一份設定檔裡 listen 的位址」要 /healthz，回 200 加 {"status":"ok"} 才算健康。
// 最終映像只有這個執行檔（沒有 shell、curl），所以檢查由執行檔自己做。它只讀 listen，不載入整份設定，
// 也就不需要金鑰的環境變數，不會因為設定的其他部分而誤判。
func healthcheck(configPath string, out io.Writer) error {
	if configPath == "" {
		return errors.New("必須用 -config 指定設定檔")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	var c struct {
		Listen string `yaml:"listen"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("設定檔不是合法的 YAML: %w", err)
	}
	url, err := healthURL(c.Listen)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("連不上 %s: %w", url, err)
	}
	defer resp.Body.Close()
	var body struct{ Status string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&body); err != nil || resp.StatusCode != http.StatusOK || body.Status != "ok" {
		return fmt.Errorf("%s 不健康：HTTP %d，狀態 %q", url, resp.StatusCode, body.Status)
	}
	fmt.Fprintln(out, "ok")
	return nil
}

// healthURL 把 listen（可能是 0.0.0.0:8080、[::]:8080、:8080）換成本機可以連的 /healthz 網址。
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("設定檔的 listen %q 不是 主機:埠: %w", listen, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}
