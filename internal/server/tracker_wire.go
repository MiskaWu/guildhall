package server

import "guildhall/internal/tracker"

// api/tracker.yaml 的 schemas，和把 Service 給的東西轉成它們。這裡只搬值：看的人看得懂什麼由 Service 決定。
// 清單一律送 []，不送 null；契約寫可以是 null 的，空值送 null。

type trackerPersonJSON struct {
	Rev      int64        `json:"rev"`
	Subject  string       `json:"subject"`
	Name     string       `json:"name"`
	Account  string       `json:"account"`
	Role     tracker.Role `json:"role"`
	Active   bool         `json:"active"`
	LastSeen string       `json:"lastSeen"`
}

type trackerMeJSON struct {
	Person          trackerPersonJSON `json:"person"`
	Manager         bool              `json:"manager"`
	CanManagePeople bool              `json:"canManagePeople"`
	Unread          int               `json:"unread"`
}

type trackerStateJSON struct {
	Key      string           `json:"key"`
	Name     string           `json:"name"`
	Category tracker.Category `json:"category"`
}

type trackerKindJSON struct {
	Kind          tracker.Kind       `json:"kind"`
	Name          string             `json:"name"`
	ReviewerRoles []tracker.Role     `json:"reviewerRoles"`
	CreateFields  []tracker.Field    `json:"createFields"`
	CreateNeeds   []tracker.Need     `json:"createNeeds"`
	States        []trackerStateJSON `json:"states"`
}

type whoJSON struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
}

type turnJSON struct {
	Seat tracker.Seat `json:"seat"`
	Who  *whoJSON     `json:"who"`
	Mine bool         `json:"mine"`
}

type ticketRowJSON struct {
	ID        int64            `json:"id"`
	Kind      tracker.Kind     `json:"kind"`
	State     trackerStateJSON `json:"state"`
	Turn      *turnJSON        `json:"turn"`
	Title     string           `json:"title"`
	Rank      string           `json:"rank"`
	Priority  string           `json:"priority"`
	Project   string           `json:"project"`
	Milestone string           `json:"milestone"`
	Due       *string          `json:"due"`
	Reporter  whoJSON          `json:"reporter"`
	Assignee  *whoJSON         `json:"assignee"`
	Reviewer  *whoJSON         `json:"reviewer"`
	Updated   string           `json:"updated"`
}

type actionJSON struct {
	Key   string           `json:"key"`
	Name  string           `json:"name"`
	To    trackerStateJSON `json:"to"`
	Needs []tracker.Need   `json:"needs"`
}

type ticketJSON struct {
	ticketRowJSON
	Rev          int64              `json:"rev"`
	Body         string             `json:"body"`
	Steps        string             `json:"steps"`
	Actual       string             `json:"actual"`
	Expected     string             `json:"expected"`
	Acceptance   string             `json:"acceptance"`
	FoundVersion string             `json:"foundVersion"`
	FixedVersion string             `json:"fixedVersion"`
	Created      string             `json:"created"`
	Closed       *string            `json:"closed"`
	Sender       *whoJSON           `json:"sender"`
	Editable     []tracker.Field    `json:"editable"`
	Actions      []actionJSON       `json:"actions"`
	Files        []trackerFileJSON  `json:"files"`
	Events       []trackerEventJSON `json:"events"`
	Links        []linkJSON         `json:"links"`
}

type linkJSON struct {
	ID    int64            `json:"id"`
	Kind  tracker.Kind     `json:"kind"`
	Title string           `json:"title"`
	State trackerStateJSON `json:"state"`
}

type trackerFileJSON struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Type      string  `json:"type"`
	Size      int     `json:"size"`
	AddedBy   whoJSON `json:"addedBy"`
	Added     string  `json:"added"`
	Removable bool    `json:"removable"`
}

type changeJSON struct {
	Field  tracker.Field `json:"field"`
	Before string        `json:"before"`
	After  string        `json:"after"`
}

type mentionJSON struct {
	At     int     `json:"at"`
	Length int     `json:"length"`
	Person whoJSON `json:"person"`
}

type trackerEventJSON struct {
	ID      int64             `json:"id"`
	At      string            `json:"at"`
	Actor   whoJSON           `json:"actor"`
	Kind    tracker.EventKind `json:"kind"`
	Note    string            `json:"note"`
	Action  string            `json:"action"`
	From    string            `json:"from"`
	To      string            `json:"to"`
	Changes []changeJSON      `json:"changes"`

	Mentions []mentionJSON `json:"mentions"`
	Link     int64         `json:"link"`
}

