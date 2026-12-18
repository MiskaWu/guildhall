// Package migrations embeds the SQL migrations of the PostgreSQL store.
//
// Files are named NNNN_name.sql; NNNN is the version, applied in ascending
// order by store.Migrate. An applied file must never be edited: add a new one.
package migrations

import "embed"

// Files holds every *.sql migration.
//
//go:embed *.sql
var Files embed.FS
