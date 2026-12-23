package store_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/auth"
	"guildhall/internal/auth/sessiontest"
	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// noSessionSQL is noSQL for these calls, whose own names ("update session")
// are words of SQL too: it looks for what only a statement or the database's
// text would carry.
func noSessionSQL(t *testing.T, what string, err error) {
	t.Helper()
	msg := strings.ToLower(err.Error())
	for _, leak := range []string{"sqlstate", "error:", "$1", "where ", " from ", "auth_sessions", "auth_links", "id_hash", "refresh_token"} {
		if strings.Contains(msg, leak) {
			t.Errorf("%s: the message %q contains %q", what, err.Error(), leak)
		}
	}
}

func newKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

// anotherPool is a second, independent pool on the same database and schema:
// a second server.
func anotherPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func newSessions(t *testing.T, opts ...store.SessionOption) (*store.SessionStore, *pgxpool.Pool, []byte) {
	t.Helper()
	_, pool := newRepo(t)
	key := newKey(t)
	s, err := store.NewSessionStore(pool, key, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s, pool, key
}

func newSession(subject string, expires time.Time) auth.Session {
	b := make([]byte, 32)
	rand.Read(b)
	tok := make([]byte, 16)
	rand.Read(tok)
	return auth.Session{
		ID:           base64.RawURLEncoding.EncodeToString(b),
		Viewer:       auth.Viewer{Subject: subject, Name: subject + " name", Groups: []string{"dev-org/everyone"}},
		ExpiresAt:    expires,
		RefreshToken: "SECRET-refresh-" + hex.EncodeToString(tok),
		ClaimsAt:     time.Now(),
	}
}

// The behaviour every SessionStore has, on two pools of their own: two servers.
func TestSessionStoreConformance(t *testing.T) {
	sessiontest.Run(t, func(t *testing.T) (auth.SessionStore, auth.SessionStore) {
		_, pool := newRepo(t)
		key := newKey(t)
		a, err := store.NewSessionStore(pool, key)
		if err != nil {
			t.Fatal(err)
		}
		b, err := store.NewSessionStore(anotherPool(t, pool), key)
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	})
}

// What the table holds, read from the table: not the id, not the token.
func TestSessionsAtRest(t *testing.T) {
	ctx := context.Background()
	s, pool, _ := newSessions(t)
	a := newSession("alice", time.Now().Add(time.Hour))
	b := newSession("bob", time.Now().Add(time.Hour))
	b.RefreshToken = a.RefreshToken // the same token under two ids
	empty := newSession("carol", time.Now().Add(time.Hour))
	empty.RefreshToken = ""
	for _, x := range []auth.Session{a, b, empty} {
		if err := s.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	type row struct {
		hash, sealed []byte
		whole        string
	}
	rows := map[string]row{}
	rs, err := pool.Query(ctx, `SELECT id_hash, refresh_token, row_to_json(t)::text FROM auth_sessions t`)
	if err != nil {
		t.Fatal(err)
	}
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.hash, &r.sealed, &r.whole); err != nil {
			t.Fatal(err)
		}
		rows[hex.EncodeToString(r.hash)] = r
	}
	if rs.Err() != nil || len(rows) != 3 {
		t.Fatalf("the table holds %d rows (%v); want 3", len(rows), rs.Err())
	}

	for _, x := range []auth.Session{a, b} {
		sum := sha256.Sum256([]byte(x.ID))
		r, ok := rows[hex.EncodeToString(sum[:])]
		if !ok {
			t.Fatalf("no row keyed by the SHA-256 of the id of %s", x.Viewer.Subject)
		}
		// Everything the table says about the row, as bytes and as text.
		hay := append(append(append([]byte{}, r.hash...), r.sealed...), r.whole...)
		for what, needle := range map[string]string{"id": x.ID, "token": x.RefreshToken, "token prefix": x.RefreshToken[:20]} {
			for form, n := range map[string]string{
				"as is": needle, "hex": hex.EncodeToString([]byte(needle)),
				"base64": base64.StdEncoding.EncodeToString([]byte(needle)), "base64url": base64.RawURLEncoding.EncodeToString([]byte(needle)),
			} {
				if bytes.Contains(hay, []byte(n)) {
					t.Errorf("the row of %s shows the %s %s", x.Viewer.Subject, what, form)
				}
			}
		}
	}
	// A new nonce for each seal, and an empty token is not recognisable by its length.
	sa, sb := rows[hex.EncodeToString(sha(a.ID))], rows[hex.EncodeToString(sha(b.ID))]
	// Compared by nonce, the 12 bytes after the version byte: the whole bytes
	// would differ anyway, the row being part of what is authenticated.
	if bytes.Equal(sa.sealed[1:13], sb.sealed[1:13]) {
		t.Error("two seals share a nonce: reusing one under the same key gives away the tokens")
	}
	if se := rows[hex.EncodeToString(sha(empty.ID))]; len(se.sealed) <= 16 {
		t.Errorf("an empty token is stored as %d bytes; want it sealed like any other", len(se.sealed))
	}
	// And the other columns are what they should be.
	var subject, name string
	var groups []string
	if err := pool.QueryRow(ctx, `SELECT subject, name, groups FROM auth_sessions WHERE id_hash = $1`, sha(a.ID)).Scan(&subject, &name, &groups); err != nil {
		t.Fatal(err)
	}
	if subject != "alice" || name != "alice name" || len(groups) != 1 {
		t.Errorf("row of alice = %q %q %v", subject, name, groups)
	}
}

