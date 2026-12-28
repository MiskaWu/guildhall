package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"guildhall/internal/tracker"
)

// The daily reports of Team Tracker, in tracker_dailies.

var _ tracker.DailyRepository = (*TrackerStore)(nil)

const dailyColumns = `id, rev, person, to_char(day, 'YYYY-MM-DD'), attendance, health, yesterday, plan, blockers, coalesce(helper, ''), tickets, submitted, updated`

func scanDaily(row pgx.CollectableRow) (d tracker.Daily, err error) {
	var submitted *time.Time
	err = row.Scan(&d.ID, &d.Rev, &d.Author, &d.Day, &d.Attendance, &d.Health, &d.Yesterday, &d.Plan, &d.Blockers, &d.Helper, &d.Tickets, &submitted, &d.Updated)
	d.Submitted, d.Updated = utc(submitted), d.Updated.UTC()
	if len(d.Tickets) == 0 {
		d.Tickets = nil
	}
	return d, err
}

// Daily implements tracker.DailyRepository.
func (s *TrackerStore) Daily(ctx context.Context, author, day string) (tracker.Daily, error) {
	if !storable(author) {
		return tracker.Daily{}, tracker.ErrNotFound
	}
	return one(ctx, s, "read daily", scanDaily, `SELECT `+dailyColumns+` FROM tracker_dailies WHERE person = $1 AND day = $2::text::date`, author, day)
}

// Dailies implements tracker.DailyRepository.
func (s *TrackerStore) Dailies(ctx context.Context, author, before string, limit int) ([]tracker.Daily, error) {
	return all(ctx, s, "list dailies", scanDaily, `SELECT `+dailyColumns+` FROM tracker_dailies
		WHERE person = $1 AND day < $2::text::date ORDER BY tracker_dailies.day DESC LIMIT $3`, author, before, max(limit, 0))
}

// Submitted implements tracker.DailyRepository.
func (s *TrackerStore) Submitted(ctx context.Context, day string) ([]tracker.Daily, error) {
	return all(ctx, s, "read team dailies", scanDaily, `SELECT `+dailyColumns+` FROM tracker_dailies
		WHERE day = $1::text::date AND submitted IS NOT NULL ORDER BY person COLLATE "C"`, day)
}

// SaveDaily implements tracker.DailyRepository. Of several writers holding the
// same Rev one writes the row; the others wait for it and then match nothing.
func (s *TrackerStore) SaveDaily(ctx context.Context, d tracker.Daily, notify string) (saved tracker.Daily, err error) {
	tickets := append([]int64{}, d.Tickets...) // never NULL
	err = s.inTx(ctx, "save daily", pgx.TxOptions{}, func(tx pgx.Tx) error {
		sql := `UPDATE tracker_dailies SET rev = rev + 1, attendance = $4, health = $5, yesterday = $6, plan = $7, blockers = $8,
				helper = nullif($9, ''), tickets = $10, submitted = $11, updated = $12
			WHERE person = $1 AND day = $2::text::date AND rev = $3 RETURNING ` + dailyColumns
		if d.Rev == 0 {
			sql = `INSERT INTO tracker_dailies (person, day, rev, attendance, health, yesterday, plan, blockers, helper, tickets, submitted, updated)
				VALUES ($1, $2::text::date, $3::bigint + 1, $4, $5, $6, $7, $8, nullif($9, ''), $10, $11, $12)
				ON CONFLICT (person, day) DO NOTHING RETURNING ` + dailyColumns
		}
		rows, _ := tx.Query(ctx, sql, d.Author, d.Day, d.Rev, d.Attendance, d.Health, d.Yesterday, d.Plan, d.Blockers, d.Helper, tickets, orNull(d.Submitted), d.Updated)
		saved, err = pgx.CollectOneRow(rows, scanDaily) // returns the error of Query, too
		if errors.Is(err, pgx.ErrNoRows) {
			return tracker.ErrConflict
		}
		if err != nil || notify == "" {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO tracker_notices (person, daily, at, reason) VALUES ($1, $2, $3, $4)
			ON CONFLICT (daily, person) WHERE daily IS NOT NULL DO NOTHING`, notify, saved.ID, d.Updated, tracker.ReasonHelp)
		return err
	})
	if err != nil {
		return tracker.Daily{}, err
	}
	return saved, nil
}

// TicketsByID implements tracker.DailyRepository.
func (s *TrackerStore) TicketsByID(ctx context.Context, ids []int64) ([]tracker.Ticket, error) {
	return all(ctx, s, "read linked tickets", scanTicket, `SELECT `+ticketBrief+` FROM tracker_tickets WHERE id = ANY($1) ORDER BY id`, ids)
}
