package trackertest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// DailyRepository is both interfaces, as one repository has them.
type DailyRepository interface {
	tracker.Repository
	tracker.DailyRepository
}

// RunDailyRepository checks a tracker.DailyRepository against what the
// interface says, whatever it is made of. open returns a new, empty one.
func RunDailyRepository(t *testing.T, open func(t *testing.T) DailyRepository) {
	for name, run := range map[string]func(*repoSuite, DailyRepository){
		"save and read back":       dailyReadBack,
		"revs":                     dailyRevs,
		"twenty saves at once":     dailyAtOnce,
		"notices":                  dailyNotices,
		"notices of both kinds":    dailyNoticesMixed,
		"tickets by ID":            dailyTickets,
		"dailies share no memory":  dailyMemory,
		"earlier ones, and a team": dailyLists,
	} {
		t.Run(name, func(t *testing.T) {
			r := open(t)
			s := &repoSuite{T: t, r: r, ctx: t.Context()}
			for _, p := range []string{"alice", "bob", "carol", "Zoe"} {
				s.person(p)
			}
			run(s, r)
		})
	}
}

func repoDaily(author, day string) tracker.Daily {
	return tracker.Daily{Author: author, Day: day, Updated: repoAt(1),
		DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Normal}}
}

func dailyReadBack(s *repoSuite, r DailyRepository) {
	save := repoMust[tracker.Daily](s, "SaveDaily")
	if _, err := r.Daily(s.ctx, "alice", "2026-03-02"); !errors.Is(err, tracker.ErrNotFound) {
		s.Errorf("a report nobody wrote: %v", err)
	}
	d := repoDaily("alice", "2026-03-02")
	d.DailyValues = tracker.DailyValues{Attendance: tracker.NoMeeting, Health: tracker.AtRisk, Yesterday: "昨日\n成果", Plan: "計畫", Blockers: "阻礙", Helper: "bob", Tickets: []int64{3, 1, 2}}
	d.Submitted = repoAt(0)
	got := save(r.SaveDaily(s.ctx, d, ""))
	d.ID, d.Rev = got.ID, 1
	s.equal("what was saved", got, d)
	s.equal("what is read", save(r.Daily(s.ctx, "alice", "2026-03-02")), d)

	next := repoDaily("alice", "2026-03-02") // every value goes back to empty
	next.Rev, next.Updated, next.Attendance = 1, repoAt(5), tracker.OnLeave
	got = save(r.SaveDaily(s.ctx, next, ""))
	next.ID, next.Rev = d.ID, 2
	s.equal("what was changed", got, next)
	s.equal("what is read then", save(r.Daily(s.ctx, "alice", "2026-03-02")), next)
}

func dailyRevs(s *repoSuite, r DailyRepository) {
	save := repoMust[tracker.Daily](s, "SaveDaily")
	refused := func(what string, rev int64) {
		s.Helper()
		d := repoDaily("alice", "2026-03-02")
		d.Rev, d.Plan, d.Helper, d.Submitted = rev, "refused", "bob", repoAt(3)
		if _, err := r.SaveDaily(s.ctx, d, "bob"); !errors.Is(err, tracker.ErrConflict) {
			s.Errorf("%s: %v", what, err)
		}
	}
	refused("a rev of a report nobody wrote", 1)
	was := save(r.SaveDaily(s.ctx, repoDaily("alice", "2026-03-02"), ""))
	refused("a second first one", 0)
	refused("a rev to come", 2)
	s.equal("after refused saves", save(r.Daily(s.ctx, "alice", "2026-03-02")), was)
	s.equal("notices of refused saves", s.unread("bob"), 0)
	save(r.SaveDaily(s.ctx, repoDaily("alice", "2026-03-03"), ""))
	save(r.SaveDaily(s.ctx, repoDaily("bob", "2026-03-02"), ""))
}

func dailyAtOnce(s *repoSuite, r DailyRepository) {
	for rev := range int64(2) { // the first one, then a change
		errs := repoAtOnce(20, func(int) error {
			d := repoDaily("alice", "2026-03-02")
			d.Rev, d.Submitted, d.Helper = rev, repoAt(1), "bob"
			_, err := r.SaveDaily(s.ctx, d, "bob")
			return err
		})
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else if !errors.Is(err, tracker.ErrConflict) {
				s.Errorf("at once: %v", err)
			}
		}
		s.equal("saves of one rev that succeeded", won, 1)
		s.equal("bob's notices", s.unread("bob"), 1)
	}
}

func dailyNotices(s *repoSuite, r DailyRepository) {
	save := repoMust[tracker.Daily](s, "SaveDaily")
	d := repoDaily("alice", "2026-03-02")
	d.Submitted, d.Helper = repoAt(1), "bob"
	d = save(r.SaveDaily(s.ctx, d, "bob"))
	d.Updated = repoAt(2)
	d = save(r.SaveDaily(s.ctx, d, "bob")) // knows already
	d.Updated = repoAt(3)
	d = save(r.SaveDaily(s.ctx, d, "carol"))
	d.Updated = repoAt(4)
	save(r.SaveDaily(s.ctx, d, "bob"))
	other := repoDaily("alice", "2026-03-03")
	save(r.SaveDaily(s.ctx, other, "bob")) // another report
	list := s.noticesOf("bob", 10)
	if len(list) != 2 {
		s.Fatalf("bob has %d notices, want one for each report", len(list))
	}
	s.equal("the newest", *list[0].Daily, tracker.DailyNotice{Author: "alice", Day: "2026-03-03", At: repoAt(1)})
	s.equal("the first", *list[1].Daily, tracker.DailyNotice{Author: "alice", Day: "2026-03-02", At: repoAt(1)})
	for _, n := range list {
		if n.Reason != tracker.ReasonHelp || n.Read || n.Title != "" || n.Kind != "" || !n.Event.At.IsZero() || n.Event.ID != 0 {
			s.Errorf("the notice is %+v", n)
		}
	}
	s.equal("carol's", s.unread("carol"), 1)
	s.ok("ReadNotices", r.ReadNotices(s.ctx, "bob", list[1].ID, list[1].ID, repoAt(9)))
	s.equal("bob's unread", s.unread("bob"), 1)
}

