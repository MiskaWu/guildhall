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
	"strconv"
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

// DefaultStatementTimeout cuts off any single statement that runs longer,
// lock waits included, so a stuck query cannot hold a request forever.
const DefaultStatementTimeout = 5 * time.Second

// Option configures a pool made by PoolConfig or Open.
type Option func(*options)

type options struct{ statementTimeout *time.Duration }

// WithStatementTimeout sets the per-statement time limit; 0 turns it off.
func WithStatementTimeout(d time.Duration) Option {
	return func(o *options) { o.statementTimeout = &d }
}

// PoolConfig parses dsn and sets statement_timeout on every connection:
// the option if given, else a statement_timeout already in the DSN, else
// DefaultStatementTimeout.
func PoolConfig(dsn string, opts ...Option) (*pgxpool.Config, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: connection string: %w", err)
	}
	if o.statementTimeout == nil {
		if _, set := cfg.ConnConfig.RuntimeParams["statement_timeout"]; set {
			return cfg, nil
		}
		d := DefaultStatementTimeout
		o.statementTimeout = &d
	}
	if *o.statementTimeout < 0 {
		return nil, errors.New("store: statement timeout must not be negative")
	}
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(o.statementTimeout.Milliseconds(), 10)
	return cfg, nil
}

// New wraps a pool whose schema is already migrated (see Migrate). The caller
// keeps ownership of the pool and its statement timeout (see PoolConfig).
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Open connects to dsn, migrates the schema and returns a Repository that owns
// its pool; release it with Close.
func Open(ctx context.Context, dsn string, opts ...Option) (*Repository, error) {
	cfg, err := PoolConfig(dsn, opts...)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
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

// ErrTimeout: a statement ran into the pool's statement timeout and was
// cancelled by the database. It is the database being too slow, not the caller
// going away: a caller whose own context ended gets that context's error
// (context.Canceled or context.DeadlineExceeded) instead, never ErrTimeout.
var ErrTimeout = errors.New("database statement timed out")

// classified is a database error reduced to a category. Its message is the
// category only: the database's own text can quote the SQL or the data, and
// the layers above may show our message to users. The cause stays reachable
// through errors.As and Unwrap, for logs.
type classified struct {
	op    string
	kind  error
	cause error
}

func (e *classified) Error() string        { return "store: " + e.op + ": " + e.kind.Error() }
func (e *classified) Is(target error) bool { return target == e.kind }
func (e *classified) Unwrap() error        { return e.cause }

// fail wraps a database error. Text PostgreSQL cannot hold (a NUL character,
// bytes that are not UTF-8) is the caller's bad input and becomes
// knowledge.ErrInvalid; the domain validates first, so this is the last line
// of defence.
//
// Two different things end a statement with SQLSTATE 57014: the statement
// timeout, and the caller cancelling (the client went away, so pgx asks the
// server to stop). The message text cannot tell them apart (it follows the
// server's language), the caller's context can: if it is done, the statement
// ended because of it and the error is its error; otherwise it was the
// timeout, ErrTimeout.
func fail(ctx context.Context, op string, err error) error {
	if cerr := ctx.Err(); cerr != nil && (errors.Is(err, cerr) || cancelled(err)) {
		return &classified{op, cerr, err}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "22021", "22P05": // character_not_in_repertoire, untranslatable_character
			return &classified{op, knowledge.ErrInvalid, err}
		case "57014": // query_canceled: statement_timeout
			return &classified{op, ErrTimeout, err}
		}
	}
	return fmt.Errorf("store: %s: %w", op, err)
}

func cancelled(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "57014"
}

func utc(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

// Load implements knowledge.Repository.
func (r *Repository) Load(ctx context.Context, id string) (knowledge.Document, error) {
	docs, err := readDocs(ctx, r.pool, ` WHERE doc.id = $1`, id)
	if err != nil {
		return knowledge.Document{}, err
	}
	if len(docs) == 0 {
		return knowledge.Document{ID: id}, nil
	}
	return docs[0], nil
}

// Text implements knowledge.Repository.
func (r *Repository) Text(ctx context.Context, id string, n int) (string, error) {
	var text string
	err := r.pool.QueryRow(ctx, `SELECT body FROM versions WHERE doc = $1 AND n = $2`, id, n).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", knowledge.ErrNotFound
	}
	if err != nil {
		return "", fail(ctx, "text", err)
	}
	return text, nil
}

// selectDocs reads whole documents, minus version texts and original bytes,
// in one statement: versions and sharings come back as JSON arrays, so a
// document is one consistent snapshot and one round trip however many
// children it has. The arrays hold only what is small (a title, a name, a
// URL). Version texts, which can be tens of megabytes each, never go through
// them: PostgreSQL cannot hold a value of 1 GB or more, and a document with
// enough versions would put every search that reaches it out of action.
const selectDocs = `SELECT doc.id, doc.rev, doc.epoch, doc.allowed, doc.missing, doc.restored, doc.checked,
	coalesce((SELECT json_agg(json_build_object('n', v.n, 'digest', v.digest, 'title', v.title,
		'author', v.author, 'name', v.name, 'captured', v.captured) ORDER BY v.n)
		FROM versions v WHERE v.doc = doc.id), '[]'::json),
	coalesce((SELECT json_agg(json_build_object('group', s.grp, 'source', s.source, 'channel', s.channel,
		'sharedBy', s.shared_by, 'sharedOn', s.shared_on, 'url', s.url, 'version', s.version,
		'recorded', s.recorded, 'recordedBySubject', s.recorded_by_subject, 'recordedByName', s.recorded_by_name)
		ORDER BY s.pos)
		FROM sharings s WHERE s.doc = doc.id), '[]'::json)
	FROM documents doc`

