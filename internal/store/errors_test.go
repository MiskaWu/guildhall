package store_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgxpool"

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

// The caller going away is not the database being slow: a cancelled context
// stays context.Canceled and an expired one context.DeadlineExceeded, never
// ErrTimeout. The backend answers 503 to ErrTimeout only.
//
// pgx can end a cancelled statement in two ways. By default it drops the
// connection and returns the context's error. Configured to send a cancel
// request instead (the usual production setting: the connection survives), the
// server ends the statement with SQLSTATE 57014, the code the statement
// timeout uses too; that is where the two must be told apart.
func TestCallerCancellationIsNotATimeout(t *testing.T) {
	for name, tweak := range map[string]func(*pgxpool.Config){
		"drop the connection": nil,
		"send a cancel request": func(cfg *pgxpool.Config) {
			cfg.ConnConfig.BuildContextWatcherHandler = func(c *pgconn.PgConn) ctxwatch.Handler {
				return &pgconn.CancelRequestContextWatcherHandler{Conn: c, DeadlineDelay: 5 * time.Second}
			}
		},
	} {
		t.Run(name, func(t *testing.T) { cancellationIsNotATimeout(t, tweak) })
	}
}

func cancellationIsNotATimeout(t *testing.T, tweak func(*pgxpool.Config)) {
	repo, pool := newRepoWith(t, tweak, store.WithStatementTimeout(0)) // no timeout of the database's own
	if err := repo.Save(context.Background(), sample()); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err := holder.Exec(context.Background(), `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func(context.Context) error{
		"Load": func(ctx context.Context) error { _, err := repo.Load(ctx, "hero"); return err },
		"Save": func(ctx context.Context) error { return repo.Save(ctx, knowledge.Document{ID: "new"}) },
		"Candidates": func(ctx context.Context) error {
			_, err := repo.Candidates(ctx, viewers[5], knowledge.Query{}, "", 10)
			return err
		},
	}
	for name, call := range calls {
		for i, delay := range []time.Duration{0, 20 * time.Millisecond, 120 * time.Millisecond, 120 * time.Millisecond, 250 * time.Millisecond} {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(delay, cancel)
			err := call(ctx)
			cancel()
			if !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrTimeout) {
				t.Errorf("%s cancelled after %v (try %d) = %v; want context.Canceled and not ErrTimeout", name, delay, i, err)
			}
			noSQL(t, name, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		err := call(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, store.ErrTimeout) {
			t.Errorf("%s past the caller's deadline = %v; want context.DeadlineExceeded and not ErrTimeout", name, err)
		}
	}
}

// A database timeout that fires while the caller is still waiting is
// ErrTimeout, and the caller's context is fine afterwards.
func TestTimeoutLeavesTheCallersContextAlone(t *testing.T) {
	repo, pool := newRepo(t, store.WithStatementTimeout(200*time.Millisecond))
	holder, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err := holder.Exec(context.Background(), `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = repo.Load(ctx, "hero")
	if !errors.Is(err, store.ErrTimeout) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("Load = %v (context: %v); want ErrTimeout only", err, ctx.Err())
	}
}

// Storing text costs time in proportion to its size (see textAllowance): a
// big text is not cut off by a timeout meant for stuck statements, and the
// allowance ends with the transaction.
func TestSaveTimeoutGrowsWithTheText(t *testing.T) {
	ctx := context.Background()
	repo, pool := newRepoWith(t, func(cfg *pgxpool.Config) { cfg.MaxConns = 1 }, store.WithStatementTimeout(150*time.Millisecond))
	var text strings.Builder
	for i := 0; text.Len() < 10<<20; i++ {
		fmt.Fprintf(&text, "word%d unique%d ", i, i*7919)
	}
	d := knowledge.Document{ID: "big", Allowed: true, Checked: t0,
		Versions: []knowledge.Version{version(1, "Big", text.String(), []byte("x"))},
		Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
	start := time.Now()
	if err := repo.Save(ctx, d); err != nil {
		t.Fatalf("Save of %d MiB of text under a 150 ms timeout = %v after %v", text.Len()>>20, err, time.Since(start))
	}
	var timeout string
	if err := pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&timeout); err != nil || timeout != "150ms" {
		t.Fatalf("statement_timeout after the Save = %q, %v; want the pool's 150ms back", timeout, err)
	}
}

// A pool without a statement timeout stays without one.
func TestSaveAllowanceKeepsTimeoutOff(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t, store.WithStatementTimeout(0))
	d := knowledge.Document{ID: "big", Allowed: true, Checked: t0,
		Versions: []knowledge.Version{version(1, "Big", strings.Repeat("abc def ", 2<<17), []byte("x"))},
		Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
}
