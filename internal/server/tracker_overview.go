package server

import (
	"net/http"
	"time"

	"guildhall/internal/tracker"
)

// 團隊總覽的路由（port.go 規則 50 到 54）。和其他工單路由一樣只做轉換；服務另有介面 tracker.Overview。

// UseOverview 接上團隊總覽。和 UseTracker 一起呼叫；沒呼叫時這兩條路由回 404。
func (s *Server) UseOverview(o tracker.Overview) { s.overview = o }

func (s *Server) registerOverview() {
	s.tracking("GET /api/tracker/overview/people", s.trackerProgress)
	s.tracking("GET /api/tracker/overview/quality", s.trackerQuality)
}

type progressRowJSON struct {
	Who      *whoJSON    `json:"who"`
	Inactive bool        `json:"inactive"`
	Todo     int         `json:"todo"`
	Doing    int         `json:"doing"`
	Review   int         `json:"review"`
	Returned int         `json:"returned"`
	DueSoon  int         `json:"dueSoon"`
	Overdue  int         `json:"overdue"`
	Longest  longestJSON `json:"longest"`
}

type longestJSON struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Days  int    `json:"days"`
}

type stayJSON struct {
	Category tracker.Category `json:"category"`
	Count    int              `json:"count"`
	Median   int              `json:"median"`
	Worst    int              `json:"worst"`
}

type weekJSON struct {
	Start  string `json:"start"` // 週一的日期
	Opened int    `json:"opened"`
	Closed int    `json:"closed"`
}

type sentBackJSON struct {
	ID    int64            `json:"id"`
	Title string           `json:"title"`
	State trackerStateJSON `json:"state"`
	Times int              `json:"times"`
}

func (s *Server) trackerProgress(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	if s.overview == nil {
		notFound(w, r)
		return nil
	}
	p, err := s.overview.Progress(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		People []progressRowJSON `json:"people"`
		Idle   []whoJSON         `json:"idle"`
	}{each(p.People, func(p tracker.PersonProgress) progressRowJSON {
		return progressRowJSON{maybeWho(p.Who), p.Inactive, p.Todo, p.Doing, p.Review, p.Returned, p.DueSoon, p.Overdue,
			longestJSON{p.Longest.ID, p.Longest.Title, p.Longest.Days}}
	}), each(p.Idle, toWho)})
	return nil
}

func (s *Server) trackerQuality(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	if s.overview == nil {
		notFound(w, r)
		return nil
	}
	q, err := s.overview.Quality(r.Context(), v)
	if err != nil {
		return err
	}
	ranks := map[string]int{"none": q.Ranks[""]}
	for _, rank := range tracker.Ranks() {
		ranks[rank] = q.Ranks[rank]
	}
	writeJSON(w, http.StatusOK, struct {
		Ranks    map[string]int `json:"ranks"`
		Stays    []stayJSON     `json:"stays"`
		Weeks    []weekJSON     `json:"weeks"`
		SentBack []sentBackJSON `json:"sentBack"`
	}{ranks,
		each(q.Stays, func(s tracker.Stay) stayJSON { return stayJSON{s.Category, s.Count, s.Median, s.Worst} }),
		each(q.Weeks, func(w tracker.Week) weekJSON {
			return weekJSON{tracker.Date(w.Start).Format(time.DateOnly), w.Opened, w.Closed}
		}),
		each(q.SentBack, func(b tracker.SentBackBug) sentBackJSON {
			return sentBackJSON{b.ID, b.Title, toTrackerState(b.State), b.Times}
		})})
	return nil
}
