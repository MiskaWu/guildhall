package auth

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// 帳號連結：把一個外部帳號（目前是 Discord 使用者 ID）連到一個登入帳號，伺服器才能代表那個人做事。
//
// 預期行為（改動時先改這一段）：
//
//   - 一個外部帳號最多連到一個人；一個人可以連好幾個外部帳號。已經連到別人的外部帳號搶不走，要原本的人先取消；
//     同一個人再連一次，就換成新的授權。
//   - 連結有自己的一份授權（自己向提供者登入一次拿到的 refresh token），和網頁的工作階段互不影響：
//     網頁登出不會取消連結。強制登出（RevokeSubject）會連連結一起刪。
//   - 建立要兩邊都證明過：票（LinkTicket）由伺服器發給那個外部帳號、加密、10 分鐘有效，寫明是哪個外部帳號；
//     開票的人要先登入網頁，看到是哪個外部帳號之後按確認（StartLink，呼叫端要擋跨站請求），再向提供者登入一次。
//     回來的人必須就是按確認的那個人，否則不連。
//   - 代表那個人做事之前一定先向提供者確認身分與群組（Acting），10 秒內剛確認過的不重問，連按好幾則才不會排隊。
//     提供者明確拒絕（停權、刪除、撤銷）：連結刪掉，等於沒連過。問不到：這次不做，連結保留，也不沿用舊的群組。
//   - 90 天沒用就失效。另外每天替每個連結確認一次（KeepLinks），提供者的授權才不會因為太久沒用而過期，
//     離開的人的連結也會在一天內消失；這種確認不算「用過」，不延長 90 天。
//
// 已知取捨：把自己的票傳給別人，對方又在頁面上按了確認，自己的外部帳號就會連到對方名下。擋不掉（和騙人按授權相同），
// 所以頁面要寫清楚是哪個外部帳號、按了會怎樣，每次代表人做事的回覆也要寫是用誰的身分。

const (
	ticketTTL  = 10 * time.Minute
	linkMaxAge = 10 * time.Second
	linkTTL    = 90 * 24 * time.Hour
	linkIdle   = 24 * time.Hour
)

var (
	// ErrNotLinked：這個外部帳號沒有連到任何人（從沒連過、取消了、過期，或提供者明確拒絕了）。
	ErrNotLinked = errors.New("auth: account is not linked")
	// ErrUnconfirmed：有連結，但現在確認不了那個人的身分；過一會兒再試。
	ErrUnconfirmed = errors.New("auth: identity cannot be confirmed right now")
	// ErrTicket：票無效或過期。
	ErrTicket = errors.New("auth: invalid or expired link ticket")
)

// Link 是一個已經連好的外部帳號。
type Link struct {
	Account  string // 外部帳號的 ID，不會變
	Handle   string // 給人看的帳號名稱，連結當時的
	LinkedAt time.Time
}

// LinkStore 是帳號連結的儲存。連結的授權用 Session 表示，ID 是外部帳號。
// Get、Update、Delete、DeleteBySubject、Claim 的語意與 SessionStore 相同，跑同一套行為規格（internal/auth/sessiontest）；
// 但兩者一定要分開放：工作階段的 ID 就是 cookie，外部帳號的 ID 卻是公開的，混在一起就能拿它當 cookie 登入。
type LinkStore interface {
	grantStore
	DeleteBySubject(ctx context.Context, subject string) (int, error)
	// Connect 把外部帳號 s.ID 連到 s.Viewer。它已經連到另一個人而且沒過期時回 false，什麼都不改；同一個人再連就取代。
	Connect(ctx context.Context, s Session, handle string) (ok bool, err error)
	// Linked 列出某個人還有效的連結，先連的在前。
	Linked(ctx context.Context, subject string) ([]Link, error)
	// Stale 列出上次確認早於 before、還有效的外部帳號，最久沒確認的在前。
	Stale(ctx context.Context, before time.Time) ([]string, error)
}

// WithLinks 開啟帳號連結。
func WithLinks(store LinkStore) Option { return func(s *Service) { s.links = store } }

// LinksEnabled 回報有沒有開帳號連結。沒開時不能呼叫其他連結的方法。
func (s *Service) LinksEnabled() bool { return s.links != nil }

// Ticket 是一張票的內容：要連的是哪個外部帳號。
type Ticket struct {
	Account string `json:"a"`
	Handle  string `json:"h"`
	Expires int64  `json:"e"` // Unix 秒
}

// LinkTicket 發一張票給外部帳號。只能交給那個帳號本人（例如只有他看得到的回覆）。
func (s *Service) LinkTicket(account, handle string) (string, error) {
	return s.ticket.seal(Ticket{Account: account, Handle: handle, Expires: s.now().Add(ticketTTL).Unix()})
}

// OpenTicket 讀出票的內容；無效或過期回 ErrTicket。
func (s *Service) OpenTicket(ticket string) (Ticket, error) {
	var t Ticket
	if !s.ticket.open(ticket, &t) || !s.now().Before(time.Unix(t.Expires, 0)) {
		return Ticket{}, ErrTicket
	}
	return t, nil
}

// linkIntent 是登入狀態裡的「這次要連哪個外部帳號、是誰按的確認」。
type linkIntent struct {
	Account string `json:"a"`
	Handle  string `json:"h"`
	Subject string `json:"s"`
}

// StartLink 在 v 按下確認之後開始連結：設登入用的 cookie，回傳要導向的提供者網址。
// 完成後瀏覽器回到 next（站內路徑，由呼叫端寫死），帶著 result=<LinkResult>。
func (s *Service) StartLink(w http.ResponseWriter, v Viewer, ticket, next string) (string, error) {
	t, err := s.OpenTicket(ticket)
	if err != nil {
		return "", err
	}
	return s.authorize(w, loginState{Next: next, Link: &linkIntent{Account: t.Account, Handle: t.Handle, Subject: v.Subject}})
}

