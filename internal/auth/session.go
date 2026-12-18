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

// SessionStore 是工作階段的儲存介面。目前只有記憶體實作，之後可換成資料庫。
type SessionStore interface {
	Create(ctx context.Context, s Session) error
	// Get 找不到或已過期時回 ok=false。
	Get(ctx context.Context, id string) (s Session, ok bool, err error)
	// Update 取代一個仍存在的工作階段；它已被刪除（登出、強制登出）時回 false，不會復活。
	Update(ctx context.Context, s Session) (ok bool, err error)
	Delete(ctx context.Context, id string) error
	// DeleteBySubject 刪掉某個人所有的工作階段，回傳刪了幾個。
	DeleteBySubject(ctx context.Context, subject string) (int, error)
}

// MemoryStore 把工作階段放在記憶體；重啟後全部失效。
type MemoryStore struct {
	mu        sync.Mutex
	sessions  map[string]Session
	bySubject map[string]map[string]struct{} // subject → 該人的工作階段 ID
	now       func() time.Time
	lastPurge time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: map[string]Session{}, bySubject: map[string]map[string]struct{}{}, now: time.Now}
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
	if _, ok := m.sessions[s.ID]; !ok {
		return false, nil
	}
	m.removeLocked(s.ID)
	m.putLocked(s)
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
