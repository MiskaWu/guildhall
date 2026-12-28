package tracker

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// This file holds the rules of port.go that need no storage: who may do what,
// whose turn it is, what a change comes to, and what a person sees.

// editable lists the fields p can change on t now, in the order of Fields
// (rules 8 to 10, 12 and 13).
func (f *Flow) editable(t Ticket, p Person) (out []Field) {
	s, ok := f.state(t.Kind, t.State)
	if !ok || s.Category == Closed {
		return nil
	}
	manager := p.Role.Manager()
	qa := t.Kind == Bug && p.Role == QA
	takesPart := manager || p.Subject == t.Reporter || p.Subject == t.Assignee
	// A bug nobody has confirmed yet is QA's to hand out.
	unconfirmed := t.Kind == Bug && s.Category == Todo && (s.Turn == SeatQA || s.Turn == SeatReporter)
	for _, field := range FieldsOf(t.Kind) {
		can := takesPart || qa
		switch field {
		case Rank:
			can = manager || qa
		case Assignee, Reviewer:
			can = takesPart
			if unconfirmed {
				can = manager || qa
			}
		}
		if s.Category == Review {
			switch field {
			case Assignee, Acceptance, FixedVersion:
				can = false
			case Reviewer:
				can = manager
			}
		}
		if can {
			out = append(out, field)
		}
	}
	return out
}

// createFields lists what p can fill in when opening a ticket (rule 10).
func (f *Flow) createFields(k Kind, p Person) []Field {
	fresh := Ticket{Kind: k, State: f.opening(k, p.Role).State, Reporter: p.Subject}
	return slices.DeleteFunc(f.editable(fresh, p), func(field Field) bool { return field == FixedVersion })
}

// may reports whether p is one of those a says can do it.
func (a actionFlow) may(t Ticket, p Person) bool {
	return slices.ContainsFunc(a.Who, func(who string) bool {
		switch Seat(who) {
		case SeatReporter, SeatAssignee, SeatReviewer:
			return t.holder(Seat(who)) == p.Subject
		case SeatManager:
			return p.Role.Manager()
		}
		return Role(who) == p.Role
	})
}

// withManagers reports whether every managing role can get a done in a state
// of category c when nobody else is left: by themselves, or by putting
// somebody in the seat it belongs to, which rule 12 limits.
func (a actionFlow) withManagers(c Category) bool {
	has := func(who string) bool { return slices.Contains(a.Who, who) }
	return has(string(SeatManager)) || has(string(PM)) && has(string(Producer)) && has(string(Admin)) ||
		has(string(SeatReviewer)) || has(string(SeatAssignee)) && c != Review
}

// sending is how the ticket of r got into the review it is in: who sent it
// there, and who had been the assignee if that step replaced them (rule 14).
// Both are empty outside a review.
func (f *Flow) sending(r Record) (sender, worker string) {
	k := r.Ticket.Kind
	if f.view(k, r.Ticket.State).Category != Review {
		return "", ""
	}
	for _, e := range slices.Backward(r.Events) {
		if e.Kind == Created || e.Kind == Moved && f.view(k, e.From).Category != Review {
			return e.Actor, e.Changes[Assignee][0]
		}
	}
	return "", ""
}

// sends reports whether a takes t to a review it is not in yet.
func (f *Flow) sends(t Ticket, a actionFlow) bool {
	return f.view(t.Kind, a.To).Category == Review && f.view(t.Kind, t.State).Category != Review
}

// holder is who sits in one of the three seats of a ticket.
func (t Ticket) holder(s Seat) string {
	switch s {
	case SeatReporter:
		return t.Reporter
	case SeatAssignee:
		return t.Assignee
	case SeatReviewer:
		return t.Reviewer
	}
	return ""
}

func (t Ticket) takesPart(subject string) bool {
	return subject == t.Reporter || subject == t.Assignee || subject == t.Reviewer
}

// scene is one request: who asks, when, and everybody there is.
type scene struct {
	flow   *Flow
	now    time.Time
	me     Person
	people map[string]Person
}

func (sc *scene) anyQA() bool {
	for _, p := range sc.people {
		if p.Active && p.Role == QA {
			return true
		}
	}
	return false
}

// turn is whose turn it is on t (rule 20). There is no seat when t is closed.
func (sc *scene) turn(t Ticket) (Seat, string) {
	s, _ := sc.flow.state(t.Kind, t.State)
	switch s.Turn {
	case "":
		return "", ""
	case SeatQA:
		if sc.anyQA() {
			return SeatQA, ""
		}
	default:
		if who := t.holder(s.Turn); sc.people[who].Active {
			return s.Turn, who
		}
	}
	return SeatManager, ""
}

