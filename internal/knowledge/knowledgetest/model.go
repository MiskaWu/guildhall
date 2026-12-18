// Package knowledgetest checks a knowledge.Library against an independent
// model of the rules documented in internal/knowledge/port.go.
//
// The model folds the complete history of events into the state it implies
// and derives every expected observation from that state. It never calls the
// library under test to decide what is expected.
//
// Histories are enumerated by increasing length over a fixed alphabet, so the
// first failure is a shortest counterexample within that alphabet. Every
// prefix of a history is itself an enumerated history, so observations are
// checked once, at the end of each history; Apply's acceptance is checked at
// every step. Set GUILDHALL_TRACE to a history to replay only that one.
package knowledgetest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"guildhall/internal/knowledge"
)

// Alphabet of the enumerated histories.
//
//	G  grant
//	R  revoke
//	A  capture text A, shared by 小明 on discord for group x
//	B  capture text B, shared by 小芳 on nas for group y
//	C  capture text A, shared by 小芳 on nas for group y
//	M  the source reports the document missing
//	L  capture text B shared like A, scheduled under a stale epoch
const Alphabet = "GRABCML"

const (
	doc    = "hero"
	title  = "角色升星設計"
	author = "企劃甲"
	name   = "spec.md"
	textA  = "HERO_07 需要 8 枚碎片"
	textB  = "HERO_07 需要 12 枚碎片 營地確認"
)

var (
	ming = knowledge.Sharing{Group: "x", Source: "discord", Channel: "玩法設計", SharedBy: "小明", SharedOn: "2026-11-18", URL: "https://chat.example/m/1"}
	fang = knowledge.Sharing{Group: "y", Source: "nas", Channel: "企劃目錄", SharedBy: "小芳", SharedOn: "2026-12-02"}
	base = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
)

type step struct {
	action  knowledge.Action
	text    string
	sharing knowledge.Sharing
	late    bool
}

var steps = map[byte]step{
	'G': {action: knowledge.Grant},
	'R': {action: knowledge.Revoke},
	'A': {action: knowledge.Capture, text: textA, sharing: ming},
	'B': {action: knowledge.Capture, text: textB, sharing: fang},
	'C': {action: knowledge.Capture, text: textA, sharing: fang},
	'M': {action: knowledge.Missing},
	'L': {action: knowledge.Capture, text: textB, sharing: ming, late: true},
}

var viewers = []knowledge.Viewer{
	{Subject: "only-x", Groups: []string{"x"}},
	{Subject: "only-y", Groups: []string{"y"}},
	{Subject: "both", Groups: []string{"y", "x"}},
	{Subject: "nobody"},
	{Subject: "admin", Admin: true},
}

var queries = []knowledge.Query{
	{},
	{Terms: "營地"},
	{Terms: "8 枚"},
	{SharedBy: "小明"},
	{SharedBy: "小明", Terms: "營地"},
	{Source: "DISCORD", Terms: "hero_07"},
	{From: "2026-12-01"},
	{Channel: "企劃目錄", To: "2026-11-30"},
}

// Run checks the libraries returned by open against the model for every
// history up to maxLen events. open must return an empty library each call.
func Run(t *testing.T, open func(t *testing.T) knowledge.Library, maxLen int) {
	t.Helper()
	if trace := os.Getenv("GUILDHALL_TRACE"); trace != "" {
		replay(t, open(t), trace)
		return
	}
	count, want := 0, 0
	for size, n := 1, len(Alphabet); size <= maxLen; size, n = size+1, n*len(Alphabet) {
		want += n
		history := make([]byte, size)
		var walk func(int)
		walk = func(i int) {
			if i == size {
				replay(t, open(t), string(history))
				count++
				return
			}
			for j := 0; j < len(Alphabet); j++ {
				history[i] = Alphabet[j]
				walk(i + 1)
			}
		}
		walk(0)
	}
	if count != want {
		t.Fatalf("enumerated %d histories, want %d", count, want)
	}
	t.Logf("verified %d nonempty histories through length %d", count, maxLen)
}

type version struct {
	text     string
	captured time.Time
}

type model struct {
	allowed  bool
	epoch    uint64
	versions []version
	sharings []knowledge.Sharing
	missing  bool
	restored bool
	checked  time.Time
}

func (m *model) denies(s step) bool {
	switch s.action {
	case knowledge.Capture, knowledge.Missing:
		return !m.allowed || s.late
	}
	return false
}