func sha(id string) []byte { h := sha256.Sum256([]byte(id)); return h[:] }

type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, string(p))
	return len(p), nil
}

func (l *logLines) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "")
}

// A key is the only way to read a refresh token back: another key, or a row
// altered or moved, reads as no session, never as a wrong or empty token.
func TestSessionsNeedTheKeyTheyWereWrittenWith(t *testing.T) {
	ctx := context.Background()
	_, pool := newRepo(t)
	key := newKey(t)
	var logged logLines
	log := slog.New(slog.NewTextHandler(&logged, nil))
	right, err := store.NewSessionStore(pool, key, store.WithSessionLogger(log))
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := store.NewSessionStore(pool, newKey(t), store.WithSessionLogger(log))
	if err != nil {
		t.Fatal(err)
	}

	s := newSession("alice", time.Now().Add(time.Hour))
	other := newSession("bob", time.Now().Add(time.Hour))
	for _, x := range []auth.Session{s, other} {
		if err := right.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := right.Get(ctx, s.ID); !ok || err != nil {
		t.Fatalf("the right key: ok=%v err=%v", ok, err)
	}

	// Another key.
	got, ok, err := wrong.Get(ctx, s.ID)
	if ok || err != nil || got.RefreshToken != "" || got.Viewer.Subject != "" {
		t.Fatalf("another key: got %+v ok=%v err=%v; want not found and nothing of the session", got, ok, err)
	}
	// The key is the whole secret: a key that begins like it, or has it as its
	// beginning, is another key.
	for name, k := range map[string][]byte{"prefix": key[:31], "extended": append(append([]byte{}, key...), 'x')} {
		if p, err := store.NewSessionStore(pool, k); err == nil {
			if _, ok, _ := p.Get(ctx, s.ID); ok {
				t.Errorf("a %s of the key opens the session", name)
			}
		}
	}

	// A sealed token altered, cut short, or moved to another session.
	tamper := map[string]string{
		"flipped byte":  `UPDATE auth_sessions SET refresh_token = set_byte(refresh_token, 20, get_byte(refresh_token, 20) # 1) WHERE id_hash = $1`,
		"cut short":     `UPDATE auth_sessions SET refresh_token = substring(refresh_token from 1 for 5) WHERE id_hash = $1`,
		"empty":         `UPDATE auth_sessions SET refresh_token = '' WHERE id_hash = $1`,
		"other version": `UPDATE auth_sessions SET refresh_token = set_byte(refresh_token, 0, 9) WHERE id_hash = $1`,
	}
	for name, sql := range tamper {
		x := newSession("dave", time.Now().Add(time.Hour))
		if err := right.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, sql, sha(x.ID)); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := right.Get(ctx, x.ID); ok || err != nil || got.RefreshToken != "" {
			t.Errorf("%s: got %+v ok=%v err=%v; want not found", name, got, ok, err)
		}
	}
	if _, err := pool.Exec(ctx, `
		UPDATE auth_sessions SET refresh_token = (SELECT refresh_token FROM auth_sessions WHERE id_hash = $2) WHERE id_hash = $1`,
		sha(s.ID), sha(other.ID)); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := right.Get(ctx, s.ID); ok || err != nil || got.RefreshToken != "" {
		t.Errorf("a token moved to another session: got %+v ok=%v err=%v; want not found", got, ok, err)
	}
	if _, ok, _ := right.Get(ctx, other.ID); !ok {
		t.Error("the session the token was copied from stopped working")
	}

	// The operator hears of it, without anything that identifies or opens a session.
	out := logged.all()
	if !strings.Contains(out, "解不開") {
		t.Errorf("nothing was logged about unreadable sessions: %q", out)
	}
	for _, secret := range []string{s.ID, s.RefreshToken, other.ID, other.RefreshToken, hex.EncodeToString(sha(s.ID))} {
		if strings.Contains(out, secret) {
			t.Errorf("the log shows %q", secret)
		}
	}

	// The key is a copy: the caller overwriting its slice changes nothing.
	k := newKey(t)
	c, err := store.NewSessionStore(pool, k)
	if err != nil {
		t.Fatal(err)
	}
	x := newSession("erin", time.Now().Add(time.Hour))
	if err := c.Create(ctx, x); err != nil {
		t.Fatal(err)
	}
	clear(k)
	if got, ok, err := c.Get(ctx, x.ID); !ok || err != nil || got.RefreshToken != x.RefreshToken {
		t.Errorf("after the key slice was overwritten: got %+v ok=%v err=%v", got, ok, err)
	}
}