// on reports whether it is p's turn, given what turn returned.
func (p Person) on(seat Seat, who string) bool {
	switch seat {
	case "":
		return false
	case SeatQA:
		return p.Role == QA
	case SeatManager:
		return p.Role.Manager()
	}
	return p.Subject == who
}

// recipients lists who gets a notice of something I did to t, by Subject
// (rules 28 and 36). moved says whether t came to its state by it, mentions
// whom I mentioned.
func (sc *scene) recipients(t Ticket, moved bool, mentions []Mention) (out []Recipient) {
	seat, who := sc.turn(t)
	for subject, p := range sc.people {
		if subject == sc.me.Subject || !p.Active {
			continue
		}
		switch {
		case moved && p.on(seat, who):
			out = append(out, Recipient{subject, ReasonTurn})
		case slices.ContainsFunc(mentions, func(m Mention) bool { return m.Person == subject }):
			out = append(out, Recipient{subject, ReasonMention})
		case !t.takesPart(subject):
		case moved:
			out = append(out, Recipient{subject, ReasonWatch})
		default:
			out = append(out, Recipient{subject, ReasonComment})
		}
	}
	slices.SortFunc(out, func(a, b Recipient) int { return cmp.Compare(a.Person, b.Person) })
	return out
}

// oneLine reports whether f is free text without line breaks.
func (f Field) oneLine() bool {
	switch f {
	case Title, Project, Milestone, FoundVersion, FixedVersion:
		return true
	}
	return false
}

// tidy is what is stored of a value somebody typed: one-line fields lose the
// space around them, and nothing but space is empty.
func (f Field) tidy(value string) string {
	if f.oneLine() {
		return strings.TrimSpace(value)
	}
	return unblank(value)
}

