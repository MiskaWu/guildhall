package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"guildhall/internal/tracker"
)

// The sums of the team overview (port.go rules 50 to 54). The database makes
// them: what comes back grows with the number of people, not of tickets.

var _ tracker.OverviewRepository = (*TrackerStore)(nil)

// overviewStates is the states of the flow as a table. $1, $2 and $3 are their
// kinds, keys and categories.
const overviewStates = `states AS (
	SELECT * FROM unnest($1::text[], $2::text[], $3::text[]) AS s(kind, state, category))`

// daysInState is today's date less that of the event that brought ticket t
// into its state. $4 is today, $5 the time zone.
const daysInState = `coalesce($4::date - (
	SELECT (e.at AT TIME ZONE $5)::date FROM tracker_events e
	WHERE e.ticket = t.id AND e.kind IN ('created', 'moved') ORDER BY e.id DESC LIMIT 1), 0)`

func overviewArgs(q tracker.OverviewQuery) []any {
	kinds, states, categories := make([]string, len(q.States)), make([]string, len(q.States)), make([]string, len(q.States))
	for i, s := range q.States {
		kinds[i], states[i], categories[i] = string(s.Kind), s.State, string(s.Category)
	}
	return []any{kinds, states, categories, tracker.Date(q.Now).Format(time.DateOnly), tracker.TimeZone}
}

func scanHeld(row pgx.CollectableRow) (h tracker.Held, err error) {
	err = row.Scan(&h.Subject, &h.Todo, &h.Doing, &h.Review, &h.Returned, &h.DueSoon, &h.Overdue, &h.Longest.ID, &h.Longest.Title, &h.Longest.Days)
	return h, err
}

// Holdings implements tracker.OverviewRepository.
func (s *TrackerStore) Holdings(ctx context.Context, q tracker.OverviewQuery) ([]tracker.Held, error) {
	return all(ctx, s, "sum holdings", scanHeld, `WITH `+overviewStates+`, open AS (
		SELECT t.id, t.title, t.due, s.category,
			coalesce(CASE WHEN s.category = 'review' THEN t.reviewer ELSE t.assignee END, '') AS holder,
			`+daysInState+` AS days
		FROM tracker_tickets t JOIN states s USING (kind, state)
		WHERE t.closed IS NULL AND s.category <> 'closed')
	SELECT holder,
		count(*) FILTER (WHERE category = 'todo'),
		count(*) FILTER (WHERE category = 'doing'),
		count(*) FILTER (WHERE category = 'review'),
		count(*) FILTER (WHERE category = 'returned'),
		count(*) FILTER (WHERE due >= $4::date AND due <= $4::date + $6::int),
		count(*) FILTER (WHERE due < $4::date),
		(array_agg(id ORDER BY days DESC, id))[1],
		(array_agg(title ORDER BY days DESC, id))[1],
		max(days)
	FROM open GROUP BY holder`, append(overviewArgs(q), tracker.SoonDays)...)
}

// BugStats implements tracker.OverviewRepository. Its statements see one
// snapshot.
func (s *TrackerStore) BugStats(ctx context.Context, q tracker.OverviewQuery) (tracker.BugStats, error) {
	var out tracker.BugStats
	args := overviewArgs(q)
	starts := tracker.WeekStarts(q.Now)
	ends := append(append([]time.Time{}, starts[1:]...), starts[len(starts)-1].AddDate(0, 0, 7))
	const openBugs = `open AS (
		SELECT t.rank, s.category, ` + daysInState + ` AS days
		FROM tracker_tickets t JOIN states s USING (kind, state)
		WHERE t.kind = 'bug' AND t.closed IS NULL AND s.category <> 'closed')`
	err := s.inTx(ctx, "sum bugs", pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		// The ranks and the stays are two groupings of the same bugs.
		out = tracker.BugStats{Ranks: map[string]int{}}
		var category, rank string
		var stay tracker.Stay
		var byRank bool
		rows, _ := tx.Query(ctx, `WITH `+overviewStates+`, `+openBugs+`
			SELECT grouping(category) = 1, coalesce(rank, ''), coalesce(category, ''), count(*),
				percentile_disc(0.5) WITHIN GROUP (ORDER BY days), max(days)
			FROM open GROUP BY GROUPING SETS ((rank), (category))`, args...)
		if _, err := pgx.ForEachRow(rows, []any{&byRank, &rank, &category, &stay.Count, &stay.Median, &stay.Worst}, func() error {
			if byRank {
				out.Ranks[rank] = stay.Count
			} else {
				stay.Category = tracker.Category(category)
				out.Stays = append(out.Stays, stay)
			}
			return nil
		}); err != nil {
			return err
		}

		rows, _ = tx.Query(ctx, `SELECT w.start,
				(SELECT count(*) FROM tracker_tickets WHERE kind = 'bug' AND created >= w.start AND created < w.until),
				(SELECT count(*) FROM tracker_tickets WHERE kind = 'bug' AND closed >= w.start AND closed < w.until)
			FROM unnest($1::timestamptz[], $2::timestamptz[]) WITH ORDINALITY AS w(start, until, n) ORDER BY w.n`, starts, ends)
		var week tracker.Week
		if _, err := pgx.ForEachRow(rows, []any{&week.Start, &week.Opened, &week.Closed}, func() error {
			week.Start = week.Start.UTC()
			out.Weeks = append(out.Weeks, week)
			return nil
		}); err != nil {
			return err
		}

		rows, _ = tx.Query(ctx, `WITH `+overviewStates+`
			SELECT t.id, t.title, t.state, count(*)
			FROM tracker_events e
			JOIN states s ON s.kind = 'bug' AND s.state = e.to_state AND s.category = 'returned'
			JOIN tracker_tickets t ON t.id = e.ticket AND t.kind = s.kind
			WHERE e.kind = 'moved'
			GROUP BY t.id ORDER BY count(*) DESC, t.id LIMIT $4`, append(args[:3:3], tracker.MaxSentBack)...)
		var back tracker.SentBack
		_, err := pgx.ForEachRow(rows, []any{&back.ID, &back.Title, &back.State, &back.Times}, func() error {
			out.SentBack = append(out.SentBack, back)
			return nil
		})
		return err
	})
	if err != nil {
		return tracker.BugStats{}, err
	}
	return out, nil
}