// LinkResult 是連結流程的結果，放在導回頁面的 result 參數。頁面只拿它挑說明文字；有沒有連上，一律以 Links 為準。
type LinkResult string

const (
	LinkDone   LinkResult = "linked"
	LinkOther  LinkResult = "other-person" // 在提供者登入的不是按確認的那個人
	LinkTaken  LinkResult = "taken"        // 這個外部帳號已經連到別人
	LinkFailed LinkResult = "failed"
)

func linkDone(next string, r LinkResult) string {
	return next + "?" + url.Values{"result": {string(r)}}.Encode()
}

func (s *Service) finishLink(ctx context.Context, in linkIntent, v Viewer, refreshToken string) LinkResult {
	if s.links == nil {
		return LinkFailed
	}
	if v.Subject != in.Subject {
		s.logger.Warn("帳號連結沒有完成：登入的不是按確認的那個人", "confirmed_by", in.Subject, "signed_in", v.Subject)
		return LinkOther
	}
	now := s.now()
	ok, err := s.links.Connect(ctx, Session{ID: in.Account, Viewer: v, ExpiresAt: now.Add(linkTTL), RefreshToken: refreshToken, ClaimsAt: now}, in.Handle)
	switch {
	case err != nil:
		s.logger.Error("無法儲存帳號連結", "err", err)
		return LinkFailed
	case !ok:
		s.logger.Warn("帳號連結沒有完成：這個外部帳號已經連到別人", "account", in.Account, "subject", v.Subject)
		return LinkTaken
	}
	s.logger.Info("帳號已連結", "account", in.Account, "subject", v.Subject)
	return LinkDone
}

// Links 列出某個人的連結。
func (s *Service) Links(ctx context.Context, subject string) ([]Link, error) {
	return s.links.Linked(ctx, subject)
}

// Unlink 取消某個人所有的連結。
func (s *Service) Unlink(ctx context.Context, subject string) error {
	n, err := s.links.DeleteBySubject(ctx, subject)
	if err == nil && n > 0 {
		s.logger.Info("帳號連結已取消", "subject", subject, "count", n)
	}
	return err
}

// Acting 回答「外部帳號現在代表誰」，身分與群組是剛向提供者確認過的。沒連結是 ErrNotLinked，確認不了是 ErrUnconfirmed。
func (s *Service) Acting(ctx context.Context, account string) (Viewer, error) {
	switch res := s.acting.confirm(ctx, account); res.state {
	case confirmOK:
		return res.sess.Viewer, nil
	case confirmLater:
		return Viewer{}, ErrUnconfirmed
	default:
		return Viewer{}, ErrNotLinked
	}
}

// KeepLinks 每小時找出超過一天沒確認的連結，逐一向提供者確認，直到 ctx 結束。
// 多台伺服器同時跑也只有一台去問（見 confirmer.reconfirm）。
func (s *Service) KeepLinks(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		s.confirmIdleLinks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) confirmIdleLinks(ctx context.Context) {
	accounts, err := s.links.Stale(ctx, s.now().Add(-linkIdle))
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error("無法列出太久沒確認的帳號連結", "err", err)
		}
		return
	}
	for _, a := range accounts {
		if ctx.Err() != nil {
			return
		}
		if s.idle.confirm(ctx, a).state == confirmLater {
			return // 提供者或資料庫暫時不行，其他的多半也一樣；一小時後再來
		}
	}
}

// MemoryLinks 把帳號連結放在記憶體；重啟後全部消失。
type MemoryLinks struct {
	*MemoryStore
	info map[string]Link // 由 MemoryStore.mu 保護；可能留著已經刪掉的，讀的時候以 sessions 為準
}

func NewMemoryLinks() *MemoryLinks {
	return &MemoryLinks{MemoryStore: NewMemoryStore(), info: map[string]Link{}}
}

func (m *MemoryLinks) Connect(_ context.Context, s Session, handle string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.purgeLocked()
	if cur, ok := m.sessions[s.ID]; ok && cur.Viewer.Subject != s.Viewer.Subject && m.now().Before(cur.ExpiresAt) {
		return false, nil
	}
	m.removeLocked(s.ID)
	m.putLocked(s)
	maps.DeleteFunc(m.info, func(id string, _ Link) bool { _, ok := m.sessions[id]; return !ok })
	m.info[s.ID] = Link{Account: s.ID, Handle: handle, LinkedAt: m.now()}
	return true, nil
}

func (m *MemoryLinks) Linked(_ context.Context, subject string) ([]Link, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Link{}
	for id := range m.bySubject[subject] {
		if m.now().Before(m.sessions[id].ExpiresAt) {
			out = append(out, m.info[id])
		}
	}
	slices.SortFunc(out, func(a, b Link) int {
		return cmp.Or(a.LinkedAt.Compare(b.LinkedAt), cmp.Compare(a.Account, b.Account))
	})
	return out, nil
}

func (m *MemoryLinks) Stale(_ context.Context, before time.Time) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var stale []Session
	for _, s := range m.sessions {
		if s.ClaimsAt.Before(before) && m.now().Before(s.ExpiresAt) {
			stale = append(stale, s)
		}
	}
	slices.SortFunc(stale, func(a, b Session) int { return a.ClaimsAt.Compare(b.ClaimsAt) })
	out := make([]string, len(stale))
	for i, s := range stale {
		out[i] = s.ID
	}
	return out, nil
}
