package tracker

// The team overview, rules 50 to 54 of port.go. It has interfaces of its own:
// it only reads, and what it reads are sums that the store has to make.

import (
	"cmp"
	"context"
	"slices"
	"time"
	_ "time/tzdata" // the image that runs this need not have the time zones
)

// TimeZone is where days begin and end (rules 29 and 51).
const TimeZone = "Asia/Taipei"

const (
	SoonDays    = 3  // due today or this many days later is due soon
	Weeks       = 4  // weeks of opened and closed bugs
	MaxSentBack = 10 // bugs in the list of those sent back
)

var taipei = func() *time.Location {
	zone, err := time.LoadLocation(TimeZone)
	if err != nil {
		panic(err) // cannot happen: the zones are part of the program
	}
	return zone
}()

// Date is the calendar date of t in TimeZone, as midnight UTC, so that two of
// them are whole days apart.
func Date(t time.Time) time.Time {
	y, m, d := t.In(taipei).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DaysBetween is how many dates lie from the date of from to that of to.
func DaysBetween(from, to time.Time) int { return int(Date(to).Sub(Date(from)) / (24 * time.Hour)) }

// WeekStarts returns when each of the last Weeks weeks begins, oldest first:
// Mondays at 00:00 in TimeZone.
func WeekStarts(now time.Time) []time.Time {
	y, m, d := now.In(taipei).Date()
	monday := d - (int(now.In(taipei).Weekday())+6)%7
	out := make([]time.Time, Weeks)
	for i := range out {
		out[i] = time.Date(y, m, monday-7*(Weeks-1-i), 0, 0, 0, 0, taipei).UTC()
	}
	return out
}

// What an OverviewRepository answers.

// StateCategory says which category a state of the flow is in.
type StateCategory struct {
	StateRef
	Category Category
}

// OverviewQuery is what the sums are made from.
type OverviewQuery struct {
	Now time.Time
	// States are all states of the flow with their categories; a ticket in a
	// state that is not among them is not counted.
	States []StateCategory
}

// Held sums the open tickets one person holds (rule 52).
type Held struct {
	Subject                       string // empty for those nobody holds
	Todo, Doing, Review, Returned int
	DueSoon, Overdue              int
	// The ticket longest in its state.
	Longest struct {
		ID    int64
		Title string
		Days  int
	}
}

// Stay is how long the open bugs of one category have been in their state.
type Stay struct {
	Category             Category
	Count, Median, Worst int
}

// Week is the bugs of one week.
type Week struct {
	Start          time.Time // Monday 00:00 in TimeZone
	Opened, Closed int
}

// SentBack is a bug that has been moved into a returned state.
type SentBack struct {
	ID    int64
	Title string
	State string // key
	Times int
}

// BugStats is rules 53 and 54 as stored.
type BugStats struct {
	Ranks    map[string]int // open bugs by rank, "" for none; no zero entries
	Stays    []Stay         // open categories that hold a bug, in any order
	Weeks    []Week         // one for each of WeekStarts, oldest first
	SentBack []SentBack     // at most MaxSentBack, in the order of rule 54
}

// OverviewRepository sums what a Repository keeps. It holds no rules beyond
// the sums themselves, and each method sees one moment.
type OverviewRepository interface {
	// Holdings returns one Held for every subject that holds an open ticket,
	// and one with the empty subject if some ticket is held by nobody, in any
	// order.
	Holdings(ctx context.Context, q OverviewQuery) ([]Held, error)
	BugStats(ctx context.Context, q OverviewQuery) (BugStats, error)
}

// What an Overview returns.

// PersonProgress is a row of the progress by person. Who is nobody on the row
// of the tickets nobody holds.
type PersonProgress struct {
	Held
	Who      Who
	Inactive bool
}

// Progress is rule 52.
type Progress struct {
	People []PersonProgress
	Idle   []Who // active people who hold nothing, by name
}

// SentBackBug is a SentBack as shown.
type SentBackBug struct {
	ID    int64
	Title string
	State State
	Times int
}

// Quality is rules 53 and 54.
type Quality struct {
	Ranks    map[string]int // every one of Ranks and ""
	Stays    []Stay         // every open category, in the order of Categories
	Weeks    []Week
	SentBack []SentBackBug
}

// Overview is what the HTTP API uses. Both return ErrInactive and the
// repositories' own errors.
type Overview interface {
	Progress(ctx context.Context, v Visitor) (Progress, error)
	Quality(ctx context.Context, v Visitor) (Quality, error)
}

type overview struct {
	svc    Service
	people Repository
	sums   OverviewRepository
	flow   *Flow
	now    func() time.Time
}

// NewOverview returns the Overview of the tickets svc keeps in people and
// sums. A nil now is the real clock.
func NewOverview(svc Service, people Repository, sums OverviewRepository, flow *Flow, now func() time.Time) Overview {
	if now == nil {
		now = time.Now
	}
	return &overview{svc, people, sums, flow, now}
}

// enter lets in whoever rule 50 lets in, and says what to count.
func (o *overview) enter(ctx context.Context, v Visitor) (OverviewQuery, error) {
	me, err := o.svc.Me(ctx, v) // makes the record of a first visit
	if err != nil {
		return OverviewQuery{}, err
	}
	if !me.Person.Active {
		return OverviewQuery{}, ErrInactive
	}
	q := OverviewQuery{Now: o.now().UTC().Truncate(time.Microsecond)}
	o.flow.each(func(ref StateRef, s stateFlow) { q.States = append(q.States, StateCategory{ref, s.Category}) })
	return q, nil
}

func (o *overview) Progress(ctx context.Context, v Visitor) (Progress, error) {
	q, err := o.enter(ctx, v)
	if err != nil {
		return Progress{}, err
	}
	held, err := o.sums.Holdings(ctx, q)
	if err != nil {
		return Progress{}, err
	}
	// Read after the sums: whoever holds a ticket has a record by then.
	people, err := o.people.People(ctx)
	if err != nil {
		return Progress{}, err
	}
	bySubject := make(map[string]Held, len(held))
	for _, h := range held {
		bySubject[h.Subject] = h
	}
	slices.SortFunc(people, func(a, b Person) int {
		return cmp.Or(cmp.Compare(a.Name(), b.Name()), cmp.Compare(a.Subject, b.Subject))
	})
	var out Progress
	for _, p := range people {
		who := Who{Subject: p.Subject, Name: p.Name()}
		if h, ok := bySubject[p.Subject]; ok {
			out.People = append(out.People, PersonProgress{Held: h, Who: who, Inactive: !p.Active})
		} else if p.Active {
			out.Idle = append(out.Idle, who)
		}
	}
	if h, ok := bySubject[""]; ok {
		out.People = append(out.People, PersonProgress{Held: h})
	}
	return out, nil
}

func (o *overview) Quality(ctx context.Context, v Visitor) (Quality, error) {
	q, err := o.enter(ctx, v)
	if err != nil {
		return Quality{}, err
	}
	stats, err := o.sums.BugStats(ctx, q)
	if err != nil {
		return Quality{}, err
	}
	out := Quality{Ranks: map[string]int{}, Weeks: stats.Weeks}
	for _, r := range append(Ranks(), "") {
		out.Ranks[r] = stats.Ranks[r]
	}
	for _, c := range Categories() {
		if c == Closed {
			continue
		}
		stay := Stay{Category: c}
		if i := slices.IndexFunc(stats.Stays, func(s Stay) bool { return s.Category == c }); i >= 0 {
			stay = stats.Stays[i]
		}
		out.Stays = append(out.Stays, stay)
	}
	for _, b := range stats.SentBack {
		out.SentBack = append(out.SentBack, SentBackBug{ID: b.ID, Title: b.Title, State: o.flow.view(Bug, b.State), Times: b.Times})
	}
	return out, nil
}
