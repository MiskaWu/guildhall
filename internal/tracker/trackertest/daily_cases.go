package trackertest

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// OpenDaily returns the two services over one new, empty repository.
type OpenDaily func(t *testing.T, now func() time.Time) (tracker.Service, tracker.DailyService)

// RunDaily checks the daily reports against the model in daily_model.go: named
// stories, and walks of random steps. After every step everybody looks at
// everything. A difference is reported as "MODEL: …".
func RunDaily(t *testing.T, open OpenDaily, walks int) {
	for name, story := range map[string]func(*dailyPlay){
		"midnight in Taipei":        midnight,
		"on leave":                  onLeave,
		"drafts stay with me":       drafts,
		"two tabs":                  twoTabs,
		"deactivated people":        deactivated,
		"sent again":                sentAgain,
		"limits":                    limits,
		"twenty earlier ones":       pages,
		"tickets are not touched":   untouched,
		"what cannot be combined":   combinations,
		"the worst come first":      order,
		"somebody new was not late": newcomer,
	} {
		t.Run(name, func(t *testing.T) { story(startDaily(t, open)) })
	}
	for seed := range walks {
		t.Run(fmt.Sprintf("walk %d", seed), func(t *testing.T) { dailyWalk(startDaily(t, open), uint64(seed)) })
	}
}

type dailyPlay struct {
	t     *testing.T
	world dailyWorld
	now   time.Time
	svc   tracker.Service
	daily tracker.DailyService
	steps []string
	one   int64 // a ticket
}

