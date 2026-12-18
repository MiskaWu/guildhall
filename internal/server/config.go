// Package server 是 Guildhall 的 HTTP 服務：路由、中介層、靜態檔。
package server

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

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
	// Storage 一定要明寫：memory（重啟後資料全部消失，只給本機開發與測試）或 postgres（要設 database.url）。
	// 公開網站（public_url 不是本機）只准 postgres。
	Storage  string   `yaml:"storage"`
	Database Database `yaml:"database"`
	// Seed 是一個來源事件的 JSON 檔（格式同 testdata/demo.json），啟動時用 Apply 套用到記憶體儲存。
	// 只給開發與端對端測試用；只能和 storage: memory 一起用。
	Seed string `yaml:"seed"`
}

// 儲存的兩種選擇。
const (
	StorageMemory   = "memory"
	StoragePostgres = "postgres"
)

// knownDevClientSecrets 是 repo 裡公開的開發用 client secret（deploy/dev 的設定與 cmd/devidp 的預設）。
// 它出現在任何公開網站的設定裡都是錯的；測試會確認這份清單涵蓋 devidp 的預設值。
var knownDevClientSecrets = []string{"dev-only-client-secret-not-a-real-secret"}

// GroupName 是一個群組的 ID（身分提供者發的值）與給人看的名稱。
type GroupName struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

// Database 是 storage: postgres 時的連線設定。
type Database struct {
	URL string `yaml:"url"`
	// ConnectTimeout 是啟動時連上資料庫並完成遷移的時間上限（例如 30s）；超過就拒絕啟動。沒寫是 30 秒。
	// 位址連不上或對方不回應時，沒有上限的話伺服器會一直卡住、什麼紀錄都沒有。
	ConnectTimeout time.Duration `yaml:"connect_timeout"`
}

// DefaultConnectTimeout 是 database.connect_timeout 沒寫時的上限。
const DefaultConnectTimeout = 30 * time.Second

// Branding 是品牌設定。顏色只有主色與強調色（契約 Branding.colors），其他顏色（含深色模式）由前端推導並保證對比；
// 所以設定檔不收別的鍵，也不收別的格式。
type Branding struct {
	Name string `yaml:"name"`
	// LogoFile 是部署者提供的標誌圖檔（png、svg、webp、jpg），由本站送出；沒設就沒有標誌。
	LogoFile string `yaml:"logo_file"`
	// LogoURL 已經移除：只用來認出舊設定、給明確的錯誤。頁面只載入本站的圖片，外部網址會被擋成空白。
	LogoURL  *string     `yaml:"logo_url"`
	Colors   BrandColors `yaml:"colors"`
	HomeText string      `yaml:"home_text"`

	logo *logoAsset // ParseConfig 讀進來、檢查過的 LogoFile
}

