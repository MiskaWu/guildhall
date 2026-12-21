package auth

import (
	"fmt"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Config 是 OIDC 登入的設定，對應設定檔的 auth 區塊。
type Config struct {
	Issuer       string `yaml:"issuer"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	// ClientSecretEnv 與 ClientSecretFile 是 client secret 的另外兩種來源：環境變數名稱、檔案路徑（內容去掉頭尾空白）。
	// 三者只能擇一；server 解析設定時把讀到的值填進 ClientSecret。公開網站只准用這兩種，不准把 secret 寫進設定檔。
	ClientSecretEnv  string   `yaml:"client_secret_env"`
	ClientSecretFile string   `yaml:"client_secret_file"`
	RedirectURL      string   `yaml:"redirect_url"`
	Scopes           []string `yaml:"scopes"`
	GroupsClaim      string   `yaml:"groups_claim"`
	// NameClaim 是「顯示人名」用的 claim（收錄者、分享者預設值、頁首都用它），沒寫是 name。
	// 一定要用使用者在身分提供者那邊自己改不了的欄位：能自改的名稱可以被拿來冒充別人（改成「Dave（管理者）」）。
	// Casdoor 的 name 是帳號、使用者改不了（實測 2.404.0，2026-12-21），displayName 能自改，不要用；換別家前先確認同一件事。
	NameClaim  string `yaml:"name_claim"`
	CookieName string `yaml:"cookie_name"`

	// CookieSecure 是設定檔裡的 cookie_secure。沒寫時由 public_url 的 scheme 決定；
	// 網站是 https 卻寫 false 會被 server 設定檢查拒絕。
	CookieSecure *bool `yaml:"cookie_secure"`
	// Secure 是最後生效的值（server 解析設定時填入），為真時 cookie 帶 Secure 並改用 __Host- 前綴。
	Secure bool `yaml:"-"`

	// SessionTTL 是工作階段的絕對上限。
	SessionTTL time.Duration `yaml:"session_ttl"`
	// ClaimsMaxAge 是群組等身分資料最久多久向提供者確認一次；
	// 被移出群組或停權的人，最遲這麼久之後就看不到東西了。
	ClaimsMaxAge time.Duration `yaml:"claims_max_age"`
	// LoginStateKey 用來加密「等待完成的登入」cookie。沒設就在啟動時隨機產生
	// （重啟時進行中的登入會作廢；多個實例要共用同一個值）。設了就至少要 MinLoginStateKey 個位元組。
	// 來源有三種、只能設一個：login_state_key（直接寫，只給本機開發）、login_state_key_env（環境變數名稱）、
	// login_state_key_file（檔案路徑，結尾的換行不算）。server 解析設定時把讀到的值填進 LoginStateKey。
	LoginStateKey     string `yaml:"login_state_key"`
	LoginStateKeyEnv  string `yaml:"login_state_key_env"`
	LoginStateKeyFile string `yaml:"login_state_key_file"`

	// SessionKey 是資料庫版工作階段用來加密 refresh token 的金鑰；storage 是 postgres 時必填，是 memory 時不能寫。
	// 與 client secret 一樣有三種來源（設定檔本身、環境變數、檔案），只能擇一，公開網站不准寫在設定檔裡；
	// server 解析設定時把讀到的值填進 SessionKey。不能和 login_state_key 相同，至少 MinSessionKey 個位元組。
	// 多台伺服器共用同一個資料庫時，每台的金鑰必須一致，否則讀不回別台寫的工作階段，使用者會隨機被登出。
	SessionKey     string `yaml:"session_key"`
	SessionKeyEnv  string `yaml:"session_key_env"`
	SessionKeyFile string `yaml:"session_key_file"`
}

// MinSessionKey 是工作階段金鑰的最短長度（位元組），與資料庫版儲存要求的相同。
const MinSessionKey = 32

// MinLoginStateKey 是 login_state_key 的最短長度（位元組）：它是加密 cookie 的金鑰來源，太短等於沒有。
const MinLoginStateKey = 32

// MaxClaimsMaxAge 是 claims_max_age 的上限：被移出群組或停權的人，最遲這麼久之後就看不到東西了。
// 文件對外說的是 10 分鐘內生效；不設上限的話，部署者為了少打身分提供者寫個一年，伺服器也會照辦、不吭聲。
const MaxClaimsMaxAge = time.Hour

// WithDefaults 補上沒填的欄位。
func (c Config) WithDefaults() Config {
	if len(c.Scopes) == 0 {
		// offline_access 讓標準提供者（例如 Entra）發 refresh token。
		c.Scopes = []string{oidc.ScopeOpenID, "profile", "email", oidc.ScopeOfflineAccess}
	}
	if c.GroupsClaim == "" {
		c.GroupsClaim = "groups"
	}
	if c.NameClaim == "" {
		c.NameClaim = "name"
	}
	if c.CookieName == "" {
		c.CookieName = "guildhall_session"
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 8 * time.Hour
	}
	if c.ClaimsMaxAge <= 0 {
		c.ClaimsMaxAge = 10 * time.Minute
	}
	return c
}

// Validate 檢查必填欄位與數值關係。
// client secret 不是必填：不給時是公開用戶端，只靠 PKCE（每次登入都帶，見 Service.Login）。
// 有些提供者規定應用程式的 secret 不離開它的主機（Casdoor 的應用程式 secret 能呼叫它的管理 API）。
func (c Config) Validate() error {
	for name, v := range map[string]string{
		"auth.issuer":       c.Issuer,
		"auth.client_id":    c.ClientID,
		"auth.redirect_url": c.RedirectURL,
	} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("設定缺少 %s", name)
		}
	}
	if err := c.CheckLoginStateKey(); err != nil {
		return err
	}
	if err := c.CheckClaimsMaxAge(); err != nil {
		return err
	}
	if c.ClaimsMaxAge > c.SessionTTL {
		return fmt.Errorf("auth.claims_max_age (%s) 不能大於 auth.session_ttl (%s)", c.ClaimsMaxAge, c.SessionTTL)
	}
	return nil
}

// CheckClaimsMaxAge 拒絕超過 MaxClaimsMaxAge 的 claims_max_age（沒設是合法的：用預設的 10 分鐘）。
func (c Config) CheckClaimsMaxAge() error {
	if c.ClaimsMaxAge > MaxClaimsMaxAge {
		return fmt.Errorf("auth.claims_max_age (%s) 不能超過 %s：群組變動與停權要在這段時間內生效，設得更長等於讓被移出群組或停權的人繼續看得到東西", c.ClaimsMaxAge, MaxClaimsMaxAge)
	}
	return nil
}

// CheckLoginStateKey 拒絕太短的 login_state_key（沒設是合法的：啟動時隨機產生）。
func (c Config) CheckLoginStateKey() error {
	if c.LoginStateKey != "" && len(c.LoginStateKey) < MinLoginStateKey {
		return fmt.Errorf("auth.login_state_key 太短（%d 個位元組），至少要 %d 個；請用隨機產生的值，例如 openssl rand -base64 32", len(c.LoginStateKey), MinLoginStateKey)
	}
	return nil
}

// cookieName 在 Secure 時加上 __Host- 前綴：瀏覽器因此保證這個 cookie 只能由 https 的本站設定，
// 且不能帶 Domain、路徑必須是 /。
func (c Config) cookieName(name string) string {
	if c.Secure && !strings.HasPrefix(name, "__Host-") {
		return "__Host-" + name
	}
	return name
}

func (c Config) sessionCookieName() string { return c.cookieName(c.CookieName) }
func (c Config) loginCookieName() string   { return c.cookieName(c.CookieName + "_login") }
