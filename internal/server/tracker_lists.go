package server

import (
	"net/http"
	"strings"

	"guildhall/internal/tracker"
)

// 首頁與清單補上的部分（port.go 的規則 30 到 33）。

// homeRowJSON 是首頁的一列：清單的一列，加上最近一次交付或退回的說明、有沒有還沒讀的通知。
type homeRowJSON struct {
	ticketRowJSON
	Handoff string `json:"handoff"`
	Unread  bool   `json:"unread"`
}

func toHomeRow(r tracker.HomeRow) homeRowJSON {
	return homeRowJSON{toTicketRow(r.Row), r.Handoff, r.Unread}
}

// sortOf 讀契約的 sort：前面有減號就是反過來排。
func sortOf(raw string) (by tracker.Sort, desc bool) {
	name, desc := strings.CutPrefix(raw, "-")
	return tracker.Sort(name), desc
}

func (s *Server) trackerCounts(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	c, err := s.tracker.Counts(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Open   int `json:"open"`
		Review int `json:"review"`
		Late   int `json:"late"`
		Severe int `json:"severe"`
	}{c.Open, c.Review, c.Late, c.Severe})
	return nil
}

func (s *Server) trackerReadTicket(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	var upTo int64
	if err := readMembers(w, r, required("upTo", &upTo)); err != nil {
		return err
	}
	if upTo < 1 {
		return badRequest()
	}
	if err := s.tracker.ReadTicket(r.Context(), v, id, upTo); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