// BrandColors 是 #RRGGBB；沒設的不送出。
type BrandColors struct {
	Primary string `yaml:"primary"`
	Accent  string `yaml:"accent"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (c BrandColors) check() error {
	for name, v := range map[string]string{"primary": c.Primary, "accent": c.Accent} {
		if v != "" && !hexColor.MatchString(v) {
			return fmt.Errorf("branding.colors.%s 必須是 #RRGGBB（實際為 %q）", name, v)
		}
	}
	return nil
}

// present 是線上格式：只含有設的顏色。
func (c BrandColors) present() map[string]string {
	out := map[string]string{}
	if c.Primary != "" {
		out["primary"] = c.Primary
	}
	if c.Accent != "" {
		out["accent"] = c.Accent
	}
	return out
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
		// 和 storage 一樣不給預設：沒寫就聽所有網卡（:8080）太容易在不知情時把服務開到整個網路。
		return Config{}, errors.New("listen 必須明寫，例如 127.0.0.1:8080（只聽本機）或 :8080（所有網卡）")
	}
	if c.WebDir == "" {
		c.WebDir = "web/dist"
	}
	if c.Branding.Name == "" {
		c.Branding.Name = "Guildhall"
	}
	origin, local, err := publicOrigin(c.PublicURL)
	if err != nil {
		return Config{}, fmt.Errorf("設定 public_url: %w", err)
	}
	if err := c.checkStorage(local); err != nil {
		return Config{}, err
	}
	if c.Database.ConnectTimeout < 0 {
		return Config{}, errors.New("database.connect_timeout 不能是負的")
	}
	if c.Database.ConnectTimeout == 0 {
		c.Database.ConnectTimeout = DefaultConnectTimeout
	}
	if err := c.Branding.Colors.check(); err != nil {
		return Config{}, err
	}
	if c.Branding.LogoURL != nil {
		return Config{}, errors.New("branding.logo_url 已移除：頁面只載入本站的圖片，外部網址會被擋成空白；改用 branding.logo_file 指向圖檔（png、svg、webp、jpg），由本站送出")
	}
	if c.Branding.LogoFile != "" {
		logo, err := loadLogo(c.Branding.LogoFile)
		if err != nil {
			return Config{}, err
		}
		c.Branding.logo = logo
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
	if err := c.checkAuth(local); err != nil {
		return Config{}, err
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

// checkStorage 檢查儲存選擇：明寫、與 database.url、seed 搭得起來，公開網站不准用記憶體。
func (c Config) checkStorage(local bool) error {
	switch c.Storage {
	case StorageMemory:
		if c.Database.URL != "" {
			return fmt.Errorf("storage 是 memory，卻設了 database.url：要用資料庫就寫 storage: postgres，要用記憶體就拿掉 database.url")
		}
		if !local {
			return fmt.Errorf("public_url 不是本機，storage 不能是 memory：記憶體儲存重啟後資料全部消失，請用 storage: postgres 並設 database.url")
		}
	case StoragePostgres:
		if c.Database.URL == "" {
			return fmt.Errorf("storage 是 postgres，必須設 database.url")
		}
		if c.Seed != "" {
			return fmt.Errorf("storage 是 postgres 時不能設 seed：seed 只給記憶體儲存的開發與測試用，絕不能灌進正式資料庫")
		}
	case "":
		return fmt.Errorf("必須明寫 storage: memory 或 storage: postgres（沒寫時默默用記憶體，重啟後資料全沒）")
	default:
		return fmt.Errorf("storage 只能是 memory 或 postgres，實際為 %q", c.Storage)
	}
	return nil
}

// resolveSecret 把 client secret 從三種來源（設定檔本身、環境變數、檔案）擇一讀出來。
func (c *Config) resolveSecret() (inline bool, err error) {
	a := &c.Auth
	n := 0
	for _, set := range []bool{a.ClientSecret != "", a.ClientSecretEnv != "", a.ClientSecretFile != ""} {
		if set {
			n++
		}
	}
	if n > 1 {
		return false, fmt.Errorf("auth.client_secret、client_secret_env、client_secret_file 只能設一個")
	}
	switch {
	case a.ClientSecretEnv != "":
		v, ok := os.LookupEnv(a.ClientSecretEnv)
		if !ok || strings.TrimSpace(v) == "" {
			return false, fmt.Errorf("auth.client_secret_env 指的環境變數 %s 沒有設或是空的", a.ClientSecretEnv)
		}
		a.ClientSecret = strings.TrimSpace(v)
	case a.ClientSecretFile != "":
		raw, err := os.ReadFile(a.ClientSecretFile)
		if err != nil {
			return false, fmt.Errorf("讀不到 auth.client_secret_file: %w", err)
		}
		if strings.TrimSpace(string(raw)) == "" {
			return false, fmt.Errorf("auth.client_secret_file %s 是空的", a.ClientSecretFile)
		}
		a.ClientSecret = strings.TrimSpace(string(raw))
	default:
		return a.ClientSecret != "", nil
	}
	return false, nil
}

// checkAuth 檢查登入設定中「設錯了也能啟動、卻不安全」的部分；必填欄位由 auth.Config.Validate 管。
func (c *Config) checkAuth(local bool) error {
	inline, err := c.resolveSecret()
	if err != nil {
		return err
	}
	if !local {
		if inline {
			return fmt.Errorf("public_url 不是本機時，client secret 不能寫在設定檔裡：改用 auth.client_secret_env 或 auth.client_secret_file")
		}
		if slices.Contains(knownDevClientSecrets, c.Auth.ClientSecret) {
			return fmt.Errorf("auth 的 client secret 是 repo 裡公開的開發用值，不能用在公開網站")
		}
	}
	if c.Auth.Issuer != "" {
		u, err := url.Parse(c.Auth.Issuer)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return fmt.Errorf("auth.issuer 必須是 http(s) 網址，實際為 %q", c.Auth.Issuer)
		}
		if u.Scheme != "https" && !isLocalHost(u.Hostname()) {
			return fmt.Errorf("auth.issuer 不是本機，必須用 https（實際為 %q）：http 的登入服務會讓授權碼與 token 明文經過網路", c.Auth.Issuer)
		}
	}
	return c.Auth.CheckLoginStateKey()
}

// isLocalHost 判斷主機名稱是不是本機：localhost 或迴路位址。
func isLocalHost(host string) bool {
	host = strings.ToLower(host) // 主機名稱不分大小寫
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// publicOrigin 嚴格解析 public_url：只收 scheme://主機[:非預設埠]，不准有路徑、查詢、片段與帳密。
// 瀏覽器送的 Origin 不會帶預設埠，也不會帶路徑；寫成那樣只會讓所有寫入都被當成跨站而拒絕。
// 公開網站（主機不是本機）還必須是 https。回傳 Origin 的樣子與是不是本機。
func publicOrigin(publicURL string) (origin string, local bool, err error) {
	u, perr := url.Parse(publicURL)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false, fmt.Errorf("必須是 http(s)://主機[:埠] 形式，實際為 %q", publicURL)
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", false, fmt.Errorf("只能是 scheme://主機[:埠]，不能有路徑、查詢、片段或帳密（實際為 %q）；網站必須掛在根路徑", publicURL)
	}
	if p := u.Port(); (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80") {
		return "", false, fmt.Errorf("不要寫預設埠 :%s（瀏覽器的 Origin 不帶預設埠，寫了所有寫入都會被拒絕）：%q", p, publicURL)
	}
	local = isLocalHost(u.Hostname())
	if !local && u.Scheme != "https" {
		return "", false, fmt.Errorf("不是本機的網站必須用 https（實際為 %q）", publicURL)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), local, nil
}

// OriginOf 從公開網址取出 Origin 標頭會長的樣子（scheme://host[:port]）。規則同 publicOrigin。
func OriginOf(publicURL string) (string, error) {
	origin, _, err := publicOrigin(publicURL)
	return origin, err
}
