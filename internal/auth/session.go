package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"
)

// Session 是伺服器端儲存的登入狀態；cookie 只帶不透明的 ID。
type Session struct {
	ID     string
	Viewer Viewer
	// ExpiresAt 是工作階段的絕對上限，重新取得 claims 不會延長它。
	ExpiresAt time.Time
	// RefreshToken 用來向提供者重新取得 claims；提供者可能每次換發新的。
	RefreshToken string
	// ClaimsAt 是 Viewer 上次向提供者確認的時間。
	ClaimsAt time.Time
}

// SessionStore 是工作階段的儲存介面。記憶體版（這裡）與 PostgreSQL 版（internal/store）跑同一套行為規格 internal/auth/sessiontest。
type SessionStore interface {
	Create(ctx context.Context, s Session) error
	// Get 找不到或已過期時回 ok=false。
	Get(ctx context.Context, id string) (s Session, ok bool, err error)
	// Update 取代一個仍存在的工作階段；它已被刪除（登出、強制登出）時回 false，不會復活。
	// 不能換人：儲存裡的 Subject 和 s 的不同時也回 false、什麼都不改
	// （帳號連結的 ID 會重複使用：甲取消之後乙連上同一個外部帳號，甲那邊還沒做完的確認不能把它蓋回甲）。
	Update(ctx context.Context, s Session) (ok bool, err error)
	Delete(ctx context.Context, id string) error
	// DeleteBySubject 刪掉某個人所有的工作階段，回傳刪了幾個。
	DeleteBySubject(ctx context.Context, subject string) (int, error)
	// Claim 讓共用這份儲存的多台伺服器裡，同一個工作階段同時只有一台去向提供者重新確認身分
	// （提供者常在 refresh 時換發新的 refresh token、舊的立刻作廢，兩台各換一次會有一台被拒）。
	// 工作階段還在、沒過期，而且沒有人持有或持有已過了期限時，由呼叫者持有到 until，回 true；
	// 否則回 false，找不到不是錯誤。持有在 Update 或刪除時結束，沒結束的到 until 自動失效。
	// 過期與期限都以儲存自己的時鐘判斷，和 Get 相同。持有不影響讀取、Update 與刪除。
	Claim(ctx context.Context, id string, until time.Time) (ok bool, err error)
}

// MemoryStore 把工作階段放在記憶體；重啟後全部失效。
type MemoryStore struct {
	mu        sync.Mutex
	sessions  map[string]Session
	bySubject map[string]map[string]struct{} // subject → 該人的工作階段 ID
	claims    map[string]time.Time           // 工作階段 ID → 持有的期限
	now       func() time.Time
	lastPurge time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: map[string]Session{}, bySubject: map[string]map[string]struct{}{}, claims: map[string]time.Time{}, now: time.Now}
}

func (m *MemoryStore) Create(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.purgeLocked()
	m.putLocked(s)
	return nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (Session, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, false, nil
	}
	if !m.now().Before(s.ExpiresAt) {
		m.removeLocked(id)
		return Session{}, false, nil
	}
	return s, true, nil
}

func (m *MemoryStore) Update(_ context.Context, s Session) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.sessions[s.ID]; !ok || cur.Viewer.Subject != s.Viewer.Subject {
		return false, nil
	}
	m.removeLocked(s.ID)
	m.putLocked(s)
	return true, nil
}

func (m *MemoryStore) Claim(_ context.Context, id string, until time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	now := m.now()
	if !ok || !now.Before(s.ExpiresAt) {
		return false, nil
	}
	if held, ok := m.claims[id]; ok && now.Before(held) {
		return false, nil
	}
	m.claims[id] = until
	return true, nil
}

func (m *MemoryStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeLocked(id)
	return nil
}

func (m *MemoryStore) DeleteBySubject(_ context.Context, subject string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := m.bySubject[subject]
	n := len(ids)
	for id := range ids {
		delete(m.sessions, id)
		delete(m.claims, id)
	}
	delete(m.bySubject, subject)
	return n, nil
}

func (m *MemoryStore) putLocked(s Session) {
	m.sessions[s.ID] = s
	ids := m.bySubject[s.Viewer.Subject]
	if ids == nil {
		ids = map[string]struct{}{}
		m.bySubject[s.Viewer.Subject] = ids
	}
	ids[s.ID] = struct{}{}
}

func (m *MemoryStore) removeLocked(id string) {
	s, ok := m.sessions[id]
	if !ok {
		return
	}
	delete(m.sessions, id)
	delete(m.claims, id)
	if ids := m.bySubject[s.Viewer.Subject]; ids != nil {
		delete(ids, id)
		if len(ids) == 0 {
			delete(m.bySubject, s.Viewer.Subject)
		}
	}
}

// purgeLocked 在每次建立時順手清掉過期的，避免記憶體只增不減。
// 最多每分鐘掃一次，建立工作階段不會因為表大而變慢。
func (m *MemoryStore) purgeLocked() {
	now := m.now()
	if now.Sub(m.lastPurge) < time.Minute {
		return
	}
	m.lastPurge = now
	for id, s := range m.sessions {
		if !now.Before(s.ExpiresAt) {
			m.removeLocked(id)
		}
	}
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
