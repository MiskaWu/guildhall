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
	"guildhall/internal/discord"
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
	// Discord 有寫這一段，伺服器才會連上 Discord 開放右鍵收錄；沒寫就不連，也沒有連結帳號的頁面。
	Discord *Discord `yaml:"discord"`
	// Tracker 有寫這一段才開 Team Tracker（工單）；沒寫就沒有它的路由，選單也不出現。
	Tracker *Tracker `yaml:"tracker"`
	// Slides 有寫這一段，簡報才看得到畫面；沒寫就只逐張顯示文字。
	Slides *Slides `yaml:"slides"`
}

// Slides 是簡報預覽的設定。
type Slides struct {
	// ConverterURL 是轉檔服務（Gotenberg）的位址，例如 http://converter:3000。它收得到簡報的原檔，只能放在自己的內部網路。
	ConverterURL string `yaml:"converter_url"`
}

func (s *Slides) validate() error {
	u, err := url.Parse(s.ConverterURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		// 不印出值：寫錯的網址裡可能有密碼。
		return errors.New("slides.converter_url 要寫轉檔服務的位址，例如 http://converter:3000（不帶帳號密碼與參數）；不開簡報預覽就整段拿掉")
	}
	return nil
}

// Discord 是右鍵收錄的設定。
type Discord struct {
	// 機器人權杖，三種提供方式只能設一個；拿到它的人就能冒充機器人，所以公開網站只准 token_env 與 token_file。
	Token     string `yaml:"token"`
	TokenEnv  string `yaml:"token_env"`
	TokenFile string `yaml:"token_file"`

	discord.Config `yaml:",inline"`

	// Rules 是檢查過的頻道與時區，由 ParseConfig 填。
	Rules *discord.Rules `yaml:"-"`
}

