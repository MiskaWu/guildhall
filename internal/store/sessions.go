package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/auth"
)

// MinSessionKeyLen is the shortest key NewSessionStore accepts.
const MinSessionKeyLen = 32

// purgeEvery is how often, at most, one SessionStore deletes expired rows.
const purgeEvery = time.Minute

// SessionStore keeps login sessions in PostgreSQL (table auth_sessions), so
// they survive a restart and several servers can share them.
//
// At rest, a session never shows what could be used to act as its owner:
//   - the id (which is the cookie) is stored only as its SHA-256, so a reader
//     of the table cannot log in with it;
//   - the refresh token is sealed with AES-256-GCM under a key that is not in
//     the database, and the seal is tied to the row, so it cannot be moved to
//     another session.
//
// Time is this server's clock: an expired row is invisible to Get and Update
// at once, and is deleted when a session is created, at most once a minute per
// SessionStore. Servers whose clocks differ disagree about the end of a session
// by that difference, as they do about a cookie's.
type SessionStore struct{ grants }

var _ auth.SessionStore = (*SessionStore)(nil)

// grants is a table of authorizations: a person, their groups as last
// confirmed, and the sealed refresh token to confirm them again. Sessions and
// account links are the same thing under different keys, and share every
// statement that does not create a row.
type grants struct {
	pool *pgxpool.Pool
	aead cipher.AEAD
	now  func() time.Time
	log  *slog.Logger

	table  string              // constants below, never input
	column string              // the primary key
	key    func(id string) any // what the table keeps of an id
	noun   string              // for errors: "get session"

	lastPurge atomic.Int64 // unix nanoseconds of the last purge; 0 = never
}

// init derives the AES key from the secret, so any length of secret above the
// minimum works, and the same secret under another label does not give the
// same key.
func (g *grants) init(pool *pgxpool.Pool, key []byte, label string, opts []SessionOption) error {
	if len(key) < MinSessionKeyLen {
		return fmt.Errorf("store: session key is %d bytes; at least %d are required", len(key), MinSessionKeyLen)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(label))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return fmt.Errorf("store: session key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("store: session key: %w", err)
	}
	g.pool, g.aead, g.now, g.log = pool, aead, time.Now, slog.New(slog.DiscardHandler)
	for _, opt := range opts {
		opt(g)
	}
	return nil
}

// SessionOption configures a SessionStore or a LinkStore.
type SessionOption func(*grants)

// WithSessionLogger sets where the store reports sessions it cannot read.
// Without it they are not reported.
func WithSessionLogger(l *slog.Logger) SessionOption {
	return func(s *grants) {
		if l != nil {
			s.log = l
		}
	}
}

// WithSessionClock replaces the clock; for tests.
func WithSessionClock(now func() time.Time) SessionOption {
	return func(s *grants) { s.now = now }
}

// NewSessionStore stores sessions in pool, whose schema must be migrated
// (see Migrate). key seals the refresh tokens and must be at least
// MinSessionKeyLen bytes of secret; it is not read from anywhere else and a
// copy is kept, not the slice. Changing the key later makes the sessions
// written under the old one unreadable: people sign in again.
//
// The pool's statement timeout (see PoolConfig) applies to every call, and the
// errors are classified as everywhere in this package: a statement cut off by
// that timeout is ErrTimeout, the caller's own context ending keeps
// context.Canceled or context.DeadlineExceeded.
func NewSessionStore(pool *pgxpool.Pool, key []byte, opts ...SessionOption) (*SessionStore, error) {
	s := &SessionStore{grants{table: "auth_sessions", column: "id_hash", key: func(id string) any { return idHash(id) }, noun: "session"}}
	if err := s.init(pool, key, "guildhall/auth/session-refresh-token/v1", opts); err != nil {
		return nil, err
	}
	return s, nil
}

// Sessions is NewSessionStore on the Repository's pool, so the backend opens
// one pool and one Close for both.
func (r *Repository) Sessions(key []byte, opts ...SessionOption) (*SessionStore, error) {
	return NewSessionStore(r.pool, key, opts...)
}

// idHash is what the table keeps of a session id.
func idHash(id string) []byte {
	h := sha256.Sum256([]byte(id))
	return h[:]
}

// sealVersion starts every sealed token, so that a later change of algorithm
// can tell old rows from new ones.
const sealVersion = 1

// seal returns version, nonce, ciphertext and tag. The row (the hash of its
// id, whatever the table keeps of it) is authenticated with it, so a sealed token copied to another row does
// not open.
func (s *grants) seal(hash []byte, token string) ([]byte, error) {
	out := make([]byte, 1+s.aead.NonceSize(), 1+s.aead.NonceSize()+len(token)+s.aead.Overhead())
	out[0] = sealVersion
	if _, err := io.ReadFull(rand.Reader, out[1:]); err != nil {
		return nil, fmt.Errorf("store: session nonce: %w", err)
	}
	return s.aead.Seal(out, out[1:], []byte(token), hash), nil
}

var errUnreadable = errors.New("sealed token does not open")

func (s *grants) open(hash, sealed []byte) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < 1+n+s.aead.Overhead() || sealed[0] != sealVersion {
		return "", errUnreadable
	}
	plain, err := s.aead.Open(nil, sealed[1:1+n], sealed[1+n:], hash)
	if err != nil {
		return "", errUnreadable
	}
	return string(plain), nil
}

