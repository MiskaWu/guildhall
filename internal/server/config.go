// Package server 是 Guildhall 的 HTTP 服務：路由、中介層、靜態檔。
package server

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"guildhall/internal/auth"
)

// Config 是整份設定檔。品牌與登入都由部署設定決定，repo 內不放任何組織的資料。
type Config struct {
	Listen string `yaml:"listen"`
	// PublicURL 是使用者在瀏覽器看到的網址（含 scheme 與主機），改狀態請求的 Origin 要與它一致，
	// 登入回呼網址也預設由它推出。
	PublicURL string `yaml:"public_url"`
	WebDir    string `yaml:"web_dir"`
	// AdminGroups 列出管理者群組；觀看者屬於其中任一個，GET /api/me 的 admin 就是 true。
	AdminGroups []string    `yaml:"admin_groups"`
	Branding    Branding    `yaml:"branding"`
	Auth        auth.Config `yaml:"auth"`
}

// Branding 是品牌設定。Colors 的鍵是 CSS 自訂屬性名（不含開頭的 --），例如 accent。
type Branding struct {
	Name     string            `yaml:"name"`
	LogoURL  string            `yaml:"logo_url"`
	Colors   map[string]string `yaml:"colors"`
	HomeText string            `yaml:"home_text"`
}

// LoadConfig 讀 YAML 設定檔。未知的欄位視為錯誤，免得打錯字被默默忽略。
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return ParseConfig(raw)
}

func ParseConfig(raw []byte) (Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("設定檔格式錯誤: %w", err)
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.WebDir == "" {
		c.WebDir = "web/dist"
	}
	if c.Branding.Name == "" {
		c.Branding.Name = "Guildhall"
	}
	origin, err := OriginOf(c.PublicURL)
	if err != nil {
		return Config{}, fmt.Errorf("設定 public_url: %w", err)
	}
	if c.Auth.RedirectURL == "" {
		c.Auth.RedirectURL = origin + "/auth/callback"
	}
	// cookie 的 Secure：沒寫就跟著 public_url 的 scheme。https 的網站不准關掉，
	// 否則工作階段 cookie 會在任何一次 http 請求中明文外送。
	https := strings.HasPrefix(origin, "https://")
	switch explicit := c.Auth.CookieSecure; {
	case explicit == nil:
		c.Auth.Secure = https
	case !*explicit && https:
		return Config{}, fmt.Errorf("public_url 是 https，auth.cookie_secure 不能設成 false")
	default:
		c.Auth.Secure = *explicit
	}
	return c, nil
}

// OriginOf 從公開網址取出 Origin 標頭會長的樣子（scheme://host[:port]）。
func OriginOf(publicURL string) (string, error) {
	u, err := url.Parse(publicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("必須是 http(s)://主機[:埠] 形式，實際為 %q", publicURL)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
