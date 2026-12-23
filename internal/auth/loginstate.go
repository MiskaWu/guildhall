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
	// Link 有值時，這次登入是要把一個外部帳號連到這個人，不是登入網頁。
	Link *linkIntent `json:"l,omitempty"`
}

// sealer 用 AES-256-GCM 加密並驗證交給瀏覽器保管的小東西：內容使用者看不到也改不了。
// aad 綁定用途：同一把金鑰加密的其他東西（例如連結用的票）不能拿來冒充。過期由各自的內容判斷。
type sealer struct {
	aead cipher.AEAD
	aad  []byte
}

func newSealer(secret, purpose string) (*sealer, error) {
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
	return &sealer{aead, []byte(purpose)}, nil
}

func (s *sealer) seal(v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, s.aad)), nil
}

// open 解開並驗證，內容放進 v；被竄改、金鑰或用途不同都回 false。
func (s *sealer) open(value string, v any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return false
	}
	plain, err := s.aead.Open(nil, raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():], s.aad)
	return err == nil && json.Unmarshal(plain, v) == nil
}