func (m *model) apply(s step, at time.Time) {
	switch s.action {
	case knowledge.Grant:
		if !m.allowed {
			m.epoch++
			m.allowed = true
			if len(m.versions) > 0 {
				m.restored = true
			}
		}
	case knowledge.Revoke:
		if m.allowed {
			m.epoch++
			m.allowed = false
		}
	case knowledge.Missing:
		m.missing = true
		m.checked = at
	case knowledge.Capture:
		n := len(m.versions)
		if n == 0 || m.versions[n-1].text != s.text {
			m.versions = append(m.versions, version{s.text, at})
			n++
		}
		sh := s.sharing
		sh.Version = n
		sh.Recorded = at
		if !slices.ContainsFunc(m.sharings, func(o knowledge.Sharing) bool { return sameSharing(o, sh) }) {
			m.sharings = append(m.sharings, sh)
		}
		m.missing, m.restored = false, false
		m.checked = at
	}
}

func sameSharing(a, b knowledge.Sharing) bool {
	a.Recorded, b.Recorded = time.Time{}, time.Time{}
	return a == b
}

func replay(t *testing.T, lib knowledge.Library, history string) {
	t.Helper()
	ctx := context.Background()
	var m model
	for i := 0; i < len(history); i++ {
		s, ok := steps[history[i]]
		if !ok {
			t.Fatalf("GUILDHALL_TRACE=%s: unknown step %q", history, history[i])
		}
		at := base.Add(time.Duration(i+1) * time.Second)
		c := knowledge.Change{Doc: doc, Action: s.action, At: at}
		if s.action == knowledge.Capture || s.action == knowledge.Missing {
			c.Epoch = m.epoch
			if s.late {
				c.Epoch = 0
				if m.epoch > 2 {
					c.Epoch = m.epoch - 2
				}
			}
		}
		if s.action == knowledge.Capture {
			c.Title, c.Author, c.Name = title, author, name
			c.Raw, c.Text, c.Sharing = []byte(s.text), s.text, s.sharing
		}
		err := lib.Apply(ctx, c)
		denied := m.denies(s)
		if denied != errors.Is(err, knowledge.ErrDenied) || (!denied && err != nil) {
			t.Fatalf("GUILDHALL_TRACE=%s at %s: apply denied=%v, got %v", history, history[:i+1], denied, err)
		}
		if !denied {
			m.apply(s, at)
		}
	}
	observe(t, lib, history, &m)
}

func observe(t *testing.T, lib knowledge.Library, history string, m *model) {
	t.Helper()
	ctx := context.Background()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("GUILDHALL_TRACE=%s at %s: %s", history, history, fmt.Sprintf(format, args...))
	}
	for _, v := range viewers {
		seen := m.visible(v)
		for _, q := range queries {
			got, err := lib.Search(ctx, v, q)
			if err != nil {
				fail("viewer %s search %+v: %v", v.Subject, q, err)
			}
			if want, have := renderResults(m.search(seen, q)), renderResults(got); want != have {
				fail("viewer %s search %+v\nwant:\n%shave:\n%s", v.Subject, q, want, have)
			}
		}
		opens := versionsOf(seen)
		for n := 0; n <= len(m.versions)+1; n++ {
			pos := n
			if n == 0 && len(opens) > 0 {
				pos = opens[len(opens)-1]
			}
			page, err := lib.Open(ctx, v, doc, n)
			raw, rawErr := lib.Raw(ctx, v, doc, n)
			if !slices.Contains(opens, pos) {
				if !errors.Is(err, knowledge.ErrNotFound) || page.Doc != "" || page.Version.Title != "" || len(page.Sharings) != 0 {
					fail("viewer %s open v%d: want not found, got %v %+v", v.Subject, n, err, page)
				}
				if !errors.Is(rawErr, knowledge.ErrNotFound) || len(raw) != 0 {
					fail("viewer %s raw v%d: want not found, got %v (%d bytes)", v.Subject, n, rawErr, len(raw))
				}
				continue
			}
			if err != nil || rawErr != nil {
				fail("viewer %s open v%d: %v / raw: %v", v.Subject, n, err, rawErr)
			}
			if want, have := renderPage(m.page(seen, opens, pos)), renderPage(page); want != have {
				fail("viewer %s open v%d\nwant:\n%shave:\n%s", v.Subject, n, want, have)
			}
			if string(raw) != m.versions[pos-1].text {
				fail("viewer %s raw v%d: got %q", v.Subject, n, raw)
			}
		}
	}
}

