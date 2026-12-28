// Package trackertest checks implementations of the contracts in
// internal/tracker/port.go: any tracker.Service against an independent model
// of the rules (model.go, cases.go), and any tracker.Repository against one
// suite (repository.go).
//
// The model is given nothing but what has happened, one fact after the other.
// world folds these into the tickets, people and notices they imply, and
// everything expected of the Service - who may do what, whose turn it is, who is told,
// every view and every refusal - is derived from that. It never calls the
// Service to decide what is expected, and never reads the flow file: what the
// built-in flow should do is written out by hand in flows, so a change of
// that file has to be made here as well.
package trackertest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"guildhall/internal/tracker"
)

// stage is a state of the built-in flow and what can be done in it.
type stage struct {
	key, name string
	category  tracker.Category
	turn      tracker.Seat
	moves     []move
}

// move is an action in one state. who lists the seats and roles that may do
// it; one of them is enough.
type move struct {
	key, name, to string
	who           string
	needs         []tracker.Need
}

const (
	assignee   = tracker.Need(tracker.Assignee)
	reviewer   = tracker.Need(tracker.Reviewer)
	rank       = tracker.Need(tracker.Rank)
	fixed      = tracker.Need(tracker.FixedVersion)
	acceptance = tracker.Need(tracker.Acceptance)
	note       = tracker.Note
)

func needs(n ...tracker.Need) []tracker.Need { return n }

var bugStages = []stage{
	{"triage", "待 QA 認證", tracker.Todo, tracker.SeatQA, []move{
		{"accept", "確認有效", "ready", "qa pm producer admin", needs(assignee, rank)},
		{"ask", "請回報者補充", "need_info", "qa pm producer admin", needs(note)},
		{"dismiss", "無效或重複", "invalid", "qa pm producer admin", needs(note)},
	}},
	{"need_info", "待補充", tracker.Todo, tracker.SeatReporter, []move{
		{"supply", "補充完成", "triage", "reporter pm producer admin", needs(note)},
	}},
	{"ready", "待修正", tracker.Todo, tracker.SeatAssignee, []move{
		{"start", "開始修正", "fixing", "assignee pm producer admin", nil},
		{"submit", "送驗", "verify", "assignee pm producer admin", needs(reviewer, fixed, note)},
	}},
	{"fixing", "修正中", tracker.Doing, tracker.SeatAssignee, []move{
		{"submit", "送驗", "verify", "assignee pm producer admin", needs(reviewer, fixed, note)},
	}},
	{"verify", "待複驗", tracker.Review, tracker.SeatReviewer, []move{
		{"pass", "通過", "done", "reviewer", nil},
		{"fail", "退回", "failed", "reviewer", needs(note)},
	}},
	{"failed", "複驗未過", tracker.Returned, tracker.SeatAssignee, []move{
		{"start", "開始修正", "fixing", "assignee pm producer admin", nil},
		{"submit", "送驗", "verify", "assignee pm producer admin", needs(reviewer, fixed, note)},
	}},
	{"done", "已結案", tracker.Closed, "", []move{
		{"reopen", "重開", "failed", "reviewer pm producer admin", needs(note)},
	}},
	{"invalid", "不處理", tracker.Closed, "", []move{
		{"recheck", "重新認證", "triage", "reporter qa pm producer admin", needs(note)},
	}},
}

var taskStages = []stage{
	{"todo", "待處理", tracker.Todo, tracker.SeatAssignee, []move{
		{"start", "開始處理", "doing", "assignee pm producer admin", needs(assignee)},
		{"submit", "送驗", "review", "assignee pm producer admin", needs(assignee, reviewer, acceptance, note)},
		{"drop", "不做了", "dropped", "pm producer admin", needs(note)},
	}},
	{"doing", "處理中", tracker.Doing, tracker.SeatAssignee, []move{
		{"submit", "送驗", "review", "assignee pm producer admin", needs(assignee, reviewer, acceptance, note)},
		{"drop", "不做了", "dropped", "pm producer admin", needs(note)},
	}},
	{"review", "待驗收", tracker.Review, tracker.SeatReviewer, []move{
		{"pass", "通過", "done", "reviewer", nil},
		{"fail", "退回", "returned", "reviewer", needs(note)},
	}},
	{"returned", "退回", tracker.Returned, tracker.SeatAssignee, []move{
		{"start", "開始處理", "doing", "assignee pm producer admin", needs(assignee)},
		{"submit", "送驗", "review", "assignee pm producer admin", needs(assignee, reviewer, acceptance, note)},
		{"drop", "不做了", "dropped", "pm producer admin", needs(note)},
	}},
	{"done", "已完成", tracker.Closed, "", []move{
		{"reopen", "重開", "returned", "reviewer pm producer admin", needs(note)},
	}},
	{"dropped", "不做了", tracker.Closed, "", []move{
		{"reopen", "重開", "returned", "reviewer pm producer admin", needs(note)},
	}},
}