func TestSessionKeyMustBeLongEnough(t *testing.T) {
	_, pool := newRepo(t)
	for _, n := range []int{0, 1, 16, 31} {
		if _, err := store.NewSessionStore(pool, make([]byte, n)); err == nil {
			t.Errorf("a key of %d bytes was accepted", n)
		}
	}
	for _, n := range []int{32, 33, 64} {
		if _, err := store.NewSessionStore(pool, bytes.Repeat([]byte{7}, n)); err != nil {
			t.Errorf("a key of %d bytes: %v", n, err)
		}
	}
	repo, _ := newRepo(t)
	if _, err := repo.Sessions(make([]byte, 8)); err == nil {
		t.Error("Repository.Sessions accepted a key of 8 bytes")
	}
	if _, err := repo.Sessions(newKey(t)); err != nil {
		t.Error(err)
	}
}

// The table does not only grow: expired rows are deleted as sessions are
// created, at most once a minute by a server.
func TestExpiredSessionsAreDeleted(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	advance := func(d time.Duration) { mu.Lock(); clock = clock.Add(d); mu.Unlock() }
	s, pool, _ := newSessions(t, store.WithSessionClock(now))

	rows := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM auth_sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	create := func(subject string, ttl time.Duration) auth.Session {
		t.Helper()
		x := newSession(subject, now().Add(ttl))
		x.ClaimsAt = now()
		if err := s.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x
	}

	// 10:00 the first Create purges (nothing yet). Two sessions end at 10:10.
	create("a", 10*time.Minute)
	create("b", 10*time.Minute)
	advance(30 * time.Second)
	create("c", time.Hour)
	if n := rows(); n != 3 {
		t.Fatalf("%d rows; want 3", n)
	}

	// 10:15: a and b ended at 10:10, and the last purge is 15 minutes old: this Create purges.
	advance(15 * time.Minute)
	live := create("d", time.Hour)
	if n := rows(); n != 2 {
		t.Fatalf("after the first Create past their end, %d rows; want c and d only", n)
	}

	// Not more than once a minute: a session that ends now lingers until the minute is over.
	short := create("e", time.Second)
	advance(5 * time.Second)
	create("f", time.Hour)
	if n := rows(); n != 4 {
		t.Fatalf("%d rows 5 s after the last purge; want 4 (the expired one is still there)", n)
	}
	if _, ok, _ := s.Get(ctx, short.ID); ok {
		t.Fatal("an expired session that is still in the table can be read")
	}
	advance(time.Minute)
	create("g", time.Hour)
	if n := rows(); n != 4 {
		t.Fatalf("%d rows a minute later; want 4: c, d, f, g", n)
	}
	if _, ok, _ := s.Get(ctx, live.ID); !ok {
		t.Fatal("a live session was deleted")
	}

	// An expired row nobody has purged yet cannot be revived by Update, and is not counted.
	late := create("h", 10*time.Second)
	advance(11 * time.Second)
	late.ExpiresAt = now().Add(time.Hour)
	if ok, err := s.Update(ctx, late); ok || err != nil {
		t.Fatalf("Update of an expired session: ok=%v err=%v; want false", ok, err)
	}
	if n, err := s.DeleteBySubject(ctx, "h"); n != 0 || err != nil {
		t.Fatalf("DeleteBySubject counts %d, %v for an expired session; want 0", n, err)
	}
	if n := rows(); n != 4 {
		t.Fatalf("%d rows after DeleteBySubject; want it to remove the expired row too (4)", n)
	}
}

