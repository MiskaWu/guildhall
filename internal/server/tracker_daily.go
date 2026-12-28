package server

import (
	"net/http"

	"guildhall/internal/tracker"
)

// 日報與朝會的路由。規則在 internal/tracker/daily_port.go（40 到 49），線上格式在 api/tracker.yaml 的 daily 那一段。

// UseDaily 開啟日報：在 UseTracker 之後、開始服務之前呼叫。誰能用和工單完全相同。
func (s *Server) UseDaily(svc tracker.DailyService) {
	s.daily = svc
	s.tracking("GET /api/tracker/daily", s.dailyMine)
	s.tracking("PUT /api/tracker/daily", s.dailySave)
	s.tracking("GET /api/tracker/daily/team", s.dailyTeam)
}

type dailyNoticeJSON struct {
	Author whoJSON `json:"author"`
	Day    string  `json:"day"`
	At     string  `json:"at"`
}

type dailyTicketJSON struct {
	ID    int64            `json:"id"`
	Kind  tracker.Kind     `json:"kind"`
	Title string           `json:"title"`
	State trackerStateJSON `json:"state"`
}

type dailyJSON struct {
	Day        string             `json:"day"`
	Rev        int64              `json:"rev"`
	Attendance tracker.Attendance `json:"attendance"`
	Health     tracker.Health     `json:"health"`
	Yesterday  string             `json:"yesterday"`
	Plan       string             `json:"plan"`
	Blockers   string             `json:"blockers"`
	Helper     *whoJSON           `json:"helper"`
	Tickets    []dailyTicketJSON  `json:"tickets"`
	Submitted  *string            `json:"submitted"`
	Updated    string             `json:"updated"`
}

type dailyEntryJSON struct {
	Who      whoJSON    `json:"who"`
	Expected bool       `json:"expected"`
	Daily    *dailyJSON `json:"daily"`
}

func toDaily(d tracker.DailyView) dailyJSON {
	return dailyJSON{
		Day: d.Day, Rev: d.Rev, Attendance: d.Attendance, Health: d.Health, Yesterday: d.Yesterday, Plan: d.Plan, Blockers: d.Blockers,
		Helper: maybeWho(d.Helping),
		Tickets: each(d.Linked, func(t tracker.TicketRef) dailyTicketJSON {
			return dailyTicketJSON{t.ID, t.Kind, t.Title, toTrackerState(t.State)}
		}),
		Submitted: checkedJSON(d.Submitted), Updated: timeJSON(d.Updated),
	}
}

func maybeDaily(d *tracker.DailyView) *dailyJSON {
	if d == nil {
		return nil
	}
	out := toDaily(*d)
	return &out
}

func (s *Server) dailyMine(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	mine, err := s.daily.MyDaily(r.Context(), v, r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Today string      `json:"today"`
		Mine  *dailyJSON  `json:"mine"`
		Past  []dailyJSON `json:"past"`
		Next  *string     `json:"next"`
	}{mine.Today, maybeDaily(mine.Mine), each(mine.Past, toDaily), orNull(mine.Next)})
	return nil
}

func (s *Server) dailySave(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	var d tracker.DailySave
	if err := readMembers(w, r, required("day", &d.Day), required("rev", &d.Rev), required("submit", &d.Submit),
		required("attendance", &d.Attendance), required("health", &d.Health), required("yesterday", &d.Yesterday),
		required("plan", &d.Plan), required("blockers", &d.Blockers), required("helper", &d.Helper), required("tickets", &d.Tickets)); err != nil {
		return err
	}
	if d.Rev < 0 {
		return badRequest()
	}
	saved, err := s.daily.SaveDaily(r.Context(), v, d)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toDaily(saved))
	return nil
}

func (s *Server) dailyTeam(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	team, err := s.daily.TeamDaily(r.Context(), v, r.URL.Query().Get("day"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Day    string           `json:"day"`
		Today  string           `json:"today"`
		People []dailyEntryJSON `json:"people"`
	}{team.Day, team.Today, each(team.People, func(e tracker.TeamDailyEntry) dailyEntryJSON {
		return dailyEntryJSON{toWho(e.Who), e.Expected, maybeDaily(e.Daily)}
	})})
	return nil
}