// kindTable is what the model knows about a kind.
type kindTable struct {
	kind      tracker.Kind
	name      string
	stages    []stage
	reviewers []tracker.Role
	fields    []tracker.Field
}

var (
	bugFields = []tracker.Field{tracker.Title, tracker.Body, tracker.Steps, tracker.Actual, tracker.Expected, tracker.Rank, tracker.Priority,
		tracker.Project, tracker.Milestone, tracker.FoundVersion, tracker.FixedVersion, tracker.Due, tracker.Assignee, tracker.Reviewer}
	workFields = []tracker.Field{tracker.Title, tracker.Body, tracker.Acceptance, tracker.Priority,
		tracker.Project, tracker.Milestone, tracker.Due, tracker.Assignee, tracker.Reviewer}
	anyone = []tracker.Role{tracker.Member, tracker.QA, tracker.PM, tracker.Producer, tracker.Admin}
	kinds  = []kindTable{
		{tracker.Bug, "Bug", bugStages, []tracker.Role{tracker.QA, tracker.PM, tracker.Admin}, bugFields},
		{tracker.Improvement, "改善需求", taskStages, anyone, workFields},
		{tracker.Task, "工作任務", taskStages, anyone, workFields},
	}
)

func tableOf(k tracker.Kind) kindTable {
	i := slices.IndexFunc(kinds, func(t kindTable) bool { return t.kind == k })
	if i < 0 {
		return kindTable{}
	}
	return kinds[i]
}

func stageOf(k tracker.Kind, key string) stage {
	for _, s := range tableOf(k).stages {
		if s.key == key {
			return s
		}
	}
	panic("model: no stage " + string(k) + "/" + key)
}

// opens is where a ticket starts and what is needed for that (rule 7).
func opens(k tracker.Kind, by tracker.Role) (string, []tracker.Need) {
	switch {
	case k != tracker.Bug:
		return "todo", nil
	case by == tracker.QA:
		return "ready", needs(assignee, rank)
	}
	return "triage", nil
}

// What happens.

const (
	seen    tracker.EventKind = "seen"    // subject made a request as account
	settled tracker.EventKind = "settled" // subject was given a role, name and active flag
	read    tracker.EventKind = "read"    // subject read the notices of facts from from up to upTo, of ticket if given
)

// fact is one thing that happened.
type fact struct {
	what tracker.EventKind
	at   time.Time
	by   string

	subject, account, display string
	role                      tracker.Role
	active                    bool
	from, upTo                int

	ticket     int // 1, 2, ... in the order they were opened
	kind       tracker.Kind
	action, to string
	set        map[tracker.Field]string
	note       string
	key        string
	file       tracker.File
	mentions   []tracker.Mention
	other      int // the ticket it was linked to or unlinked from; the same happens to that one, as the next fact
}

// history is what the facts about one ticket add up to.
type history struct {
	tracker.Ticket // ID stays 0
	n              int
	events         []happened
	files          []tracker.File
	links          []int // numbers, in no order
	// While the ticket is in review: who sent it there, and whose work it was
	// when they did.
	sender, worker string
}

// happened is an event and the number of its fact.
type happened struct {
	tracker.Event
	fact int
}

// told is a notice.
type told struct {
	fact, ticket int
	reason       tracker.Reason
	read         bool
}

// world is what all facts so far add up to.
type world struct {
	people  map[string]*tracker.Person
	tickets []*history
	notices map[string][]told // oldest first
	facts   int
	opened  map[[2]string]int // the number of the ticket a reporter opened with a key
}

func newWorld() *world {
	return &world{people: map[string]*tracker.Person{}, notices: map[string][]told{}, opened: map[[2]string]int{}}
}