func unblank(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// plain reports whether s is text the database can hold (rule 26), of at most limit characters.
func plain(s string, limit int) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

func plainLine(s string, limit int) bool {
	return plain(s, limit) && !strings.ContainsFunc(s, unicode.IsControl)
}

// mentionable reports whether mentions can be those of text (rule 35), which is plain.
func (sc *scene) mentionable(text string, mentions []Mention) bool {
	if len(mentions) > MaxMentions {
		return false
	}
	all, end := []rune(text), 0
	for _, m := range mentions {
		if m.At < end || m.Len < 2 || m.At > len(all) || m.Len > len(all)-m.At || !sc.people[m.Person].Active {
			return false
		}
		end = m.At + m.Len
		if all[m.At] != '@' || slices.ContainsFunc(all[m.At:end], unicode.IsControl) {
			return false
		}
	}
	return true
}

// allowed reports whether a ticket of kind k can be given value, already tidy, for f.
func (sc *scene) allowed(k Kind, f Field, value string) bool {
	if value == "" {
		return f != Title
	}
	switch f {
	case Rank:
		return slices.Contains(Ranks(), value)
	case Priority:
		return slices.Contains(Priorities(), value)
	case Due:
		day, err := time.Parse(time.DateOnly, value)
		return err == nil && day.Year() > 0
	case Assignee:
		return sc.people[value].Active
	case Reviewer:
		return sc.people[value].Active && slices.Contains(sc.flow.reviewerRoles(k), sc.people[value].Role)
	}
	if f.oneLine() {
		return plainLine(value, f.MaxLen())
	}
	return plain(value, f.MaxLen())
}

// permit is ErrForbidden unless every field of c is one of can, or needed.
func permit(c Changes, can []Field, needs []Need) error {
	for f := range c {
		if !slices.Contains(can, f) && !slices.Contains(needs, Need(f)) {
			return ErrForbidden
		}
	}
	return nil
}

// apply puts c, which is permitted, into t and then checks what came out:
// values, the note with its mentions, the reviewer, and what is needed (rules
// 14, 16, 23 and 35). barred is
// who cannot be the reviewer besides the assignee. It returns each changed
// field before and after; nil if there is none.
func (sc *scene) apply(t *Ticket, c Changes, note string, mentions []Mention, needs []Need, barred ...string) (map[Field][2]string, error) {
	var changed map[Field][2]string
	var bad []Field
	for _, f := range FieldsOf(t.Kind) {
		if raw, ok := c[f]; ok {
			before, after := t.Get(f), f.tidy(raw)
			if before != after {
				if changed == nil {
					changed = map[Field][2]string{}
				}
				changed[f] = [2]string{before, after}
				t.Set(f, after)
				if !sc.allowed(t.Kind, f, after) {
					bad = append(bad, f)
					continue
				}
			}
		}
		if f == Title && t.Title == "" {
			bad = append(bad, f)
		}
	}
	if len(bad) > 0 || !plain(note, MaxNote) || !sc.mentionable(note, mentions) {
		return nil, &InvalidError{bad}
	}
	if t.Reviewer != "" && (t.Reviewer == t.Assignee || slices.Contains(barred, t.Reviewer)) {
		return nil, ErrSelfReview
	}
	if missing := t.missing(needs, note); len(missing) > 0 {
		return nil, &MissingError{missing}
	}
	return changed, nil
}

// missing lists those of needs that t and note do not have, in the order of Needs.
func (t Ticket) missing(needs []Need, note string) (out []Need) {
	for _, n := range Needs() {
		if !slices.Contains(needs, n) {
			continue
		}
		if n == Note && unblank(note) == "" || n != Note && t.Get(Field(n)) == "" {
			out = append(out, n)
		}
	}
	return out
}

// What I see.

func (sc *scene) who(subject string) Who {
	if subject == "" {
		return Who{}
	}
	if p, ok := sc.people[subject]; ok {
		return Who{subject, p.Name()}
	}
	return Who{subject, subject}
}

func (sc *scene) row(t Ticket) Row {
	r := Row{Ticket: t, State: sc.flow.view(t.Kind, t.State), Reporter: sc.who(t.Reporter), Assignee: sc.who(t.Assignee), Reviewer: sc.who(t.Reviewer)}
	if seat, who := sc.turn(t); seat != "" {
		r.Turn = &Turn{Seat: seat, Who: sc.who(who), Mine: sc.me.on(seat, who)}
	}
	return r
}

func (sc *scene) rows(list []Ticket) []Row {
	out := make([]Row, len(list))
	for i, t := range list {
		out[i] = sc.row(t)
	}
	return out
}

func (sc *scene) detail(r Record) Detail {
	t := r.Ticket
	sender, _ := sc.flow.sending(r)
	d := Detail{Row: sc.row(t), Sender: sc.who(sender), Editable: sc.flow.editable(t, sc.me)}
	for _, a := range sc.flow.kinds[t.Kind].Actions {
		if slices.Contains(a.From, t.State) && a.may(t, sc.me) {
			then, needs := t, a.Needs
			if t.Reviewer == sc.me.Subject && sc.flow.sends(t, a) {
				then.Reviewer, needs = "", append(slices.Clone(needs), Need(Reviewer))
			}
			d.Actions = append(d.Actions, Action{Key: a.Key, Name: a.Name, To: sc.flow.view(t.Kind, a.To), Needs: then.missing(needs, "")})
		}
	}
	for _, f := range r.Files {
		d.Files = append(d.Files, sc.file(f, d.State.Category))
	}
	for _, e := range r.Events {
		d.Events = append(d.Events, sc.event(t.Kind, e))
	}
	for _, l := range r.Links {
		d.Links = append(d.Links, Link{ID: l.ID, Kind: l.Kind, Title: l.Title, State: sc.flow.view(l.Kind, l.State)})
	}
	return d
}

// file is f on a ticket in a state of category c.
func (sc *scene) file(f File, c Category) FileView {
	return FileView{File: f, By: sc.who(f.AddedBy), Removable: c != Closed && (f.AddedBy == sc.me.Subject || sc.me.Role.Manager())}
}

// event is e, of a ticket of kind k.
func (sc *scene) event(k Kind, e Event) EventView {
	for _, a := range sc.flow.kinds[k].Actions {
		if a.Key == e.Action {
			e.Action = a.Name
			break
		}
	}
	e.From, e.To = sc.flow.view(k, e.From).Name, sc.flow.view(k, e.To).Name
	changes := make(map[Field][2]string, len(e.Changes))
	for f, v := range e.Changes {
		if f == Assignee || f == Reviewer {
			v = [2]string{sc.who(v[0]).Name, sc.who(v[1]).Name}
		}
		changes[f] = v
	}
	e.Changes = changes
	out := EventView{Event: e, By: sc.who(e.Actor)}
	for _, m := range e.Mentions {
		out.Mentioned = append(out.Mentioned, sc.who(m.Person))
	}
	return out
}

// urgency orders the lists of Home (rule 21).
func urgency(a, b Ticket) int {
	place := func(list []string, v string) int {
		if i := slices.Index(list, v); i >= 0 {
			return i
		}
		return len(list)
	}
	due := func(t Ticket) string { return cmp.Or(t.Due, "~") } // after every digit
	return cmp.Or(
		cmp.Compare(place(Ranks(), a.Rank), place(Ranks(), b.Rank)),
		cmp.Compare(place(Priorities(), a.Priority), place(Priorities(), b.Priority)),
		cmp.Compare(due(a), due(b)),
		a.Updated.Compare(b.Updated),
		cmp.Compare(a.ID, b.ID),
	)
}