type trackerNoticeJSON struct {
	ID     int64             `json:"id"`
	Reason tracker.Reason    `json:"reason"`
	Read   bool              `json:"read"`
	Ticket *int64            `json:"ticket"`
	Title  string            `json:"title"`
	Event  *trackerEventJSON `json:"event"`
	Daily  *dailyNoticeJSON  `json:"daily"`
}

// each 把一串東西逐一轉換；沒有東西時是 []，不是 null。
func each[A, B any](in []A, convert func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = convert(v)
	}
	return out
}

// list 讓空的清單送 []。
func list[T any](in []T) []T { return append([]T{}, in...) }

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toTrackerPerson(p tracker.Person) trackerPersonJSON {
	return trackerPersonJSON{p.Rev, p.Subject, p.Name(), p.Account, p.Role, p.Active, timeJSON(p.LastSeen)}
}

func toTrackerState(s tracker.State) trackerStateJSON {
	return trackerStateJSON{s.Key, s.Name, s.Category}
}

func toTrackerKind(k tracker.KindInfo) trackerKindJSON {
	return trackerKindJSON{k.Kind, k.Name, list(k.ReviewerRoles), list(k.CreateFields), list(k.CreateNeeds), each(k.States, toTrackerState)}
}

func toWho(w tracker.Who) whoJSON { return whoJSON{w.Subject, w.Name} }

// maybeWho：零值的 Who 是「沒有人」。
func maybeWho(w tracker.Who) *whoJSON {
	if w == (tracker.Who{}) {
		return nil
	}
	out := toWho(w)
	return &out
}

func toTicketRow(r tracker.Row) ticketRowJSON {
	t := r.Ticket
	out := ticketRowJSON{
		ID: t.ID, Kind: t.Kind, State: toTrackerState(r.State), Title: t.Title, Rank: t.Rank, Priority: t.Priority,
		Project: t.Project, Milestone: t.Milestone, Due: orNull(t.Due),
		Reporter: toWho(r.Reporter), Assignee: maybeWho(r.Assignee), Reviewer: maybeWho(r.Reviewer), Updated: timeJSON(t.Updated),
	}
	if r.Turn != nil {
		out.Turn = &turnJSON{r.Turn.Seat, maybeWho(r.Turn.Who), r.Turn.Mine}
	}
	return out
}

func toTicket(d tracker.Detail) ticketJSON {
	t := d.Ticket
	return ticketJSON{
		ticketRowJSON: toTicketRow(d.Row),
		Rev:           t.Rev, Body: t.Body, Steps: t.Steps, Actual: t.Actual, Expected: t.Expected, Acceptance: t.Acceptance,
		FoundVersion: t.FoundVersion, FixedVersion: t.FixedVersion, Created: timeJSON(t.Created), Closed: checkedJSON(t.Closed),
		Sender:   maybeWho(d.Sender),
		Editable: list(d.Editable),
		Actions: each(d.Actions, func(a tracker.Action) actionJSON {
			return actionJSON{a.Key, a.Name, toTrackerState(a.To), list(a.Needs)}
		}),
		Files:  each(d.Files, toTrackerFile),
		Events: each(d.Events, toTrackerEvent),
		Links:  each(d.Links, func(l tracker.Link) linkJSON { return linkJSON{l.ID, l.Kind, l.Title, toTrackerState(l.State)} }),
	}
}

func toTrackerFile(f tracker.FileView) trackerFileJSON {
	return trackerFileJSON{f.ID, f.Name, f.Type, f.Size, toWho(f.By), timeJSON(f.Added), f.Removable}
}

// toTrackerEvent 的改動照欄位在工單上的順序列出（儲存的是 map，沒有順序）。
func toTrackerEvent(e tracker.EventView) trackerEventJSON {
	changes := []changeJSON{}
	for _, f := range tracker.Fields() {
		if c, ok := e.Changes[f]; ok {
			changes = append(changes, changeJSON{f, c[0], c[1]})
		}
	}
	mentions := make([]mentionJSON, len(e.Mentions))
	for i, m := range e.Mentions {
		mentions[i] = mentionJSON{m.At, m.Len, toWho(e.Mentioned[i])}
	}
	return trackerEventJSON{e.ID, timeJSON(e.At), toWho(e.By), e.Kind, e.Note, e.Action, e.From, e.To, changes, mentions, e.Link}
}

func toTrackerNotice(n tracker.Notice) trackerNoticeJSON {
	out := trackerNoticeJSON{ID: n.ID, Reason: n.Reason, Read: n.Read, Title: n.Title}
	if n.Daily != nil {
		out.Daily = &dailyNoticeJSON{toWho(n.By), n.Daily.Day, timeJSON(n.Daily.At)}
		return out
	}
	event := toTrackerEvent(n.Event)
	out.Ticket, out.Event = &n.Event.Ticket, &event
	return out
}