// happen adds a fact and returns its number.
func (w *world) happen(f fact) int {
	i := w.facts
	w.facts++
	switch f.what {
	case seen:
		if p := w.people[f.subject]; p != nil {
			p.Account = f.account
		} else {
			w.people[f.subject] = &tracker.Person{Rev: 1, Subject: f.subject, Account: f.account, Role: f.role, Active: true, FirstSeen: f.at}
		}
		return i
	case settled:
		p := w.people[f.subject]
		p.Rev, p.Role, p.DisplayName, p.Active = p.Rev+1, f.role, f.display, f.active
		return i
	case read:
		for j := range w.notices[f.subject] {
			if n := &w.notices[f.subject][j]; n.fact >= f.from && n.fact <= f.upTo && (f.ticket == 0 || f.ticket == n.ticket) {
				n.read = true
			}
		}
		return i
	}
	e := tracker.Event{At: f.at, Actor: f.by, Kind: f.what, Note: f.note, Mentions: f.mentions, Link: int64(f.other)}
	if f.what == tracker.Created {
		t := &history{n: len(w.tickets) + 1}
		t.Kind, t.State, t.Reporter, t.Created, t.Rev = f.kind, f.to, f.by, f.at, 1
		for field, v := range f.set {
			t.Set(field, v)
		}
		w.tickets = append(w.tickets, t)
		e.To = f.to
		if f.key != "" {
			w.opened[[2]string{f.by, f.key}] = t.n
		}
	}
	t := w.tickets[f.ticket-1]
	t.Updated = f.at
	if f.what == tracker.Moved {
		switch was, is := inReview(t.Kind, t.State), inReview(t.Kind, f.to); {
		case !was && is:
			t.sender, t.worker = f.by, t.Assignee
		case !is:
			t.sender, t.worker = "", ""
		}
	}
	if f.what == tracker.Moved || f.what == tracker.Edited {
		t.Rev++
		for field, v := range f.set {
			if old := t.Get(field); old != v {
				if e.Changes == nil {
					e.Changes = map[tracker.Field][2]string{}
				}
				e.Changes[field] = [2]string{old, v}
				t.Set(field, v)
			}
		}
	}
	switch f.what {
	case tracker.Moved:
		e.Action, e.From, e.To = f.action, t.State, f.to
		t.State, t.Closed = f.to, time.Time{}
		if stageOf(t.Kind, f.to).category == tracker.Closed {
			t.Closed = f.at
		}
	case tracker.FileAdded:
		t.files = append(t.files, f.file)
		e.Note = f.file.Name
	case tracker.FileRemoved:
		for j := range t.files {
			if t.files[j].ID == f.file.ID {
				t.files[j].Removed = f.at
			}
		}
		e.Note = f.file.Name
	case tracker.Linked:
		t.links = append(t.links, f.other)
		e.Note = w.tickets[f.other-1].Title
	case tracker.Unlinked:
		t.links = slices.DeleteFunc(slices.Clone(t.links), func(n int) bool { return n == f.other })
		e.Note = w.tickets[f.other-1].Title
	}
	t.events = append(t.events, happened{e, i})
	w.tell(i, f, t)
	return i
}

func inReview(k tracker.Kind, state string) bool { return stageOf(k, state).category == tracker.Review }

// tell is rules 28 and 36: who gets a notice of fact i about t.
func (w *world) tell(i int, f fact, t *history) {
	moved := f.what == tracker.Moved || f.what == tracker.Created
	if !moved && f.what != tracker.Commented {
		return
	}
	for subject, p := range w.people {
		if subject == f.by || !p.Active {
			continue
		}
		takesPart := subject == t.Reporter || subject == t.Assignee || subject == t.Reviewer
		reason := tracker.Reason("")
		switch {
		case moved && w.isTurnOf(subject, t):
			reason = tracker.ReasonTurn
		case moved && takesPart:
			reason = tracker.ReasonWatch
		case takesPart:
			reason = tracker.ReasonComment
		}
		for _, m := range f.mentions {
			if m.Person == subject && reason != tracker.ReasonTurn {
				reason = tracker.ReasonMention
			}
		}
		if reason != "" {
			w.notices[subject] = append(w.notices[subject], told{fact: i, ticket: t.n, reason: reason})
		}
	}
}

func (w *world) role(subject string) tracker.Role {
	if p := w.people[subject]; p != nil {
		return p.Role
	}
	return ""
}

func (w *world) active(subject string) bool {
	p := w.people[subject]
	return p != nil && p.Active
}

func (w *world) manages(subject string) bool {
	switch w.role(subject) {
	case tracker.PM, tracker.Producer, tracker.Admin:
		return true
	}
	return false
}

func (w *world) name(subject string) string {
	if p := w.people[subject]; p.DisplayName != "" {
		return p.DisplayName
	} else {
		return p.Account
	}
}