// visible returns the sharings v may see, in Match order.
func (m *model) visible(v knowledge.Viewer) []knowledge.Sharing {
	var out []knowledge.Sharing
	if !m.allowed {
		return out
	}
	for _, s := range m.sharings {
		if v.Admin || slices.Contains(v.Groups, s.Group) {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b knowledge.Sharing) int {
		if a.SharedOn != b.SharedOn {
			return -strings.Compare(a.SharedOn, b.SharedOn)
		}
		if a.Version != b.Version {
			return b.Version - a.Version
		}
		for _, p := range [][2]string{{a.Group, b.Group}, {a.Source, b.Source}, {a.Channel, b.Channel}, {a.SharedBy, b.SharedBy}, {a.URL, b.URL}} {
			if c := strings.Compare(p[0], p[1]); c != 0 {
				return c
			}
		}
		return 0
	})
	return out
}

func versionsOf(seen []knowledge.Sharing) []int {
	var ns []int
	for _, s := range seen {
		if !slices.Contains(ns, s.Version) {
			ns = append(ns, s.Version)
		}
	}
	slices.Sort(ns)
	return ns
}

func (m *model) search(seen []knowledge.Sharing, q knowledge.Query) []knowledge.Result {
	terms := strings.Fields(strings.ToLower(q.Terms))
	var matches []knowledge.Match
	for _, s := range seen {
		if q.Source != "" && !strings.EqualFold(q.Source, s.Source) ||
			q.Channel != "" && !strings.EqualFold(q.Channel, s.Channel) ||
			q.SharedBy != "" && !strings.EqualFold(q.SharedBy, s.SharedBy) ||
			q.From != "" && s.SharedOn < q.From ||
			q.To != "" && s.SharedOn > q.To {
			continue
		}
		text := m.versions[s.Version-1].text
		corpus := strings.ToLower(strings.Join([]string{doc, title, author, name, text}, "\n"))
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(corpus, term) }) {
			continue
		}
		matches = append(matches, knowledge.Match{Sharing: s, Title: title, Author: author, Snippet: strings.Join(strings.Fields(text), " ")})
	}
	if len(matches) == 0 {
		return nil
	}
	opens := versionsOf(seen)
	return []knowledge.Result{{Doc: doc, Latest: opens[len(opens)-1], Missing: m.missing, Restored: m.restored, Checked: m.checked, Matches: matches}}
}

func (m *model) page(seen []knowledge.Sharing, opens []int, n int) knowledge.Page {
	v := m.versions[n-1]
	return knowledge.Page{
		Doc: doc,
		Version: knowledge.Version{N: n, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(v.text))),
			Title: title, Author: author, Name: name, Text: v.text, Captured: v.captured},
		Versions: opens, Sharings: seen,
		Missing: m.missing, Restored: m.restored, Checked: m.checked,
	}
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func renderSharing(s knowledge.Sharing) string {
	return fmt.Sprintf("v%d group=%s source=%s channel=%s by=%s on=%s url=%s recorded=%s",
		s.Version, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, stamp(s.Recorded))
}

func renderResults(rs []knowledge.Result) string {
	var b strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&b, "doc=%s latest=%d missing=%v restored=%v checked=%s\n", r.Doc, r.Latest, r.Missing, r.Restored, stamp(r.Checked))
		for _, m := range r.Matches {
			fmt.Fprintf(&b, "  %s title=%s author=%s snippet=%q\n", renderSharing(m.Sharing), m.Title, m.Author, m.Snippet)
		}
	}
	return b.String()
}

func renderPage(p knowledge.Page) string {
	var b strings.Builder
	v := p.Version
	fmt.Fprintf(&b, "doc=%s versions=%v missing=%v restored=%v checked=%s\n", p.Doc, p.Versions, p.Missing, p.Restored, stamp(p.Checked))
	fmt.Fprintf(&b, "  open v%d digest=%s title=%s author=%s name=%s captured=%s text=%q\n", v.N, v.Digest, v.Title, v.Author, v.Name, stamp(v.Captured), v.Text)
	for _, s := range p.Sharings {
		fmt.Fprintf(&b, "  %s\n", renderSharing(s))
	}
	return b.String()
}