// Create implements auth.SessionStore. An id already in use is an error: it
// never replaces another session.
func (s *SessionStore) Create(ctx context.Context, sess auth.Session) error {
	if sess.ID == "" {
		return errors.New("store: create session: the session id is empty")
	}
	hash := idHash(sess.ID)
	sealed, err := s.seal(hash, sess.RefreshToken)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO auth_sessions (id_hash, subject, name, groups, refresh_token, claims_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		hash, sess.Viewer.Subject, sess.Viewer.Name, groupsOf(sess.Viewer.Groups), sealed, sess.ClaimsAt, sess.ExpiresAt)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" { // unique_violation
			return errors.New("store: create session: the session id is already in use")
		}
		return fail(ctx, "create session", err)
	}
	s.purge(ctx)
	return nil
}

// groupsOf is never nil: nil would be stored as NULL.
func groupsOf(g []string) []string {
	if g == nil {
		return []string{}
	}
	return g
}

// purge deletes the expired rows, unless this store did so less than a minute
// ago. A failure does not fail the call that made it: the rows are only
// garbage, and the next one tries again.
func (s *grants) purge(ctx context.Context) {
	now := s.now()
	last := s.lastPurge.Load()
	if d := now.UnixNano() - last; last != 0 && d >= 0 && d < int64(purgeEvery) {
		return
	}
	if !s.lastPurge.CompareAndSwap(last, now.UnixNano()) {
		return // another request of this server is purging
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM `+s.table+` WHERE expires_at <= $1`, now); err != nil {
		s.lastPurge.Store(last)
		if ctx.Err() == nil {
			s.log.Warn("過期的授權沒有清掉", "err", fail(ctx, "purge "+s.noun+"s", err))
		}
	}
}

// Get implements auth.SessionStore. A session whose refresh token does not
// open (written under another key, or altered) reads as not found, and is
// reported to the logger without any id or token.
func (s *grants) Get(ctx context.Context, id string) (auth.Session, bool, error) {
	var (
		sess   = auth.Session{ID: id}
		sealed []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT subject, name, groups, refresh_token, claims_at, expires_at
		FROM `+s.table+` WHERE `+s.column+` = $1 AND expires_at > $2`, s.key(id), s.now()).
		Scan(&sess.Viewer.Subject, &sess.Viewer.Name, &sess.Viewer.Groups, &sealed, &sess.ClaimsAt, &sess.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Session{}, false, nil
	}
	if err != nil {
		return auth.Session{}, false, fail(ctx, "get "+s.noun, err)
	}
	if sess.RefreshToken, err = s.open(idHash(id), sealed); err != nil {
		s.log.Warn("refresh token 解不開：寫入時的金鑰與現在不同，或資料被改過；當作沒有這份授權", "kind", s.noun)
		return auth.Session{}, false, nil
	}
	if len(sess.Viewer.Groups) == 0 {
		sess.Viewer.Groups = nil
	}
	sess.ClaimsAt, sess.ExpiresAt = sess.ClaimsAt.UTC(), sess.ExpiresAt.UTC()
	return sess, true, nil
}

// Update implements auth.SessionStore. Only a live session of the same person
// is replaced: one that was deleted, or has expired, stays gone however late
// the update comes. It also ends a claim on the session (see Claim).
func (s *grants) Update(ctx context.Context, sess auth.Session) (bool, error) {
	sealed, err := s.seal(idHash(sess.ID), sess.RefreshToken)
	if err != nil {
		return false, err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE `+s.table+`
		SET name = $3, groups = $4, refresh_token = $5, claims_at = $6, expires_at = $7, claimed_until = NULL
		WHERE `+s.column+` = $1 AND subject = $2 AND expires_at > $8`,
		s.key(sess.ID), sess.Viewer.Subject, sess.Viewer.Name, groupsOf(sess.Viewer.Groups), sealed, sess.ClaimsAt, sess.ExpiresAt, s.now())
	if err != nil {
		return false, fail(ctx, "update "+s.noun, err)
	}
	return tag.RowsAffected() == 1, nil
}

// Delete implements auth.SessionStore.
func (s *grants) Delete(ctx context.Context, id string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM `+s.table+` WHERE `+s.column+` = $1`, s.key(id)); err != nil {
		return fail(ctx, "delete "+s.noun, err)
	}
	return nil
}

// DeleteBySubject implements auth.SessionStore. The count is of the sessions
// that were still valid; expired rows go too, but were already gone to anyone.
func (s *grants) DeleteBySubject(ctx context.Context, subject string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		WITH gone AS (DELETE FROM `+s.table+` WHERE subject = $1 RETURNING expires_at)
		SELECT count(*) FROM gone WHERE expires_at > $2`, subject, s.now()).Scan(&n)
	if err != nil {
		return 0, fail(ctx, "delete "+s.noun+"s of a person", err)
	}
	return n, nil
}

// Claim implements auth.SessionStore: one conditional UPDATE, so of any number
// of servers asking at once exactly one gets the row. PostgreSQL makes the
// others wait for the row lock and then test the condition again on the row as
// the winner left it, where it no longer holds. Whether a claim is still held
// is read from this server's clock, as expiry is.
func (s *grants) Claim(ctx context.Context, id string, until time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE `+s.table+` SET claimed_until = $2
		WHERE `+s.column+` = $1 AND expires_at > $3 AND (claimed_until IS NULL OR claimed_until <= $3)`,
		s.key(id), until, s.now())
	if err != nil {
		return false, fail(ctx, "claim "+s.noun, err)
	}
	return tag.RowsAffected() == 1, nil
}
