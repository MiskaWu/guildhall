package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"
)

// loginTTL 是從按下登入到完成的時間上限。
const loginTTL = 10 * time.Minute

// loginState 是「等待完成的登入」。它不存在伺服器上，而是加密後放在瀏覽器的 cookie：
// 伺服器端不記任何東西，沒登入的人無論送多少請求都不會讓伺服器記憶體成長。
type loginState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
	Expires  int64  `json:"e"` // Unix 秒
}

// sealer 用 AES-256-GCM 加密並驗證 loginState：內容使用者看不到（verifier 不外露）也改不了。
type sealer struct{ aead cipher.AEAD }

var sealAAD = []byte("guildhall/login-state/v1") // 綁定用途，這把金鑰加密的其他東西不能拿來冒充

func newSealer(secret string) (*sealer, error) {
	key := make([]byte, 32)
	if secret != "" {
		sum := sha256.Sum256([]byte(secret))
		key = sum[:]
	} else if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead}, nil
}

func (s *sealer) seal(ls loginState) (string, error) {
	plain, err := json.Marshal(ls)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, sealAAD)), nil
}

// open 解開並驗證；被竄改、金鑰不同、已過期都回 ok=false。
func (s *sealer) open(value string, now time.Time) (loginState, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return loginState{}, false
	}
	plain, err := s.aead.Open(nil, raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():], sealAAD)
	if err != nil {
		return loginState{}, false
	}
	var ls loginState
	if json.Unmarshal(plain, &ls) != nil || !now.Before(time.Unix(ls.Expires, 0)) {
		return loginState{}, false
	}
	return ls, true
}
