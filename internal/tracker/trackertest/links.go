package trackertest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/tracker"
)

// Mentions and linked tickets (rules 35 to 39), for a Service and for a Repository.

// said puts a text together. A part that starts with "@" mentions the person
// with that subject, but for "@@", which only looks like it.
func said(parts ...string) (text string, mentions []tracker.Mention) {
	for _, part := range parts {
		if strings.HasPrefix(part, "@") && !strings.HasPrefix(part, "@@") {
			mentions = append(mentions, tracker.Mention{At: len([]rune(text)), Len: len([]rune(part)), Person: part[1:]})
		}
		text += part
	}
	return text, mentions
}

func mentions(t *testing.T, open Open) {
	p := start(t, open)
	seats := seatings[0]
	n := p.build(tracker.Task, "doing", seats)
	comment := func(by string, parts ...string) {
		t.Helper()
		c := call{op: opComment, by: by, ticket: n}
		c.note, c.mentions = said(parts...)
		p.do(c)
		p.look()
	}
	comment("dev", "請 ", "@qa1", " 和 ", "@pm", " 看一下")        // one takes part, one does not
	comment("rep", "🙂 第一行\n", "@dev", "@dev", "，還有 ", "@dev") // however often, once
	comment("dev", "我自己 ", "@dev")
	comment("member", "@member", " 與 ", "@site")
	comment("dev", "信箱 a@@qa1 與 @@pm 只是文字")
	for _, c := range cast { // the deactivated one is refused
		comment("rep", "給 ", "@"+c.subject)
	}
	comment("rep", "@nobody")

	// Shown with the name they have now, also once they cannot be mentioned any more.
	p.must(call{op: opSetPerson, by: "root", person: tracker.PersonChange{Subject: "pm", Role: tracker.PM, DisplayName: "換了名字", Active: true}})
	p.see("dev", n)
	p.must(call{op: opSetPerson, by: "root", person: tracker.PersonChange{Subject: "pm", Role: tracker.PM, Active: false}})
	p.see("dev", n)
	p.look()
	comment("dev", "@pm", " 在嗎")
	p.usual()

	// What is no mention at all.
	const text = "@甲 與\n@乙"
	for _, m := range [][]tracker.Mention{
		{{At: 0, Len: 2, Person: "pm"}, {At: 5, Len: 2, Person: "qa1"}}, // these are
		{{At: 5, Len: 2, Person: "qa1"}, {At: 0, Len: 2, Person: "pm"}},
		{{At: 0, Len: 2, Person: "pm"}, {At: 0, Len: 2, Person: "qa1"}},
		{{At: 0, Len: 2, Person: ""}}, {{At: 0, Len: 1, Person: "pm"}}, {{At: 0, Len: 0, Person: "pm"}}, {{At: 5, Len: -1, Person: "pm"}},
		{{At: 1, Len: 2, Person: "pm"}}, {{At: -1, Len: 3, Person: "pm"}}, {{At: 5, Len: 3, Person: "pm"}}, {{At: 7, Len: 2, Person: "pm"}},
		{{At: 99, Len: 2, Person: "pm"}}, {{At: 5, Len: 1 << 62, Person: "pm"}}, {{At: 1 << 62, Len: 1 << 62, Person: "pm"}},
		{{At: 0, Len: 5, Person: "pm"}}, {{At: 0, Len: 4, Person: "pm"}},
	} {
		p.do(call{op: opComment, by: "dev", ticket: n, note: text, mentions: m})
	}
	for _, many := range []int{20, 21} {
		c := call{op: opComment, by: "dev", ticket: n}
		c.note, c.mentions = said(slices.Repeat([]string{"@pm"}, many)...)
		p.do(c)
	}
	p.do(call{op: opComment, by: "dev", ticket: n, note: " ", mentions: []tracker.Mention{{At: 0, Len: 1, Person: "pm"}}})
	p.do(call{op: opComment, by: "dev", ticket: n + 9, note: "@", mentions: []tracker.Mention{{At: 0, Len: 1, Person: "pm"}}})
	p.look()

	// With an action: the reviewer's turn comes first, the reporter would have
	// had a watch notice, and member takes no part.
	submit := call{op: opAct, by: "dev", ticket: n, action: "submit"}
	submit.note, submit.mentions = said("好了，", "@qa1", " 請驗，", "@rep", " 與 ", "@member", " 知道一下")
	p.must(submit)
	p.look()
	fail := call{op: opAct, by: "qa1", ticket: n, action: "fail"}
	fail.note, fail.mentions = said("還沒好 ", "@dev", " ", "@qa1", " ", "@pm")
	p.must(fail)
	p.look()
	// Where it comes among everything else that can be wrong (rule 23).
	bad := call{op: opAct, by: "dev", ticket: n, action: "submit", note: "@甲", mentions: []tracker.Mention{{At: 0, Len: 2, Person: "gone"}}}
	for _, change := range []func(*call){
		func(*call) {}, func(c *call) { c.stale = true }, func(c *call) { c.action = "pass" }, func(c *call) { c.by = "member" },
		func(c *call) { c.set = map[tracker.Field]string{tracker.Title: "", tracker.Due: "x"} },
		func(c *call) { c.set = map[tracker.Field]string{tracker.Reviewer: "dev"} },
		func(c *call) { c.set = map[tracker.Field]string{tracker.Acceptance: ""} },
		func(c *call) { c.action = "start" }, func(c *call) { c.action, c.note = "start", "" },
	} {
		c := bad
		change(&c)
		p.do(c)
	}
	p.look()
}