func dailyNoticesMixed(s *repoSuite, r DailyRepository) {
	id := s.open(repoTicket(repoT0), repoTurn("bob"))
	repoMust[tracker.Daily](s, "SaveDaily")(r.SaveDaily(s.ctx, repoDaily("alice", "2026-03-02"), "bob"))
	repoMust[tracker.Event](s, "Comment")(r.Comment(s.ctx, tracker.Event{Ticket: id, At: repoAt(2), Actor: "alice", Kind: tracker.Commented, Note: "x"},
		[]tracker.Recipient{{Person: "bob", Reason: tracker.ReasonComment}}))
	var kinds []tracker.Reason
	for _, n := range s.noticesOf("bob", 10) {
		kinds = append(kinds, n.Reason)
		if (n.Daily == nil) != (n.Event.Ticket == id) {
			s.Errorf("the notice is %+v", n)
		}
	}
	s.equal("bob's notices", kinds, []tracker.Reason{tracker.ReasonComment, tracker.ReasonHelp, tracker.ReasonTurn})
	s.equal("bob's latest two", len(s.noticesOf("bob", 2)), 2)
}

func dailyTickets(s *repoSuite, r DailyRepository) {
	full := repoFull()
	full.Reporter = "alice"
	one, two := s.open(repoTicket(repoT0)), s.open(full)
	list := repoMust[[]tracker.Ticket](s, "TicketsByID")(r.TicketsByID(s.ctx, []int64{two, 999, one, two}))
	if len(list) != 2 || list[0].ID != one || list[1].ID != two || list[1].Title != full.Title || list[1].Body != "" {
		s.Errorf("the tickets are %+v", list)
	}
	s.equal("no IDs", len(repoMust[[]tracker.Ticket](s, "TicketsByID")(r.TicketsByID(s.ctx, nil))), 0)
}

func dailyMemory(s *repoSuite, r DailyRepository) {
	save := repoMust[tracker.Daily](s, "SaveDaily")
	d := repoDaily("alice", "2026-03-02")
	d.Tickets, d.Submitted = []int64{1, 2}, repoAt(1)
	got := save(r.SaveDaily(s.ctx, d, ""))
	d.Tickets[0], got.Tickets[1] = 8, 9
	for range 2 {
		again := save(r.Daily(s.ctx, "alice", "2026-03-02"))
		s.equal("the tickets", again.Tickets, []int64{1, 2})
		again.Tickets[0] = 7
		team := repoMust[[]tracker.Daily](s, "Submitted")(r.Submitted(s.ctx, "2026-03-02"))
		team[0].Tickets[0] = 6
		past := repoMust[[]tracker.Daily](s, "Dailies")(r.Dailies(s.ctx, "alice", "2026-03-09", 5))
		past[0].Tickets[0] = 5
	}
}

func dailyLists(s *repoSuite, r DailyRepository) {
	days := []string{"2025-12-31", "2026-03-02", "2026-01-01", "2026-03-01"}
	for _, author := range []string{"carol", "alice", "Zoe"} {
		for i, day := range days {
			d := repoDaily(author, day)
			if i > 0 || author == "Zoe" {
				d.Submitted = repoAt(i)
			}
			if author == "alice" && day == "2026-03-02" {
				d.Submitted = time.Time{}
			}
			repoMust[tracker.Daily](s, "SaveDaily")(r.SaveDaily(s.ctx, d, ""))
		}
	}
	past := func(before string, limit int) (out []string) {
		for _, d := range repoMust[[]tracker.Daily](s, "Dailies")(r.Dailies(s.ctx, "carol", before, limit)) {
			if d.Author != "carol" {
				s.Errorf("a report of %s among carol's", d.Author)
			}
			out = append(out, d.Day)
		}
		return out
	}
	s.equal("all before, drafts included", past("2026-03-02", 9), []string{"2026-03-01", "2026-01-01", "2025-12-31"})
	s.equal("the latest two", past("2026-03-03", 2), []string{"2026-03-02", "2026-03-01"})
	s.equal("none", len(past("2026-03-02", 0))+len(past("2025-12-31", 5)), 0)
	team := func(day string) (out []string) {
		for _, d := range repoMust[[]tracker.Daily](s, "Submitted")(r.Submitted(s.ctx, day)) {
			out = append(out, d.Author)
		}
		return out
	}
	s.equal("a day with a draft", team("2026-03-02"), []string{"Zoe", "carol"})
	s.equal("a day with drafts", team("2025-12-31"), []string{"Zoe"})
	s.equal("a day without any", len(slices.Concat(team("2026-02-02"))), 0)
}
