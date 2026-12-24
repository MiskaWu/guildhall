package tracker

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// This file reads the flow file and checks it (rules 15 to 18 of port.go).

//go:embed default_flow.json
var defaultFlow []byte

// Flow is how tickets of each kind move. Get one from ParseFlow or DefaultFlow.
type Flow struct {
	file  flowFile
	kinds map[Kind]kindFlow // the same with every SameAs filled in
}

// flowFile is the format of the flow file.
type flowFile struct {
	Categories []Category        `json:"categories"`
	Kinds      map[Kind]kindFlow `json:"kinds"`
}

type kindFlow struct {
	Name string `json:"name"`
	// SameAs takes everything but the name from another kind.
	SameAs        Kind             `json:"sameAs"`
	Initial       string           `json:"initial"`
	InitialByRole map[Role]opening `json:"initialByRole"`
	ReviewerRoles []Role           `json:"reviewerRoles"` // empty: any role
	States        []stateFlow      `json:"states"`
	Actions       []actionFlow     `json:"actions"`
}

// opening is where a ticket starts when somebody with a certain role opens it.
type opening struct {
	State string `json:"state"`
	Needs []Need `json:"needs"`
}

type stateFlow struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Category Category `json:"category"`
	Turn     Seat     `json:"turn"`    // open states only; not manager
	Outcome  string   `json:"outcome"` // closed states only: done or dropped
	Retired  bool     `json:"retired"`
}

type actionFlow struct {
	Key  string   `json:"key"`
	Name string   `json:"name"`
	From []string `json:"from"`
	To   string   `json:"to"`
	// Who holds seats (reporter, assignee, reviewer), roles, or manager for
	// every managing role; one of them is enough.
	Who   []string `json:"who"`
	Needs []Need   `json:"needs"`
}

const (
	outcomeDone    = "done"
	outcomeDropped = "dropped"
)

// DefaultFlow is the flow built into the program.
func DefaultFlow() *Flow {
	f, err := ParseFlow(defaultFlow)
	if err != nil {
		panic("tracker: the built-in flow: " + err.Error())
	}
	return f
}

// ParseFlow reads a flow file and checks rules 15 to 18, except for the
// states in use, which NewService checks. The error says what is wrong with
// it, for the person who wrote it.
func ParseFlow(raw []byte) (*Flow, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f flowFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("not a flow file: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("not a flow file: more than one JSON value")
	}
	if !slices.Equal(f.Categories, Categories()) {
		return nil, fmt.Errorf("categories has to be %q, the five the program knows (rule 15), not %q", Categories(), f.Categories)
	}
	for k := range f.Kinds {
		if !slices.Contains(Kinds(), k) {
			return nil, fmt.Errorf("there is no kind %q, only %q", k, Kinds())
		}
	}
	flow, names := &Flow{file: f, kinds: map[Kind]kindFlow{}}, []string{}
	for _, k := range Kinds() {
		one, ok := f.Kinds[k]
		if !ok {
			return nil, fmt.Errorf("kind %q is missing", k)
		}
		if strings.TrimSpace(one.Name) == "" || slices.Contains(names, one.Name) {
			return nil, fmt.Errorf("kind %q needs a name of its own, not %q (rule 18)", k, one.Name)
		}
		names = append(names, one.Name)
		if one.SameAs != "" {
			if one.Initial != "" || one.InitialByRole != nil || one.ReviewerRoles != nil || one.States != nil || one.Actions != nil {
				return nil, fmt.Errorf("kind %q is sameAs %q and can only have a name besides", k, one.SameAs)
			}
			other, ok := f.Kinds[one.SameAs]
			if !ok || other.SameAs != "" {
				return nil, fmt.Errorf("kind %q: sameAs has to name a kind with states of its own, not %q", k, one.SameAs)
			}
			name := one.Name
			one = other
			one.Name = name
		}
		flow.kinds[k] = one
	}
	// Those with states of their own come first, so that a mistake is reported where it is.
	for _, shared := range []bool{false, true} {
		for _, k := range Kinds() {
			if (f.Kinds[k].SameAs != "") != shared {
				continue
			}
			if err := flow.check(k); err != nil {
				return nil, fmt.Errorf("kind %q: %w", k, err)
			}
		}
	}
	return flow, nil
}

// keyFormat is that of a state or action key, also in the API contract.
var keyFormat = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)