func startDaily(t *testing.T, open OpenDaily) *dailyPlay {
	p := &dailyPlay{t: t, now: time.Date(2026, 3, 2, 1, 0, 0, 123456789, time.UTC)} // 09:00 on Monday in Taipei
	p.world = dailyWorld{people: map[string]*dailyPerson{}, tickets: map[int64]tracker.TicketRef{}}
	p.svc, p.daily = open(t, func() time.Time { return p.now })
	for _, who := range []string{"root", "amy", "ben", "cat"} {
		p.join(who)
	}
	for _, title := range []string{"first", "second", "third"} {
		d, err := p.svc.Create(t.Context(), p.visitor("amy"), tracker.Task, tracker.Changes{tracker.Title: title}, "")
		if err != nil {
			t.Fatal(err)
		}
		p.one = d.Ticket.ID
		p.world.tickets[p.one] = tracker.TicketRef{ID: p.one, Kind: tracker.Task, Title: title, State: d.State}
	}
	for _, who := range []string{"root", "amy", "ben", "cat"} { // what the tickets told them is not looked at here
		if err := p.svc.ReadNotices(t.Context(), p.visitor(who), 0, 1<<40); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func (p *dailyPlay) visitor(who string) tracker.Visitor {
	return tracker.Visitor{Subject: who, Account: who, Admin: who == "root"}
}

func (p *dailyPlay) join(who string) {
	if p.world.people[who] == nil {
		p.world.people[who] = &dailyPerson{name: who, joined: localDay(p.now)}
	}
	if _, err := p.svc.Me(p.t.Context(), p.visitor(who)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *dailyPlay) fail(format string, args ...any) {
	p.t.Helper()
	p.t.Fatalf("MODEL: %s\nafter\n%s", fmt.Sprintf(format, args...), strings.Join(p.steps, "\n"))
}

func (p *dailyPlay) same(what string, want, got any) {
	p.t.Helper()
	if a, b := shown(want), shown(got); a != b {
		p.fail("%s\nexpected %s\ngot %s", what, a, b)
	}
}

func (p *dailyPlay) today() string { return localDay(p.now) }

// rev is the current one of who's report of today.
func (p *dailyPlay) rev(who string) int64 { return int64(len(p.world.of(who, p.today()))) }

func (p *dailyPlay) set(who string, active bool) {
	p.t.Helper()
	p.steps = append(p.steps, fmt.Sprintf("%s: active %v", who, active))
	list, err := p.svc.People(p.t.Context(), p.visitor("root"))
	if err != nil {
		p.t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(x tracker.Person) bool { return x.Subject == who })
	if _, err := p.svc.SetPerson(p.t.Context(), p.visitor("root"), tracker.PersonChange{Rev: list[i].Rev, Subject: who, Role: list[i].Role, Active: active}); err != nil {
		p.t.Fatal(err)
	}
	p.world.people[who].off = !active
	p.look()
}

// save does what the model says it should, or the test fails.
func (p *dailyPlay) save(who string, s tracker.DailySave) error {
	p.t.Helper()
	short := s
	for _, v := range []*string{&short.Yesterday, &short.Plan, &short.Blockers} {
		if r := []rune(*v); len(r) > 20 {
			*v = fmt.Sprintf("%s… (%d)", string(r[:3]), len(r))
		}
	}
	p.steps = append(p.steps, fmt.Sprintf("%s %s: %+v", p.now.UTC().Format(time.RFC3339), who, short))
	want := p.world.judge(who, s, p.now)
	got, err := p.daily.SaveDaily(p.t.Context(), p.visitor(who), s)
	if !errors.Is(err, want.err) || want.err == nil && err != nil {
		p.fail("saving comes to %v, expected %v %v", err, want.err, want.fields)
	}
	if detail := (*tracker.DailyError)(nil); errors.As(err, &detail) != (want.fields != nil) || detail != nil && !slices.Equal(detail.Fields, want.fields) {
		p.fail("saving comes to %v, expected %v %v", err, want.err, want.fields)
	}
	if err == nil {
		got.ID = 0
		p.same("the answer to saving", *p.world.view(who, s.Day), got)
	}
	p.look()
	return want.err
}

// must is save where the story needs a certain answer: it checks the model.
func (p *dailyPlay) must(want error, who string, s tracker.DailySave) {
	p.t.Helper()
	if got := p.save(who, s); !errors.Is(got, want) {
		p.t.Fatalf("the model itself says %v, the story needs %v\n%s", got, want, strings.Join(p.steps, "\n"))
	}
}

// look has everybody look at everything.
func (p *dailyPlay) look() {
	p.t.Helper()
	ctx, today := p.t.Context(), p.today()
	for who, person := range p.world.people {
		v := p.visitor(who)
		mine, err := p.daily.MyDaily(ctx, v, "")
		if person.off {
			_, err2 := p.daily.TeamDaily(ctx, v, "")
			if !errors.Is(err, tracker.ErrInactive) || !errors.Is(err2, tracker.ErrInactive) {
				p.fail("%s is deactivated and sees reports: %v, %v", who, err, err2)
			}
			continue
		}
		if err != nil {
			p.fail("%s's own reports: %v", who, err)
		}
		if mine.Mine != nil {
			mine.Mine.ID = 0
		}
		for i := range mine.Past {
			mine.Past[i].ID = 0
		}
		p.same(who+"'s own reports", p.world.mine(who, "", p.now), mine)
		for _, day := range []string{"", today, localDay(p.now.Add(-24 * time.Hour))} {
			team, err := p.daily.TeamDaily(ctx, v, day)
			if err != nil {
				p.fail("%s looks at the team on %q: %v", who, day, err)
			}
			for i := range team.People {
				if team.People[i].Daily != nil {
					team.People[i].Daily.ID = 0
				}
			}
			if day == "" {
				day = today
			}
			p.same(who+" looks at the team on "+day, p.world.team(day, p.now), team)
		}
		list, err := p.svc.Notices(ctx, v)
		if err != nil {
			p.fail("%s's notices: %v", who, err)
		}
		var asked []tracker.DailyNotice
		for _, n := range list.Notices {
			if (n.Daily != nil) != (n.Reason == tracker.ReasonHelp) || n.Daily != nil && (n.By.Subject != n.Daily.Author || n.Title != "" || n.Event.ID != 0 || n.Read) {
				p.fail("%s got the notice %+v", who, n)
			}
			if n.Daily != nil {
				asked = append(asked, *n.Daily)
			}
		}
		want := p.world.asked(who)
		p.same("who asked "+who+" for help", want[:min(len(want), 40)], asked[:min(len(asked), 40)])
		if list.Unread != len(want) {
			p.fail("%s has %d unread notices, expected %d", who, list.Unread, len(want))
		}
	}
}

// full is a report that can be submitted.
func (p *dailyPlay) full(who string) tracker.DailySave {
	return tracker.DailySave{Day: p.today(), Rev: p.rev(who), Submit: true,
		DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Normal, Yesterday: "did", Plan: "do"}}
}

// blocked is one that asks helper for help.
func (p *dailyPlay) blocked(who, helper string) tracker.DailySave {
	s := p.full(who)
	s.Health, s.Blockers, s.Helper = tracker.Blocked, "stuck", helper
	return s
}

func (p *dailyPlay) at(day, hour, minute, second int) { // on a clock in Taipei
	p.now = time.Date(2026, 3, day, hour-8, minute, second, 0, time.UTC)
	p.steps = append(p.steps, "it is "+p.now.UTC().Format(time.RFC3339))
	p.look()
}

func midnight(p *dailyPlay) {
	p.at(2, 7, 30, 0) // still 1 March in UTC
	p.must(nil, "amy", p.full("amy"))
	p.at(2, 23, 59, 59)
	late, s := p.full("amy"), p.full("ben")
	late.Plan = "changed"
	p.must(nil, "amy", late)
	late.Rev++
	late.Plan = "changed again"
	p.at(3, 0, 0, 0)
	p.must(tracker.ErrNotToday, "amy", late)
	p.must(tracker.ErrNotToday, "ben", s)
	s.Day = p.today()
	p.must(nil, "ben", s)
	tomorrow := p.full("cat")
	tomorrow.Day = "2026-03-04"
	p.must(tracker.ErrNotToday, "cat", tomorrow)
	for _, day := range []string{"2026-03-04", "2026-02-30", "yesterday", "2026-3-2"} {
		if _, err := p.daily.TeamDaily(p.t.Context(), p.visitor("amy"), day); !errors.Is(err, tracker.ErrInvalid) {
			p.fail("the team on %q: %v", day, err)
		}
	}
}

func onLeave(p *dailyPlay) {
	s := p.full("amy")
	s.Attendance, s.Yesterday, s.Plan = tracker.OnLeave, "", ""
	p.must(nil, "amy", s)
	for _, a := range []tracker.Attendance{tracker.Present, tracker.NoMeeting} {
		s := p.full("ben")
		s.Attendance, s.Yesterday = a, " \n"
		p.must(tracker.ErrMissing, "ben", s)
		s.Yesterday, s.Plan = "did", ""
		p.must(tracker.ErrMissing, "ben", s)
	}
	s.Rev, s.Health = 1, tracker.AtRisk // on leave, but something may go wrong
	p.must(tracker.ErrMissing, "amy", s)
	s.Blockers, s.Helper = "who takes over?", "ben"
	p.must(nil, "amy", s)
}

func drafts(p *dailyPlay) {
	s := p.blocked("amy", "ben")
	s.Submit, s.Plan, s.Tickets = false, "", []int64{p.one}
	p.must(nil, "amy", s) // nobody else can tell, and ben is not told: look
	s.Rev, s.Submit = 1, true
	p.must(tracker.ErrMissing, "amy", s)
	s.Plan = "do"
	p.must(nil, "amy", s)
	s.Rev, s.Submit, s.Plan = 2, false, "hide it again"
	p.must(tracker.ErrUnavailable, "amy", s)
	empty := tracker.DailySave{Day: p.today(), DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Normal}}
	p.must(nil, "cat", empty)
	p.at(3, 9, 0, 0) // never submitted: still only cat's
}

func twoTabs(p *dailyPlay) {
	one, two := p.full("amy"), p.full("amy")
	two.Plan = "something else"
	p.must(nil, "amy", one)
	p.must(tracker.ErrConflict, "amy", two)
	two.Rev = 1
	p.must(nil, "amy", two)
	two.Rev = 7
	p.must(tracker.ErrConflict, "amy", two)

	// Really at the same time: one of them wins.
	results := make(chan error, 8)
	for i := range cap(results) {
		s := p.blocked("ben", "cat")
		s.Plan = fmt.Sprint(i)
		go func() {
			_, err := p.daily.SaveDaily(p.t.Context(), p.visitor("ben"), s)
			results <- err
		}()
	}
	won := 0
	for range cap(results) {
		if err := <-results; err == nil {
			won++
		} else if !errors.Is(err, tracker.ErrConflict) {
			p.t.Errorf("at the same time: %v", err)
		}
	}
	mine, err := p.daily.MyDaily(p.t.Context(), p.visitor("ben"), "")
	list, err2 := p.svc.Notices(p.t.Context(), p.visitor("cat"))
	if won != 1 || err != nil || err2 != nil || mine.Mine.Rev != 1 || list.Unread != 1 {
		p.fail("%d of the saves at the same time succeeded, %d notices, %v %v", won, list.Unread, err, err2)
	}
}

func deactivated(p *dailyPlay) {
	p.must(nil, "amy", p.blocked("amy", "cat"))
	p.must(nil, "cat", p.full("cat"))
	p.set("cat", false) // did report: listed, not expected
	p.must(tracker.ErrInactive, "cat", p.full("cat"))
	p.must(tracker.ErrInvalid, "ben", p.blocked("ben", "cat"))
	again := p.blocked("amy", "cat") // was named before
	again.Plan = "more"
	p.must(nil, "amy", again)
	away := p.blocked("amy", "ben")
	p.must(nil, "amy", away)
	p.must(tracker.ErrInvalid, "amy", p.blocked("amy", "cat"))
	p.at(3, 9, 0, 0) // cat is not expected any more
	draft := p.blocked("amy", "ben")
	draft.Submit = false
	p.must(nil, "amy", draft)
	p.set("ben", false)
	draft.Rev, draft.Submit = 1, true
	p.must(tracker.ErrInvalid, "amy", draft) // named in a draft only: checked
	p.set("cat", true)
}

func sentAgain(p *dailyPlay) {
	s := p.blocked("amy", "ben")
	p.must(nil, "amy", s)
	p.now = p.now.Add(time.Hour)
	p.must(tracker.ErrConflict, "amy", s) // the answer was lost and it is sent again
	s.Rev = 1
	p.must(nil, "amy", s) // nothing changed: no new Rev, no new time
	s.Plan = "more"
	p.must(nil, "amy", s) // ben is not told again
	s.Rev, s.Helper = 2, "cat"
	p.must(nil, "amy", s)
	s.Rev, s.Helper = 3, "ben"
	p.must(nil, "amy", s) // ben knows already
	s.Rev, s.Helper, s.Blockers, s.Health = 4, "", "", tracker.Normal
	p.must(nil, "amy", s)
}

func limits(p *dailyPlay) {
	for i := range 3 { // each text on its own
		s := p.blocked("amy", "")
		*[]*string{&s.Yesterday, &s.Plan, &s.Blockers}[i] = strings.Repeat("字", 2001)
		p.must(tracker.ErrInvalid, "amy", s)
	}
	s := p.full("amy")
	s.Yesterday, s.Plan = strings.Repeat("字", 2000), "a\x00b"
	p.must(tracker.ErrInvalid, "amy", s)
	s.Plan = "a\xff"
	p.must(tracker.ErrInvalid, "amy", s)
	s.Plan = "line\nline"
	p.must(nil, "amy", s)
	for _, tickets := range [][]int64{{p.one, 999}, {0}, make([]int64, 21), func() (out []int64) {
		for i := range int64(21) {
			out = append(out, i+1)
		}
		return out
	}()} {
		s := p.full("ben")
		s.Tickets = tickets
		p.must(tracker.ErrInvalid, "ben", s)
	}
	s = p.full("ben")
	s.Tickets = []int64{p.one, p.one - 1, p.one}
	p.must(nil, "ben", s)
	s = p.full("cat")
	s.Attendance, s.Health = "late", ""
	p.must(tracker.ErrInvalid, "cat", s)
}

func pages(p *dailyPlay) {
	for range 43 {
		p.must(nil, "amy", p.full("amy"))
		p.now = p.now.Add(24 * time.Hour)
	}
	before, days := "", 0
	for range 3 {
		got, err := p.daily.MyDaily(p.t.Context(), p.visitor("amy"), before)
		if err != nil {
			p.t.Fatal(err)
		}
		for i := range got.Past {
			got.Past[i].ID = 0
		}
		p.same("amy's reports before "+before, p.world.mine("amy", before, p.now), got)
		before, days = got.Next, days+len(got.Past)
	}
	if before != "" || days != 43 {
		p.fail("%d days on three pages, then %q", days, before)
	}
	if _, err := p.daily.MyDaily(p.t.Context(), p.visitor("amy"), "soon"); !errors.Is(err, tracker.ErrInvalid) {
		p.fail("before no day at all: %v", err)
	}
}

func untouched(p *dailyPlay) {
	read := func() tracker.Detail {
		d, err := p.svc.Ticket(p.t.Context(), p.visitor("ben"), p.one)
		if err != nil {
			p.t.Fatal(err)
		}
		return d
	}
	was := read()
	p.now = p.now.Add(time.Hour)
	s := p.blocked("amy", "ben")
	s.Tickets = []int64{p.one}
	p.must(nil, "amy", s)
	p.same("the linked ticket", was, read())
}

func combinations(p *dailyPlay) {
	s := p.full("amy")
	s.Blockers = "stuck"
	p.must(tracker.ErrInvalid, "amy", s)
	s.Submit = false // not even as a draft
	p.must(tracker.ErrInvalid, "amy", s)
	s.Blockers, s.Helper = "", "ben"
	p.must(tracker.ErrInvalid, "amy", s)
	p.must(tracker.ErrInvalid, "amy", p.blocked("amy", "amy"))
	p.must(tracker.ErrInvalid, "amy", p.blocked("amy", "nobody"))
	p.must(nil, "amy", p.blocked("amy", ""))
}

func order(p *dailyPlay) {
	for _, who := range []string{"dan", "eve"} {
		p.join(who)
	}
	p.must(nil, "amy", p.full("amy"))
	p.must(nil, "cat", p.blocked("cat", ""))
	risk := p.blocked("dan", "")
	risk.Health = tracker.AtRisk
	p.must(nil, "dan", risk)
	p.must(nil, "eve", p.blocked("eve", ""))
	team, err := p.daily.TeamDaily(p.t.Context(), p.visitor("ben"), "")
	if err != nil {
		p.t.Fatal(err)
	}
	var names []string
	for _, e := range team.People {
		names = append(names, e.Name)
	}
	if want := []string{"cat", "eve", "dan", "amy", "ben", "root"}; !slices.Equal(names, want) {
		p.fail("the order is %v, expected %v", names, want)
	}
}

func newcomer(p *dailyPlay) {
	p.at(3, 0, 30, 0)
	p.join("dan")
	p.look() // not on the list of 2 March
	p.at(4, 0, 30, 0)
}

func dailyWalk(p *dailyPlay, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 9))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	seldom := func(n int) bool { return r.IntN(n) == 0 }
	for range 40 {
		var there []string
		for who := range p.world.people {
			there = append(there, who)
		}
		slices.Sort(there)
		switch r.IntN(8) {
		case 0:
			p.now = p.now.Add(time.Duration(r.IntN(9*60)) * time.Minute)
			p.steps = append(p.steps, "it is "+p.now.UTC().Format(time.RFC3339))
		case 1:
			if who := pick(there...); who != "root" {
				p.set(who, p.world.people[who].off)
			}
		case 2:
			if seldom(3) {
				p.join(pick("dan", "eve"))
			}
		default:
			who := pick(there...)
			s := tracker.DailySave{Day: p.today(), Rev: p.rev(who), Submit: !seldom(3)}
			if seldom(10) {
				s.Rev += int64(r.IntN(3)) - 1
			}
			if seldom(15) {
				s.Day = localDay(p.now.Add(time.Duration(r.IntN(3)-1) * 24 * time.Hour))
			}
			s.Attendance = tracker.Attendance(pick("present", "present", "no_meeting", "leave"))
			s.Health = tracker.Health(pick("normal", "risk", "blocked"))
			s.Yesterday, s.Plan = pick("did", "did", "done", " "), pick("do", "do", "later", "")
			if s.Health != "normal" || seldom(8) {
				s.Blockers, s.Helper = pick("stuck", "stuck", "waiting", ""), pick("", "amy", "ben", "cat", "nobody")
			}
			for range r.IntN(3) {
				s.Tickets = append(s.Tickets, int64(r.IntN(3))+p.one-2)
			}
			p.save(who, s)
		}
	}
}
