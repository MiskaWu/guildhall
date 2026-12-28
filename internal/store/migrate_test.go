package store_test

import (
	"context"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
	"guildhall/migrations"
)

// files returns the embedded migrations up to and including version max, as a
// build that knows only those would carry them, plus extra files.
func files(t *testing.T, max int, extra map[string]string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	all, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range all {
		prefix, _, _ := strings.Cut(name, "_")
		if n, err := strconv.Atoi(prefix); err != nil || n > max {
			continue
		}
		body, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = &fstest.MapFile{Data: body}
	}
	for name, body := range extra {
		out[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return out
}

// latest is the highest version among the embedded migrations.
func latest(t *testing.T) int {
	t.Helper()
	all := files(t, 1<<30, nil)
	max := 0
	for name := range all {
		prefix, _, _ := strings.Cut(name, "_")
		n, err := strconv.Atoi(prefix)
		if err != nil {
			t.Fatalf("migration %q is not named NNNN_name.sql", name)
		}
		max = max2(max, n)
	}
	return max
}

func max2(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// file names a fake migration of a version later than every real one.
func later(t *testing.T, offset int, name string) string {
	return fmt.Sprintf("%04d_%s.sql", latest(t)+offset, name)
}

type warnings []string

func (w *warnings) add(msg string) { *w = append(*w, msg) }

func TestMigrate(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	for i := 0; i < 2; i++ { // the second run must change nothing
		if err := store.Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT version, breaking FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[int]bool{}
	for rows.Next() {
		var v int
		var breaking bool
		if err := rows.Scan(&v, &breaking); err != nil {
			t.Fatal(err)
		}
		got[v] = breaking
	}
	// Each file says what it is, and the log keeps it: the first has no
	// declaration and is recorded as breaking, the cautious answer; the rest
	// are recorded as they declared.
	declared := regexp.MustCompile(`(?m)^-- breaking: (yes|no)$`)
	for name, f := range files(t, 1<<30, nil) {
		prefix, _, _ := strings.Cut(name, "_")
		version, _ := strconv.Atoi(prefix)
		want := true
		if m := declared.FindStringSubmatch(string(f.Data)); m != nil {
			want = m[1] == "yes"
		} else if version > 1 {
			t.Fatalf("%s has no breaking declaration", name)
		}
		if breaking, ok := got[version]; !ok || breaking != want {
			t.Errorf("migration %d recorded as breaking = %v (recorded: %v); the file says %v", version, breaking, ok, want)
		}
	}
	if len(got) != len(files(t, 1<<30, nil)) {
		t.Errorf("%d migrations recorded for %d files", len(got), len(files(t, 1<<30, nil)))
	}
}

func TestMigrateRefusesEditedFiles(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = 'edited' WHERE version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, pool); err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("migrate with a changed checksum: %v; want an edited-file error", err)
	}
}

// An older build meets a database a newer one has migrated. It stops only for
// a migration marked breaking; one that is not is a warning.
func TestOlderBuildOnANewerDatabase(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	if err := store.Migrate(ctx, pool); err != nil { // the newest build
		t.Fatal(err)
	}

	var w warnings
	if err := store.MigrateFS(ctx, pool, files(t, 1, nil), w.add); err != nil {
		t.Fatalf("a build that knows only migration 1 on a database with the non-breaking ones after it: %v", err)
	}
	if len(w) != len(files(t, latest(t), nil))-1 || !strings.Contains(w[0], "0002_recorded_by") || !strings.Contains(w[1], "0003_search_text") {
		t.Fatalf("warnings = %q; want one for each unknown migration, in order", w)
	}

	// The same database, once a breaking migration has been applied.
	next := latest(t) + 1
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum, breaking) VALUES ($1, 'drop_old_columns', 'x', true)`, next); err != nil {
		t.Fatal(err)
	}
	w = nil
	err := store.MigrateFS(ctx, pool, files(t, latest(t), nil), w.add)
	if err == nil || !strings.Contains(err.Error(), "breaking") || !strings.Contains(err.Error(), fmt.Sprintf("%04d_drop_old_columns", next)) {
		t.Fatalf("a build that does not know breaking migration %d: %v; want a refusal naming it", next, err)
	}
	if len(w) != 0 {
		t.Fatalf("a refusal must not also warn: %q", w)
	}
	// The real Migrate does not know it either.
	if err := store.Migrate(ctx, pool); err == nil {
		t.Fatal("Migrate accepted a database with an unknown breaking migration")
	}
}

// Going back from the build that brought Team Tracker (0010) to the one before
// it: that build starts on the new database, says so once, and reads and
// writes its own tables; the tickets are still there for the way forward.
func TestBuildBeforeTheTrackerOnItsDatabase(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO tracker_people (subject, name, first_seen, last_seen) VALUES ('u', 'U', now(), now())`,
		`INSERT INTO tracker_tickets (kind, state, title, reporter, created, updated) VALUES ('bug', 'triage', 'T', 'u', now(), now())`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var w warnings
	if err := store.MigrateFS(ctx, pool, files(t, 9, nil), w.add); err != nil {
		t.Fatalf("the build before 0010: %v", err)
	}
	if len(w) != len(files(t, latest(t), nil))-len(files(t, 9, nil)) || !strings.Contains(w[0], "0010_tracker") {
		t.Fatalf("warnings = %q; want 0010_tracker first", w)
	}
	repo := store.New(pool)
	d := knowledge.Document{ID: "d", Allowed: true, Checked: t0, Versions: []knowledge.Version{version(1, "T", "text", []byte("x"))},
		Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Load(ctx, "d"); err != nil || len(got.Versions) != 1 {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM tracker_tickets`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d tickets left, %v", n, err)
	}
}

// A database nobody declared anything for (the schema_migrations table of the
// first build has no breaking column) is read as breaking: the cautious answer.
func TestUnknownMigrationOfAnOldLogIsBreaking(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (version integer PRIMARY KEY, name text NOT NULL,
		checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES (9999, 'future', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, pool); err == nil || !strings.Contains(err.Error(), "9999") {
		t.Fatalf("migrate on a newer database: %v; want an unknown-version error", err)
	}
}

func TestMigrationsAfterTheFirstMustDeclareBreaking(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	for name, body := range map[string]string{
		"0002_silent.sql":  "CREATE TABLE silent (x int);",
		"0002_typo.sql":    "-- breaking: maybe\nCREATE TABLE typo (x int);",
		"0002_twice.sql":   "-- breaking: no\n-- breaking: yes\nCREATE TABLE twice (x int);",
		"0002_late.sql":    "CREATE TABLE late (x int);\n-- breaking: no\n",
		"0002_no_name.sql": "",
	} {
		err := store.MigrateFS(ctx, pool, files(t, 1, map[string]string{name: body}), func(string) {})
		if err == nil {
			t.Errorf("%s was accepted", name)
		} else if !strings.Contains(err.Error(), name) {
			t.Errorf("%s: error %q does not name the file", name, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = current_schema()`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d tables exist after refused migrations (%v); nothing may run", n, err)
	}
}

// A migration may run outside a transaction, for statements that cannot be in
// one, such as CREATE INDEX CONCURRENTLY.
func TestMigrationWithoutATransaction(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	quiet := func(string) {}

	// One that did not declare it fails like PostgreSQL says, and leaves nothing behind.
	name := later(t, 1, "index")
	inTx := files(t, latest(t), map[string]string{
		name: "-- breaking: no\nCREATE INDEX CONCURRENTLY sharings_url ON sharings (url);"})
	if err := store.MigrateFS(ctx, pool, inTx, quiet); err == nil || !strings.Contains(err.Error(), name[:len(name)-4]) {
		t.Fatalf("CONCURRENTLY inside a transaction: %v; want a failure naming the migration", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = $1`, latest(t)+1).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the failed migration is recorded (%d, %v)", n, err)
	}

	outside := files(t, latest(t), map[string]string{
		name: "-- breaking: no\n-- transaction: no\nCREATE INDEX CONCURRENTLY sharings_url ON sharings (url);"})
	if err := store.MigrateFS(ctx, pool, outside, quiet); err != nil {
		t.Fatalf("declared without a transaction: %v", err)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = 'sharings_url'`).Scan(&valid); err != nil || !valid {
		t.Fatalf("index sharings_url: valid = %v, %v", valid, err)
	}
	var breaking bool
	if err := pool.QueryRow(ctx, `SELECT breaking FROM schema_migrations WHERE version = $1`, latest(t)+1).Scan(&breaking); err != nil || breaking {
		t.Fatalf("the new migration recorded as breaking = %v, %v; want recorded and not breaking", breaking, err)
	}
	if err := store.MigrateFS(ctx, pool, outside, quiet); err != nil {
		t.Fatalf("second run: %v", err)
	}

	// The connection that ran it goes back to the pool in its normal state.
	var timeout string
	if err := pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&timeout); err != nil || timeout != "5s" {
		t.Fatalf("statement_timeout after a migration = %q, %v; want the pool's 5s back", timeout, err)
	}
	var held int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND granted`).Scan(&held); err != nil || held != 0 {
		t.Fatalf("%d advisory locks still held after Migrate (%v)", held, err)
	}
}

// Upgrading a database made by the first build: its rows survive, the new
// columns read as unknown, and what was stored is searchable by the new
// search text without anyone saving it again.
func TestUpgradeKeepsExistingRows(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	quiet := func(string) {}
	// The first build's log has no breaking column; reproduce that by hand.
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (version integer PRIMARY KEY, name text NOT NULL,
		checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	first := files(t, 1, nil)
	body, err := fs.ReadFile(first, "0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(body)); err != nil {
		t.Fatal(err)
	}
	var sum string
	if err := pool.QueryRow(ctx, `SELECT encode(sha256($1::bytea), 'hex')`, body).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	const oldText = "Kelvin \u212A and \u017Ftone" // the Kelvin sign and the long s fold to k and s
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO schema_migrations (version, name, checksum) VALUES (1, 'init', $1)`, []any{sum}},
		{`INSERT INTO documents (id, rev, epoch, allowed, missing, restored) VALUES ('Old-Doc', 1, 1, true, false, false)`, nil},
		{`INSERT INTO versions (doc, n, digest, title, author, name, body, captured, raw)
			VALUES ('Old-Doc', 1, 'd', 'Old TITLE', 'Ann', 'f.md', $1, now(), 'raw')`, []any{oldText}},
		{`INSERT INTO sharings (doc, pos, grp, source, channel, shared_by, shared_on, url, version, recorded)
			VALUES ('Old-Doc', 0, 'x', 'nas', 'c', 'bob', '2026-12-01', 'u', 1, now())`, nil},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}

	if err := store.MigrateFS(ctx, pool, files(t, latest(t), nil), quiet); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	repo := store.New(pool)
	got, err := repo.Load(ctx, "Old-Doc")
	if err != nil || len(got.Sharings) != 1 {
		t.Fatalf("Load after the upgrade = %+v, %v", got, err)
	}
	if got.Sharings[0].RecordedBy != (knowledge.Recorder{}) {
		t.Fatalf("RecordedBy of a row from before = %+v; want empty strings", got.Sharings[0].RecordedBy)
	}
	viewer := knowledge.Viewer{Subject: "u", Groups: []string{"x"}}
	for _, term := range []string{"old-doc", "title", "ann", "f.md", "kelvin", "stone"} {
		docs, err := repo.Candidates(ctx, viewer, knowledge.Query{Terms: term}, "", 10)
		if err != nil || len(docs) != 1 || docs[0].Versions[0].Text != oldText {
			t.Errorf("Candidates for %q after the upgrade = %+v, %v; want the old document with its text", term, docs, err)
		}
	}
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("the real migrations on an upgraded database: %v", err)
	}
}

// The search text is lower-cased in ASCII only, whatever the database's locale
// would do with other letters, and folds the four runes that reach an ASCII
// letter.
func TestSearchTextIsNormalizedWhateverTheLocale(t *testing.T) {
	ctx := context.Background()
	repo, pool := newRepo(t)
	v := version(1, "\u0130STANBUL \u00DCNITE", "Kelvin \u212A, \u017Ftone, \u0131s\u0131 \u00C9COLE ABC xyz", []byte("x"))
	v.Author, v.Name = "Zed \u00D6mer", "SPEC.MD"
	d := knowledge.Document{ID: "Doc-ID", Allowed: true, Checked: t0, Versions: []knowledge.Version{v},
		Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	var hay string
	if err := pool.QueryRow(ctx, `SELECT hay FROM versions WHERE doc = 'Doc-ID'`).Scan(&hay); err != nil {
		t.Fatal(err)
	}
	// Letters outside A-Z (\u00DC, \u00D6, \u00C9) keep their case; the four runes become i, i, s, k.
	want := "doc-id istanbul \u00DCnite zed \u00D6mer spec.md kelvin k, stone, isi \u00C9cole abc xyz"
	if hay != want {
		t.Fatalf("hay = %q\nwant  %q", hay, want)
	}
}