// check is what one kind has to be like.
func (f *Flow) check(k Kind) error {
	flow := f.kinds[k]
	var keys, names []string
	named := func(what, key, name string) error {
		switch {
		case !keyFormat.MatchString(key):
			return fmt.Errorf("%s %q: a key is up to 40 of a-z and _, starting with a letter", what, key)
		case slices.Contains(keys, key):
			return fmt.Errorf("two %ss have the key %q (rule 18)", what, key)
		case strings.TrimSpace(name) == "":
			return fmt.Errorf("%s %q has no name", what, key)
		case slices.Contains(names, name):
			return fmt.Errorf("two %ss have the name %q (rule 18)", what, name)
		}
		keys, names = append(keys, key), append(names, name)
		return nil
	}
	for _, s := range flow.States {
		if err := named("state", s.Key, s.Name); err != nil {
			return err
		}
		switch {
		case !slices.Contains(Categories(), s.Category):
			return fmt.Errorf("state %q: there is no category %q, only %q (rule 15)", s.Key, s.Category, Categories())
		case s.Category == Closed && s.Outcome != outcomeDone && s.Outcome != outcomeDropped:
			return fmt.Errorf("state %q is closed, so its outcome has to be done or dropped, not %q", s.Key, s.Outcome)
		case s.Category != Closed && s.Outcome != "":
			return fmt.Errorf("state %q is open, so it cannot have an outcome (%q)", s.Key, s.Outcome)
		case s.Category == Closed && s.Turn != "":
			return fmt.Errorf("state %q is closed, so it is nobody's turn (%q)", s.Key, s.Turn)
		case s.Category != Closed && (s.Turn == SeatManager || !slices.Contains(Seats(), s.Turn)):
			return fmt.Errorf("state %q: turn has to be reporter, assignee, reviewer or qa, not %q (rule 20)", s.Key, s.Turn)
		}
	}
	for i, r := range flow.ReviewerRoles {
		if !slices.Contains(Roles(), r) || slices.Contains(flow.ReviewerRoles[:i], r) {
			return fmt.Errorf("reviewerRoles: %q is not a role, or there twice", r)
		}
	}
	keys, names = nil, nil
	for _, a := range flow.Actions {
		if err := named("action", a.Key, a.Name); err != nil {
			return err
		}
		if err := f.checkAction(k, a); err != nil {
			return fmt.Errorf("action %q: %w", a.Key, err)
		}
	}
	if err := f.checkOpening(k); err != nil {
		return err
	}
	return flow.checkPaths()
}

func (f *Flow) checkAction(k Kind, a actionFlow) error {
	if len(a.From) == 0 || len(a.Who) == 0 {
		return errors.New("from and who cannot be empty")
	}
	to, ok := f.state(k, a.To)
	if !ok {
		return fmt.Errorf("to: there is no state %q", a.To)
	}
	if to.Retired {
		return fmt.Errorf("to: %q is retired, it is no longer entered (rule 18)", a.To)
	}
	for i, from := range a.From {
		s, ok := f.state(k, from)
		if !ok || slices.Contains(a.From[:i], from) {
			return fmt.Errorf("from: there is no state %q, or it is there twice", from)
		}
		if to.Outcome == outcomeDone && s.Category != Review {
			return fmt.Errorf("it leads from %q to %q without a review: a state with outcome done is only entered from category review (rule 17)", from, a.To)
		}
	}
	for i, w := range a.Who {
		if !slices.Contains(Seats(), Seat(w)) && !slices.Contains(Roles(), Role(w)) || slices.Contains(a.Who[:i], w) {
			return fmt.Errorf("who: %q is neither a seat nor a role, or there twice", w)
		}
	}
	if to.Outcome == outcomeDone && !slices.Equal(a.Who, []string{string(SeatReviewer)}) {
		return fmt.Errorf("it leads to %q, which has outcome done, so it belongs to the reviewer alone, not %q (rule 17)", a.To, a.Who)
	}
	return checkNeeds(k, a.Needs)
}

func checkNeeds(k Kind, needs []Need) error {
	for i, n := range needs {
		if !slices.Contains(Needs(), n) || slices.Contains(needs[:i], n) {
			return fmt.Errorf("needs: %q is not one of %q, or there twice", n, Needs())
		}
		if n != Note && !slices.Contains(FieldsOf(k), Field(n)) {
			return fmt.Errorf("needs: a ticket of this kind has no %s", n)
		}
	}
	return nil
}

