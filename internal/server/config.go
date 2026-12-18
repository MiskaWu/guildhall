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
	AdminGroups []string `yaml:"admin_groups"`
	// Groups 由部署決定群組的顯示名稱；沒列在這裡的群組，畫面上的名稱就是它的 ID。
	// 對照只在伺服器這一層做，領域層與上傳、篩選一律只用 ID。
	Groups   []GroupName `yaml:"groups"`
	Branding Branding    `yaml:"branding"`
	Auth     auth.Config `yaml:"auth"`
	Database Database    `yaml:"database"`
	// Seed 是一個來源事件的 JSON 檔（格式同 testdata/demo.json），啟動時用 Apply 套用到記憶體儲存。
	// 只給開發與端對端測試用；與 database.url 同時設定會拒絕啟動。
	Seed string `yaml:"seed"`
}

// GroupName 是一個群組的 ID（身分提供者發的值）與給人看的名稱。
type GroupName struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

// Database 設定儲存。沒有 url 時用記憶體儲存，重啟後資料全部消失。
type Database struct {
	URL string `yaml:"url"`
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
	if c.Database.URL != "" && c.Seed != "" {
		return Config{}, fmt.Errorf("database.url 與 seed 不能同時設定：seed 只給記憶體儲存的開發與測試用，絕不能灌進正式資料庫")
	}
	seen := map[string]bool{}
	for i, g := range c.Groups {
		switch {
		case g.ID == "" || g.Name == "":
			return Config{}, fmt.Errorf("groups[%d]：id 與 name 都要填", i)
		case seen[g.ID]:
			return Config{}, fmt.Errorf("groups：id %q 重複", g.ID)
		}
		seen[g.ID] = true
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
