package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"guildhall/internal/tracker"
)

// Linked tickets: tracker_links holds each pair once, the lower ID in a.

const linksOf = `SELECT ` + ticketBrief + ` FROM tracker_tickets WHERE id IN
	(SELECT b FROM tracker_links WHERE a = $1 UNION ALL SELECT a FROM tracker_links WHERE b = $1) ORDER BY id`

// Link implements tracker.Repository.
func (s *TrackerStore) Link(ctx context.Context, e, back tracker.Event, max int) (tracker.Record, error) {
	return s.relate(ctx, "link tickets", e, back, func(tx pgx.Tx, a, b int64) (bool, error) {
		var linked, full bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tracker_links WHERE a = $1 AND b = $2),
			(SELECT count(*) FROM tracker_links WHERE a = $1 OR b = $1) >= $3 OR
			(SELECT count(*) FROM tracker_links WHERE a = $2 OR b = $2) >= $3`, a, b, max).Scan(&linked, &full); err != nil || linked {
			return false, err
		}
		if full {
			return false, tracker.ErrTooManyLinks
		}
		_, err := tx.Exec(ctx, `INSERT INTO tracker_links (a, b) VALUES ($1, $2)`, a, b)
		return true, err
	})
}

// Unlink implements tracker.Repository.
func (s *TrackerStore) Unlink(ctx context.Context, e, back tracker.Event) (tracker.Record, error) {
	return s.relate(ctx, "unlink tickets", e, back, func(tx pgx.Tx, a, b int64) (bool, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM tracker_links WHERE a = $1 AND b = $2`, a, b)
		return tag.RowsAffected() > 0, err
	})
}

// relate runs change with both tickets locked, and records it if it did
// something. The rows are locked in the order of their IDs by everybody, so
// two people who link the same tickets from either side do not wait for each
// other for ever.
func (s *TrackerStore) relate(ctx context.Context, op string, e, back tracker.Event, change func(tx pgx.Tx, a, b int64) (bool, error)) (tracker.Record, error) {
	return s.record(ctx, op, pgx.TxOptions{}, func(tx pgx.Tx) (int64, error) {
		rows, _ := tx.Query(ctx, `SELECT closed IS NOT NULL AND id = $1 FROM tracker_tickets WHERE id IN ($1, $2)
			ORDER BY id FOR NO KEY UPDATE`, e.Ticket, back.Ticket)
		closed, err := pgx.CollectRows(rows, pgx.RowTo[bool]) // returns the error of Query, too
		if err != nil {
			return 0, err
		}
		if len(closed) != 2 {
			return 0, tracker.ErrNotFound
		}
		if closed[0] || closed[1] {
			return 0, tracker.ErrForbidden
		}
		done, err := change(tx, min(e.Ticket, back.Ticket), max(e.Ticket, back.Ticket))
		if err != nil || !done {
			return e.Ticket, err
		}
		for _, e := range []tracker.Event{e, back} {
			if _, err := touch(ctx, tx, e.Ticket, e.At); err != nil {
				return 0, err
			}
			if _, err := tell(ctx, tx, e.Ticket, e, nil); err != nil {
				return 0, err
			}
		}
		return e.Ticket, nil
	})
}
