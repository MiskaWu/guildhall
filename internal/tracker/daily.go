package tracker

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
)

// daily implements the rules of daily_port.go. Who is asking, and the record
// of them, is the same as for tickets.
type daily struct {
	who  *service // only for meeting people; its flow names the states of linked tickets
	repo DailyRepository
}

var _ DailyService = (*daily)(nil)

// NewDailyService returns the DailyService that keeps its reports, people and
// notices in repo. flow is the one NewService accepted for the same repo.
func NewDailyService(repo interface {
	Repository
	DailyRepository
}, flow *Flow, opts ...Option) DailyService {
	s := &service{repo: repo, flow: flow, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return &daily{who: s, repo: repo}
}

func isDay(s string) bool {
	d, err := time.Parse(time.DateOnly, s)
	return err == nil && d.Year() > 0
}

func (s *daily) MyDaily(ctx context.Context, v Visitor, before string) (MyDaily, error) {
	sc, err := s.who.enter(ctx, v)
	if err != nil {
		return MyDaily{}, err
	}
	out := MyDaily{Today: DayOf(sc.now)}
	switch {
	case before == "":
		before = out.Today
	case !isDay(before):
		return MyDaily{}, &DailyError{ErrInvalid, []DailyField{DailyDay}}
	default:
		before = min(before, out.Today)
	}
	list, err := s.repo.Dailies(ctx, v.Subject, before, DailyPageSize+1)
	if err != nil {
		return MyDaily{}, err
	}
	if len(list) > DailyPageSize {
		list = list[:DailyPageSize]
		out.Next = list[DailyPageSize-1].Day
	}
	today, err := s.repo.Daily(ctx, v.Subject, out.Today)
	there := err == nil
	if there {
		list = append(list, today)
	} else if !errors.Is(err, ErrNotFound) {
		return MyDaily{}, err
	}
	views, err := s.views(ctx, sc, list)
	if err != nil {
		return MyDaily{}, err
	}
	if there {
		last := len(views) - 1
		out.Mine, views = &views[last], views[:last]
	}
	out.Past = views
	return out, nil
}

func (s *daily) SaveDaily(ctx context.Context, v Visitor, save DailySave) (DailyView, error) {
	sc, err := s.who.enter(ctx, v)
	if err != nil {
		return DailyView{}, err
	}
	if !isDay(save.Day) {
		return DailyView{}, &DailyError{ErrInvalid, []DailyField{DailyDay}}
	}
	if save.Day != DayOf(sc.now) {
		return DailyView{}, ErrNotToday
	}
	old, err := s.repo.Daily(ctx, v.Subject, save.Day)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return DailyView{}, err
	}
	if old.Rev != save.Rev {
		return DailyView{}, ErrConflict
	}
	submitted := !old.Submitted.IsZero()
	if submitted && !save.Submit {
		return DailyView{}, ErrUnavailable
	}
	values := save.DailyValues
	values.Yesterday, values.Plan, values.Blockers = unblank(values.Yesterday), unblank(values.Plan), unblank(values.Blockers)
	values.Tickets = once(values.Tickets)
	kept := ""
	if submitted {
		kept = old.Helper
	}
	linked, err := s.check(ctx, sc, values, kept)
	if err != nil {
		return DailyView{}, err
	}
	if missing := values.missing(); save.Submit && len(missing) > 0 {
		return DailyView{}, &DailyError{ErrMissing, missing}
	}
	if old.Rev > 0 && submitted == save.Submit && old.equal(values) {
		return sc.daily(old, linked), nil
	}
	next, notify := old, ""
	next.Author, next.Day, next.DailyValues, next.Updated = v.Subject, save.Day, values, sc.now
	if save.Submit {
		if !submitted {
			next.Submitted = sc.now
		}
		if values.Helper != kept {
			notify = values.Helper
		}
	}
	if next, err = s.repo.SaveDaily(ctx, next, notify); err != nil {
		return DailyView{}, err
	}
	return sc.daily(next, linked), nil
}