// turn is rule 20: the seat, and who sits there. No seat when t is closed.
func (w *world) turn(t *history) (tracker.Seat, string) {
	var sits string
	switch s := stageOf(t.Kind, t.State); s.turn {
	case "":
		return "", ""
	case tracker.SeatQA:
		for subject, p := range w.people {
			if p.Active && w.role(subject) == tracker.QA {
				return tracker.SeatQA, ""
			}
		}
	case tracker.SeatReporter:
		sits = t.Reporter
	case tracker.SeatAssignee:
		sits = t.Assignee
	case tracker.SeatReviewer:
		sits = t.Reviewer
	}
	if !w.active(sits) {
		return tracker.SeatManager, ""
	}
	return stageOf(t.Kind, t.State).turn, sits
}

func (w *world) isTurnOf(subject string, t *history) bool {
	switch seat, sits := w.turn(t); seat {
	case "":
		return false
	case tracker.SeatQA:
		return w.role(subject) == tracker.QA
	case tracker.SeatManager:
		return w.manages(subject)
	default:
		return sits == subject
	}
}

// canPress is whether m, a move of t's state, is open to subject.
func (w *world) canPress(subject string, t *history, m move) bool {
	for _, who := range strings.Fields(m.who) {
		switch who {
		case "reporter":
			if t.Reporter == subject {
				return true
			}
		case "assignee":
			if t.Assignee == subject {
				return true
			}
		case "reviewer":
			if t.Reviewer == subject {
				return true
			}
		default:
			if string(w.role(subject)) == who {
				return true
			}
		}
	}
	return false
}

// canChange is rules 8 to 10, 12 and 13.
func (w *world) canChange(subject string, t *history, f tracker.Field) bool {
	if !slices.Contains(tableOf(t.Kind).fields, f) {
		return false
	}
	s := stageOf(t.Kind, t.State)
	manager, qa := w.manages(subject), w.role(subject) == tracker.QA
	involved := t.Reporter == subject || t.Assignee == subject || manager
	switch s.category {
	case tracker.Closed:
		return false
	case tracker.Review:
		switch f {
		case tracker.Assignee, tracker.Acceptance, tracker.FixedVersion:
			return false
		case tracker.Reviewer:
			return manager
		}
	}
	switch f {
	case tracker.Rank:
		return qa || manager
	case tracker.Assignee, tracker.Reviewer:
		if s.key == "triage" || s.key == "need_info" {
			return qa || manager
		}
		return involved
	}
	return involved || t.Kind == tracker.Bug && qa
}

// canFillIn is what subject can fill in when opening a ticket of kind k.
func (w *world) canFillIn(subject string, k tracker.Kind) (out []tracker.Field) {
	fresh := &history{}
	fresh.Kind, fresh.Reporter = k, subject
	fresh.State, _ = opens(k, w.role(subject))
	for _, f := range tableOf(k).fields {
		if f != tracker.FixedVersion && w.canChange(subject, fresh, f) {
			out = append(out, f)
		}
	}
	return out
}

// Refusals.

// verdict is the answer a request deserves: err is nil when it succeeds.
type verdict struct {
	err    error
	fields []tracker.Field
	needs  []tracker.Need
}

func (v verdict) String() string {
	if v.err == nil {
		return "ok"
	}
	return fmt.Sprint(v.err, v.fields, v.needs)
}

func refuse(err error) verdict { return verdict{err: err} }

var oneLine = []tracker.Field{tracker.Title, tracker.Project, tracker.Milestone, tracker.FoundVersion, tracker.FixedVersion}

// stored is what is kept of a value somebody typed: one-line fields lose the
// space around them, and a longer text of nothing but space is empty.
func stored(f tracker.Field, v string) string {
	if slices.Contains(oneLine, f) || strings.TrimSpace(v) == "" {
		return strings.TrimSpace(v)
	}
	return v
}

var longest = map[tracker.Field]int{
	tracker.Title: 200, tracker.Body: 20000, tracker.Steps: 5000, tracker.Actual: 5000, tracker.Expected: 5000, tracker.Acceptance: 5000,
	tracker.Project: 100, tracker.Milestone: 100, tracker.FoundVersion: 100, tracker.FixedVersion: 100,
}

// storable is whether a database can keep s as text.
func storable(s string) bool { return utf8.ValidString(s) && !strings.Contains(s, "\x00") }

// meant is rule 35: whether mentions can be those of text.
func (w *world) meant(text string, mentions []tracker.Mention) bool {
	var chars []string
	for _, r := range text {
		chars = append(chars, string(r))
	}
	free := 0 // the first character no mention has yet
	for _, m := range mentions {
		if m.At < free || m.Len < 0 || max(m.At, m.Len) > len(chars) || m.At+m.Len > len(chars) {
			return false
		}
		said := strings.Join(chars[m.At:m.At+m.Len], "")
		if !strings.HasPrefix(said, "@") || said == "@" || strings.ContainsFunc(said, unicode.IsControl) || !w.active(m.Person) {
			return false
		}
		free = m.At + m.Len
	}
	return len(mentions) <= 20
}