// resolve 讀出權杖並檢查頻道；錯誤訊息不含權杖。
func (d *Discord) resolve(local bool) error {
	token, inline, err := resolveSource("discord", "token", d.Token, d.TokenEnv, d.TokenFile)
	switch {
	case err != nil:
		return err
	case token == "":
		return errors.New("有 discord 這一段就要給機器人權杖：discord.token_file（檔案路徑）或 discord.token_env（環境變數名稱）；不開放從 Discord 收錄就整段拿掉")
	case inline && !local:
		return errors.New("public_url 不是本機時，機器人權杖不能寫在設定檔裡：改用 discord.token_env 或 discord.token_file")
	case strings.ContainsAny(token, " \t\r\n"):
		return errors.New("discord 的機器人權杖中間有空白：只放權杖本身，不要帶 Bot 前綴或其他文字")
	case len(d.Channels) == 0:
		return errors.New("discord.channels 至少要列一個頻道，否則哪裡都不能收錄")
	}
	d.Token = token
	d.Rules, err = d.Config.Rules()
	return err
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
	// URL 是連線網址（postgres://使用者@主機:埠/資料庫?sslmode=…）。密碼有三種提供方式、只能設一個：
	// 寫在 URL 裡（只給本機開發）、password（直接寫，只給本機開發）、password_env（環境變數名稱）、password_file（檔案路徑，結尾的換行不算）。
	// 用後面三種時 URL 不帶密碼，解析設定時把讀到的密碼組進 URL（特殊字元會正確跳脫）。公開網站只准 password_env 與 password_file。
	URL          string `yaml:"url"`
	Password     string `yaml:"password"`
	PasswordEnv  string `yaml:"password_env"`
	PasswordFile string `yaml:"password_file"`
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
	if err := c.resolveDatabase(local); err != nil {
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
	if c.Discord != nil {
		if err := c.Discord.resolve(local); err != nil {
			return Config{}, err
		}
	}
	if c.Tracker != nil {
		if err := c.Tracker.validate(); err != nil {
			return Config{}, err
		}
	}
	if c.Slides != nil {
		if err := c.Slides.validate(); err != nil {
			return Config{}, err
		}
	}
	if err := checkRedirectURL(c.Auth.RedirectURL, origin, local); err != nil {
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

// resolveSource 把一個祕密值從三種來源（設定檔本身、環境變數、檔案）擇一讀出來。
// section 與 field 是設定鍵的路徑（例如 auth 與 client_secret），三種來源的鍵就是 section.field、section.field_env、section.field_file。
// 回傳讀到的值（結尾的換行與空白不算），以及它是不是直接寫在設定檔裡；三個都沒設就回空字串。
func resolveSource(section, field, inline, env, file string) (value string, wasInline bool, err error) {
	key := section + "." + field
	n := 0
	for _, set := range []bool{inline != "", env != "", file != ""} {
		if set {
			n++
		}
	}
	if n > 1 {
		return "", false, fmt.Errorf("%[1]s、%[2]s_env、%[2]s_file 只能設一個", key, field)
	}
	switch {
	case env != "":
		v, ok := os.LookupEnv(env)
		if !ok || strings.TrimSpace(v) == "" {
			return "", false, fmt.Errorf("%s_env 指的環境變數 %s 沒有設或是空的", key, env)
		}
		return strings.TrimSpace(v), false, nil
	case file != "":
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", false, fmt.Errorf("讀不到 %s_file: %w", key, err)
		}
		if strings.TrimSpace(string(raw)) == "" {
			return "", false, fmt.Errorf("%s_file %s 是空的", key, file)
		}
		return strings.TrimSpace(string(raw)), false, nil
	}
	return inline, inline != "", nil
}

// dbURLHasPassword 判斷連線字串裡有沒有帶密碼：postgres:// 網址看使用者資訊與 password 參數，
// 其他格式（鍵值式）看有沒有 password=。
func dbURLHasPassword(raw string) bool {
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		if u.User != nil {
			if _, ok := u.User.Password(); ok {
				return true
			}
		}
		return u.Query().Has("password")
	}
	return strings.Contains(strings.ToLower(raw), "password=")
}

// resolveDatabase 處理資料庫密碼：三種來源擇一，公開網站不准寫在設定檔（含寫在 database.url 裡），
// 讀到的密碼組進 database.url。錯誤訊息不含連線網址（它可能帶密碼）。memory 不能設密碼（沒有資料庫可連）。
func (c *Config) resolveDatabase(local bool) error {
	d := &c.Database
	written := d.Password != "" || d.PasswordEnv != "" || d.PasswordFile != ""
	if c.Storage == StorageMemory {
		if written {
			return errors.New("storage 是 memory，卻設了資料庫密碼（database.password、password_env 或 password_file）：記憶體儲存沒有資料庫可連")
		}
		return nil
	}
	pw, inline, err := resolveSource("database", "password", d.Password, d.PasswordEnv, d.PasswordFile)
	if err != nil {
		return err
	}
	embedded := dbURLHasPassword(d.URL)
	if !local {
		if inline {
			return errors.New("public_url 不是本機時，資料庫密碼不能寫在設定檔裡：改用 database.password_env 或 database.password_file")
		}
		if embedded {
			return errors.New("public_url 不是本機時，database.url 裡不能帶密碼：拿掉它，改用 database.password_env 或 database.password_file")
		}
	}
	if pw == "" {
		return nil
	}
	if embedded {
		return errors.New("資料庫密碼只能擇一：database.url 裡已經帶了密碼，又設了 database.password、password_env 或 password_file")
	}
	u, err := url.Parse(d.URL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("用 database.password、password_env 或 password_file 提供密碼時，database.url 必須是 postgres://使用者@主機/資料庫 這種網址")
	}
	if u.User == nil || u.User.Username() == "" {
		return errors.New("database.url 要含使用者名稱（postgres://使用者@主機/資料庫），密碼才組得進去")
	}
	u.User = url.UserPassword(u.User.Username(), pw)
	d.URL = u.String()
	return nil
}

// resolveSecret 把 client secret 讀出來填進 Auth.ClientSecret。
func (c *Config) resolveSecret() (inline bool, err error) {
	a := &c.Auth
	a.ClientSecret, inline, err = resolveSource("auth", "client_secret", a.ClientSecret, a.ClientSecretEnv, a.ClientSecretFile)
	return inline, err
}

// checkSessionKey 檢查工作階段金鑰：postgres 必填且要夠長、不能和 login_state_key 相同、公開網站不能寫在設定檔；
// memory 不能寫（寫了代表以為工作階段會存進資料庫，其實重啟就全沒）。讀到的值填進 Auth.SessionKey。
func (c *Config) checkSessionKey(local bool) error {
	a := &c.Auth
	written := a.SessionKey != "" || a.SessionKeyEnv != "" || a.SessionKeyFile != ""
	if c.Storage == StorageMemory {
		if written {
			return errors.New("storage 是 memory，卻設了工作階段金鑰（auth.session_key、session_key_env 或 session_key_file）：記憶體儲存的工作階段重啟就消失，用不到金鑰；要存進資料庫就寫 storage: postgres，要用記憶體就拿掉金鑰")
		}
		return nil
	}
	if !written {
		return errors.New("storage 是 postgres，必須設工作階段金鑰：auth.session_key_env（環境變數名稱）或 auth.session_key_file（檔案路徑），本機開發可直接寫 auth.session_key；請用隨機產生的值，例如 openssl rand -base64 32；多台伺服器共用同一個資料庫時，每台的金鑰要一致")
	}
	key, inline, err := resolveSource("auth", "session_key", a.SessionKey, a.SessionKeyEnv, a.SessionKeyFile)
	if err != nil {
		return err
	}
	a.SessionKey = key
	if inline && !local {
		return errors.New("public_url 不是本機時，工作階段金鑰不能寫在設定檔裡：改用 auth.session_key_env 或 auth.session_key_file")
	}
	if len(key) < auth.MinSessionKey {
		return fmt.Errorf("auth.session_key 太短（%d 個位元組），至少要 %d 個；請用隨機產生的值，例如 openssl rand -base64 32", len(key), auth.MinSessionKey)
	}
	if key == a.LoginStateKey {
		return errors.New("auth.session_key 不能和 auth.login_state_key 相同：兩把金鑰各管各的，其中一把外洩時不該連累另一把")
	}
	return nil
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
	if err := c.Auth.CheckClaimsMaxAge(); err != nil {
		return err
	}
	a := &c.Auth
	loginKey, inlineLogin, err := resolveSource("auth", "login_state_key", a.LoginStateKey, a.LoginStateKeyEnv, a.LoginStateKeyFile)
	if err != nil {
		return err
	}
	if inlineLogin && !local {
		return errors.New("public_url 不是本機時，login_state_key 不能寫在設定檔裡：改用 auth.login_state_key_env 或 auth.login_state_key_file")
	}
	a.LoginStateKey = loginKey
	if err := c.Auth.CheckLoginStateKey(); err != nil {
		return err
	}
	return c.checkSessionKey(local)
}

// checkRedirectURL 檢查登入回呼網址：公開網站（public_url 不是本機）的 redirect_url 必須是 https，而且和 public_url 同源，
// 否則授權碼會經過明文 http，或被送到別的主機。沒寫是合法的（由 public_url 推出）。本機開發不限制。
func checkRedirectURL(redirect, origin string, local bool) error {
	if redirect == "" || local {
		return nil
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("public_url 不是本機時，auth.redirect_url 必須是 https 網址，實際為 %q：http 會讓授權碼明文經過網路", redirect)
	}
	if got := u.Scheme + "://" + strings.ToLower(u.Host); got != origin {
		return fmt.Errorf("auth.redirect_url 必須和 public_url 同源（%s），實際為 %s：回呼落在別的主機，授權碼就送到那裡去了", origin, got)
	}
	return nil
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