func links(t *testing.T, open Open) {
	p := start(t, open)
	task := func(by, title string) int {
		p.must(call{op: opCreate, by: by, kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: title}})
		return len(p.now.tickets)
	}
	link := func(op, by string, a, b int) verdict {
		t.Helper()
		return p.do(call{op: op, by: by, ticket: a, other: b})
	}
	a, b, c := task("rep", "甲"), task("dev", "乙"), p.build(tracker.Bug, "verify", seatings[0])
	for _, who := range cast { // also before there is anything to take away
		link(opUnlink, who.subject, a, b)
		link(opLink, who.subject, a, a)
		link(opLink, who.subject, a, 99)
		link(opLink, who.subject, 99, a)
		link(opUnlink, who.subject, a, 99)
	}
	link(opLink, "rep", a, b)
	p.look()
	link(opLink, "rep", a, b)
	link(opLink, "dev", b, a) // it is there from either side
	link(opLink, "member", b, a)
	link(opLink, "qa2", c, a)
	link(opLink, "qa2", a, c)
	p.look()

	// The list shows what the other ticket is now; the history what it was.
	p.must(call{op: opEdit, by: "dev", ticket: b, set: map[tracker.Field]string{tracker.Title: "乙改名"}, note: "更正"})
	p.see("rep", a)
	link(opUnlink, "dev", b, a) // from the other side
	link(opUnlink, "dev", b, a)
	link(opUnlink, "rep", a, b)
	link(opLink, "dev", b, a)

	// A closed ticket neither takes nor gives up one, but its open neighbour does.
	p.must(call{op: opAct, by: "pm", ticket: b, action: "drop", note: "不做了"})
	p.see("rep", a)
	for _, by := range []string{"dev", "pm", "member"} {
		link(opUnlink, by, b, a)
		link(opLink, by, b, a)
		link(opLink, by, b, c)
		link(opLink, by, b, b)
	}
	link(opUnlink, "rep", a, b)
	link(opLink, "rep", a, b)
	p.look()

	// Both sides have the limit.
	hub := task("rep", "很多關聯")
	for i := range 20 {
		if v := link(opLink, "pm", hub, task("rep", fmt.Sprint("第 ", i))); v.err != nil {
			p.fail("the case is wrong: link %d is %s", i, v)
		}
	}
	last := len(p.now.tickets)
	link(opLink, "pm", hub, a)
	link(opLink, "pm", a, hub)
	link(opLink, "pm", hub, last)
	link(opLink, "member", hub, a)
	link(opUnlink, "pm", last, hub)
	link(opLink, "pm", a, hub)
	link(opLink, "pm", last, hub)
	p.look()
}

// linked has the tickets of a Record's Links.
func linked(r tracker.Record) []int64 { return repoIDs(r.Links) }

func (s *repoSuite) relation(kind tracker.EventKind, a, b int64, at int) (e, back tracker.Event) {
	e = tracker.Event{Ticket: a, At: repoAt(at), Actor: "bob", Kind: kind, Note: fmt.Sprint("to ", b), Link: b}
	back = tracker.Event{Ticket: b, At: repoAt(at), Actor: "bob", Kind: kind, Note: fmt.Sprint("to ", a), Link: a}
	return e, back
}

func (s *repoSuite) link(a, b int64, at, max int) (tracker.Record, error) {
	e, back := s.relation(tracker.Linked, a, b, at)
	return s.r.Link(s.ctx, e, back, max)
}

func (s *repoSuite) unlink(a, b int64, at int) (tracker.Record, error) {
	e, back := s.relation(tracker.Unlinked, a, b, at)
	return s.r.Unlink(s.ctx, e, back)
}