// A second Create with an id in use is refused and changes nothing; a bad id
// or bad text is refused too.
func TestCreateNeverReplacesAnotherSession(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSessions(t)
	first := newSession("alice", time.Now().Add(time.Hour))
	if err := s.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := newSession("mallory", time.Now().Add(time.Hour))
	second.ID = first.ID
	if err := s.Create(ctx, second); err == nil {
		t.Fatal("Create with an id in use succeeded")
	}
	if got, ok, err := s.Get(ctx, first.ID); !ok || err != nil || got.Viewer.Subject != "alice" || got.RefreshToken != first.RefreshToken {
		t.Fatalf("the first session after the refused Create: %+v ok=%v err=%v", got, ok, err)
	}
	if err := s.Create(ctx, auth.Session{Viewer: auth.Viewer{Subject: "x"}, ExpiresAt: time.Now().Add(time.Hour)}); err == nil {
		t.Error("Create with an empty id succeeded")
	}
	bad := newSession("nul\x00", time.Now().Add(time.Hour))
	if err := s.Create(ctx, bad); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Create with a NUL in the subject = %v; want ErrInvalid", err)
	} else {
		noSessionSQL(t, "Create", err)
	}
}

// The classification of this package: a statement the database cuts off is
// ErrTimeout (the backend answers 503), the caller going away keeps its own
// error. A lock on the table makes every call wait.
func TestSessionQueriesClassifyTimeouts(t *testing.T) {
	ctx := context.Background()
	_, pool := newRepo(t, store.WithStatementTimeout(300*time.Millisecond))
	s, err := store.NewSessionStore(pool, newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	live := newSession("alice", time.Now().Add(time.Hour))
	if err := s.Create(ctx, live); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx)
	if _, err := holder.Exec(ctx, `LOCK TABLE auth_sessions IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func(ctx context.Context) error{
		"Create": func(ctx context.Context) error { return s.Create(ctx, newSession("bob", time.Now().Add(time.Hour))) },
		"Get":    func(ctx context.Context) error { _, _, err := s.Get(ctx, live.ID); return err },
		"Update": func(ctx context.Context) error { _, err := s.Update(ctx, live); return err },
		"Delete": func(ctx context.Context) error { return s.Delete(ctx, live.ID) },
		"Claim": func(ctx context.Context) error {
			_, err := s.Claim(ctx, live.ID, time.Now().Add(time.Minute))
			return err
		},
		"DeleteBySubject": func(ctx context.Context) error {
			_, err := s.DeleteBySubject(ctx, "alice")
			return err
		},
	}
	for name, call := range calls {
		start := time.Now()
		err := call(ctx)
		if !errors.Is(err, store.ErrTimeout) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Errorf("%s behind a lock = %v after %v; want ErrTimeout within seconds", name, err, time.Since(start))
			continue
		}
		noSessionSQL(t, name, err)
	}

	// The caller's deadline, shorter than the database's: its own error.
	for name, call := range calls {
		cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		err := call(cctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, store.ErrTimeout) {
			t.Errorf("%s past the caller's deadline = %v; want context.DeadlineExceeded and not ErrTimeout", name, err)
		}
	}
	cctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := calls["Get"](cctx); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrTimeout) {
		t.Errorf("Get cancelled by the caller = %v; want context.Canceled and not ErrTimeout", err)
	}

	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Get(ctx, live.ID); !ok || err != nil {
		t.Fatalf("Get after the lock is gone: ok=%v err=%v", ok, err)
	}
}

// Claim, on the clock of the store and with the table in view. Two servers
// share one clock here so that the end of a claim can be stepped to.
func TestClaimIsHeldUntilItsTimeUpdateOrDelete(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	advance := func(d time.Duration) { mu.Lock(); clock = clock.Add(d); mu.Unlock() }
	_, pool := newRepo(t)
	key := newKey(t)
	a, err := store.NewSessionStore(pool, key, store.WithSessionClock(now))
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.NewSessionStore(anotherPool(t, pool), key, store.WithSessionClock(now))
	if err != nil {
		t.Fatal(err)
	}
	claim := func(st *store.SessionStore, id string, d time.Duration) bool {
		t.Helper()
		ok, err := st.Claim(ctx, id, now().Add(d))
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	s := newSession("alice", now().Add(time.Hour))
	s.ClaimsAt = now()
	if err := a.Create(ctx, s); err != nil {
		t.Fatal(err)
	}

	if !claim(a, s.ID, 30*time.Second) {
		t.Fatal("the first Claim was refused")
	}
	if claim(b, s.ID, 30*time.Second) {
		t.Fatal("another server took a session that is held")
	}
	if claim(a, s.ID, 30*time.Second) {
		t.Fatal("the holder took it again before letting go")
	}
	// Held means held to the end, not to the middle: just before is still held, the time itself is free.
	advance(30*time.Second - time.Microsecond)
	if claim(b, s.ID, time.Minute) {
		t.Fatal("a claim ended a microsecond early")
	}
	advance(time.Microsecond)
	if !claim(b, s.ID, 30*time.Second) {
		t.Fatal("a claim that has reached its time still holds")
	}
	if claim(a, s.ID, 30*time.Second) {
		t.Fatal("the server that lost the claim took it back")
	}

	// A held session reads, updates and deletes as usual; Update lets go.
	if got, ok, err := a.Get(ctx, s.ID); !ok || err != nil || got.RefreshToken != s.RefreshToken {
		t.Fatalf("Get of a held session: %+v ok=%v err=%v", got, ok, err)
	}
	s.RefreshToken = "rotated"
	if ok, err := a.Update(ctx, s); !ok || err != nil {
		t.Fatalf("Update of a held session: ok=%v err=%v", ok, err)
	}
	if !claim(a, s.ID, 30*time.Second) {
		t.Fatal("Update did not end the claim")
	}
	var held bool
	if err := pool.QueryRow(ctx, `SELECT claimed_until IS NOT NULL FROM auth_sessions WHERE id_hash = $1`, sha(s.ID)).Scan(&held); err != nil || !held {
		t.Fatalf("a claim is not in the table: %v %v", held, err)
	}
	if err := b.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if claim(a, s.ID, time.Minute) {
		t.Fatal("Claim of a deleted session")
	}

	// Not found is not an error; an expired session cannot be claimed, held or not.
	if ok, err := a.Claim(ctx, newSession("x", now()).ID, now().Add(time.Minute)); ok || err != nil {
		t.Fatalf("Claim of an unknown id: ok=%v err=%v", ok, err)
	}
	short := newSession("bob", now().Add(10*time.Second))
	if err := a.Create(ctx, short); err != nil {
		t.Fatal(err)
	}
	advance(10 * time.Second)
	if claim(a, short.ID, time.Minute) {
		t.Fatal("Claim of an expired session")
	}

	// Two sessions are claimed apart, and a person signed out loses the claims with the rows.
	one, two := newSession("carol", now().Add(time.Hour)), newSession("carol", now().Add(time.Hour))
	for _, x := range []auth.Session{one, two} {
		if err := a.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if !claim(a, one.ID, time.Minute) || !claim(a, two.ID, time.Minute) {
		t.Fatal("two sessions of one person could not be claimed side by side")
	}
	if n, err := b.DeleteBySubject(ctx, "carol"); n != 2 || err != nil {
		t.Fatalf("DeleteBySubject of claimed sessions = %d, %v; want 2", n, err)
	}
}

// Many servers asking together: exactly one wins, however often it is tried.
func TestClaimGoesToExactlyOneOfManyServers(t *testing.T) {
	ctx := context.Background()
	_, pool := newRepo(t)
	key := newKey(t)
	var stores []*store.SessionStore
	for range 4 {
		st, err := store.NewSessionStore(anotherPool(t, pool), key)
		if err != nil {
			t.Fatal(err)
		}
		stores = append(stores, st)
	}
	for round := range 20 {
		s := newSession("alice", time.Now().Add(time.Hour))
		if err := stores[0].Create(ctx, s); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		start := make(chan struct{})
		for i := range 32 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ok, err := stores[i%len(stores)].Claim(ctx, s.ID, time.Now().Add(time.Minute))
				if err != nil {
					t.Error(err)
				}
				if ok {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}()
		}
		close(start)
		wg.Wait()
		if won != 1 {
			t.Fatalf("round %d: %d of 32 claims won; want exactly 1", round, won)
		}
	}
}
