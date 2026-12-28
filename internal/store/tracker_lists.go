package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"guildhall/internal/tracker"
)

// Rules 30 to 33 of package tracker: counts, handoffs, what is unread and the
// orders of List.

// placeColumns is what an Order with Values looks up in them.
var placeColumns = map[tracker.Sort]string{
	tracker.SortKind:     "kind",
	tracker.SortState:    "(kind || '/' || state)", // tracker.StateRef.String
	tracker.SortAssignee: "assignee",
	tracker.SortReviewer: "reviewer",
	tracker.SortPriority: "priority",
}

// place is the number o puts a ticket by, the lowest first and those without
// a value last; at is the same of the ticket after which a page starts.
func (a *trackerArgs) place(o tracker.Order, after *tracker.Cursor) (place, at string, err error) {
	const last = `2147483647`
	var of func(value string) string
	column, value := placeColumns[o.By], ""
	switch o.By {
	case tracker.SortNumber:
		of = func(v string) string { return v }
		if o.Desc {
			of = func(v string) string { return `(-` + v + `)` }
		}
		column = "id"
		if after != nil {
			value = a.add(after.ID) + `::bigint`
		}
	case tracker.SortDue:
		of = func(v string) string { return `coalesce(` + v + ` - date '2000-01-01', ` + last + `)` }
		if o.Desc {
			of = func(v string) string { return `coalesce(date '2000-01-01' - ` + v + `, ` + last + `)` }
		}
		column = "due"
		if after != nil {
			value = `nullif(` + a.add(after.Value) + `::text, '')::date`
		}
	default:
		if column == "" {
			return "", "", fmt.Errorf("store: tracker: list tickets: there is no order by %q", o.By)
		}
		values := a.add(o.Values)
		of = func(v string) string {
			return `coalesce(array_position(` + values + `::text[], ` + v + `), ` + last + `)`
		}
		if after != nil {
			value = a.add(after.Value) + `::text`
		}
	}
	if after == nil {
		return of(column), "", nil
	}
	return of(column), of(value), nil
}

// Counts implements tracker.Repository.
func (s *TrackerStore) Counts(ctx context.Context, filters []tracker.Filter) ([]int, error) {
	if len(filters) == 0 {
		return []int{}, nil
	}
	sql, args := countsSQL(filters)
	return one(ctx, s, "count tickets", pgx.RowTo[[]int], sql, planned(args)...)
}

func countsSQL(filters []tracker.Filter) (string, []any) {
	var a trackerArgs
	var counts []string
	for _, f := range filters {
		counts = append(counts, `(SELECT count(*) FROM tracker_tickets WHERE `+a.matches(f)+`)`)
	}
	return `SELECT ARRAY[` + strings.Join(counts, `, `) + `]`, a
}

const lastMovesSQL = `SELECT ` + eventColumns + ` FROM unnest($1::bigint[]) AS k(id)
	CROSS JOIN LATERAL (SELECT * FROM tracker_events WHERE ticket = k.id AND kind = 'moved' ORDER BY id DESC LIMIT 1) e`

// LastMoves implements tracker.Repository.
func (s *TrackerStore) LastMoves(ctx context.Context, tickets []int64) ([]tracker.Event, error) {
	if len(tickets) == 0 {
		return nil, nil
	}
	return all(ctx, s, "read last moves", func(row pgx.CollectableRow) (e tracker.Event, err error) {
		into, done := eventInto(&e)
		err = row.Scan(into...)
		done()
		return e, err
	}, lastMovesSQL, tickets)
}

const unreadTicketsSQL = `SELECT DISTINCT e.ticket FROM tracker_notices n JOIN tracker_events e ON e.id = n.event
	WHERE n.person = $1 AND n.read IS NULL AND e.ticket = ANY($2)`

// UnreadTickets implements tracker.Repository.
func (s *TrackerStore) UnreadTickets(ctx context.Context, person string, tickets []int64) ([]int64, error) {
	if len(tickets) == 0 {
		return nil, nil
	}
	return all(ctx, s, "list unread tickets", pgx.RowTo[int64], unreadTicketsSQL, person, tickets)
}

// ReadTicket implements tracker.Repository.
func (s *TrackerStore) ReadTicket(ctx context.Context, person string, ticket, upTo int64, at time.Time) error {
	return s.inTx(ctx, "mark notices of a ticket", pgx.TxOptions{}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE tracker_notices n SET read = $4 FROM tracker_events e
			WHERE n.person = $1 AND n.read IS NULL AND e.id = n.event AND e.ticket = $2 AND e.id <= $3`, person, ticket, upTo, at)
		return err
	})
}
