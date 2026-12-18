package devidp

// 預設值與 deploy/dev 的設定（server.dev.yaml、init_data.json）相同，測試會檢查，
// 所以本機把 Casdoor 換成 devidp，應用程式的設定不必改。
const (
	DevListen       = "127.0.0.1:8000"
	DevClientID     = "guildhall-dev-client"
	DevClientSecret = "dev-only-client-secret-not-a-real-secret" // 本機假值
)

// Account 是固定的開發帳號。內容必須與 deploy/dev/init_data.json 的使用者一致（測試會檢查），
// 這樣本機換用 Casdoor 或這個假提供者，登入後看到的群組與名稱都相同。
type Account struct {
	Sub         string
	Name        string // 帳號
	DisplayName string
	Groups      []string
}

// Accounts 全部帳號的密碼都不存在：假提供者不驗密碼。
var Accounts = []Account{
	{"dev-sub-alice", "alice", "Alice（企劃）", []string{"dev-org/everyone", "dev-org/planning"}},
	{"dev-sub-bob", "bob", "Bob（美術）", []string{"dev-org/everyone", "dev-org/art"}},
	{"dev-sub-carol", "carol", "Carol（企劃兼美術）", []string{"dev-org/everyone", "dev-org/planning", "dev-org/art"}},
	{"dev-sub-dave", "dave", "Dave（管理者）", []string{"dev-org/everyone", "dev-org/guildhall-admins"}},
}

// AccountByName 依帳號找。
func AccountByName(name string) (Account, bool) {
	for _, a := range Accounts {
		if a.Name == name {
			return a, true
		}
	}
	return Account{}, false
}

// Claims 是這個帳號放進 ID token 的內容，形狀與 Casdoor 相同：name 是帳號、顯示名稱在 displayName、群組在 groups。
func (a Account) Claims() map[string]any {
	return map[string]any{"sub": a.Sub, "name": a.Name, "displayName": a.DisplayName, "groups": append([]string(nil), a.Groups...)}
}