func (s *repoSuite) links() {
	full := repoFull()
	full.Closed = repoTicket(repoT0).Closed
	a, b, c := s.open(repoTicket(repoT0)), s.open(full), s.open(repoTicket(repoT0))
	start, alone := s.load(a), s.load(c)
	s.equal("links at first", len(start.Links), 0)

	got := repoMust[tracker.Record](s, "Link")(s.link(b, a, 5, 2)) // the later one first
	s.equal("what Link returned", tidied(got), s.load(b))
	s.equal("links of b", linked(got), []int64{a})
	ra := s.load(a)
	want := s.load(b).Ticket
	want.Body, want.Steps, want.Actual, want.Expected, want.Acceptance = "", "", "", "", ""
	s.equal("the linked ticket, without long texts", ra.Links, []tracker.Ticket{want})
	e, back := s.relation(tracker.Linked, b, a, 5)
	e.ID, back.ID = got.Events[len(got.Events)-1].ID, ra.Events[len(ra.Events)-1].ID
	s.equal("the event of b", got.Events[len(got.Events)-1], e)
	s.equal("the event of a", ra.Events[len(ra.Events)-1], back)
	moved := start.Ticket
	moved.Updated = repoAt(5)
	s.equal("a: only Updated", ra.Ticket, moved)

	// Again, from either side: nothing is stored, also when both are full.
	before, beforeB := s.load(a), s.load(b)
	for _, pair := range [][2]int64{{a, b}, {b, a}} {
		s.equal("linking twice", linked(repoMust[tracker.Record](s, "Link again")(s.link(pair[0], pair[1], 50, 1))), []int64{pair[1]})
	}
	s.equal("a after linking twice", s.load(a), before)
	s.equal("b after linking twice", s.load(b), beforeB)

	// The limit is that of either side.
	_, err := s.link(a, c, 51, 1)
	s.is("Link of a full ticket", err, tracker.ErrTooManyLinks)
	_, err = s.link(c, a, 51, 1)
	s.is("Link to a full ticket", err, tracker.ErrTooManyLinks)
	s.equal("c after refused links", s.load(c), alone)
	s.equal("links by number", linked(repoMust[tracker.Record](s, "Link")(s.link(c, a, 6, 2))), []int64{a})
	s.equal("links of a", linked(s.load(a)), []int64{b, c})

	got = repoMust[tracker.Record](s, "Unlink")(s.unlink(a, b, 4)) // late: Updated stays
	s.equal("links of a without b", linked(got), []int64{c})
	s.equal("the last event of a", got.Events[len(got.Events)-1].Kind, tracker.Unlinked)
	moved.Updated = repoAt(6)
	s.equal("a in the end", got.Ticket, moved)
	s.equal("links of b", len(s.load(b).Links), 0)
	before, beforeB = s.load(a), s.load(b)
	repoMust[tracker.Record](s, "Unlink again")(s.unlink(b, a, 60))
	s.equal("a after unlinking twice", s.load(a), before)
	s.equal("b after unlinking twice", s.load(b), beforeB)

	for _, id := range []int64{0, -1, 1 << 40} {
		for what, call := range map[string]func() (tracker.Record, error){
			"Link from": func() (tracker.Record, error) { return s.link(id, a, 70, 9) }, "Link to": func() (tracker.Record, error) { return s.link(a, id, 70, 9) },
			"Unlink from": func() (tracker.Record, error) { return s.unlink(id, a, 70) }, "Unlink to": func() (tracker.Record, error) { return s.unlink(a, id, 70) },
		} {
			_, err := call()
			s.is(fmt.Sprintf("%s %d", what, id), err, tracker.ErrNotFound)
		}
	}
	s.equal("a after all that", s.load(a), before)
}

// Only the ticket it is done from has to be open.
func (s *repoSuite) linksOfClosed() {
	t := repoTicket(repoT0)
	t.State, t.Closed = "done", repoAt(1)
	closed, open := s.open(t), s.open(repoTicket(repoT0))
	_, err := s.link(closed, open, 5, 9)
	s.is("Link of a closed ticket", err, tracker.ErrForbidden)
	repoMust[tracker.Record](s, "Link")(s.link(open, closed, 5, 9))
	before := s.load(closed)
	s.equal("links of the closed ticket", linked(before), []int64{open})
	_, err = s.unlink(closed, open, 6)
	s.is("Unlink of a closed ticket", err, tracker.ErrForbidden)
	_, err = s.link(closed, open, 6, 9)
	s.is("Link again of a closed ticket", err, tracker.ErrForbidden)
	s.equal("the closed ticket", s.load(closed), before)
	repoMust[tracker.Record](s, "Unlink")(s.unlink(open, closed, 7))
	s.equal("links in the end", len(s.load(closed).Links), 0)
}

