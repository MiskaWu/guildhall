package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/migrations"
)

// migrationLock serializes concurrent Migrate calls on one database.
const migrationLock = 0x6755_1d4a_11

// migration is one embedded SQL file. The rules for writing one are in
// migrations/README.md.
type migration struct {
	version       int
	name          string
	checksum      string
	sql           string
	breaking      bool // an older build cannot run on the database once this is applied
	transactional bool // run in a transaction together with its record
}

var directive = regexp.MustCompile(`(?i)^--\s*(breaking|transaction)\s*:\s*(yes|no)\s*$`)

// header reads the declarations in the leading comment lines of a migration.
// declared is false when the file does not say whether it is breaking.
func header(body string) (breaking, transactional, declared bool, err error) {
	transactional = true
	seen := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "--") {
			break
		}
		m := directive.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key, yes := strings.ToLower(m[1]), strings.EqualFold(m[2], "yes")
		if seen[key] {
			return false, false, false, fmt.Errorf("%q is declared twice", key)
		}
		seen[key] = true
		if key == "breaking" {
			breaking, declared = yes, true
		} else {
			transactional = yes
		}
	}
	if !declared {
		breaking = true // not saying is the cautious answer
	}
	return breaking, transactional, declared, nil
}

// load reads the migrations of files in version order. Every migration after
// the first must declare whether it is breaking.
func load(files fs.FS) ([]migration, error) {
	entries, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	var list []migration
	for _, file := range entries {
		prefix, name, ok := strings.Cut(strings.TrimSuffix(file, ".sql"), "_")
		version, err := strconv.Atoi(prefix)
		if !ok || err != nil || version < 1 {
			return nil, fmt.Errorf("store: migration %q must be named NNNN_name.sql", file)
		}
		body, err := fs.ReadFile(files, file)
		if err != nil {
			return nil, err
		}
		breaking, transactional, declared, err := header(string(body))
		if err != nil {
			return nil, fmt.Errorf("store: migration %q: %w", file, err)
		}
		if !declared && version > 1 {
			return nil, fmt.Errorf("store: migration %q must declare \"-- breaking: yes\" or \"-- breaking: no\" in its header", file)
		}
		sum := sha256.Sum256(body)
		list = append(list, migration{version, name, hex.EncodeToString(sum[:]), string(body), breaking, transactional})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].version < list[j].version })
	for i := 1; i < len(list); i++ {
		if list[i].version == list[i-1].version {
			return nil, fmt.Errorf("store: two migrations share version %d", list[i].version)
		}
	}
	return list, nil
}

// Migrate applies the embedded migrations that the database has not recorded
// yet and records each one, with its checksum and whether it is breaking, in
// schema_migrations. It refuses a database whose recorded history does not
// match the files: an edited file, or a migration this build does not know and
// that is marked breaking. A migration this build does not know and that is
// not breaking is only logged as a warning: the build can still run on it.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return MigrateFS(ctx, pool, migrations.Files, func(msg string) { slog.Warn(msg) })
}