type jsonVersion struct {
	N        int       `json:"n"`
	Digest   string    `json:"digest"`
	Title    string    `json:"title"`
	Author   string    `json:"author"`
	Name     string    `json:"name"`
	Captured time.Time `json:"captured"`
}

type jsonSharing struct {
	Group             string    `json:"group"`
	Source            string    `json:"source"`
	Channel           string    `json:"channel"`
	SharedBy          string    `json:"sharedBy"`
	SharedOn          string    `json:"sharedOn"`
	URL               string    `json:"url"`
	Version           int       `json:"version"`
	Recorded          time.Time `json:"recorded"`
	RecordedBySubject string    `json:"recordedBySubject"`
	RecordedByName    string    `json:"recordedByName"`
}

// querier is what a pool, a connection or a transaction offers.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// readDocs returns the documents selected by tail (a WHERE, ORDER BY and LIMIT
// clause on the alias doc), without version texts.
func readDocs(ctx context.Context, q querier, tail string, args ...any) ([]knowledge.Document, error) {
	rows, err := q.Query(ctx, selectDocs+tail, args...)
	if err != nil {
		return nil, fail(ctx, "read", err)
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
			return nil, fail(ctx, "read", err)
		}
		d.Rev, d.Epoch, d.Checked = uint64(rev), uint64(epoch), utc(checked)
		for _, v := range versions {
			d.Versions = append(d.Versions, knowledge.Version{N: v.N, Digest: v.Digest, Title: v.Title,
				Author: v.Author, Name: v.Name, Captured: v.Captured.UTC()})
		}
		for _, s := range sharings {
			d.Sharings = append(d.Sharings, knowledge.Sharing{Group: s.Group, Source: s.Source, Channel: s.Channel,
				SharedBy: s.SharedBy, SharedOn: s.SharedOn, URL: s.URL, Version: s.Version, Recorded: s.Recorded.UTC(),
				RecordedBy: knowledge.Recorder{Subject: s.RecordedBySubject, Name: s.RecordedByName}})
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fail(ctx, "read", err)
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
	if err := allowForText(ctx, tx, d); err != nil {
		return err
	}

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
		return fail(ctx, "save document", err)
	}
	if tag.RowsAffected() == 0 {
		return knowledge.ErrConflict
	}

	batch := &pgx.Batch{}
	for _, v := range d.Versions {
		if v.Raw == nil {
			continue
		}
		batch.Queue(`INSERT INTO versions (doc, n, digest, title, author, name, body, captured, raw, sig)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			d.ID, v.N, v.Digest, v.Title, v.Author, v.Name, v.Text, v.Captured, v.Raw,
			signature(hayOf(d.ID, v.Title, v.Author, v.Name, v.Text)))
	}
	batch.Queue(`DELETE FROM sharings WHERE doc = $1`, d.ID)
	for i, s := range d.Sharings {
		batch.Queue(`INSERT INTO sharings (doc, pos, grp, source, channel, shared_by, shared_on, url, version, recorded,
			recorded_by_subject, recorded_by_name)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			d.ID, i, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, s.Version, s.Recorded,
			s.RecordedBy.Subject, s.RecordedBy.Name)
	}
	results := tx.SendBatch(ctx, batch)
	for i := 0; i < batch.Len(); i++ {
		if _, err := results.Exec(); err != nil {
			results.Close()
			return fail(ctx, "save children", err)
		}
	}
	if err := results.Close(); err != nil {
		return fail(ctx, "save children", err)
	}

	// Every version of d must now exist: one without Raw that was never stored
	// would otherwise vanish silently.
	var stored int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM versions WHERE doc = $1`, d.ID).Scan(&stored); err != nil {
		return fail(ctx, "save check", err)
	}
	if stored != len(d.Versions) {
		return fmt.Errorf("store: document %q has %d versions but %d are stored", d.ID, len(d.Versions), stored)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(ctx, "save commit", err)
	}
	return nil
}

// textAllowance is how much longer, per MiB of new version text, a Save may
// take than the statement timeout. Writing text is not free: the search text
// is computed as it is stored (and its signature before that), measured at 0.1
// to 0.25 s per MiB, so 24 MiB (the most a document may carry) needs several
// seconds, more than the default timeout. A stuck write still ends, only later.
const textAllowance = time.Second

// allowForText raises the statement timeout of the transaction tx by
// textAllowance per MiB of new version text in d, when the pool has a timeout
// at all and the text is a MiB or more.
func allowForText(ctx context.Context, tx pgx.Tx, d knowledge.Document) error {
	var bytes int
	for _, v := range d.Versions {
		if v.Raw != nil {
			bytes += len(v.Text)
		}
	}
	if bytes < 1<<20 {
		return nil
	}
	extra := int64(textAllowance/time.Millisecond) * int64(bytes) >> 20
	if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout',
		CASE WHEN t = interval '0' THEN '0' ELSE ((extract(epoch FROM t) * 1000)::bigint + $1::bigint) || 'ms' END, true)
		FROM (SELECT current_setting('statement_timeout')::interval AS t) x`, extra); err != nil {
		return fail(ctx, "save timeout", err)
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
		return nil, fail(ctx, "raw", err)
	}
	return raw, nil
}
