package trackertest

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"guildhall/internal/tracker"
)

// An independent model of the daily reports (rules 40 to 49 in daily_port.go).
// It keeps only what was accepted, in order, and works out everything else
// from that each time it is asked. It never calls the program under test.

// saved is one accepted save that changed something.
type saved struct {
	author, day string
	submit      bool
	values      tracker.DailyValues
	at          time.Time
}

type dailyPerson struct {
	name   string
	off    bool
	joined string // day of the first request
}

type dailyWorld struct {
	people  map[string]*dailyPerson
	log     []saved
	tickets map[int64]tracker.TicketRef
}

// localDay is the date on a clock in Taipei, eight hours ahead all year.
func localDay(at time.Time) string { return at.UTC().Add(8 * time.Hour).Format("2006-01-02") }

func (w *dailyWorld) of(author, day string) (out []saved) {
	for _, s := range w.log {
		if s.author == author && s.day == day {
			out = append(out, s)
		}
	}
	return out
}

func wasSubmitted(list []saved) bool {
	return slices.ContainsFunc(list, func(s saved) bool { return s.submit })
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// typed is what is kept of a request.
func typed(v tracker.DailyValues) tracker.DailyValues {
	for _, s := range []*string{&v.Yesterday, &v.Plan, &v.Blockers} {
		if blank(*s) {
			*s = ""
		}
	}
	seen := map[int64]bool{}
	var tickets []int64
	for _, id := range v.Tickets {
		if !seen[id] {
			tickets = append(tickets, id)
		}
		seen[id] = true
	}
	v.Tickets = tickets
	return v
}

// answer is what a save should come to.
type answer struct {
	err    error
	fields []tracker.DailyField
}

// judge says what becomes of a save, and records it if it changes something.
func (w *dailyWorld) judge(author string, s tracker.DailySave, now time.Time) answer {
	if w.people[author].off {
		return answer{err: tracker.ErrInactive}
	}
	if d, err := time.Parse("2006-01-02", s.Day); err != nil || d.Year() == 0 {
		return answer{tracker.ErrInvalid, []tracker.DailyField{"day"}}
	}
	if s.Day != localDay(now) {
		return answer{err: tracker.ErrNotToday}
	}
	before := w.of(author, s.Day)
	if s.Rev != int64(len(before)) {
		return answer{err: tracker.ErrConflict}
	}
	already := wasSubmitted(before)
	if already && !s.Submit {
		return answer{err: tracker.ErrUnavailable}
	}
	v := typed(s.DailyValues)
	var last tracker.DailyValues
	if len(before) > 0 {
		last = before[len(before)-1].values
	}

	wrong := map[tracker.DailyField]bool{}
	wrong["attendance"] = v.Attendance != "present" && v.Attendance != "no_meeting" && v.Attendance != "leave"
	trouble := v.Health == "risk" || v.Health == "blocked"
	wrong["health"] = !trouble && v.Health != "normal"
	text := func(s string) bool { return storable(s) && utf8.RuneCountInString(s) <= 2000 }
	wrong["yesterday"], wrong["plan"], wrong["blockers"] = !text(v.Yesterday), !text(v.Plan), !text(v.Blockers)
	if v.Health == "normal" && v.Blockers != "" {
		wrong["blockers"] = true
	}
	if h := v.Helper; h != "" {
		p := w.people[h]
		stays := already && last.Helper == h
		wrong["helper"] = v.Health == "normal" || h == author || !stays && (p == nil || p.off)
	}
	wrong["tickets"] = len(v.Tickets) > 20
	for _, id := range v.Tickets {
		if _, ok := w.tickets[id]; !ok {
			wrong["tickets"] = true
		}
	}
	order := []tracker.DailyField{"attendance", "health", "yesterday", "plan", "blockers", "helper", "tickets"}
	var bad, lacks []tracker.DailyField
	for _, f := range order {
		if wrong[f] {
			bad = append(bad, f)
		}
	}
	if bad != nil {
		return answer{tracker.ErrInvalid, bad}
	}
	if s.Submit {
		if v.Attendance != "leave" && v.Yesterday == "" {
			lacks = append(lacks, "yesterday")
		}
		if v.Attendance != "leave" && v.Plan == "" {
			lacks = append(lacks, "plan")
		}
		if trouble && v.Blockers == "" {
			lacks = append(lacks, "blockers")
		}
	}
	if lacks != nil {
		return answer{tracker.ErrMissing, lacks}
	}
	same := len(before) > 0 && already == s.Submit && last.Attendance == v.Attendance && last.Health == v.Health && last.Yesterday == v.Yesterday &&
		last.Plan == v.Plan && last.Blockers == v.Blockers && last.Helper == v.Helper && slices.Equal(last.Tickets, v.Tickets)
	if !same {
		w.log = append(w.log, saved{author, s.Day, s.Submit, v, now.UTC().Truncate(time.Microsecond)})
	}
	return answer{}
}

func (w *dailyWorld) who(subject string) tracker.Who {
	if subject == "" {
		return tracker.Who{}
	}
	return tracker.Who{Subject: subject, Name: w.people[subject].name}
}

// view is a report as its author sees it, nil when there is none. IDs are the
// repository's and left out.
func (w *dailyWorld) view(author, day string) *tracker.DailyView {
	list := w.of(author, day)
	if list == nil {
		return nil
	}
	last := list[len(list)-1]
	out := tracker.DailyView{Helping: w.who(last.values.Helper)}
	out.Rev, out.Author, out.Day, out.DailyValues, out.Updated = int64(len(list)), author, day, last.values, last.at
	if i := slices.IndexFunc(list, func(s saved) bool { return s.submit }); i >= 0 {
		out.Submitted = list[i].at
	}
	for _, id := range last.values.Tickets {
		out.Linked = append(out.Linked, w.tickets[id])
	}
	return &out
}

func (w *dailyWorld) mine(subject, before string, now time.Time) tracker.MyDaily {
	today := localDay(now)
	out := tracker.MyDaily{Today: today, Mine: w.view(subject, today)}
	var days []string
	for _, s := range w.log {
		if s.author == subject && s.day < today && (before == "" || s.day < before) && !slices.Contains(days, s.day) {
			days = append(days, s.day)
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	if len(days) > 20 {
		days = days[:20]
		out.Next = days[19]
	}
	for _, d := range days {
		out.Past = append(out.Past, *w.view(subject, d))
	}
	return out
}

func (w *dailyWorld) team(day string, now time.Time) tracker.TeamDaily {
	out := tracker.TeamDaily{Day: day, Today: localDay(now)}
	for subject, p := range w.people {
		e := tracker.TeamDailyEntry{Who: w.who(subject), Expected: !p.off && p.joined <= day}
		if wasSubmitted(w.of(subject, day)) {
			e.Daily = w.view(subject, day)
		}
		if e.Expected || e.Daily != nil {
			out.People = append(out.People, e)
		}
	}
	rank := func(e tracker.TeamDailyEntry) int {
		switch {
		case e.Daily == nil:
			return 4
		case e.Daily.Health == "blocked":
			return 1
		case e.Daily.Health == "risk":
			return 2
		}
		return 3
	}
	slices.SortFunc(out.People, func(a, b tracker.TeamDailyEntry) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.Name, b.Name), strings.Compare(a.Subject, b.Subject))
	})
	return out
}

// asked lists who asked subject for help, newest first.
func (w *dailyWorld) asked(subject string) (out []tracker.DailyNotice) {
	for i, s := range w.log {
		earlier := slices.ContainsFunc(w.log[:i], func(e saved) bool {
			return e.author == s.author && e.day == s.day && e.submit && e.values.Helper == subject
		})
		if s.submit && s.values.Helper == subject && !earlier {
			out = append(out, tracker.DailyNotice{Author: s.author, Day: s.day, At: s.at})
		}
	}
	slices.Reverse(out)
	return out
}
