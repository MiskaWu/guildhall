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
// checked once, at the end of each history; every step's acceptance and
// receipt are checked as they happen. Set GUILDHALL_TRACE to a history to
// replay only that one.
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
//	G  a source grants the document
//	R  a source revokes it
//	A  a source captures text A, shared by 小明 on discord for group x
//	B  a source captures the long text B, shared by 小芳 on nas for group y
//	C  a source captures text A, shared by 小芳 on nas for group y
//	M  the source reports the document missing
//	L  like B but shared like A, scheduled under a stale epoch
//	T  like A but under another title
//	S  like M, scheduled under a stale epoch
//	U  a viewer of group y uploads text A to the document for group y
//	N  that viewer says 小明 originally shared the first sharing they recorded,
//	   else the first they see, else one that does not exist
//
// Every capture's Sharing carries a forged RecordedBy that the library must
// replace: with the operator for a source, with the uploader for U. U after
// GCBA is the case where the latest version of all (A, shared with x) equals
// the upload but the uploader's latest (B) does not, so a new version is due.
// After each history, malformed input (a source outside Sources(), a capture
// without a recorder) must be refused with ErrInvalid and change nothing.
const Alphabet = "GRABCMLTSUN"

const (
	doc    = "hero"
	title  = "角色升星設計"
	title2 = "角色升星設計（修訂）"
	author = "企劃甲"
	name   = "spec.md"
	textA  = "HERO_07 需要 8 枚碎片"
)

// textB is long enough that its snippet starts mid-text and is cut short.
var textB = "HERO_07  升星需求整理\n\n" + strings.Repeat("一星到五星的碎片數量、金幣成本與等級門檻都列在下方表格。", 3) +
	"最後決議：需要 12 枚碎片，營地確認後生效。" + strings.Repeat("附錄記錄了每次討論的時間與參與者。", 4)

var (
	forged   = knowledge.Recorder{Subject: "forged", Name: "冒名"}
	operator = knowledge.Recorder{Subject: "cli-operator", Name: "管理員"}
	ming     = knowledge.Sharing{Group: "x", Source: "discord", Channel: "玩法設計", SharedBy: "小明", SharedOn: "2026-11-18", URL: "https://chat.example/m/1", RecordedBy: forged}
	fang     = knowledge.Sharing{Group: "y", Source: "nas", Channel: "企劃目錄", SharedBy: "小芳", SharedOn: "2026-12-02", RecordedBy: forged}
	uploader = knowledge.Viewer{Subject: "uploader-y", Name: "上傳者乙", Groups: []string{"y"}}
	base     = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
)

type step struct {
	action  knowledge.Action
	text    string
	title   string
	sharing knowledge.Sharing
	late    bool
	upload  bool
	sharer  string // the name a correction gives; the other fields are unused then
}