func (f *Flow) checkOpening(k Kind) error {
	flow := f.kinds[k]
	starts := func(where, key string) error {
		switch s, ok := f.state(k, key); {
		case !ok:
			return fmt.Errorf("%s: there is no state %q", where, key)
		case s.Category == Closed:
			return fmt.Errorf("%s: %q is closed, a ticket cannot start there (rule 17)", where, key)
		case s.Retired:
			return fmt.Errorf("%s: %q is retired, it is no longer entered (rule 18)", where, key)
		}
		return nil
	}
	if err := starts("initial", flow.Initial); err != nil {
		return err
	}
	for r := range flow.InitialByRole {
		if !slices.Contains(Roles(), r) {
			return fmt.Errorf("initialByRole: there is no role %q", r)
		}
	}
	for _, r := range Roles() {
		o, ok := flow.InitialByRole[r]
		if !ok {
			continue
		}
		where := "initialByRole " + string(r)
		if err := starts(where, o.State); err != nil {
			return err
		}
		if err := checkNeeds(k, o.Needs); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		can := f.createFields(k, Person{Subject: "-", Role: r})
		for _, n := range o.Needs {
			if !slices.Contains(can, Field(n)) {
				return fmt.Errorf("%s: needs %s, which this role cannot fill in when opening a ticket, so it could never open one (rule 10)", where, n)
			}
		}
	}
	return nil
}

// checkPaths is the rest of rule 18.
func (flow kindFlow) checkPaths() error {
	// spread adds to set every state that next leads to from one in it.
	spread := func(set map[string]bool, next func(a actionFlow, from string) (string, string)) {
		for grew := true; grew; {
			grew = false
			for _, a := range flow.Actions {
				for _, from := range a.From {
					if x, y := next(a, from); set[x] && !set[y] {
						set[y], grew = true, true
					}
				}
			}
		}
	}
	reached := map[string]bool{flow.Initial: true}
	for _, o := range flow.InitialByRole {
		reached[o.State] = true
	}
	spread(reached, func(a actionFlow, from string) (string, string) { return from, a.To })
	ends := map[string]bool{}
	for _, s := range flow.States {
		if s.Category == Closed {
			ends[s.Key] = true
		}
	}
	left := maps.Clone(ends) // the same with nobody but the managers
	spread(ends, func(a actionFlow, from string) (string, string) { return a.To, from })
	spread(left, func(a actionFlow, from string) (string, string) {
		if !a.withManagers(flow.category(from)) {
			return "", ""
		}
		return a.To, from
	})
	for _, s := range flow.States {
		if !reached[s.Key] && !s.Retired {
			return fmt.Errorf("state %q can never be reached (rule 18)", s.Key)
		}
		if !ends[s.Key] {
			return fmt.Errorf("state %q is a dead end: no closed state can be reached from it (rule 18)", s.Key)
		}
		if s.Category != Closed && !slices.ContainsFunc(flow.Actions, func(a actionFlow) bool {
			return slices.Contains(a.From, s.Key) && a.To != s.Key && slices.Contains(a.Who, string(s.Turn))
		}) {
			return fmt.Errorf("in state %q it is the turn of %s, who has no action that leads out of it (rule 18)", s.Key, s.Turn)
		}
		if !left[s.Key] {
			return fmt.Errorf("in state %q a ticket is stuck once there is no %s and only managers are left: let who of an action that leads on have \"manager\" (rule 18)", s.Key, s.Turn)
		}
	}
	return nil
}

func (flow kindFlow) category(state string) Category {
	for _, s := range flow.States {
		if s.Key == state {
			return s.Category
		}
	}
	return ""
}

func (f *Flow) state(k Kind, key string) (stateFlow, bool) {
	for _, s := range f.kinds[k].States {
		if s.Key == key {
			return s, true
		}
	}
	return stateFlow{}, false
}

// action is the action of that key which leaves state.
func (f *Flow) action(k Kind, state, key string) (actionFlow, bool) {
	for _, a := range f.kinds[k].Actions {
		if a.Key == key && slices.Contains(a.From, state) {
			return a, true
		}
	}
	return actionFlow{}, false
}

// opening is where a ticket of kind k starts when somebody with role r opens it (rule 7).
func (f *Flow) opening(k Kind, r Role) opening {
	if o, ok := f.kinds[k].InitialByRole[r]; ok {
		return o
	}
	return opening{State: f.kinds[k].Initial}
}

// reviewerRoles lists the roles a reviewer can have.
func (f *Flow) reviewerRoles(k Kind) []Role {
	if roles := f.kinds[k].ReviewerRoles; len(roles) > 0 {
		return slices.Clone(roles)
	}
	return Roles()
}

// view is a state as shown. A key the flow does not have is its own name.
func (f *Flow) view(k Kind, key string) State {
	if s, ok := f.state(k, key); ok {
		return State{Key: s.Key, Name: s.Name, Category: s.Category}
	}
	return State{Key: key, Name: key}
}

// each calls do with every state of every kind, retired ones included.
func (f *Flow) each(do func(StateRef, stateFlow)) {
	for _, k := range Kinds() {
		for _, s := range f.kinds[k].States {
			do(StateRef{Kind: k, State: s.Key}, s)
		}
	}
}