// valid is whether v, as stored, can be the new value of f.
func (w *world) valid(k tracker.Kind, f tracker.Field, v string) bool {
	switch f {
	case tracker.Rank:
		return slices.Contains([]string{"", "V", "S", "A", "B", "C"}, v)
	case tracker.Priority:
		return slices.Contains([]string{"", "high", "normal", "low"}, v)
	case tracker.Due:
		var y, m, d int
		if v == "" {
			return true
		}
		if n, _ := fmt.Sscanf(v, "%4d-%2d-%2d", &y, &m, &d); n != 3 || fmt.Sprintf("%04d-%02d-%02d", y, m, d) != v || y < 1 || m < 1 || m > 12 || d < 1 {
			return false
		}
		return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	case tracker.Assignee:
		return v == "" || w.active(v)
	case tracker.Reviewer:
		return v == "" || w.active(v) && slices.Contains(tableOf(k).reviewers, w.role(v))
	}
	if slices.Contains(oneLine, f) && strings.ContainsFunc(v, unicode.IsControl) {
		return false
	}
	return storable(v) && len([]rune(v)) <= longest[f]
}

// settle judges new values for t, which this person may set, together with
// what has to be there afterwards. sender and worker are those of the review t
// is in then, if it is in one. It returns the values that change.
func (w *world) settle(t *history, set map[tracker.Field]string, required []tracker.Need, why string, mentions []tracker.Mention, sender, worker string) (map[tracker.Field]string, verdict) {
	after, changed := t.Values, map[tracker.Field]string{}
	var bad []tracker.Field
	for _, f := range tableOf(t.Kind).fields {
		if raw, ok := set[f]; ok && stored(f, raw) != t.Get(f) {
			v := stored(f, raw)
			changed[f] = v
			after.Set(f, v)
			if !w.valid(t.Kind, f, v) {
				bad = append(bad, f)
				continue
			}
		}
		if f == tracker.Title && after.Title == "" {
			bad = append(bad, f)
		}
	}
	if len(bad) > 0 || !storable(why) || len([]rune(why)) > 5000 || !w.meant(why, mentions) {
		return nil, verdict{err: tracker.ErrInvalid, fields: bad}
	}
	// Rule 14, seen from the reviewer: it is neither who has the ticket now
	// nor, in a review, who sent it there or had it until then.
	if by := after.Reviewer; by != "" && (by == after.Assignee || by == sender || by == worker) {
		return nil, refuse(tracker.ErrSelfReview)
	}
	if lacks := lacking(after, required, why); len(lacks) > 0 {
		return nil, verdict{err: tracker.ErrMissing, needs: lacks}
	}
	return changed, verdict{}
}

func lacking(v tracker.Values, required []tracker.Need, why string) (out []tracker.Need) {
	for _, n := range required {
		if n == note && strings.TrimSpace(why) == "" || n != note && v.Get(tracker.Field(n)) == "" {
			out = append(out, n)
		}
	}
	return out
}

func (w *world) mayAll(subject string, t *history, set map[tracker.Field]string, also []tracker.Need) bool {
	for f := range set {
		if !w.canChange(subject, t, f) && !slices.Contains(also, tracker.Need(f)) {
			return false
		}
	}
	return true
}

