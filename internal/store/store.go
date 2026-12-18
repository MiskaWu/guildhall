// Package store is the PostgreSQL implementation of knowledge.Repository.
//
// It holds no rules: visibility, epochs and version pinning belong to
// knowledge.Library. The one thing it adds beyond storage is Candidates, a
// SQL pre-filter that may return too much but never too little.
package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
)

// Repository stores knowledge documents in PostgreSQL.
type Repository struct {
	pool  *pgxpool.Pool
	owned bool
}

var _ knowledge.Repository = (*Repository)(nil)

// New wraps a pool whose schema is already migrated (see Migrate). The caller
// keeps ownership of the pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Open connects to dsn, migrates the schema and returns a Repository that owns
// its pool; release it with Close.
func Open(ctx context.Context, dsn string) (*Repository, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Repository{pool: pool, owned: true}, nil
}

// Close releases the pool when Open created it.
func (r *Repository) Close() {
	if r.owned {
		r.pool.Close()
	}
}

func int64Of(name string, v uint64) (int64, error) {
	if v > math.MaxInt64-1 {
		return 0, fmt.Errorf("store: %s %d out of range", name, v)
	}
	return int64(v), nil
}

func utc(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

// Load implements knowledge.Repository.
func (r *Repository) Load(ctx context.Context, id string) (knowledge.Document, error) {
	docs, err := r.read(ctx, func(ctx context.Context, tx pgx.Tx) ([]string, error) {
		return []string{id}, nil
	})
	if err != nil {
		return knowledge.Document{}, err
	}
	if len(docs) == 0 {
		return knowledge.Document{ID: id}, nil
	}
	return docs[0], nil
}

// read runs pick and loads the documents it names in one consistent snapshot,
// ordered by ID. Raw bytes are never selected.
func (r *Repository) read(ctx context.Context, pick func(context.Context, pgx.Tx) ([]string, error)) ([]knowledge.Document, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer tx.Rollback(ctx)
	ids, err := pick(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}

	rows, err := tx.Query(ctx, `SELECT id, rev, epoch, allowed, missing, restored, checked
		FROM documents WHERE id = ANY($1) ORDER BY id COLLATE "C"`, ids)
	if err != nil {
		return nil, fmt.Errorf("store: read documents: %w", err)
	}
	var docs []knowledge.Document
	index := map[string]int{}
	for rows.Next() {
		var d knowledge.Document
		var rev, epoch int64
		var checked *time.Time
		if err := rows.Scan(&d.ID, &rev, &epoch, &d.Allowed, &d.Missing, &d.Restored, &checked); err != nil {
			return nil, fmt.Errorf("store: read documents: %w", err)
		}
		d.Rev, d.Epoch, d.Checked = uint64(rev), uint64(epoch), utc(checked)
		index[d.ID] = len(docs)
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read documents: %w", err)
	}

	rows, err = tx.Query(ctx, `SELECT doc, n, digest, title, author, name, body, captured
		FROM versions WHERE doc = ANY($1) ORDER BY doc COLLATE "C", n`, ids)
	if err != nil {
		return nil, fmt.Errorf("store: read versions: %w", err)
	}
	for rows.Next() {
		var doc string
		var v knowledge.Version
		var captured time.Time
		if err := rows.Scan(&doc, &v.N, &v.Digest, &v.Title, &v.Author, &v.Name, &v.Text, &captured); err != nil {
			return nil, fmt.Errorf("store: read versions: %w", err)
		}
		v.Captured = captured.UTC()
		d := &docs[index[doc]]
		d.Versions = append(d.Versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read versions: %w", err)
	}

	rows, err = tx.Query(ctx, `SELECT doc, grp, source, channel, shared_by, shared_on, url, version, recorded
		FROM sharings WHERE doc = ANY($1) ORDER BY doc COLLATE "C", pos`, ids)
	if err != nil {
		return nil, fmt.Errorf("store: read sharings: %w", err)
	}
	for rows.Next() {
		var doc string
		var s knowledge.Sharing
		var recorded time.Time
		if err := rows.Scan(&doc, &s.Group, &s.Source, &s.Channel, &s.SharedBy, &s.SharedOn, &s.URL, &s.Version, &recorded); err != nil {
			return nil, fmt.Errorf("store: read sharings: %w", err)
		}
		s.Recorded = recorded.UTC()
		d := &docs[index[doc]]
		d.Sharings = append(d.Sharings, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read sharings: %w", err)
	}
	return docs, nil
}

// Save implements knowledge.Repository.
//
// Concurrency: the document row is inserted (Rev 0) or updated with
// "WHERE rev = $old" first. A concurrent writer blocks on that row until the
// winner commits, re-checks the condition and matches nothing, so exactly one
// of several writers holding the same Rev succeeds and the others get
// ErrConflict having written nothing. Versions are immutable once stored:
// only those with Raw != nil are inserted, the others must already exist.
// Sharings are replaced as a whole, in order.
func (r *Repository) Save(ctx context.Context, d knowledge.Document) error {
	rev, err := int64Of("rev", d.Rev)
	if err != nil {
		return err
	}
	epoch, err := int64Of("epoch", d.Epoch)
	if err != nil {
		return err
	}
	var checked *time.Time
	if !d.Checked.IsZero() {
		checked = &d.Checked
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var tag interface{ RowsAffected() int64 }
	if d.Rev == 0 {
		tag, err = tx.Exec(ctx, `INSERT INTO documents (id, rev, epoch, allowed, missing, restored, checked)
			VALUES ($1, 1, $2, $3, $4, $5, $6) ON CONFLICT (id) DO NOTHING`,
			d.ID, epoch, d.Allowed, d.Missing, d.Restored, checked)
	} else {
		tag, err = tx.Exec(ctx, `UPDATE documents SET rev = rev + 1, epoch = $3, allowed = $4,
			missing = $5, restored = $6, checked = $7 WHERE id = $1 AND rev = $2`,
			d.ID, rev, epoch, d.Allowed, d.Missing, d.Restored, checked)
	}
	if err != nil {
		return fmt.Errorf("store: save document: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return knowledge.ErrConflict
	}

	batch := &pgx.Batch{}
	for _, v := range d.Versions {
		if v.Raw == nil {
			continue
		}
		batch.Queue(`INSERT INTO versions (doc, n, digest, title, author, name, body, captured, raw)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			d.ID, v.N, v.Digest, v.Title, v.Author, v.Name, v.Text, v.Captured, v.Raw)
	}
	batch.Queue(`DELETE FROM sharings WHERE doc = $1`, d.ID)
	for i, s := range d.Sharings {
		batch.Queue(`INSERT INTO sharings (doc, pos, grp, source, channel, shared_by, shared_on, url, version, recorded)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			d.ID, i, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, s.Version, s.Recorded)
	}
	results := tx.SendBatch(ctx, batch)
	for i := 0; i < batch.Len(); i++ {
		if _, err := results.Exec(); err != nil {
			results.Close()
			return fmt.Errorf("store: save children: %w", err)
		}
	}
	if err := results.Close(); err != nil {
		return fmt.Errorf("store: save children: %w", err)
	}

	// Every version of d must now exist: one without Raw that was never stored
	// would otherwise vanish silently.
	var stored int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM versions WHERE doc = $1`, d.ID).Scan(&stored); err != nil {
		return fmt.Errorf("store: save check: %w", err)
	}
	if stored != len(d.Versions) {
		return fmt.Errorf("store: document %q has %d versions but %d are stored", d.ID, len(d.Versions), stored)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: save commit: %w", err)
	}
	return nil
}

// Raw implements knowledge.Repository.
func (r *Repository) Raw(ctx context.Context, id string, n int) ([]byte, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT raw FROM versions WHERE doc = $1 AND n = $2`, id, n).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, knowledge.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: raw: %w", err)
	}
	return raw, nil
}