var steps = map[byte]step{
	'G': {action: knowledge.Grant},
	'R': {action: knowledge.Revoke},
	'A': {action: knowledge.Capture, text: textA, title: title, sharing: ming},
	'B': {action: knowledge.Capture, text: textB, title: title, sharing: fang},
	'C': {action: knowledge.Capture, text: textA, title: title, sharing: fang},
	'M': {action: knowledge.Missing},
	'L': {action: knowledge.Capture, text: textB, title: title, sharing: ming, late: true},
	'T': {action: knowledge.Capture, text: textA, title: title2, sharing: ming},
	'S': {action: knowledge.Missing, late: true},
	'U': {action: knowledge.Capture, text: textA, title: title, sharing: fang, upload: true},
	'N': {sharer: "小明"},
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
	{Terms: "spec 營地"},
	{Terms: "修訂"},
	{SharedBy: "小明"},
	{SharedBy: "小明", Terms: "營地"},
	{Source: "DISCORD", Terms: "hero_07"},
	{From: "2026-12-01"},
	{Channel: "企劃目錄", To: "2026-11-30"},
	{URL: "https://chat.example/m/1"},
	{URL: "https://chat.example/M/1"},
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
	title    string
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

// refusal returns the error the step must be refused with, or nil.
func (m *model) refusal(s step) error {
	switch {
	case s.sharer != "":
		target, ok := m.correctable()
		if !ok {
			return knowledge.ErrNotFound
		}
		if target.RecordedBy.Subject != uploader.Subject {
			return knowledge.ErrForbidden
		}
	case s.upload:
		if len(m.visible(uploader)) == 0 {
			return knowledge.ErrNotFound
		}
	case s.action == knowledge.Capture || s.action == knowledge.Missing:
		if !m.allowed || s.late {
			return knowledge.ErrDenied
		}
	}
	return nil
}

// correctable is the sharing step N names: the first one the uploader
// recorded, else the first they see.
func (m *model) correctable() (knowledge.Sharing, bool) {
	seen := m.visible(uploader)
	for _, s := range seen {
		if s.RecordedBy.Subject == uploader.Subject {
			return s, true
		}
	}
	if len(seen) == 0 {
		return knowledge.Sharing{}, false
	}
	return seen[0], true
}

// rename folds an accepted correction: what results is recorded once, since
// the earlier of two that become identical.
func (m *model) rename(target knowledge.Sharing, name string) {
	var kept []knowledge.Sharing
	for _, s := range m.sharings {
		if s == target {
			s.SharedBy = name
		}
		if i := slices.IndexFunc(kept, func(o knowledge.Sharing) bool { return sameSharing(o, s) }); i >= 0 {
			if s.Recorded.Before(kept[i].Recorded) {
				kept[i].Recorded = s.Recorded
			}
			continue
		}
		kept = append(kept, s)
	}
	m.sharings = kept
}

// apply folds an accepted step and returns the receipt of a capture.
func (m *model) apply(s step, at time.Time) knowledge.Receipt {
	if s.sharer != "" {
		target, _ := m.correctable()
		m.rename(target, s.sharer)
		return knowledge.Receipt{}
	}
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
		// The version compared against: the latest of all for a source, the
		// latest the uploader can open for an upload.
		n := len(m.versions)
		recorder := operator
		if s.upload {
			opens := versionsOf(m.visible(uploader))
			n = opens[len(opens)-1]
			recorder = knowledge.Recorder{Subject: uploader.Subject, Name: uploader.Name}
		}
		created := n == 0 || m.versions[n-1].text != s.text || m.versions[n-1].title != s.title
		if created {
			m.versions = append(m.versions, version{s.text, s.title, at})
			n = len(m.versions)
		}
		sh := s.sharing
		sh.Version = n
		sh.Recorded = at
		sh.RecordedBy = recorder
		if !slices.ContainsFunc(m.sharings, func(o knowledge.Sharing) bool { return sameSharing(o, sh) }) {
			m.sharings = append(m.sharings, sh)
		}
		m.missing, m.restored = false, false
		m.checked = at
		return knowledge.Receipt{Doc: doc, Version: n, Created: created}
	}
	return knowledge.Receipt{}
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
		want := m.refusal(s)
		var err error
		var got knowledge.Receipt
		if s.sharer != "" {
			target, _ := m.correctable() // the zero Sharing names none
			err = lib.SetSharedBy(ctx, uploader, doc, target.ID(), s.sharer)
		} else if s.upload {
			got, err = lib.Upload(ctx, uploader, knowledge.Upload{Doc: doc, At: at, Title: s.title, Author: author,
				Name: name, Raw: []byte(s.text), Text: s.text, Sharing: s.sharing})
		} else {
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
				c.Title, c.Author, c.Name = s.title, author, name
				c.Raw, c.Text, c.Sharing = []byte(s.text), s.text, s.sharing
				c.Recorder = operator
			}
			err = lib.Apply(ctx, c)
		}
		if want != nil {
			if !errors.Is(err, want) {
				t.Fatalf("GUILDHALL_TRACE=%s at %s: want %v, got %v", history, history[:i+1], want, err)
			}
			if s.upload && got != (knowledge.Receipt{}) {
				t.Fatalf("GUILDHALL_TRACE=%s at %s: refused upload returned receipt %+v", history, history[:i+1], got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("GUILDHALL_TRACE=%s at %s: want success, got %v", history, history[:i+1], err)
		}
		receipt := m.apply(s, at)
		if s.upload && got != receipt {
			t.Fatalf("GUILDHALL_TRACE=%s at %s: receipt want %+v, got %+v", history, history[:i+1], receipt, got)
		}
	}
	refuseMalformed(t, lib, history, &m)
	observe(t, lib, history, &m)
}

