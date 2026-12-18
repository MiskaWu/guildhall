package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// noSQL fails when a message could quote a statement or the database's own
// error text: the layers above may show these messages to users.
func noSQL(t *testing.T, what string, err error) {
	t.Helper()
	msg := strings.ToLower(err.Error())
	for _, leak := range []string{"select", "insert", "update", "delete", "from ", "where", "sqlstate", "error:", "$1", "documents", "versions", "sharings"} {
		if strings.Contains(msg, leak) {
			t.Errorf("%s: the message %q contains %q", what, err.Error(), leak)
		}
	}
}

// PostgreSQL cannot hold NUL or invalid UTF-8 in text. The domain rejects
// those first; this is the last line of defence, and it must still say
// ErrInvalid (the API answers 422), never a plain error (500), without
// quoting the SQL, and a rejected Save must write nothing.
func TestTextPostgreSQLRejectsIsInvalid(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	good := sample()
	if err := repo.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	before, _ := repo.Load(ctx, "hero")

	// Each case adds version 3 (with bytes) and a sharing, then breaks one field.
	cases := map[string]func(d *knowledge.Document){
		"title":    func(d *knowledge.Document) { d.Versions[2].Title += "\x00" },
		"text":     func(d *knowledge.Document) { d.Versions[2].Text = "a\x00b" },
		"author":   func(d *knowledge.Document) { d.Versions[2].Author = "\x00" },
		"not utf8": func(d *knowledge.Document) { d.Versions[2].Text = "\xff\xfe" },
		"sharing":  func(d *knowledge.Document) { d.Sharings[3].Channel = "x\x00" },
	}
	for name, breakIt := range cases {
		d, _ := repo.Load(ctx, "hero")
		d.Versions = append(d.Versions, version(3, "v3", "plain", []byte("third")))
		d.Sharings = append(d.Sharings, sharing("x", "nas", "a", "2026-12-18", 3))
		breakIt(&d)
		err := repo.Save(ctx, d)
		if !errors.Is(err, knowledge.ErrInvalid) || errors.Is(err, knowledge.ErrConflict) {
			t.Errorf("%s: Save = %v; want ErrInvalid", name, err)
			continue
		}
		noSQL(t, name, err)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) {
			t.Errorf("%s: the database error must stay reachable for logs", name)
		}
		if got, _ := repo.Load(ctx, "hero"); !reflect.DeepEqual(got, before) {
			t.Errorf("%s: a rejected Save changed the document", name)
		}
		if _, err := repo.Raw(ctx, "hero", 3); !errors.Is(err, knowledge.ErrNotFound) {
			t.Errorf("%s: Raw(3) after a rejected Save: %v; want ErrNotFound", name, err)
		}
	}

	err := repo.Save(ctx, knowledge.Document{ID: "bad\x00id"})
	if !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Save with a NUL in the ID = %v; want ErrInvalid", err)
	} else {
		noSQL(t, "save id", err)
	}
	_, err = repo.Load(ctx, "bad\x00id")
	if !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Load with a NUL in the ID = %v; want ErrInvalid", err)
	} else {
		noSQL(t, "load id", err)
	}
	_, err = repo.Text(ctx, "bad\x00id", 1)
	if !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Text with a NUL in the ID = %v; want ErrInvalid", err)
	} else {
		noSQL(t, "text id", err)
	}
	_, err = repo.Candidates(ctx, knowledge.Viewer{Admin: true}, knowledge.Query{Terms: "a\x00b"}, "", 10)
	if !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Candidates with a NUL term = %v; want ErrInvalid", err)
	} else {
		noSQL(t, "candidates", err)
	}
}

func TestStatementTimeoutIsSetOnTheWholePool(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		opts []store.Option
		want string
	}{
		{"default", nil, "5s"},
		{"configured", []store.Option{store.WithStatementTimeout(750 * time.Millisecond)}, "750ms"},
		{"off", []store.Option{store.WithStatementTimeout(0)}, "0"},
	} {
		pool := newPool(t, c.opts...)
		for i := 0; i < 3; i++ { // several connections, not just the first
			var got string
			if err := pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&got); err != nil || got != c.want {
				t.Errorf("%s: statement_timeout = %q, %v; want %q", c.name, got, err, c.want)
			}
		}
	}
}

// A slow statement is cut off, and a statement stuck behind a lock too: lock
// waits count. The lock is what makes this deterministic.
func TestSlowStatementsAreCutOff(t *testing.T) {
	ctx := context.Background()
	repo, pool := newRepo(t, store.WithStatementTimeout(300*time.Millisecond))
	if err := repo.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	_, err := pool.Exec(ctx, `SELECT pg_sleep(30)`)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "57014" || time.Since(start) > 5*time.Second {
		t.Fatalf("pg_sleep(30) = %v after %v; want a cancelled statement within seconds", err, time.Since(start))
	}

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx)
	if _, err := holder.Exec(ctx, `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	blocked := map[string]func() error{
		"Load":       func() error { _, err := repo.Load(ctx, "hero"); return err },
		"Text":       func() error { _, err := repo.Text(ctx, "hero", 1); return err },
		"Save":       func() error { return repo.Save(ctx, knowledge.Document{ID: "new"}) },
		"Candidates": func() error { _, err := repo.Candidates(ctx, viewers[5], knowledge.Query{}, "", 10); return err },
	}
	for name, call := range blocked {
		start := time.Now()
		err := call()
		if name == "Text" {
			// Text reads versions, which the lock does not touch.
			if err != nil {
				t.Errorf("Text = %v; the lock on documents must not block it", err)
			}
			continue
		}
		if !errors.Is(err, store.ErrTimeout) || time.Since(start) > 5*time.Second {
			t.Errorf("%s behind a lock = %v after %v; want ErrTimeout within seconds", name, err, time.Since(start))
			continue
		}
		noSQL(t, name, err)
	}

	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Load(ctx, "hero"); err != nil || got.Rev != 1 {
		t.Fatalf("Load after the lock is gone = %+v, %v", got, err)
	}
}