// Everybody links everything to everything at once, from both sides: nobody
// waits for ever, nothing is stored twice, and no ticket gets too many.
func (s *repoSuite) linksAtOnce() {
	const n, max = 6, 3
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = s.open(repoTicket(repoT0))
	}
	type pair struct{ a, b int64 }
	var all []pair
	for range 3 {
		for _, a := range ids {
			for _, b := range ids {
				if a != b {
					all = append(all, pair{a, b})
				}
			}
		}
	}
	for i, err := range repoAtOnce(len(all), func(i int) error { _, err := s.link(all[i].a, all[i].b, 1, max); return err }) {
		if err != nil {
			s.is(fmt.Sprintf("Link %v", all[i]), err, tracker.ErrTooManyLinks)
		}
	}
	some := 0
	for _, id := range ids {
		rec := s.load(id)
		if len(rec.Links) > max || len(rec.Events) != 1+len(rec.Links) {
			s.Errorf("ticket %d has %d links and %d events", id, len(rec.Links), len(rec.Events))
		}
		some += len(rec.Links)
		for _, l := range rec.Links {
			if !slices.Contains(linked(s.load(l.ID)), id) {
				s.Errorf("ticket %d is linked to %d, but not the other way round", id, l.ID)
			}
		}
	}
	if some < n {
		s.Errorf("only %d links came of it", some/2)
	}
}

func (s *repoSuite) mentions() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	text, who := said("看 ", "@bob", "，", "@carol")
	mention := func(p string) tracker.Recipient { return tracker.Recipient{Person: p, Reason: tracker.ReasonMention} }
	comment := tracker.Event{Ticket: t.ID, At: repoAt(1), Actor: "alice", Kind: tracker.Commented, Note: text, Mentions: slices.Clone(who)}
	got := repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, comment, []tracker.Recipient{mention("bob"), mention("carol"), {Person: "dave", Reason: tracker.ReasonComment}}))
	move := tracker.Event{Ticket: t.ID, At: repoAt(2), Actor: "alice", Kind: tracker.Moved, Action: "start", From: "todo", To: "doing", Note: text, Mentions: slices.Clone(who)}
	up := t
	up.State, up.Updated = "doing", repoAt(2)
	s.ok("Update", s.store(up, move, []tracker.Recipient{repoTurn("bob"), mention("carol")}))
	rec := s.load(t.ID)
	comment.ID, move.ID = rec.Events[1].ID, rec.Events[2].ID
	s.equal("the comment", rec.Events[1], comment)
	s.equal("what Comment returned", got.Mentions, who)
	s.equal("the move", rec.Events[2], move)
	s.equal("an event without any", len(rec.Events[0].Mentions), 0)
	for person, want := range map[string][]tracker.Reason{"bob": {tracker.ReasonTurn, tracker.ReasonMention},
		"carol": {tracker.ReasonMention, tracker.ReasonMention}, "dave": {tracker.ReasonComment}, "alice": nil} {
		var reasons []tracker.Reason
		for _, n := range s.noticesOf(person, 10) {
			reasons = append(reasons, n.Reason)
			s.equal("the notice's mentions", n.Event.Mentions, who)
		}
		s.equal("the notices of "+person, reasons, want)
	}
	// What was given and returned is the caller's own.
	comment.Mentions[0].Person, rec.Events[1].Mentions[0].Person, got.Mentions[0].Person = "x", "y", "z"
	s.equal("the stored mentions", s.load(t.ID).Events[1].Mentions, who)
}

// Two tickets are linked from both sides at once, while one of them closes:
// what is stored was stored before it closed.
func (s *repoSuite) linksWhileClosing() {
	for round := range 20 {
		t := repoTicket(repoT0)
		t.ID, t.Rev = s.open(t), 1
		other := s.open(repoTicket(repoT0))
		t.State, t.Updated, t.Closed = "done", repoAt(5), repoAt(5)
		errs := repoAtOnce(2, func(i int) error {
			if i == 0 {
				_, err := s.link(t.ID, other, 5, 9)
				return err
			}
			return s.store(t, tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.Moved}, nil)
		})
		s.ok("Update", errs[1])
		rec := s.load(t.ID)
		if errs[0] != nil {
			s.is(fmt.Sprintf("round %d: Link while it closes", round), errs[0], tracker.ErrForbidden)
		}
		if last := rec.Events[len(rec.Events)-1].Kind; last != tracker.Moved || (len(rec.Links) == 1) != (errs[0] == nil) {
			s.Fatalf("round %d: %v, %d links, the last event is %s", round, errs[0], len(rec.Links), last)
		}
	}
}
