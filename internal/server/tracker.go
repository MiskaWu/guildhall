package server

import (
	"net/http"
	"slices"

	"guildhall/internal/knowledge"
	"guildhall/internal/tracker"
)

// 這個檔案把 Team Tracker 接上網站：誰能用，和它的路由。規則在 internal/tracker/port.go，線上格式在 api/tracker.yaml。

// UseTracker 開啟 Team Tracker：從這裡開始才有它的路由。只在設定有 tracker 這一段時呼叫，而且要在開始服務之前。
// 沒呼叫時，/api/tracker 底下和任何不存在的路徑一樣是 404。
func (s *Server) UseTracker(svc tracker.Service) {
	s.tracker = svc
	s.registerTracker()
}

func (s *Server) registerTracker() {
	s.tracking("GET /api/tracker/me", s.trackerMe)
	s.tracking("GET /api/tracker/flow", s.trackerFlow)
	s.tracking("GET /api/tracker/people", s.trackerPeople)
	s.tracking("PUT /api/tracker/people", s.trackerSetPerson)
	s.tracking("GET /api/tracker/home", s.trackerHome)
	s.tracking("GET /api/tracker/counts", s.trackerCounts)
	s.tracking("GET /api/tracker/tickets", s.trackerTickets)
	s.tracking("POST /api/tracker/tickets", s.trackerCreate)
	s.tracking("GET /api/tracker/tickets/{id}", s.trackerTicket)
	s.tracking("PATCH /api/tracker/tickets/{id}", s.trackerEdit)
	s.tracking("POST /api/tracker/tickets/{id}/actions/{action}", s.trackerAct)
	s.tracking("POST /api/tracker/tickets/{id}/comments", s.trackerComment)
	s.tracking("PUT /api/tracker/tickets/{id}/links/{other}", s.trackerRelate(tracker.Service.Link))
	s.tracking("DELETE /api/tracker/tickets/{id}/links/{other}", s.trackerRelate(tracker.Service.Unlink))
	s.tracking("POST /api/tracker/tickets/{id}/files", s.trackerAddFile)
	s.tracking("POST /api/tracker/tickets/{id}/read", s.trackerReadTicket)
	s.tracking("DELETE /api/tracker/files/{file}", s.trackerRemoveFile)
	s.tracking("GET /api/tracker/files/{file}/raw", s.trackerFileRaw)
	s.tracking("GET /api/tracker/notices", s.trackerNotices)
	s.tracking("POST /api/tracker/notices/read", s.trackerReadNotices)
	s.registerOverview()
}

// trackerHandler 讀請求、呼叫 Service、寫回應；失敗就回傳錯誤，由 trackerFail 照工單自己的對照表寫出去。
type trackerHandler func(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error

// tracking 註冊一條工單的路由：一定要登入；不能用 Team Tracker 的人和不存在的路徑一樣回 404。
func (s *Server) tracking(pattern string, h trackerHandler) {
	s.handle(pattern, Authenticated, func(w http.ResponseWriter, r *http.Request) {
		viewer, _ := s.viewerOf(r)
		v, ok := s.trackerVisitor(viewer)
		if !ok {
			notFound(w, r)
			return
		}
		if err := h(w, r, v); err != nil {
			s.trackerFail(w, r, err)
		}
	})
}

// trackerVisitor 是「這個人能不能用 Team Tracker」唯一的算法（port.go 規則 1）：網站有開，而且他屬於 tracker.groups 或是網站管理者。
// 路由與 /api/me 都只用它。
func (s *Server) trackerVisitor(v knowledge.Viewer) (tracker.Visitor, bool) {
	if s.tracker == nil {
		return tracker.Visitor{}, false
	}
	in := func(g string) bool { return slices.Contains(s.cfg.Tracker.Groups, g) }
	if !v.Admin && !slices.ContainsFunc(v.Groups, in) {
		return tracker.Visitor{}, false
	}
	return tracker.Visitor{Subject: v.Subject, Account: v.Name, Admin: v.Admin}, true
}