// MigrateFS is Migrate for the migrations in files, reporting warnings to
// warn. It exists so tests can play an older or newer build.
func MigrateFS(ctx context.Context, pool *pgxpool.Pool, files fs.FS, warn func(string)) (err error) {
	list, err := load(files)
	if err != nil {
		return err
	}

	// One connection for the whole run: the lock below belongs to the session.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	locked := false
	defer func() {
		// Leave the connection as the pool expects it. If that cannot be done,
		// close it: that also frees the lock.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if conn.Conn().IsClosed() {
			conn.Release()
			return
		}
		if _, e := conn.Exec(cctx, `RESET statement_timeout`); e == nil && (!locked || unlock(cctx, conn) == nil) {
			conn.Release()
			return
		}
		conn.Hijack().Close(cctx)
	}()

	// A migration may legitimately run, and wait for the lock, longer than the
	// pool's statement timeout.
	if _, err := conn.Exec(ctx, `SET statement_timeout = 0`); err != nil {
		return fmt.Errorf("store: migrate timeout: %w", err)
	}
	if err := lock(ctx, conn); err != nil {
		return fmt.Errorf("store: migrate lock: %w", err)
	}
	locked = true

	if err := ensureLog(ctx, conn); err != nil {
		return err
	}
	type record struct {
		name     string
		checksum string
		breaking bool
	}
	rows, err := conn.Query(ctx, `SELECT version, name, checksum, breaking FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("store: migrate read: %w", err)
	}
	applied := map[int]record{}
	for rows.Next() {
		var version int
		var r record
		if err := rows.Scan(&version, &r.name, &r.checksum, &r.breaking); err != nil {
			rows.Close()
			return fmt.Errorf("store: migrate read: %w", err)
		}
		applied[version] = r
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: migrate read: %w", err)
	}

	known := map[int]bool{}
	for _, m := range list {
		known[m.version] = true
	}
	var unknown []int
	for version := range applied {
		if !known[version] {
			unknown = append(unknown, version)
		}
	}
	sort.Ints(unknown)
	for _, version := range unknown {
		r := applied[version]
		if r.breaking {
			return fmt.Errorf("store: database has breaking migration %04d_%s that this build does not know: run the build that applied it, or a newer one", version, r.name)
		}
		warn(fmt.Sprintf("store: database has migration %04d_%s that this build does not know; it is not breaking, so this build keeps running without what it adds", version, r.name))
	}
	for _, m := range list {
		if r, done := applied[m.version]; done && r.checksum != m.checksum {
			return fmt.Errorf("store: migration %04d_%s was edited after it was applied", m.version, m.name)
		}
	}

	for _, m := range list {
		if _, done := applied[m.version]; done {
			continue
		}
		if err := apply(ctx, conn, m); err != nil {
			return fmt.Errorf("store: migration %04d_%s: %w", m.version, m.name, err)
		}
	}
	return nil
}

// lock takes the migration lock, polling for it. Waiting inside one
// pg_advisory_lock statement would deadlock with CREATE INDEX CONCURRENTLY:
// that statement waits for every other statement in the database that started
// before it did, which includes a waiting pg_advisory_lock of another
// instance, which waits for the lock the first one holds.
func lock(ctx context.Context, conn *pgxpool.Conn) error {
	for {
		var got bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, int64(migrationLock)).Scan(&got); err != nil {
			return err
		}
		if got {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func unlock(ctx context.Context, conn *pgxpool.Conn) error {
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_advisory_unlock($1)`, int64(migrationLock)).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errors.New("migration lock was not held")
	}
	return nil
}

// ensureLog creates schema_migrations and gives a table made by an earlier
// build the breaking column. Existing rows read as breaking, the cautious
// answer for migrations that never said.
func ensureLog(ctx context.Context, conn *pgxpool.Conn) error {
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    integer     PRIMARY KEY,
		name       text        NOT NULL,
		checksum   text        NOT NULL,
		breaking   boolean     NOT NULL DEFAULT true,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("store: migrate table: %w", err)
	}
	var has bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'schema_migrations' AND column_name = 'breaking')`).Scan(&has); err != nil {
		return fmt.Errorf("store: migrate table: %w", err)
	}
	if !has {
		if _, err := conn.Exec(ctx, `ALTER TABLE schema_migrations ADD COLUMN breaking boolean NOT NULL DEFAULT true`); err != nil {
			return fmt.Errorf("store: migrate table: %w", err)
		}
	}
	return nil
}

const insertRecord = `INSERT INTO schema_migrations (version, name, checksum, breaking) VALUES ($1, $2, $3, $4)`

// apply runs one migration. A transactional one commits together with its
// record. One that declared "transaction: no" runs as a statement of its own
// and is recorded after it succeeded, so an interrupted run is run again.
func apply(ctx context.Context, conn *pgxpool.Conn, m migration) error {
	if !m.transactional {
		if _, err := conn.Exec(ctx, m.sql); err != nil {
			return err
		}
		_, err := conn.Exec(ctx, insertRecord, m.version, m.name, m.checksum, m.breaking)
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, m.sql); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, insertRecord, m.version, m.name, m.checksum, m.breaking); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