// refuseMalformed sends input that is malformed whatever the document's state;
// observe then checks that nothing changed.
func refuseMalformed(t *testing.T, lib knowledge.Library, history string, m *model) {
	t.Helper()
	ctx := context.Background()
	at := base.Add(time.Duration(len(history)+1) * time.Second)
	badSource := fang
	badSource.Source = "upload"
	capture := func(sh knowledge.Sharing, rec knowledge.Recorder) knowledge.Change {
		return knowledge.Change{Doc: doc, Action: knowledge.Capture, Epoch: m.epoch, At: at, Title: title, Author: author,
			Name: name, Raw: []byte(textA), Text: textA, Sharing: sh, Recorder: rec}
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, knowledge.ErrInvalid) {
			t.Fatalf("GUILDHALL_TRACE=%s: %s: want ErrInvalid, got %v", history, what, err)
		}
	}
	refused("apply with a source outside Sources()", lib.Apply(ctx, capture(badSource, operator)))
	refused("apply without a recorder", lib.Apply(ctx, capture(fang, knowledge.Recorder{Name: "無名"})))
	receipt, err := lib.Upload(ctx, uploader, knowledge.Upload{Doc: doc, At: at, Title: title, Author: author,
		Name: name, Raw: []byte(textA), Text: textA, Sharing: badSource})
	refused("upload with a source outside Sources()", err)
	if receipt != (knowledge.Receipt{}) {
		t.Fatalf("GUILDHALL_TRACE=%s: refused upload returned receipt %+v", history, receipt)
	}
	_, err = lib.Search(ctx, viewers[2], knowledge.Query{Source: "upload"})
	refused("search with a source outside Sources()", err)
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
			if got.Truncated {
				fail("viewer %s search %+v: truncated with one document", v.Subject, q)
			}
			if want, have := renderResults(m.search(seen, q)), renderResults(got.Docs); want != have {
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
			meta, raw, rawErr := lib.Raw(ctx, v, doc, n)
			if !slices.Contains(opens, pos) {
				if !errors.Is(err, knowledge.ErrNotFound) || page.Doc != "" || page.Version.Title != "" || len(page.Sharings) != 0 {
					fail("viewer %s open v%d: want not found, got %v %+v", v.Subject, n, err, page)
				}
				if !errors.Is(rawErr, knowledge.ErrNotFound) || len(raw) != 0 || meta.N != 0 || meta.Title != "" {
					fail("viewer %s raw v%d: want not found, got %v (%d bytes, %+v)", v.Subject, n, rawErr, len(raw), meta)
				}
				continue
			}
			if err != nil || rawErr != nil {
				fail("viewer %s open v%d: %v / raw: %v", v.Subject, n, err, rawErr)
			}
			want := m.page(seen, opens, pos)
			if have := renderPage(page); renderPage(want) != have {
				fail("viewer %s open v%d\nwant:\n%shave:\n%s", v.Subject, n, renderPage(want), have)
			}
			wantMeta := want.Version
			wantMeta.Text = ""
			if renderVersion(wantMeta) != renderVersion(meta) {
				fail("viewer %s raw v%d metadata\nwant: %s\nhave: %s", v.Subject, n, renderVersion(wantMeta), renderVersion(meta))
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
		for _, p := range [][2]string{{a.Group, b.Group}, {a.Source, b.Source}, {a.Channel, b.Channel}, {a.SharedBy, b.SharedBy}, {a.URL, b.URL}, {a.RecordedBy.Subject, b.RecordedBy.Subject}} {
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

// expectSnippet restates the Snippet rule of port.go over runes.
func expectSnippet(text string, terms []string) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	lower := []rune(strings.ToLower(string(line)))
	start := 0
	for _, term := range terms {
		if at := runeIndex(lower, []rune(term)); at >= 0 {
			start = max(0, at-24)
			break
		}
	}
	return string(line[start:min(start+96, len(line))])
}

func runeIndex(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if slices.Equal(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func (m *model) search(seen []knowledge.Sharing, q knowledge.Query) []knowledge.Result {
	terms := strings.Fields(strings.ToLower(q.Terms))
	var matches []knowledge.Match
	for _, s := range seen {
		if q.Source != "" && !strings.EqualFold(q.Source, s.Source) ||
			q.Channel != "" && !strings.EqualFold(q.Channel, s.Channel) ||
			q.SharedBy != "" && !strings.EqualFold(q.SharedBy, s.SharedBy) ||
			q.URL != "" && s.URL != q.URL ||
			q.From != "" && s.SharedOn < q.From ||
			q.To != "" && s.SharedOn > q.To {
			continue
		}
		v := m.versions[s.Version-1]
		corpus := strings.ToLower(strings.Join([]string{doc, v.title, author, name, v.text}, "\n"))
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(corpus, term) }) {
			continue
		}
		matches = append(matches, knowledge.Match{Sharing: s, Title: v.title, Author: author, Snippet: expectSnippet(v.text, terms)})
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
			Title: v.title, Author: author, Name: name, Text: v.text, Captured: v.captured},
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
	return fmt.Sprintf("v%d group=%s source=%s channel=%s by=%s on=%s url=%s recorded=%s recorder=%s/%s",
		s.Version, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, stamp(s.Recorded),
		s.RecordedBy.Subject, s.RecordedBy.Name)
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

func renderVersion(v knowledge.Version) string {
	return fmt.Sprintf("v%d digest=%s title=%s author=%s name=%s captured=%s text=%q raw=%d",
		v.N, v.Digest, v.Title, v.Author, v.Name, stamp(v.Captured), v.Text, len(v.Raw))
}

func renderPage(p knowledge.Page) string {
	var b strings.Builder
	fmt.Fprintf(&b, "doc=%s versions=%v missing=%v restored=%v checked=%s\n", p.Doc, p.Versions, p.Missing, p.Restored, stamp(p.Checked))
	fmt.Fprintf(&b, "  open %s\n", renderVersion(p.Version))
	for _, s := range p.Sharings {
		fmt.Fprintf(&b, "  %s\n", renderSharing(s))
	}
	return b.String()
}
