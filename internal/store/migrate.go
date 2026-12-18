package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/migrations"
)

// migrationLock serializes concurrent Migrate calls on one database.
const migrationLock = 0x6755_1d4a_11

type migration struct {
	version  int
	name     string
	checksum string
	sql      string
}

// load reads the embedded migrations in version order.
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
		sum := sha256.Sum256(body)
		list = append(list, migration{version, name, hex.EncodeToString(sum[:]), string(body)})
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
// yet, all in one transaction. It records each applied version with a checksum
// in schema_migrations and refuses a database whose recorded history does not
// match the files (edited file, or a version this binary does not know).
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := load(migrations.Files)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	defer tx.Rollback(ctx)

	// A migration may legitimately run longer than the pool's statement timeout.
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		return fmt.Errorf("store: migrate timeout: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(migrationLock)); err != nil {
		return fmt.Errorf("store: migrate lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    integer     PRIMARY KEY,
		name       text        NOT NULL,
		checksum   text        NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("store: migrate table: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("store: migrate read: %w", err)
	}
	applied := map[int]string{}
	for rows.Next() {
		var version int
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return fmt.Errorf("store: migrate read: %w", err)
		}
		applied[version] = checksum
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: migrate read: %w", err)
	}

	known := map[int]bool{}
	for _, m := range list {
		known[m.version] = true
	}
	for version := range applied {
		if !known[version] {
			return fmt.Errorf("store: database has migration %d that this build does not know", version)
		}
	}
	for _, m := range list {
		if sum, done := applied[m.version]; done {
			if sum != m.checksum {
				return fmt.Errorf("store: migration %04d_%s was edited after it was applied", m.version, m.name)
			}
			continue
		}
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("store: migration %04d_%s: %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`,
			m.version, m.name, m.checksum); err != nil {
			return fmt.Errorf("store: record migration %d: %w", m.version, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: migrate commit: %w", err)
	}
	return nil
}