// once is ids without the repeated ones.
func once(ids []int64) (out []int64) {
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// check is ErrInvalid unless v, already tidy, can be stored. kept is a helper
// who is not checked again (rule 47). It returns the tickets v links.
func (s *daily) check(ctx context.Context, sc *scene, v DailyValues, kept string) (map[int64]Ticket, error) {
	var bad []DailyField
	refuse := func(f DailyField, when bool) {
		if when {
			bad = append(bad, f)
		}
	}
	calm := v.Health == Normal
	refuse(DailyAttendance, !slices.Contains(Attendances(), v.Attendance))
	refuse(DailyHealth, !slices.Contains(Healths(), v.Health))
	refuse(DailyYesterday, !plain(v.Yesterday, MaxDailyText))
	refuse(DailyPlan, !plain(v.Plan, MaxDailyText))
	refuse(DailyBlockers, !plain(v.Blockers, MaxDailyText) || calm && v.Blockers != "")
	refuse(DailyHelper, v.Helper != "" && (calm || v.Helper == sc.me.Subject || v.Helper != kept && !sc.people[v.Helper].Active))
	linked := map[int64]Ticket{}
	if len(v.Tickets) > MaxDailyTickets {
		refuse(DailyTickets, true)
	} else {
		var err error
		if linked, err = s.linked(ctx, v.Tickets); err != nil {
			return nil, err
		}
		refuse(DailyTickets, len(linked) < len(v.Tickets))
	}
	if len(bad) > 0 {
		return nil, &DailyError{ErrInvalid, bad}
	}
	return linked, nil
}

// missing is what has to be filled in before v can be submitted (rule 41).
func (v DailyValues) missing() (out []DailyField) {
	if v.Attendance != OnLeave {
		if v.Yesterday == "" {
			out = append(out, DailyYesterday)
		}
		if v.Plan == "" {
			out = append(out, DailyPlan)
		}
	}
	if v.Health != Normal && v.Blockers == "" {
		out = append(out, DailyBlockers)
	}
	return out
}

func (s *daily) linked(ctx context.Context, ids []int64) (map[int64]Ticket, error) {
	out := map[int64]Ticket{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := s.repo.TicketsByID(ctx, ids)
	for _, t := range list {
		out[t.ID] = t
	}
	return out, err
}

// views is what sc.daily makes of each of list, whose tickets are read at once.
func (s *daily) views(ctx context.Context, sc *scene, list []Daily) ([]DailyView, error) {
	var ids []int64
	for _, d := range list {
		ids = append(ids, d.Tickets...)
	}
	linked, err := s.linked(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]DailyView, len(list))
	for i, d := range list {
		out[i] = sc.daily(d, linked)
	}
	return out, nil
}

func (sc *scene) daily(d Daily, linked map[int64]Ticket) DailyView {
	view := DailyView{Daily: d, Helping: sc.who(d.Helper)}
	for _, id := range d.Tickets {
		if t, ok := linked[id]; ok {
			view.Linked = append(view.Linked, TicketRef{ID: id, Kind: t.Kind, Title: t.Title, State: sc.flow.view(t.Kind, t.State)})
		}
	}
	return view
}

func (s *daily) TeamDaily(ctx context.Context, v Visitor, day string) (TeamDaily, error) {
	sc, err := s.who.enter(ctx, v)
	if err != nil {
		return TeamDaily{}, err
	}
	out := TeamDaily{Day: day, Today: DayOf(sc.now)}
	if day == "" {
		out.Day = out.Today
	}
	if !isDay(out.Day) || out.Day > out.Today {
		return TeamDaily{}, &DailyError{ErrInvalid, []DailyField{DailyDay}}
	}
	list, err := s.repo.Submitted(ctx, out.Day)
	if err != nil {
		return TeamDaily{}, err
	}
	views, err := s.views(ctx, sc, list)
	if err != nil {
		return TeamDaily{}, err
	}
	reports := map[string]*DailyView{}
	for i := range views {
		reports[views[i].Author] = &views[i]
	}
	for _, p := range sc.people {
		e := TeamDailyEntry{Who: sc.who(p.Subject), Expected: p.Active && DayOf(p.FirstSeen) <= out.Day, Daily: reports[p.Subject]}
		if e.Expected || e.Daily != nil {
			out.People = append(out.People, e)
		}
	}
	place := func(e TeamDailyEntry) int { // the worst first, no report last
		if e.Daily == nil {
			return 1
		}
		return -slices.Index(Healths(), e.Daily.Health)
	}
	slices.SortFunc(out.People, func(a, b TeamDailyEntry) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Subject, b.Subject))
	})
	return out, nil
}
