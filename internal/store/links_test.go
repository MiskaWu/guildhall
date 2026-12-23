package store_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/auth"
	"guildhall/internal/auth/sessiontest"
	"guildhall/internal/store"
)

func newLinks(t *testing.T, opts ...store.SessionOption) (*store.LinkStore, *pgxpool.Pool, []byte) {
	t.Helper()
	_, pool := newRepo(t)
	key := newKey(t)
	s, err := store.NewLinkStore(pool, key, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s, pool, key
}

func newLink(subject, account string, expires time.Time) auth.Session {
	s := newSession(subject, expires)
	s.ID = account
	return s
}

// The behaviour every LinkStore has, on two pools of their own: two servers.
func TestLinkStoreConformance(t *testing.T) {
	sessiontest.RunLinks(t, func(t *testing.T) (auth.LinkStore, auth.LinkStore) {
		a, pool, key := newLinks(t)
		b, err := store.NewLinkStore(anotherPool(t, pool), key)
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	})
}

// An outside account's id is public and a session's id is the cookie: neither
// store finds what the other wrote, on the same database with the same key.
func TestLinksAndSessionsAreApart(t *testing.T) {
	ctx := context.Background()
	links, pool, key := newLinks(t)
	sessions, err := store.NewSessionStore(pool, key)
	if err != nil {
		t.Fatal(err)
	}
	link := newLink("alice", "100000000000000001", time.Now().Add(time.Hour))
	if ok, err := links.Connect(ctx, link, "alice_dc"); !ok || err != nil {
		t.Fatalf("Connect = %v, %v", ok, err)
	}
	sess := newSession("alice", time.Now().Add(time.Hour))
	if err := sessions.Create(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := sessions.Get(ctx, link.ID); ok || err != nil {
		t.Fatalf("a linked account read as a session: ok=%v err=%v", ok, err)
	}
	if _, ok, err := links.Get(ctx, sess.ID); ok || err != nil {
		t.Fatalf("a session read as a link: ok=%v err=%v", ok, err)
	}
	if n, err := links.DeleteBySubject(ctx, "alice"); n != 1 || err != nil {
		t.Fatalf("DeleteBySubject on links = %d, %v; want 1", n, err)
	}
	if _, ok, err := sessions.Get(ctx, sess.ID); !ok || err != nil {
		t.Fatalf("removing the links removed the session: ok=%v err=%v", ok, err)
	}
}

// What the table holds: the token only sealed, tied to its row, and under a
// key of its own.
func TestLinksAtRest(t *testing.T) {
	ctx := context.Background()
	links, pool, key := newLinks(t)
	a := newLink("alice", "100000000000000001", time.Now().Add(time.Hour))
	b := newLink("bob", "100000000000000002", time.Now().Add(time.Hour))
	for _, x := range []auth.Session{a, b} {
		if ok, err := links.Connect(ctx, x, "h"); !ok || err != nil {
			t.Fatalf("Connect = %v, %v", ok, err)
		}
	}
	var row string
	var sealed []byte
	if err := pool.QueryRow(ctx, `SELECT l::text, refresh_token FROM auth_links l WHERE account = $1`, a.ID).Scan(&row, &sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(a.RefreshToken)) || bytes.Contains([]byte(row), []byte(a.RefreshToken)) {
		t.Fatal("the refresh token is in the table in clear")
	}
	// bob's row given alice's token: it does not open there.
	if _, err := pool.Exec(ctx, `UPDATE auth_links SET refresh_token = $1 WHERE account = $2`, sealed, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := links.Get(ctx, b.ID); ok || err != nil {
		t.Fatalf("a token moved to another row opened: ok=%v err=%v", ok, err)
	}
	// The same row and id in the sessions table, same secret: the key differs.
	if _, err := pool.Exec(ctx, `
		INSERT INTO auth_sessions (id_hash, subject, name, groups, refresh_token, claims_at, expires_at)
		SELECT sha256(account::bytea), subject, name, groups, refresh_token, claims_at, expires_at FROM auth_links WHERE account = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	sessions, err := store.NewSessionStore(pool, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := sessions.Get(ctx, a.ID); ok || err != nil {
		t.Fatalf("a link's token opened as a session's: ok=%v err=%v", ok, err)
	}
	// Another key: as if there were no link.
	other, err := store.NewLinkStore(pool, newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := other.Get(ctx, a.ID); ok || err != nil {
		t.Fatalf("read under another key: ok=%v err=%v", ok, err)
	}
	if _, ok, err := links.Get(ctx, a.ID); !ok || err != nil {
		t.Fatalf("control: alice's own row reads: ok=%v err=%v", ok, err)
	}
	if _, err := store.NewLinkStore(pool, key[:31]); err == nil {
		t.Fatal("a 31 byte key was accepted")
	}
}

// Connecting clears out expired links, as creating a session does.
func TestExpiredLinksAreDeleted(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	links, pool, _ := newLinks(t, store.WithSessionClock(func() time.Time { return now }))
	if ok, err := links.Connect(ctx, newLink("alice", "1", now.Add(time.Hour)), "h"); !ok || err != nil {
		t.Fatalf("Connect = %v, %v", ok, err)
	}
	now = now.Add(2 * time.Hour)
	if ok, err := links.Connect(ctx, newLink("bob", "2", now.Add(time.Hour)), "h"); !ok || err != nil {
		t.Fatalf("Connect = %v, %v", ok, err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM auth_links`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows after the purge = %d, %v; want 1", n, err)
	}
}

// Between two purges an expired row is still in the table. It must not count:
// not listed, not kept alive, and no reason to refuse someone else.
func TestExpiredLinkStillInTheTable(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	links, pool, _ := newLinks(t, store.WithSessionClock(func() time.Time { return now }))
	if ok, err := links.Connect(ctx, newLink("alice", "1", now.Add(10*time.Second)), "h"); !ok || err != nil {
		t.Fatalf("Connect = %v, %v", ok, err)
	}
	now = now.Add(20 * time.Second) // expired, and the next purge is not due yet
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM auth_links`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("control: rows = %d, %v; want the expired one", n, err)
	}
	if got, err := links.Linked(ctx, "alice"); len(got) != 0 || err != nil {
		t.Errorf("Linked = %v, %v; want none", got, err)
	}
	if got, err := links.Stale(ctx, now.Add(time.Hour)); len(got) != 0 || err != nil {
		t.Errorf("Stale = %v, %v; want none", got, err)
	}
	if ok, err := links.Connect(ctx, newLink("bob", "1", now.Add(time.Hour)), "bob_dc"); !ok || err != nil {
		t.Errorf("Connect over an expired link = %v, %v; want true", ok, err)
	}
	if got, err := links.Linked(ctx, "bob"); len(got) != 1 || err != nil {
		t.Errorf("Linked = %v, %v; want bob's", got, err)
	}
}

func TestLinkErrorsAreClassified(t *testing.T) {
	links, _, _ := newLinks(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, call := range map[string]func() error{
		"Connect": func() error {
			_, err := links.Connect(ctx, newLink("a", "1", time.Now().Add(time.Hour)), "h")
			return err
		},
		"Linked": func() error { _, err := links.Linked(ctx, "a"); return err },
		"Stale":  func() error { _, err := links.Stale(ctx, time.Now()); return err },
		"Get":    func() error { _, _, err := links.Get(ctx, "1"); return err },
	} {
		err := call()
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s with a cancelled context: %v; want context.Canceled", name, err)
			continue
		}
		noSessionSQL(t, name, err)
	}
	if _, err := links.Connect(context.Background(), newLink("a", "", time.Now().Add(time.Hour)), "h"); err == nil {
		t.Error("an empty account was accepted")
	}
}
