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
	"github.com/jackc/pgx/v5/pgconn"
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
		return 0, fmt.Errorf("store: %w: %s %d out of range", knowledge.ErrInvalid, name, v)
	}
	return int64(v), nil
}

// fail wraps a database error. Text PostgreSQL cannot hold (a NUL character,
// bytes that are not UTF-8) is the caller's bad input, so it wraps
// knowledge.ErrInvalid and the API can answer 422 instead of 500.
func fail(op string, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "22021" /* character_not_in_repertoire */ || pg.Code == "22P05" /* untranslatable_character */) {
		return fmt.Errorf("store: %s: %w: %w", op, knowledge.ErrInvalid, err)
	}
	return fmt.Errorf("store: %s: %w", op, err)
}

func utc(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

// Load implements knowledge.Repository.
func (r *Repository) Load(ctx context.Context, id string) (knowledge.Document, error) {
	docs, err := r.query(ctx, `doc.id = $1`, id)
	if err != nil {
		return knowledge.Document{}, err
	}
	if len(docs) == 0 {
		return knowledge.Document{ID: id}, nil
	}
	return docs[0], nil
}

// selectDocs reads whole documents, minus the original bytes, in one
// statement: versions and sharings come back as JSON arrays, so a document is
// one consistent snapshot and one round trip however many children it has.
const selectDocs = `SELECT doc.id, doc.rev, doc.epoch, doc.allowed, doc.missing, doc.restored, doc.checked,
	coalesce((SELECT json_agg(json_build_object('n', v.n, 'digest', v.digest, 'title', v.title,
		'author', v.author, 'name', v.name, 'text', v.body, 'captured', v.captured) ORDER BY v.n)
		FROM versions v WHERE v.doc = doc.id), '[]'::json),
	coalesce((SELECT json_agg(json_build_object('group', s.grp, 'source', s.source, 'channel', s.channel,
		'sharedBy', s.shared_by, 'sharedOn', s.shared_on, 'url', s.url, 'version', s.version,
		'recorded', s.recorded) ORDER BY s.pos)
		FROM sharings s WHERE s.doc = doc.id), '[]'::json)
	FROM documents doc WHERE `

type jsonVersion struct {
	N        int       `json:"n"`
	Digest   string    `json:"digest"`
	Title    string    `json:"title"`
	Author   string    `json:"author"`
	Name     string    `json:"name"`
	Text     string    `json:"text"`
	Captured time.Time `json:"captured"`
}

type jsonSharing struct {
	Group    string    `json:"group"`
	Source   string    `json:"source"`
	Channel  string    `json:"channel"`
	SharedBy string    `json:"sharedBy"`
	SharedOn string    `json:"sharedOn"`
	URL      string    `json:"url"`
	Version  int       `json:"version"`
	Recorded time.Time `json:"recorded"`
}

// query returns the documents matching the SQL condition, ordered by ID.
func (r *Repository) query(ctx context.Context, condition string, args ...any) ([]knowledge.Document, error) {
	rows, err := r.pool.Query(ctx, selectDocs+condition+` ORDER BY doc.id COLLATE "C"`, args...)
	if err != nil {
		return nil, fail("read", err)
	}
	defer rows.Close()
	var docs []knowledge.Document
	for rows.Next() {
		var d knowledge.Document
		var rev, epoch int64
		var checked *time.Time
		var versions []jsonVersion
		var sharings []jsonSharing
		if err := rows.Scan(&d.ID, &rev, &epoch, &d.Allowed, &d.Missing, &d.Restored, &checked, &versions, &sharings); err != nil {
			return nil, fail("read", err)
		}
		d.Rev, d.Epoch, d.Checked = uint64(rev), uint64(epoch), utc(checked)
		for _, v := range versions {
			d.Versions = append(d.Versions, knowledge.Version{N: v.N, Digest: v.Digest, Title: v.Title,
				Author: v.Author, Name: v.Name, Text: v.Text, Captured: v.Captured.UTC()})
		}
		for _, s := range sharings {
			d.Sharings = append(d.Sharings, knowledge.Sharing{Group: s.Group, Source: s.Source, Channel: s.Channel,
				SharedBy: s.SharedBy, SharedOn: s.SharedOn, URL: s.URL, Version: s.Version, Recorded: s.Recorded.UTC()})
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fail("read", err)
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
		return fail("save document", err)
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
			return fail("save children", err)
		}
	}
	if err := results.Close(); err != nil {
		return fail("save children", err)
	}

	// Every version of d must now exist: one without Raw that was never stored
	// would otherwise vanish silently.
	var stored int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM versions WHERE doc = $1`, d.ID).Scan(&stored); err != nil {
		return fail("save check", err)
	}
	if stored != len(d.Versions) {
		return fmt.Errorf("store: document %q has %d versions but %d are stored", d.ID, len(d.Versions), stored)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail("save commit", err)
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
		return nil, fail("raw", err)
	}
	return raw, nil
}
