package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/auth"
)

// LinkStore keeps account links in PostgreSQL (table auth_links): which person
// an outside account acts for, and the grant to confirm that person with. It
// shares its statements with SessionStore, in a table of its own: an outside
// account's id is public, and must never be found where a session's cookie is
// looked up. The refresh token is sealed as a session's is, under a key derived
// for links, so neither table's tokens open in the other.
type LinkStore struct{ grants }

var _ auth.LinkStore = (*LinkStore)(nil)

// NewLinkStore stores links in pool; key and opts are as for NewSessionStore.
func NewLinkStore(pool *pgxpool.Pool, key []byte, opts ...SessionOption) (*LinkStore, error) {
	s := &LinkStore{grants{table: "auth_links", column: "account", key: func(id string) any { return id }, noun: "link"}}
	if err := s.init(pool, key, "guildhall/auth/link-refresh-token/v1", opts); err != nil {
		return nil, err
	}
	return s, nil
}

// Links is NewLinkStore on the Repository's pool.
func (r *Repository) Links(key []byte, opts ...SessionOption) (*LinkStore, error) {
	return NewLinkStore(r.pool, key, opts...)
}

// Connect implements auth.LinkStore: one INSERT that takes the row over only
// from the same person or from an expired link, so of two people connecting
// the same account at once exactly one gets it.
func (s *LinkStore) Connect(ctx context.Context, sess auth.Session, handle string) (bool, error) {
	if sess.ID == "" {
		return false, errors.New("store: connect link: the account is empty")
	}
	sealed, err := s.seal(idHash(sess.ID), sess.RefreshToken)
	if err != nil {
		return false, err
	}
	now := s.now()
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO auth_links AS l (account, handle, linked_at, subject, name, groups, refresh_token, claims_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (account) DO UPDATE
		SET handle = EXCLUDED.handle, linked_at = EXCLUDED.linked_at, subject = EXCLUDED.subject, name = EXCLUDED.name,
		    groups = EXCLUDED.groups, refresh_token = EXCLUDED.refresh_token, claims_at = EXCLUDED.claims_at,
		    expires_at = EXCLUDED.expires_at, claimed_until = NULL
		WHERE l.subject = EXCLUDED.subject OR l.expires_at <= $3`,
		sess.ID, handle, now, sess.Viewer.Subject, sess.Viewer.Name, groupsOf(sess.Viewer.Groups), sealed, sess.ClaimsAt, sess.ExpiresAt)
	if err != nil {
		return false, fail(ctx, "connect link", err)
	}
	s.purge(ctx)
	return tag.RowsAffected() == 1, nil
}

// Linked implements auth.LinkStore.
func (s *LinkStore) Linked(ctx context.Context, subject string) ([]auth.Link, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT account, handle, linked_at FROM auth_links
		WHERE subject = $1 AND expires_at > $2 ORDER BY linked_at, account COLLATE "C"`, subject, s.now())
	if err != nil {
		return nil, fail(ctx, "list links", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l auth.Link, err error) {
		err = row.Scan(&l.Account, &l.Handle, &l.LinkedAt)
		l.LinkedAt = l.LinkedAt.UTC()
		return l, err
	})
	if err != nil {
		return nil, fail(ctx, "list links", err)
	}
	return out, nil
}

// Stale implements auth.LinkStore.
func (s *LinkStore) Stale(ctx context.Context, before time.Time) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT account FROM auth_links WHERE claims_at < $1 AND expires_at > $2 ORDER BY claims_at`, before, s.now())
	if err != nil {
		return nil, fail(ctx, "list stale links", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fail(ctx, "list stale links", err)
	}
	return out, nil
}