// spoken is a note as stored.
func spoken(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// judge says what c deserves and, when it changes something, which fact it
// adds. The order of the checks is rule 23. It is given the ticket as c names it.
func (w *world) judge(c call) (verdict, *fact) {
	if !w.active(c.by) {
		return refuse(tracker.ErrInactive), nil
	}
	if c.op == opSetPerson {
		p := c.person
		switch {
		case w.people[p.Subject] == nil:
			return refuse(tracker.ErrNotFound), nil
		case c.stale:
			return refuse(tracker.ErrConflict), nil
		case !siteAdmin(c.by) && w.role(c.by) != tracker.Admin, p.Subject == c.by && !p.Active:
			return refuse(tracker.ErrForbidden), nil
		case !slices.Contains(anyone, p.Role) || !storable(p.DisplayName) || strings.ContainsFunc(strings.TrimSpace(p.DisplayName), unicode.IsControl) ||
			len([]rune(strings.TrimSpace(p.DisplayName))) > 60:
			return refuse(tracker.ErrInvalid), nil
		}
		return verdict{}, &fact{what: settled, subject: p.Subject, role: p.Role, display: strings.TrimSpace(p.DisplayName), active: p.Active}
	}
	if c.op == opCreate {
		if tableOf(c.kind).kind == "" || len(c.key) > 64 || strings.Trim(c.key, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
			return refuse(tracker.ErrInvalid), nil
		}
		can := w.canFillIn(c.by, c.kind)
		for f := range c.set {
			if !slices.Contains(can, f) {
				return refuse(tracker.ErrForbidden), nil
			}
		}
		t := &history{}
		t.Kind = c.kind
		to, required := opens(c.kind, w.role(c.by))
		set, v := w.settle(t, c.set, required, "", nil, "", "")
		if v.err != nil || w.opened[[2]string{c.by, c.key}] > 0 { // the same request again
			return v, nil
		}
		return v, &fact{what: tracker.Created, kind: c.kind, to: to, set: set, ticket: len(w.tickets) + 1, key: c.key}
	}
	if c.ticket < 1 || c.ticket > len(w.tickets) {
		return refuse(tracker.ErrNotFound), nil
	}
	t := w.tickets[c.ticket-1]
	s := stageOf(t.Kind, t.State)
	f := &fact{ticket: t.n, note: spoken(c.note)}
	switch c.op {
	case opEdit:
		f.what = tracker.Edited
		switch {
		case c.stale:
			return refuse(tracker.ErrConflict), nil
		case s.category == tracker.Closed || !w.mayAll(c.by, t, c.set, nil):
			return refuse(tracker.ErrForbidden), nil
		}
		set, v := w.settle(t, c.set, needs(note), c.note, nil, t.sender, t.worker)
		if f.set = set; len(set) == 0 {
			f = nil
		}
		return v, f
	case opAct:
		f.what = tracker.Moved
		if c.stale {
			return refuse(tracker.ErrConflict), nil
		}
		i := slices.IndexFunc(s.moves, func(m move) bool { return m.key == c.action })
		if i < 0 {
			return refuse(tracker.ErrUnavailable), nil
		}
		m := s.moves[i]
		if !w.canPress(c.by, t, m) || !w.mayAll(c.by, t, c.set, m.needs) {
			return refuse(tracker.ErrForbidden), nil
		}
		sender, worker := "", ""
		if inReview(t.Kind, m.to) {
			sender, worker = c.by, t.Assignee
		}
		set, v := w.settle(t, c.set, m.needs, c.note, c.mentions, sender, worker)
		if v.err != nil {
			return v, nil
		}
		f.action, f.to, f.set, f.mentions = m.key, m.to, set, c.mentions
		return v, f
	case opComment:
		f.what = tracker.Commented
		switch {
		case !storable(c.note) || len([]rune(c.note)) > 5000 || !w.meant(c.note, c.mentions):
			return refuse(tracker.ErrInvalid), nil
		case strings.TrimSpace(c.note) == "":
			return verdict{err: tracker.ErrMissing, needs: needs(note)}, nil
		}
		f.mentions = c.mentions
		return verdict{}, f
	case opAddFile:
		f.what = tracker.FileAdded
		there := 0
		for _, old := range t.files {
			if old.Removed.IsZero() {
				there++
			}
		}
		switch {
		case s.category == tracker.Closed:
			return refuse(tracker.ErrForbidden), nil
		case len(c.upload.raw) > 8<<20:
			return refuse(tracker.ErrFileTooLarge), nil
		case c.upload.is == "":
			return refuse(tracker.ErrFileType), nil
		case there >= 20:
			return refuse(tracker.ErrTooManyFiles), nil
		}
		f.file = tracker.File{Name: c.upload.keptAs, Type: c.upload.is, Size: len(c.upload.raw), AddedBy: c.by}
		return verdict{}, f
	case opRemoveFile:
		f.what = tracker.FileRemoved
		i := slices.IndexFunc(t.files, func(f tracker.File) bool { return f.ID == c.file && f.Removed.IsZero() })
		if i < 0 {
			return refuse(tracker.ErrNotFound), nil
		}
		if s.category == tracker.Closed || t.files[i].AddedBy != c.by && !w.manages(c.by) {
			return refuse(tracker.ErrForbidden), nil
		}
		f.file = t.files[i]
		return verdict{}, f
	}
	if c.op == opLink || c.op == opUnlink {
		some := slices.ContainsFunc(tableOf(t.Kind).fields, func(f tracker.Field) bool { return w.canChange(c.by, t, f) })
		switch {
		case c.other < 1 || c.other > len(w.tickets):
			return refuse(tracker.ErrNotFound), nil
		case !some:
			return refuse(tracker.ErrForbidden), nil
		case c.other == c.ticket:
			return refuse(tracker.ErrInvalid), nil
		case slices.Contains(t.links, c.other) == (c.op == opLink): // as they want it already
			return verdict{}, nil
		case c.op == opLink && (len(t.links) == 20 || len(w.tickets[c.other-1].links) == 20):
			return refuse(tracker.ErrTooManyLinks), nil
		}
		f.what, f.other = map[string]tracker.EventKind{opLink: tracker.Linked, opUnlink: tracker.Unlinked}[c.op], c.other
		return verdict{}, f
	}
	panic("model: unknown call " + c.op)
}

// What people should see. IDs the Service chose come from the driver.

func (w *world) who(subject string) tracker.Who {
	if subject == "" {
		return tracker.Who{}
	}
	return tracker.Who{Subject: subject, Name: w.name(subject)}
}

func stateView(k tracker.Kind, key string) tracker.State {
	s := stageOf(k, key)
	return tracker.State{Key: s.key, Name: s.name, Category: s.category}
}

// row is t in a list seen by subject.
func (w *world) row(subject string, t *history, ids *ids) tracker.Row {
	r := tracker.Row{Ticket: t.Ticket, State: stateView(t.Kind, t.State),
		Reporter: w.who(t.Reporter), Assignee: w.who(t.Assignee), Reviewer: w.who(t.Reviewer)}
	r.Ticket.ID = ids.ticket[t.n-1]
	if seat, sits := w.turn(t); seat != "" {
		r.Turn = &tracker.Turn{Seat: seat, Who: w.who(sits), Mine: w.isTurnOf(subject, t)}
	}
	return r
}

func shortened(r tracker.Row) tracker.Row {
	for _, f := range []tracker.Field{tracker.Body, tracker.Steps, tracker.Actual, tracker.Expected, tracker.Acceptance} {
		r.Ticket.Set(f, "")
	}
	return r
}

func (w *world) fileView(subject string, t *history, f tracker.File) tracker.FileView {
	open := stageOf(t.Kind, t.State).category != tracker.Closed
	return tracker.FileView{File: f, By: w.who(f.AddedBy), Removable: open && (f.AddedBy == subject || w.manages(subject))}
}

func (w *world) eventView(t *history, h happened, ids *ids) tracker.EventView {
	e := h.Event
	e.ID, e.Ticket = ids.event[h.fact], ids.ticket[t.n-1]
	if e.Kind == tracker.Moved {
		from := stageOf(t.Kind, e.From)
		i := slices.IndexFunc(from.moves, func(m move) bool { return m.key == e.Action })
		e.From, e.Action = from.name, from.moves[i].name
	}
	if e.To != "" {
		e.To = stageOf(t.Kind, e.To).name
	}
	shown := map[tracker.Field][2]string{}
	for f, v := range e.Changes {
		if f == tracker.Assignee || f == tracker.Reviewer {
			v = [2]string{w.who(v[0]).Name, w.who(v[1]).Name}
		}
		shown[f] = v
	}
	e.Changes = shown
	if e.Link != 0 {
		e.Link = ids.ticket[e.Link-1]
	}
	v := tracker.EventView{Event: e, By: w.who(e.Actor)}
	for _, m := range e.Mentions {
		v.Mentioned = append(v.Mentioned, w.who(m.Person))
	}
	return v
}

func (w *world) detail(subject string, t *history, ids *ids) tracker.Detail {
	d := tracker.Detail{Row: w.row(subject, t, ids), Sender: w.who(t.sender)}
	for _, f := range tableOf(t.Kind).fields {
		if w.canChange(subject, t, f) {
			d.Editable = append(d.Editable, f)
		}
	}
	for _, m := range stageOf(t.Kind, t.State).moves {
		if w.canPress(subject, t, m) {
			have := t.Values
			if inReview(t.Kind, m.to) && have.Reviewer == subject {
				have.Reviewer = "" // they need somebody else (every such move asks for a reviewer)
			}
			d.Actions = append(d.Actions, tracker.Action{Key: m.key, Name: m.name, To: stateView(t.Kind, m.to), Needs: lacking(have, m.needs, "")})
		}
	}
	for _, f := range t.files {
		if f.Removed.IsZero() {
			d.Files = append(d.Files, w.fileView(subject, t, f))
		}
	}
	for _, e := range t.events {
		d.Events = append(d.Events, w.eventView(t, e, ids))
	}
	for _, n := range slices.Sorted(slices.Values(t.links)) { // later ones have higher IDs
		o := w.tickets[n-1]
		d.Links = append(d.Links, tracker.Link{ID: ids.ticket[n-1], Kind: o.Kind, Title: o.Title, State: stateView(o.Kind, o.State)})
	}
	return d
}

// home is rules 21, 30 and 31.
func (w *world) home(subject string, ids *ids) tracker.Home {
	urgency := func(r tracker.HomeRow) string {
		due := r.Ticket.Due
		if due == "" {
			due = "9999-99-99"
		}
		return fmt.Sprintf("%d %d %s %020d %020d", strings.Index("VSABC-", cmp.Or(r.Ticket.Rank, "-")),
			slices.Index([]string{"high", "normal", "low", ""}, r.Ticket.Priority), due, r.Ticket.Updated.UnixMicro(), r.Ticket.ID)
	}
	var h tracker.Home
	for _, t := range w.tickets {
		if stageOf(t.Kind, t.State).category == tracker.Closed {
			continue
		}
		r := tracker.HomeRow{Row: shortened(w.row(subject, t, ids)), Handoff: handoff(t), Unread: w.unread(subject, t)}
		switch {
		case r.Turn.Mine && r.Turn.Seat == tracker.SeatReviewer:
			h.Review = append(h.Review, r)
		case r.Turn.Mine:
			h.Mine = append(h.Mine, r)
		case t.Reporter == subject || t.Assignee == subject || t.Reviewer == subject:
			h.Waiting = append(h.Waiting, r)
		}
	}
	for _, list := range []*[]tracker.HomeRow{&h.Mine, &h.Review, &h.Waiting} {
		slices.SortFunc(*list, func(a, b tracker.HomeRow) int { return strings.Compare(urgency(a), urgency(b)) })
		*list = (*list)[:min(len(*list), 100)]
	}
	return h
}

// list is every ticket q selects on day, all pages together. q has no After.
func (w *world) list(subject, day string, q tracker.Query, ids *ids) (out []tracker.Row) {
	for _, t := range w.tickets {
		s, id := stageOf(t.Kind, t.State), ids.ticket[t.n-1]
		is := func(want, have string) bool { return want == "" || want == have }
		if !is(string(q.Kind), string(t.Kind)) || !is(q.Rank, t.Rank) || !is(q.Assignee, t.Assignee) || !is(q.Reporter, t.Reporter) || !is(q.Milestone, t.Milestone) || !inScope(t, q.Scope, day) || !holds(t, q.Holder) {
			continue
		}
		inState := is(string(q.Category), string(s.category)) && is(q.State, s.key) && (q.Category != "" || q.State != "" || s.category != tracker.Closed)
		words := true
		for _, word := range strings.Fields(strings.ToLower(q.Text)) {
			words = words && (strings.Contains(strings.ToLower(t.Title), word) || strings.Contains(strings.ToLower(t.Body), word))
		}
		if text := strings.TrimSpace(q.Text); inState && words || text == fmt.Sprint(id) || text == fmt.Sprint("#", id) {
			out = append(out, shortened(w.row(subject, t, ids)))
		}
	}
	slices.SortFunc(out, func(a, b tracker.Row) int {
		return w.compare(q, a.Ticket, b.Ticket)
	})
	return out
}

// noticeList is a person's latest notices; those is their facts, in the same order.
func (w *world) noticeList(subject string, ids *ids) (l tracker.NoticeList, those []int) {
	all := w.notices[subject]
	for i := len(all) - 1; i >= 0; i-- {
		n := all[i]
		if !n.read {
			l.Unread++
		}
		if len(l.Notices) == 50 {
			continue
		}
		t := w.tickets[n.ticket-1]
		e := t.events[slices.IndexFunc(t.events, func(h happened) bool { return h.fact == n.fact })]
		l.Notices = append(l.Notices, tracker.Notice{Reason: n.reason, Read: n.read, Title: t.Title, Event: w.eventView(t, e, ids)})
		those = append(those, n.fact)
	}
	return l, those
}

// everybody is People, without LastSeen.
func (w *world) everybody() (out []tracker.Person) {
	for _, p := range w.people {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b tracker.Person) int {
		return cmp.Or(strings.Compare(w.name(a.Subject), w.name(b.Subject)), strings.Compare(a.Subject, b.Subject))
	})
	return out
}

func (w *world) flow(subject string) (out []tracker.KindInfo) {
	for _, k := range kinds {
		_, required := opens(k.kind, w.role(subject))
		info := tracker.KindInfo{Kind: k.kind, Name: k.name, ReviewerRoles: k.reviewers, CreateFields: w.canFillIn(subject, k.kind), CreateNeeds: required}
		for _, s := range k.stages {
			info.States = append(info.States, stateView(k.kind, s.key))
		}
		out = append(out, info)
	}
	return out
}
